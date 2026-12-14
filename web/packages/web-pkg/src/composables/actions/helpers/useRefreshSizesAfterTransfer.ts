import { unref } from 'vue'
import { storeToRefs } from 'pinia'
import { isSpaceResource, SpaceResource } from '@ownclouders/web-client'
import { useClientService } from '../../clientService'
import { useResourcesStore } from '../../piniaStores'
import { useRefreshSpaceUsage } from '../../spaces/useRefreshSpaceUsage'

/**
 * Copying or moving resources into a folder (duplicate, paste) changes the used quota of the
 * target space and the size of the target folder. The files list only adds the new resources,
 * so this fetches both numbers again:
 * - the quota and size of the space: shown in the user menu (personal space) and as the total
 *   below the files list in a project space root, where the space is the current folder
 * - the size of the current folder: shown as the total below the files list everywhere else,
 *   e.g. in the personal space
 */
export const useRefreshSizesAfterTransfer = () => {
  const clientService = useClientService()
  const resourcesStore = useResourcesStore()
  const { currentFolder } = storeToRefs(resourcesStore)
  const { refreshSpaceUsage } = useRefreshSpaceUsage()

  const refreshFolderSize = async (space: SpaceResource, folderId: string) => {
    const folder = unref(currentFolder)
    // the user has opened another folder meanwhile
    if (!folder || folder.id !== folderId) {
      return
    }
    // in a project space root the current folder is the space, its size comes with the space usage
    if (isSpaceResource(folder)) {
      return
    }

    const { size } = await clientService.webdav.getFileInfo(space, folder)
    folder.size = size
  }

  /**
   * @param space - the space the resources were copied or moved into
   * @param folderId - the id of the folder the resources were copied or moved into
   */
  const refreshSizesAfterTransfer = async ({
    space,
    folderId
  }: {
    space: SpaceResource
    folderId: string
  }) => {
    // the transfer itself has succeeded, so a failed refresh only leaves the old numbers
    const results = await Promise.allSettled([
      refreshSpaceUsage(space),
      refreshFolderSize(space, folderId)
    ])
    results
      .filter((result): result is PromiseRejectedResult => result.status === 'rejected')
      .forEach(({ reason }) => console.error(reason))
  }

  return { refreshSizesAfterTransfer }
}
