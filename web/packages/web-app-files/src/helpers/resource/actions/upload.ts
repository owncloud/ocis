import { Language } from 'vue3-gettext'
import { Resource } from '@ownclouders/web-client'
import { extractExtensionFromFile } from '@ownclouders/web-client'
import {
  ConflictDialog,
  OcUppyFile,
  ResolveConflict,
  resolveFileNameDuplicate,
  ResolveStrategy,
  ResourceConflictModal,
  ResourcesStore,
  useModals
} from '@ownclouders/web-pkg'

interface ConflictedResource {
  name: string
  type: string
}

const getRootFolderName = (relativeFolder?: string): string =>
  relativeFolder ? relativeFolder.replace(/^\/+/, '').split('/')[0] : ''

const replaceRootFolderName = (path: string, folder: string, newFolderName: string): string => {
  if (!path) {
    return path
  }
  const leadingSlash = path.startsWith('/') ? '/' : ''
  const withoutLeadingSlash = path.replace(/^\/+/, '')
  if (withoutLeadingSlash === folder || withoutLeadingSlash.startsWith(`${folder}/`)) {
    return `${leadingSlash}${newFolderName}${withoutLeadingSlash.slice(folder.length)}`
  }
  return path
}

/**
 * Upload endpoints end in `<upload folder url>/<relative folder>`, plus `/<file name>` for XHR
 * uploads. Rewrites the root folder segment of that relative folder part, leaving the upload
 * folder url (which may contain a segment with the same name) untouched.
 */
const replaceRootFolderInEndpoint = (
  endpoint: string,
  relativeFolder: string,
  folder: string,
  newFolderName: string
): string => {
  if (!endpoint || !relativeFolder) {
    return endpoint
  }
  const encodedRelativeFolder = relativeFolder
    .replace(/^\/+/, '')
    .split('/')
    .map(encodeURIComponent)
    .join('/')
  const needle = `/${encodedRelativeFolder}`
  let index = endpoint.lastIndexOf(needle)
  while (index > 0) {
    const next = endpoint.charAt(index + needle.length)
    if (next === '' || next === '/' || next === '?') {
      const start = index + 1
      return (
        endpoint.slice(0, start) +
        encodeURIComponent(newFolderName) +
        endpoint.slice(start + encodeURIComponent(folder).length)
      )
    }
    index = endpoint.lastIndexOf(needle, index - 1)
  }
  return endpoint
}

/**
 * Same as `replaceRootFolderInEndpoint`, for endpoints that end in `/<file name>` (XHR uploads).
 * The file name is stripped before searching and added back after, so a file named like its
 * root folder does not get its own name rewritten instead of the folder segment.
 */
const replaceRootFolderInFileEndpoint = (
  endpoint: string,
  fileName: string,
  relativeFolder: string,
  folder: string,
  newFolderName: string
): string => {
  const suffix = `/${encodeURIComponent(fileName)}`
  if (!endpoint?.endsWith(suffix)) {
    return replaceRootFolderInEndpoint(endpoint, relativeFolder, folder, newFolderName)
  }
  return (
    replaceRootFolderInEndpoint(
      endpoint.slice(0, -suffix.length),
      relativeFolder,
      folder,
      newFolderName
    ) + suffix
  )
}

const replaceFileNameInEndpoint = (
  endpoint: string,
  fileName: string,
  newFileName: string
): string => {
  const suffix = `/${encodeURIComponent(fileName)}`
  if (!endpoint?.endsWith(suffix)) {
    return endpoint
  }
  return `${endpoint.slice(0, -suffix.length)}/${encodeURIComponent(newFileName)}`
}

export class UploadResourceConflict extends ConflictDialog {
  resourcesStore: ResourcesStore

  constructor(resourcesStore: ResourcesStore, language: Language) {
    const { $gettext, $ngettext } = language
    super($gettext, $ngettext)

    this.resourcesStore = resourcesStore
  }

  resolveFileExists(
    resource: Resource,
    conflictCount: number,
    suggestMerge = false,
    separateSkipHandling = false // separate skip-handling between files and folders
  ): Promise<ResolveConflict> {
    const { dispatchModal } = useModals()

    return new Promise<ResolveConflict>((resolve) => {
      dispatchModal({
        variation: 'danger',
        title: resource.isFolder
          ? this.$gettext('Folder already exists')
          : this.$gettext('File already exists'),
        hideActions: true,
        customComponent: ResourceConflictModal,
        customComponentAttrs: () => ({
          confirmSecondaryTextOverwrite: resource.isFolder
            ? this.$gettext('Merge')
            : this.$gettext('Replace'),
          resource,
          conflictCount,
          suggestMerge,
          separateSkipHandling,
          callbackFn: (conflict: ResolveConflict) => {
            resolve(conflict)
          }
        })
      })
    })
  }

  getConflicts(files: OcUppyFile[]): ConflictedResource[] {
    const conflicts: ConflictedResource[] = []
    for (const file of files) {
      const relativeFilePath = file.meta.relativePath
      if (relativeFilePath) {
        // Logic for folders, applies to all files inside folder and subfolders
        const rootFolder = getRootFolderName(relativeFilePath)
        const exists = this.resourcesStore.resources.find((f) => f.name === rootFolder)
        if (exists) {
          if (conflicts.some((conflict) => conflict.name === rootFolder)) {
            continue
          }
          conflicts.push({ name: rootFolder, type: 'folder' })
          continue
        }
      }
      // Logic for files
      const exists = this.resourcesStore.resources.find(
        (f) => f.name === file.name && !file.meta.relativeFolder
      )
      if (exists) {
        conflicts.push({ name: file.name, type: 'file' })
      }
    }
    return conflicts
  }

