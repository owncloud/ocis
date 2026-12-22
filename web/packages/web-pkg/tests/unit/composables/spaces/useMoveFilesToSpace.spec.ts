import { mock } from 'vitest-mock-extended'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { defaultComponentMocks, getComposableWrapper } from '../../../../src/testing'
import { ResourceTransfer } from '../../../../src/helpers/resource/conflictHandling/transfer'
import { TransferType } from '../../../../src/helpers/resource/conflictHandling/types'
import type { TransferFailure } from '../../../../src/helpers/resource/conflictHandling/types'
import { useMoveFilesToSpace } from '../../../../src/composables/spaces/useMoveFilesToSpace'
import { usePasteWorker } from '../../../../src/composables/webWorkers/pasteWorker'
import { useRefreshSizesAfterTransfer } from '../../../../src/composables/actions/helpers/useRefreshSizesAfterTransfer'
import { useMessages, useResourcesStore } from '../../../../src/composables/piniaStores'

vi.mock('../../../../src/composables/webWorkers/pasteWorker', () => ({
  usePasteWorker: vi.fn().mockReturnValue({ startWorker: vi.fn() })
}))

vi.mock('../../../../src/composables/actions/helpers/useRefreshSizesAfterTransfer', () => ({
  useRefreshSizesAfterTransfer: vi.fn().mockReturnValue({ refreshSizesAfterTransfer: vi.fn() })
}))

vi.mock('../../../../src/helpers/resource/conflictHandling/transfer', () => {
  const ResourceTransfer = vi.fn()
  ResourceTransfer.prototype.getTransferData = vi.fn()
  ResourceTransfer.prototype.showResultMessage = vi.fn()
  return { ResourceTransfer }
})

const sourceSpace = mock<SpaceResource>({ id: 'source-space' })
const sourceFolder = mock<Resource>({ id: 'source-folder' })
const target = mock<SpaceResource>({ id: 'target-space', name: 'Target' })
const targetRoot = mock<Resource>({ id: 'target-root', canCreate: () => true })
const file = mock<Resource>({ id: 'file-1' })

type WorkerResult = { successful: Resource[]; failed: TransferFailure[] }

