import SpaceDropTargets from '../../../../src/components/SidebarNav/SpaceDropTargets.vue'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { useResourceDragStore, useSpacesStore } from '@ownclouders/web-pkg'
import { mock } from 'vitest-mock-extended'
import { defaultPlugins, mount } from '@ownclouders/web-test-helpers'

const dragType = 'application/x-owncloud-resources'

const testSpace = (id: string, canUpload = true) =>
  mock<SpaceResource>({
    id,
    name: id,
    type: 'space',
    driveType: 'project',
    disabled: false,
    thumbnail: undefined,
    canUpload: () => canUpload
  })

const dragEvent = (token = 'token') => ({
  dataTransfer: { types: [dragType], getData: () => token, dropEffect: 'none' }
})

describe('SpaceDropTargets', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  async function getWrapper({ folderPath = '/sub', canMove = true } = {}) {
    vi.useFakeTimers()
    const source = testSpace('Source')
    const session = {
      space: source,
      folder: mock<Resource>({ path: folderPath }),
      resources: [mock<Resource>()],
      token: 'token',
      canCopy: true,
      canMove
    }
    const wrapper = mount(SpaceDropTargets, {
      props: { anchor: document.createElement('div'), session },
      global: {
        plugins: [...defaultPlugins({ piniaOptions: { stubActions: false } })],
        stubs: { Teleport: true }
      }
    })
    useSpacesStore().spaces = [source, testSpace('Other'), testSpace('Read only', false)]
    const drag = useResourceDragStore()
    drag.active = session
    await vi.advanceTimersByTimeAsync(250)
    const item = (id: string) => wrapper.get(`[data-space-id="${id}"]`)
    return { wrapper, drag, item }
  }

  it('moves within the source space and copies into other spaces', async () => {
    const { item } = await getWrapper()
    const source = dragEvent()
    await item('Source').trigger('dragover', source)
    expect(source.dataTransfer.dropEffect).toBe('move')
    const other = dragEvent()
    await item('Other').trigger('dragover', other)
    expect(other.dataTransfer.dropEffect).toBe('copy')
    const readOnly = dragEvent()
    await item('Read only').trigger('dragover', readOnly)
    expect(readOnly.dataTransfer.dropEffect).toBe('none')
  })

  it('emits the space for a drop of its own drag', async () => {
    const { wrapper, item } = await getWrapper()
    await item('Other').trigger('drop', dragEvent())
    expect(wrapper.emitted('move')).toEqual([[expect.objectContaining({ id: 'Other' })]])
    expect(wrapper.emitted('close')).toBeTruthy()
  })

  it('ignores and clears a drag when the drop comes from another window', async () => {
    const { wrapper, drag, item } = await getWrapper()
    await item('Other').trigger('drop', dragEvent('other-window'))
    expect(wrapper.emitted('move')).toBeUndefined()
    expect(drag.active).toBeUndefined()
  })

  it.each([
    { name: 'the current root', folderPath: '/', canMove: true, label: 'Current location' },
    {
      name: 'a move that is not allowed',
      folderPath: '/sub',
      canMove: false,
      label: 'Cannot be moved'
    }
  ])('rejects a drop on $name', async ({ folderPath, canMove, label }) => {
    const { wrapper, item } = await getWrapper({ folderPath, canMove })
    expect(item('Source').text()).toContain(label)
    expect(item('Read only').text()).toContain('Read only')
    await item('Source').trigger('drop', dragEvent())
    await item('Read only').trigger('drop', dragEvent())
    expect(wrapper.emitted('move')).toBeUndefined()
  })
  it.each([
    { name: 'while the spaces load', loading: true, spaces: 1, text: 'Loading spaces…' },
    { name: 'without spaces', loading: false, spaces: 0, text: 'No spaces found' }
  ])('says so $name', async ({ loading, spaces, text }) => {
    const { wrapper } = await getWrapper()
    const spacesStore = useSpacesStore()
    spacesStore.spacesLoading = loading
    spacesStore.spaces = spacesStore.spaces.slice(0, spaces)
    await wrapper.vm.$nextTick()
    expect(wrapper.get('[role="status"]').text()).toBe(text)
    expect(wrapper.find('[data-space-id]').exists()).toBe(false)
  })
})