  async displayOverwriteDialog(
    files: OcUppyFile[],
    conflicts: ConflictedResource[]
  ): Promise<OcUppyFile[]> {
    let fileCount = 0
    let folderCount = 0
    const resolvedFileConflicts: { name: string; strategy: ResolveStrategy }[] = []
    const resolvedFolderConflicts: { name: string; strategy: ResolveStrategy }[] = []
    let doForAllConflicts = false
    let allConflictsStrategy
    let doForAllConflictsFolders = false
    let allConflictsStrategyFolders

    for (const conflict of conflicts) {
      const isFolder = conflict.type === 'folder'
      const conflictArray = isFolder ? resolvedFolderConflicts : resolvedFileConflicts

      if (doForAllConflicts && !isFolder) {
        conflictArray.push({
          name: conflict.name,
          strategy: allConflictsStrategy
        })
        continue
      }
      if (doForAllConflictsFolders && isFolder) {
        conflictArray.push({
          name: conflict.name,
          strategy: allConflictsStrategyFolders
        })
        continue
      }

      const conflictsLeft =
        conflicts.filter((c) => c.type === conflict.type).length -
        (isFolder ? folderCount : fileCount)

      const resolvedConflict: ResolveConflict = await this.resolveFileExists(
        { name: conflict.name, isFolder } as Resource,
        conflictsLeft,
        isFolder,
        true
      )
      isFolder ? folderCount++ : fileCount++
      if (resolvedConflict.doForAllConflicts) {
        if (isFolder) {
          doForAllConflictsFolders = true
          allConflictsStrategyFolders = resolvedConflict.strategy
        } else {
          doForAllConflicts = true
          allConflictsStrategy = resolvedConflict.strategy
        }
      }

      conflictArray.push({
        name: conflict.name,
        strategy: resolvedConflict.strategy
      })
    }
    const filesToSkip = resolvedFileConflicts
      .filter((e) => e.strategy === ResolveStrategy.SKIP)
      .map((e) => e.name)
    const foldersToSkip = resolvedFolderConflicts
      .filter((e) => e.strategy === ResolveStrategy.SKIP)
      .map((e) => e.name)

    // file conflicts only exist for files in the upload root, so a skipped root file must not
    // filter out files with the same name inside uploaded folders
    files = files.filter((e) => e.meta.relativeFolder || !filesToSkip.includes(e.name))
    files = files.filter(
      (file) =>
        !foldersToSkip.some(
          (folderName) => getRootFolderName(file.meta.relativeFolder) === folderName
        )
    )

    const filesToKeepBoth = resolvedFileConflicts
      .filter((e) => e.strategy === ResolveStrategy.KEEP_BOTH)
      .map((e) => e.name)
    const foldersToKeepBoth = resolvedFolderConflicts
      .filter((e) => e.strategy === ResolveStrategy.KEEP_BOTH)
      .map((e) => e.name)

    for (const fileName of filesToKeepBoth) {
      const file = files.find((e) => e.name === fileName && !e.meta.relativeFolder)
      const extension = extractExtensionFromFile({ name: fileName } as Resource)
      file.name = resolveFileNameDuplicate(fileName, extension, this.resourcesStore.resources)
      file.meta.name = file.name
      if (file.xhrUpload?.endpoint) {
        const endpoint =
          typeof file.xhrUpload.endpoint === 'function'
            ? await file.xhrUpload.endpoint(file)
            : file.xhrUpload.endpoint

        file.xhrUpload.endpoint = replaceFileNameInEndpoint(endpoint, fileName, file.name)
      }
    }
    for (const folder of foldersToKeepBoth) {
      const filesInFolder = files.filter((e) => getRootFolderName(e.meta.relativeFolder) === folder)
      for (const file of filesInFolder) {
        const newFolderName = resolveFileNameDuplicate(folder, '', this.resourcesStore.resources)
        const relativeFolder = file.meta.relativeFolder
        if (file.xhrUpload?.endpoint) {
          // XHR endpoints, and the tusEndpoint meta copied from them, end in the file name
          file.meta.tusEndpoint = replaceRootFolderInFileEndpoint(
            file.meta.tusEndpoint,
            file.name,
            relativeFolder,
            folder,
            newFolderName
          )
          const endpoint =
            typeof file.xhrUpload.endpoint === 'function'
              ? await file.xhrUpload.endpoint(file)
              : file.xhrUpload.endpoint

          file.xhrUpload.endpoint = replaceRootFolderInFileEndpoint(
            endpoint,
            file.name,
            relativeFolder,
            folder,
            newFolderName
          )
        } else {
          file.meta.tusEndpoint = replaceRootFolderInEndpoint(
            file.meta.tusEndpoint,
            relativeFolder,
            folder,
            newFolderName
          )
        }
        if (file.tus?.endpoint) {
          file.tus.endpoint = replaceRootFolderInEndpoint(
            file.tus.endpoint,
            relativeFolder,
            folder,
            newFolderName
          )
        }
        file.meta.relativeFolder = replaceRootFolderName(relativeFolder, folder, newFolderName)
        file.meta.relativePath = replaceRootFolderName(
          file.meta.relativePath,
          folder,
          newFolderName
        )
      }
    }
    return files
  }
}
