import { mock } from 'vitest-mock-extended'
import { Resource, SpaceResource } from '@ownclouders/web-client'
import { defaultComponentMocks, getComposableWrapper } from '../../../../../src/testing'
import { useRefreshSizesAfterTransfer } from '../../../../../src/composables/actions/helpers/useRefreshSizesAfterTransfer'
import { useResourcesStore, useSpacesStore } from '../../../../../src/composables/piniaStores'

const ownPersonalSpace = mock<SpaceResource>({
  id: 'personal-1',
  driveType: 'personal',
  isOwner: () => true
})
const projectSpace = mock<SpaceResource>({ id: 'project-1', driveType: 'project', type: 'space' })
const updatedDrive = mock<SpaceResource>({ id: 'personal-1', size: 200000 })

describe('useRefreshSizesAfterTransfer', () => {
  describe('space usage', () => {
    it.each([
      {
        scenario: 'refreshes it for the own personal space',
        space: ownPersonalSpace,
        refresh: true
      },
      { scenario: 'refreshes it for a project space', space: projectSpace, refresh: true },
      {
        scenario: 'leaves it alone for the personal space of someone else',
        space: mock<SpaceResource>({
          id: 'personal-2',
          driveType: 'personal',
          isOwner: () => false
        }),
        refresh: false
      },
      {
        scenario: 'leaves it alone for a share',
        space: mock<SpaceResource>({ id: 'share-1', driveType: 'share' }),
        refresh: false
      },
      {
        scenario: 'leaves it alone for a public link',
        space: mock<SpaceResource>({ id: 'public-1', driveType: 'public' }),
        refresh: false
      }
    ])('$scenario', async ({ space, refresh }) => {
      await runRefresh({
        currentFolder: mock<Resource>({ id: 'folder-1', type: 'folder' }),
        space,
        folderId: 'folder-1',
        expect: ({ $clientService }) => {
          const { getDrive } = $clientService.graphAuthenticated.drives
          const { updateSpaceUsage } = useSpacesStore()
          if (refresh) {
            expect(getDrive).toHaveBeenCalledWith(space.id, expect.anything())
            expect(updateSpaceUsage).toHaveBeenCalledWith(updatedDrive)
          } else {
            expect(getDrive).not.toHaveBeenCalled()
            expect(updateSpaceUsage).not.toHaveBeenCalled()
          }
        }
      })
    })
  })

  describe('current folder size', () => {
    it('updates the size of the folder the resources were copied into', async () => {
      const currentFolder = mock<Resource>({
        id: 'folder-1',
        type: 'folder',
        path: '/',
        size: 100000
      })
      await runRefresh({
        currentFolder,
        space: ownPersonalSpace,
        folderId: 'folder-1',
        expect: ({ $clientService }) => {
          expect($clientService.webdav.getFileInfo).toHaveBeenCalledWith(
            ownPersonalSpace,
            currentFolder
          )
          expect(useResourcesStore().currentFolder.size).toBe(200000)
        }
      })
    })

    it('leaves the folder alone when it is the space itself (project space root)', async () => {
      await runRefresh({
        currentFolder: projectSpace,
        space: projectSpace,
        folderId: projectSpace.id,
        expect: ({ $clientService }) => {
          expect($clientService.webdav.getFileInfo).not.toHaveBeenCalled()
          // the size of the space comes with the space usage instead
          expect(useSpacesStore().updateSpaceUsage).toHaveBeenCalledWith(updatedDrive)
        }
      })
    })

    it('leaves the folder alone when the user has opened another folder meanwhile', async () => {
      await runRefresh({
        currentFolder: mock<Resource>({ id: 'folder-2', type: 'folder', size: 5 }),
        space: ownPersonalSpace,
        folderId: 'folder-1',
        expect: ({ $clientService }) => {
          expect($clientService.webdav.getFileInfo).not.toHaveBeenCalled()
          expect(useResourcesStore().currentFolder.size).toBe(5)
          // the quota has changed nevertheless
          expect(useSpacesStore().updateSpaceUsage).toHaveBeenCalledWith(updatedDrive)
        }
      })
    })
  })

  it('still updates the folder size when fetching the space fails', async () => {
    const error = new Error('graph unavailable')
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await runRefresh({
      currentFolder: mock<Resource>({ id: 'folder-1', type: 'folder', size: 100000 }),
      space: ownPersonalSpace,
      folderId: 'folder-1',
      getDriveError: error,
      expect: () => {
        expect(useResourcesStore().currentFolder.size).toBe(200000)
        expect(consoleError).toHaveBeenCalledWith(error)
      }
    })
    consoleError.mockRestore()
  })
})

async function runRefresh({
  currentFolder,
  space,
  folderId,
  getDriveError,
  expect: check
}: {
  currentFolder: Resource
  space: SpaceResource
  folderId: string
  getDriveError?: Error
  expect: (mocks: ReturnType<typeof defaultComponentMocks>) => void
}) {
  const mocks = defaultComponentMocks()
  if (getDriveError) {
    mocks.$clientService.graphAuthenticated.drives.getDrive.mockRejectedValue(getDriveError)
  } else {
    mocks.$clientService.graphAuthenticated.drives.getDrive.mockResolvedValue(updatedDrive)
  }
  mocks.$clientService.webdav.getFileInfo.mockResolvedValue(mock<Resource>({ size: 200000 }))

  // the composable wrapper runs the setup on mount without waiting for it, so keep the promise
  let done: Promise<void>
  getComposableWrapper(
    () => {
      const { refreshSizesAfterTransfer } = useRefreshSizesAfterTransfer()
      done = refreshSizesAfterTransfer({ space, folderId })
    },
    {
      mocks,
      provide: mocks,
      pluginOptions: { piniaOptions: { resourcesStore: { currentFolder } } }
    }
  )
  await done
  check(mocks)
}
