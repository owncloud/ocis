import {
  isPersonalSpaceResource,
  isProjectSpaceResource,
  SpaceResource
} from '@ownclouders/web-client'
import { useClientService } from '../clientService'
import { useSharesStore, useSpacesStore, useUserStore } from '../piniaStores'

/**
 * Fetches the quota and size of a space again after its content has changed, e.g. after files
 * were copied into it or a file was saved in an editor. They are shown in the user menu
 * (personal space) and as the total below the files list in a project space root.
 */
export const useRefreshSpaceUsage = () => {
  const clientService = useClientService()
  const spacesStore = useSpacesStore()
  const sharesStore = useSharesStore()
  const userStore = useUserStore()

  const refreshSpaceUsage = async (space: SpaceResource) => {
    // the same spaces as after an upload: public links and shares have no drive to fetch
    const isOwnPersonalSpace = isPersonalSpaceResource(space) && space.isOwner(userStore.user)
    if (!isProjectSpaceResource(space) && !isOwnPersonalSpace) {
      return
    }

    const updatedSpace = await clientService.graphAuthenticated.drives.getDrive(
      space.id,
      sharesStore.graphRoles
    )
    spacesStore.updateSpaceUsage(updatedSpace)
  }

  return { refreshSpaceUsage }
}
