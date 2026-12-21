import { dirname } from 'path'
import { isLocationTrashActive } from '../../../router'

import {
  Resource,
  isProjectSpaceResource,
  extractExtensionFromFile,
  SpaceResource,
  isTrashResource,
  HttpError
} from '@ownclouders/web-client'
import {
  ResolveStrategy,
  ResolveConflict,
  resolveFileNameDuplicate,
  ConflictDialog
} from '../../../helpers/resource'
import { urlJoin } from '@ownclouders/web-client'
import { useClientService } from '../../clientService'
import { useRouter } from '../../router'
import { computed, unref } from 'vue'
import { useGettext } from 'vue3-gettext'
import type { FileAction, FileActionOptions } from '../types'
import {
  useMessages,
  useSpacesStore,
  useUserStore,
  useResourcesStore,
  useSharesStore
} from '../../piniaStores'
import { useRestoreWorker } from '../../webWorkers/restoreWorker'

export const useFileActionsRestore = () => {
  const { showMessage, showErrorMessage } = useMessages()
  const userStore = useUserStore()
  const router = useRouter()
  const { $gettext, $ngettext } = useGettext()
  const clientService = useClientService()
  const spacesStore = useSpacesStore()
  const sharesStore = useSharesStore()
  const resourcesStore = useResourcesStore()
  const { startWorker } = useRestoreWorker()

  // restoring multiple resources to the same path concurrently fails on the server,
  // so a resource colliding with another one of the batch gets a unique name
  const ensureUniqueInBatch = (
    resource: Resource,
    resolvedResources: Resource[],
    existingResources: Resource[]
  ): Resource => {
    const parentPath = dirname(resource.path)
    const batchSiblings = resolvedResources.filter((r) => dirname(r.path) === parentPath)
    if (!batchSiblings.some((r) => r.path === resource.path)) {
      return resource
    }
    const name = resolveFileNameDuplicate(resource.name, extractExtensionFromFile(resource), [
      ...existingResources,
      ...batchSiblings
    ])
    return { ...resource, name, path: urlJoin(parentPath, name) }
  }

  // FIXME: use ConflictDialog class for this
  const collectConflicts = async (space: SpaceResource, sortedResources: Resource[]) => {
    const existingResourcesCache: Record<string, Resource[]> = {}
    const conflicts: Resource[] = []
    const resolvedResources: Resource[] = []
    const missingFolderPaths: string[] = []
    const listingErrors: Record<string, Error> = {}
    const failedResources: { resource: Resource; error: Error }[] = []
    for (const resource of sortedResources) {
      const parentPath = dirname(resource.path)

      // resources are sorted parents first, so a skipped folder is known before its children
      const skippedAncestor = failedResources.find(({ resource: failed }) =>
        resource.path.startsWith(`${failed.path}/`)
      )
      if (skippedAncestor) {
        failedResources.push({ resource, error: skippedAncestor.error })
        continue
      }

      let existingResources: Resource[] = []
      if (parentPath in existingResourcesCache) {
        existingResources = existingResourcesCache[parentPath]
      } else if (!(parentPath in listingErrors)) {
        try {
          existingResources = (
            await clientService.webdav.listFiles(space, {
              path: parentPath
            })
          ).children
          existingResourcesCache[parentPath] = existingResources
        } catch (error) {
          if (error instanceof HttpError && error.statusCode === 404) {
            missingFolderPaths.push(parentPath)
            existingResourcesCache[parentPath] = existingResources
          } else {
            // without the folder content, conflicts can't be detected and restoring could replace an existing file
            listingErrors[parentPath] = error
          }
        }
      }
      if (parentPath in listingErrors) {
        failedResources.push({ resource, error: listingErrors[parentPath] })
        continue
      }
      // only a naming conflict in the parent folder needs to be resolved by the user,
      // a conflict between resources of the batch (e.g. multiple deleted versions of the same file) gets resolved automatically
      if (existingResources.some((r) => r.name === resource.name)) {
        conflicts.push(resource)
      } else {
        resolvedResources.push(ensureUniqueInBatch(resource, resolvedResources, existingResources))
      }
    }
    return {
      existingResourcesByPath: existingResourcesCache,
      conflicts,
      resolvedResources,
      missingFolderPaths: missingFolderPaths.filter(
        (path) => !existingResourcesCache[path]?.length
      ),
      failedResources
    }
  }

  // FIXME: use ConflictDialog class for this
  const collectResolveStrategies = async (conflicts: Resource[]) => {
    let count = 0
    const resolvedConflicts = []
    const allConflictsCount = conflicts.length
    let doForAllConflicts = false
    let allConflictsStrategy: ResolveStrategy
    for (const conflict of conflicts) {
      const isFolder = conflict.type === 'folder'
      if (doForAllConflicts) {
        resolvedConflicts.push({
          resource: conflict,
          strategy: allConflictsStrategy
        })
        continue
      }
      const remainingConflictCount = allConflictsCount - count
      const conflictDialog = new ConflictDialog($gettext, $ngettext)
      const resolvedConflict: ResolveConflict = await conflictDialog.resolveFileExists(
        { name: conflict.name, isFolder } as Resource,
        remainingConflictCount,
        false
      )
      count++
      if (resolvedConflict.doForAllConflicts) {
        doForAllConflicts = true
        allConflictsStrategy = resolvedConflict.strategy
      }
      resolvedConflicts.push({
        resource: conflict,
        strategy: resolvedConflict.strategy
      })
    }
    return resolvedConflicts
  }

  const restoreResources = (
    space: SpaceResource,
    resources: Resource[],
    missingFolderPaths: string[]
  ) => {
    const originalRoute = unref(router.currentRoute)

    startWorker({ space, resources, missingFolderPaths }, async ({ successful, failed }) => {
      if (successful.length) {
        let title: string
        if (successful.length === 1) {
          title = $gettext('%{resource} was restored successfully', {
            resource: successful[0].name
          })
        } else {
          title = $gettext('%{resourceCount} files restored successfully', {
            resourceCount: successful.length.toString()
          })
        }
        showMessage({ title })

        // user hasn't navigated to another location meanwhile
        if (
          originalRoute.name === unref(router.currentRoute).name &&
          originalRoute.query?.fileId === unref(router.currentRoute).query?.fileId
        ) {
          if (isLocationTrashActive(router, 'files-trash-generic')) {
            resourcesStore.removeResources(successful)
            resourcesStore.resetSelection()
          } else {
            // restored items now live in the currently viewed folder, fetch their fresh info and show them.
            // a single failing lookup must not abort the whole refresh, so upsert whatever resolves
            const restoredResources = (
              await Promise.allSettled(
                successful.map((resource) =>
                  clientService.webdav.getFileInfo(space, { path: resource.path })
                )
              )
            )
              .filter((result) => result.status === 'fulfilled')
              .map((result) => result.value)
            if (restoredResources.length) {
              resourcesStore.upsertResources(restoredResources)
            }
          }
        }

        // Reload quota
        const graphClient = clientService.graphAuthenticated
        const updatedSpace = await graphClient.drives.getDrive(space.id, sharesStore.graphRoles)
        spacesStore.updateSpaceUsage(updatedSpace)
      }

      if (failed.length) {
        showRestoreErrorMessage(failed)
      }
    })
  }

  const showRestoreErrorMessage = (failed: { resource: Resource; error: Error }[]) => {
    const translated =
      failed.length === 1
        ? $gettext('Failed to restore "%{resource}"', { resource: failed[0].resource.name })
        : $gettext('Failed to restore %{resourceCount} files', {
            resourceCount: failed.length.toString()
          })
    showErrorMessage({ title: translated, errors: [...new Set(failed.map(({ error }) => error))] })
  }

  const handler = async ({ space, resources }: FileActionOptions) => {
    // resources need to be sorted by path ASC to recover the parents first in case of deep nested folder structure
    const sortedResources = resources.sort((a, b) => a.path.length - b.path.length)

    // collect and request existing files in associated parent folders of each resource
    const {
      existingResourcesByPath,
      conflicts,
      resolvedResources,
      missingFolderPaths,
      failedResources
    } = await collectConflicts(space, sortedResources)

    if (failedResources.length) {
      showRestoreErrorMessage(failedResources)
    }

    // iterate through conflicts and collect resolve strategies
    const resolvedConflicts = await collectResolveStrategies(conflicts)

    // iterate through conflicts and behave according to strategy
    const filesToOverwrite = resolvedConflicts
      .filter((e) => e.strategy === ResolveStrategy.REPLACE)
      .map((e) => e.resource)
    // only one resource of the batch can replace an existing one, others get a unique name
    for (const resource of filesToOverwrite) {
      const existingResources = existingResourcesByPath[dirname(resource.path)] || []
      resolvedResources.push(ensureUniqueInBatch(resource, resolvedResources, existingResources))
    }
    const filesToKeepBoth = resolvedConflicts
      .filter((e) => e.strategy === ResolveStrategy.KEEP_BOTH)
      .map((e) => e.resource)

    for (let resource of filesToKeepBoth) {
      resource = { ...resource }
      const parentPath = dirname(resource.path)
      const existingResources = existingResourcesByPath[parentPath] || []
      const extension = extractExtensionFromFile(resource)
      const resolvedName = resolveFileNameDuplicate(resource.name, extension, [
        ...existingResources,
        ...resolvedConflicts.map((e) => e.resource),
        ...resolvedResources
      ])
      resource.name = resolvedName
      resource.path = urlJoin(parentPath, resolvedName)
      resolvedResources.push(resource)
    }

    if (!resolvedResources.length) {
      return
    }

    return restoreResources(space, resolvedResources, missingFolderPaths)
  }

  const actions = computed((): FileAction[] => [
    {
      name: 'restore',
      icon: 'arrow-go-back',
      label: () => $gettext('Restore'),
      handler,
      isVisible: ({ space, resources }) => {
        if (!isLocationTrashActive(router, 'files-trash-generic')) {
          return false
        }
        if (!resources.every((r) => isTrashResource(r) && r.canBeRestored())) {
          return false
        }

        if (
          isProjectSpaceResource(space) &&
          !space.canRestoreFromTrashbin({ user: userStore.user })
        ) {
          return false
        }

        return resources.length > 0
      },
      class: 'oc-files-actions-restore-trigger'
    }
  ])

  return {
    actions,
    handler,
    // HACK: exported for unit tests:
    restoreResources,
    collectConflicts
  }
}
