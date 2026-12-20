import { isSameResource } from '../../../helpers/resource'
import { isLocationTrashActive, isLocationSharesActive } from '../../../router'
import {
  PASSWORD_PROTECTED_FOLDER_FILE_EXTENSION,
  PASSWORD_PROTECTED_FOLDER_RENAMED_MESSAGE,
  Resource
} from '@ownclouders/web-client'
import { dirname, join } from 'path'
import { OpenEditor, WebDAV } from '@ownclouders/web-client/webdav'
import {
  SpaceResource,
  isPublicSpaceResource,
  isShareSpaceResource,
  extractNameWithoutExtension
} from '@ownclouders/web-client'
import { useResolvePasswordProtectedFolderCounterpart } from '../helpers'
import { createFileRouteOptions } from '../../../helpers/router'
import { renameResource as _renameResource } from '../../../helpers/resource'
import { computed, Ref } from 'vue'
import { useClientService } from '../../clientService'
import { useRouter } from '../../router'
import { useGettext } from 'vue3-gettext'
import { FileAction, FileActionOptions } from '../types'
import {
  useMessages,
  useModals,
  useCapabilityStore,
  useConfigStore,
  useResourcesStore,
  useUserStore
} from '../../piniaStores'
import { useAbility } from '../../ability'

type RenameOptions = {
  openEditor?: Ref<OpenEditor>
  onRename?: (rename: () => Promise<Resource | void>) => Promise<void>
}

