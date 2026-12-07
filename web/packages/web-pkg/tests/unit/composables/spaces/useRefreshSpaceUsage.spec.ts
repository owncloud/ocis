import { mock } from 'vitest-mock-extended'
import { SpaceResource } from '@ownclouders/web-client'
import { defaultComponentMocks, getComposableWrapper } from '../../../../src/testing'
import { useRefreshSpaceUsage } from '../../../../src/composables/spaces/useRefreshSpaceUsage'
import { useSpacesStore } from '../../../../src/composables/piniaStores'

const updatedDrive = mock<SpaceResource>({ id: 'personal-1', size: 200000 })

describe('useRefreshSpaceUsage', () => {
  it.each([
    {
      scenario: 'refreshes the own personal space',
      space: mock<SpaceResource>({ id: 'personal-1', driveType: 'personal', isOwner: () => true }),
      refresh: true
    },
    {
      scenario: 'refreshes a project space',
      space: mock<SpaceResource>({ id: 'project-1', driveType: 'project' }),
      refresh: true
    },
    {
      scenario: 'leaves the personal space of someone else alone',
      space: mock<SpaceResource>({ id: 'personal-2', driveType: 'personal', isOwner: () => false }),
      refresh: false
    },
    {
      scenario: 'leaves a share alone',
      space: mock<SpaceResource>({ id: 'share-1', driveType: 'share' }),
      refresh: false
    },
    {
      scenario: 'leaves a public link alone',
      space: mock<SpaceResource>({ id: 'public-1', driveType: 'public' }),
      refresh: false
    }
  ])('$scenario', async ({ space, refresh }) => {
    const mocks = await runRefresh(space)
    const { getDrive } = mocks.$clientService.graphAuthenticated.drives
    const { updateSpaceUsage } = useSpacesStore()
    if (refresh) {
      expect(getDrive).toHaveBeenCalledWith(space.id, expect.anything())
      expect(updateSpaceUsage).toHaveBeenCalledWith(updatedDrive)
    } else {
      expect(getDrive).not.toHaveBeenCalled()
      expect(updateSpaceUsage).not.toHaveBeenCalled()
    }
  })

  it('does nothing without a space', async () => {
    const mocks = await runRefresh(undefined)
    expect(mocks.$clientService.graphAuthenticated.drives.getDrive).not.toHaveBeenCalled()
    expect(useSpacesStore().updateSpaceUsage).not.toHaveBeenCalled()
  })
})

async function runRefresh(space: SpaceResource) {
  const mocks = defaultComponentMocks()
  mocks.$clientService.graphAuthenticated.drives.getDrive.mockResolvedValue(updatedDrive)

  // the composable wrapper runs the setup on mount without waiting for it, so keep the promise
  let done: Promise<void>
  getComposableWrapper(
    () => {
      const { refreshSpaceUsage } = useRefreshSpaceUsage()
      done = refreshSpaceUsage(space)
    },
    { mocks, provide: mocks }
  )
  await done
  return mocks
}
