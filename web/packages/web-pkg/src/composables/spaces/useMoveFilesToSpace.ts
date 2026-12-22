import { ref } from 'vue'
import { useGettext } from 'vue3-gettext'
import type { SpaceResource } from '@ownclouders/web-client'
import { ResourceTransfer, TransferType } from '../../helpers/resource/conflictHandling'
import { createLocationSpaces } from '../../router'
import { createFileRouteOptions } from '../../helpers/router'
import { useRouter } from '../router'
import { useClientService } from '../clientService'
import { useMessages, useResourcesStore, useSpacesStore, type ResourceDrag } from '../piniaStores'
import { usePasteWorker } from '../webWorkers'
import { useRefreshSizesAfterTransfer } from '../actions/helpers/useRefreshSizesAfterTransfer'

export const useMoveFilesToSpace = () => {
  const clientService = useClientService()
  const resourcesStore = useResourcesStore()
  const spacesStore = useSpacesStore()
  const { startWorker } = usePasteWorker()
  const { refreshSizesAfterTransfer } = useRefreshSizesAfterTransfer()
  const router = useRouter()
  const { showMessage, showErrorMessage } = useMessages()
  const { $gettext, $ngettext } = useGettext()
  const moving = ref(false)

  const move = async (
    {
      space: sourceSpace,
      folder: sourceFolder,
      resources: files,
      canMove
    }: Pick<ResourceDrag, 'space' | 'folder' | 'resources' | 'canMove'>,
    target: SpaceResource
  ) => {
    if (moving.value) {
      return
    }

    moving.value = true
    try {
      const root = await clientService.webdav.getFileInfo(target, { path: '/' })
      if (!root?.canCreate?.()) {
        showErrorMessage({ title: $gettext('You cannot add items to this space') })
        return
      }

      const sameSpace = sourceSpace.id === target.id
      if (sameSpace && (!canMove || sourceFolder.id === root.id)) {
        return
      }

      const transfer = new ResourceTransfer(
        sourceSpace,
        files,
        target,
        root,
        ref(sourceFolder),
        clientService,
        $gettext,
        $ngettext
      )
      // ResourceTransfer asks for confirmation before converting a cross-space move to a copy.
      const data = await transfer.getTransferData(TransferType.MOVE)
      if (!data.length) {
        return
      }

      const type = data[0].transferType
      const isMove = type === TransferType.MOVE
      await new Promise<void>((resolve, reject) => {
        startWorker(
          data,
          ({ successful, failed }) => {
            resolve()
            if (failed.length) {
              transfer.showResultMessage(failed, successful, type)
            } else if (successful.length) {
              const count = successful.length
              const params = { count: String(count), space: target.name }
              showMessage({
                status: 'success',
                title: isMove
                  ? $ngettext(
                      'Moved %{count} item to %{space}',
                      'Moved %{count} items to %{space}',
                      count,
                      params
                    )
                  : $ngettext(
                      'Copied %{count} item to %{space}',
                      'Copied %{count} items to %{space}',
                      count,
                      params
                    ),
                actions: [
                  {
                    label: $gettext('Open space'),
                    ariaLabel: $gettext('Open %{space}', { space: target.name }),
                    onClick: () =>
                      router.push(
                        createLocationSpaces(
                          'files-spaces-generic',
                          createFileRouteOptions(target, { path: '/', fileId: target.id })
                        )
                      )
                  }
                ]
              })
            }
            const stillAtSource =
              spacesStore.currentSpace?.id === sourceSpace.id &&
              resourcesStore.currentFolder?.id === sourceFolder.id
            if (isMove && stillAtSource) {
              resourcesStore.removeResources(successful)
              const movedIds = new Set(successful.map(({ id }) => id))
              resourcesStore.setSelection(
                resourcesStore.selectedIds.filter((id) => !movedIds.has(id))
              )
            }
            if (successful.length || failed.some(({ incomplete }) => incomplete)) {
              void refreshSizesAfterTransfer({
                space: target,
                folderId: isMove ? sourceFolder.id : root.id
              })
            }
          },
          reject
        )
      })
    } catch (error) {
      showErrorMessage({ title: $gettext('Could not complete the transfer'), errors: [error] })
    } finally {
      moving.value = false
    }
  }

  return { move, moving }
}