export const useFileActionsRename = ({ onRename, openEditor }: RenameOptions = {}) => {
  const { showErrorMessage } = useMessages()
  const capabilityStore = useCapabilityStore()
  const router = useRouter()
  const { $gettext } = useGettext()
  const clientService = useClientService()
  const configStore = useConfigStore()
  const { dispatchModal } = useModals()
  const userStore = useUserStore()
  const ability = useAbility()

  const resourcesStore = useResourcesStore()
  const { setCurrentFolder, upsertResource } = resourcesStore
  const { getPsecFile } = useResolvePasswordProtectedFolderCounterpart()

  const getNameErrorMsg = (
    resource: Resource,
    newName: string,
    parentResources: Resource[] = undefined
  ) => {
    const newPath =
      resource.path.substring(0, resource.path.length - resource.name.length) + newName

    if (!newName) {
      return $gettext('The name cannot be empty')
    }

    if (/[/]/.test(newName)) {
      return $gettext('The name cannot contain "/"')
    }

    if (newName === '.') {
      return $gettext('The name cannot be equal to "."')
    }

    if (newName === '..') {
      return $gettext('The name cannot be equal to ".."')
    }

    if (/\s+$/.test(newName)) {
      return $gettext('The name cannot end with whitespace')
    }

    const exists = resourcesStore.resources.find(
      (file) => file.path === newPath && resource.name !== newName
    )
    if (exists) {
      const translated = $gettext('The name "%{name}" is already taken')
      return $gettext(translated, { name: newName })
    }

    if (parentResources) {
      const exists = parentResources.find(
        (file) => file.path === newPath && resource.name !== newName
      )

      if (exists) {
        const translated = $gettext('The name "%{name}" is already taken')
        return $gettext(translated, { name: newName })
      }
    }

    return null
  }

  const renameResource = async (space: SpaceResource, resource: Resource, newName: string) => {
    let currentFolder = resourcesStore.currentFolder

    try {
      // Renaming the real folder of a password protected folder must keep the `.psec`
      // pointer file in sync. The pointer is named `<folderName>.psec` and may live in a
      // different space than the folder (which always lives in the personal space), so it
      // has to be resolved from the folder's current name *before* the folder is moved.
      const isPasswordProtectedFolder =
        resource.isFolder &&
        resource.path.startsWith('/.PasswordProtectedFolders/projects/') &&
        resource.name !== newName
      const psecFilePromise = isPasswordProtectedFolder
        ? getPsecFile(resource)
        : Promise.resolve(null)

      const newPath = join(dirname(resource.path), newName)
      await clientService.webdav.moveFiles(
        space,
        resource,
        space,
        { path: newPath },
        { openEditor: openEditor?.value }
      )

      const resolvedPsecFile = await psecFilePromise
      if (resolvedPsecFile) {
        const { psecFile, space: psecSpace } = resolvedPsecFile
        const newPsecName = `${newName}.${PASSWORD_PROTECTED_FOLDER_FILE_EXTENSION}`
        const newPsecPath = join(dirname(psecFile.path), newPsecName)

        await (clientService.webdav as WebDAV).moveFiles(psecSpace, psecFile, psecSpace, {
          path: newPsecPath
        })

        const updatedPsecFile = { ...psecFile } as Resource
        _renameResource(psecSpace, updatedPsecFile, newPsecPath)
        upsertResource(updatedPsecFile)
      }

      // When this app instance runs framed inside the password-protected-folder view modal,
      // renaming the shared folder (the public link root) here cannot update the owner's
      // `.psec` pointer file: it lives in the parent window's session and is coupled only by
      // name. Notify the parent so it can rename the `.psec` file at the same time. The check
      // `resource.fileId === space.fileId` guarantees this only fires for the shared folder
      // itself, never for a child resource renamed inside it.
      if (
        window.parent !== window &&
        configStore.options.passwordProtectedFolderView &&
        isPublicSpaceResource(space) &&
        resource.fileId === space.fileId
      ) {
        window.parent.postMessage(
          { name: PASSWORD_PROTECTED_FOLDER_RENAMED_MESSAGE, data: { newName } },
          window.location.origin
        )
      }

      const isCurrentFolder = isSameResource(resource, currentFolder)

      if (isShareSpaceResource(space) && resource.isReceivedShare()) {
        space.rename(newName)

        if (isCurrentFolder) {
          currentFolder = { ...currentFolder } as Resource
          currentFolder.name = newName
          setCurrentFolder(currentFolder)
          await router.push(
            createFileRouteOptions(space, {
              path: '',
              fileId: resource.fileId
            })
          )
          return
        }

        const sharedResource = { ...resource }
        sharedResource.name = newName
        upsertResource(sharedResource)
        return sharedResource
      }

      if (isCurrentFolder) {
        currentFolder = { ...currentFolder } as Resource
        _renameResource(space, currentFolder, newPath)
        setCurrentFolder(currentFolder)
        await router.push(
          createFileRouteOptions(space, {
            path: newPath,
            fileId: resource.fileId
          })
        )
        return
      }
      const fileResource = { ...resource } as Resource
      _renameResource(space, fileResource, newPath)
      upsertResource(fileResource)
      return fileResource
    } catch (error) {
      console.error(error)
      let title = $gettext('Failed to rename "%{file}" to "%{newName}"', {
        file: resource.name,
        newName
      })
      if (error.statusCode === 423) {
        title = $gettext('Failed to rename "%{file}" to "%{newName}" - the file is locked', {
          file: resource.name,
          newName
        })
      }
      showErrorMessage({ title, errors: [error] })
    }
  }

  const handler = async ({ space, resources }: FileActionOptions) => {
    const currentFolder = resourcesStore.currentFolder
    let parentResources: Resource[]
    if (isSameResource(resources[0], currentFolder)) {
      const parentPath = dirname(currentFolder.path)
      parentResources = (await clientService.webdav.listFiles(space, { path: parentPath })).children
    }

    const areFileExtensionsShown = resourcesStore.areFileExtensionsShown
    const suffix =
      !areFileExtensionsShown && resources[0].extension ? `.${resources[0].extension}` : ''
    const onConfirm = async (newName: string) => {
      const rename = () => renameResource(space, resources[0], newName + suffix)
      if (onRename) {
        await onRename(rename)
      } else {
        await rename()
      }
    }
    const checkName = (newName: string, setError: (error: string) => void) => {
      const error = getNameErrorMsg(resources[0], newName && newName + suffix, parentResources)
      setError(error)
    }
    const nameWithoutExtension = extractNameWithoutExtension(resources[0])
    const modalTitle =
      !resources[0].isFolder && !areFileExtensionsShown ? nameWithoutExtension : resources[0].name

    const title = resources[0].isFolder
      ? $gettext('Rename folder %{name}', { name: modalTitle })
      : $gettext('Rename file %{name}', { name: modalTitle })

    const inputValue =
      !resources[0].isFolder && !areFileExtensionsShown ? nameWithoutExtension : resources[0].name

    const inputSelectionRange =
      resources[0].isFolder || !areFileExtensionsShown
        ? null
        : ([0, nameWithoutExtension.length] as [number, number])

    dispatchModal({
      variation: 'passive',
      title,
      confirmText: $gettext('Rename'),
      hasInput: true,
      inputValue,
      inputSelectionRange,
      inputLabel: resources[0].isFolder ? $gettext('Folder name') : $gettext('File name'),
      onConfirm,
      onInput: checkName
    })
  }

  const actions = computed((): FileAction[] => [
    {
      name: 'rename',
      icon: 'pencil',
      label: () => {
        return $gettext('Rename')
      },
      handler,
      isVisible: ({ resources }) => {
        if (isLocationTrashActive(router, 'files-trash-generic')) {
          return false
        }
        if (
          isLocationSharesActive(router, 'files-shares-with-me') &&
          !capabilityStore.sharingCanRename
        ) {
          return false
        }
        if (resources.length !== 1) {
          return false
        }

        // FIXME: Remove this check as soon as renaming shares works as expected
        // see https://github.com/owncloud/ocis/issues/4866
        const rootShareIncluded = configStore.options.routing.fullShareOwnerPaths
          ? resources.some((r) => r.remoteItemPath && r.path)
          : resources.some((r) => r.remoteItemId && r.path === '/')
        if (rootShareIncluded) {
          return false
        }

        if (
          resources[0].locked &&
          (!openEditor?.value.session || resources[0].lockOwner !== openEditor.value.provider)
        ) {
          return false
        }

        const renameDisabled = resources.some((resource) => {
          return !resource.canRename({ user: userStore.user, ability }) || resource.processing
        })
        return !renameDisabled
      },
      class: 'oc-files-actions-rename-trigger'
    }
  ])

  return {
    actions,
    // HACK: exported for unit tests:
    getNameErrorMsg,
    renameResource
  }
}