describe('useMoveFilesToSpace', () => {
  beforeEach(() => {
    vi.mocked(ResourceTransfer.prototype.getTransferData).mockResolvedValue([
      { transferType: TransferType.MOVE } as any
    ])
  })

  afterEach(() => {
    vi.clearAllMocks()
  })

  it('shows an error when the target root cannot be read', async () => {
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockRejectedValue(new Error('nope'))
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    expect(useMessages().showErrorMessage).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'Could not complete the transfer' })
    )
    expect(usePasteWorker().startWorker).not.toHaveBeenCalled()
  })

  it('refuses spaces the user cannot add items to', async () => {
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(
          mock<Resource>({ canCreate: () => false })
        )
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    expect(useMessages().showErrorMessage).toHaveBeenCalledWith({
      title: 'You cannot add items to this space'
    })
    expect(ResourceTransfer).not.toHaveBeenCalled()
  })

  it('does nothing when the files already sit in the root of the target space', async () => {
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          {
            space: target,
            folder: mock<Resource>({ id: targetRoot.id }),
            resources: [file],
            canMove: true
          },
          target
        )
      }
    })
    await done

    expect(ResourceTransfer).not.toHaveBeenCalled()
    expect(useMessages().showErrorMessage).not.toHaveBeenCalled()
  })

  it('does not move files within their space when they can only be copied', async () => {
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: target, folder: sourceFolder, resources: [file], canMove: false },
          target
        )
      }
    })
    await done

    expect(ResourceTransfer).not.toHaveBeenCalled()
  })

  it('copies files that cannot be moved into another space', async () => {
    mockWorkerResult({ successful: [file], failed: [] })
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: false },
          target
        )
      }
    })
    await done

    expect(ResourceTransfer).toHaveBeenCalled()
  })

  it('does nothing when all conflicts were skipped', async () => {
    vi.mocked(ResourceTransfer.prototype.getTransferData).mockResolvedValue([])
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    expect(usePasteWorker().startWorker).not.toHaveBeenCalled()
  })

  it('shows an error when the worker fails', async () => {
    const error = new Error('worker crashed')
    vi.mocked(usePasteWorker().startWorker).mockImplementation((_data, _callback, onError) =>
      onError(error)
    )
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    expect(useMessages().showErrorMessage).toHaveBeenCalledWith({
      title: 'Could not complete the transfer',
      errors: [error]
    })
  })

  it('shows the transfer result when some items failed', async () => {
    const failed = [mock<TransferFailure>({ incomplete: undefined })]
    mockWorkerResult({ successful: [], failed })
    const { done } = getWrapper({
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    expect(ResourceTransfer.prototype.showResultMessage).toHaveBeenCalledWith(
      failed,
      [],
      TransferType.MOVE
    )
    expect(useRefreshSizesAfterTransfer().refreshSizesAfterTransfer).not.toHaveBeenCalled()
  })

  it('removes moved rows and clears their selection while the user is still at the source', async () => {
    const other = mock<Resource>({ id: 'other' })
    mockWorkerResult({ successful: [file], failed: [] })
    const { done } = getWrapper({
      currentSpace: sourceSpace,
      currentFolder: sourceFolder,
      setup: async ({ move }, mocks) => {
        useResourcesStore().selectedIds = [file.id, other.id]
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    const resourcesStore = useResourcesStore()
    expect(resourcesStore.removeResources).toHaveBeenCalledWith([file])
    expect(resourcesStore.setSelection).toHaveBeenCalledWith([other.id])
    expect(useMessages().showMessage).toHaveBeenCalledWith(
      expect.objectContaining({ status: 'success', title: 'Moved 1 item to Target' })
    )
    expect(useRefreshSizesAfterTransfer().refreshSizesAfterTransfer).toHaveBeenCalledWith({
      space: target,
      folderId: sourceFolder.id
    })
  })

  it('leaves the files list alone once the user navigated away from the source', async () => {
    mockWorkerResult({ successful: [file], failed: [] })
    const { done } = getWrapper({
      currentSpace: sourceSpace,
      currentFolder: mock<Resource>({ id: 'elsewhere' }),
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    const resourcesStore = useResourcesStore()
    expect(resourcesStore.removeResources).not.toHaveBeenCalled()
    expect(resourcesStore.setSelection).not.toHaveBeenCalled()
  })

  it('keeps the source rows when the transfer became a copy', async () => {
    vi.mocked(ResourceTransfer.prototype.getTransferData).mockResolvedValue([
      { transferType: TransferType.COPY } as any
    ])
    mockWorkerResult({ successful: [file], failed: [] })
    const { done } = getWrapper({
      currentSpace: sourceSpace,
      currentFolder: sourceFolder,
      setup: async ({ move }, mocks) => {
        mocks.$clientService.webdav.getFileInfo.mockResolvedValue(targetRoot)
        await move(
          { space: sourceSpace, folder: sourceFolder, resources: [file], canMove: true },
          target
        )
      }
    })
    await done

    expect(useResourcesStore().removeResources).not.toHaveBeenCalled()
    expect(useMessages().showMessage).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'Copied 1 item to Target' })
    )
    expect(useRefreshSizesAfterTransfer().refreshSizesAfterTransfer).toHaveBeenCalledWith({
      space: target,
      folderId: targetRoot.id
    })
  })
})

function mockWorkerResult(result: WorkerResult) {
  vi.mocked(usePasteWorker().startWorker).mockImplementation((_data, callback) => callback(result))
}

function getWrapper({
  setup,
  currentSpace,
  currentFolder
}: {
  setup: (
    instance: ReturnType<typeof useMoveFilesToSpace>,
    mocks: ReturnType<typeof defaultComponentMocks>
  ) => Promise<void>
  currentSpace?: SpaceResource
  currentFolder?: Resource
}) {
  const mocks = defaultComponentMocks()

  // the composable wrapper runs `setup` on mount without waiting for it, `done` lets a test wait
  let done: Promise<void>
  const wrapper = getComposableWrapper(
    () => {
      done = setup(useMoveFilesToSpace(), mocks)
    },
    {
      mocks,
      provide: mocks,
      pluginOptions: {
        piniaOptions: {
          resourcesStore: { currentFolder },
          spacesState: { currentSpace }
        }
      }
    }
  )
  return { wrapper, done }
}
