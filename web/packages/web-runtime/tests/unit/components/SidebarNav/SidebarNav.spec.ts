import { nextTick } from 'vue'
import SidebarNav from '../../../../src/components/SidebarNav/SidebarNav.vue'
import sidebarNavItemFixtures from '../../../__fixtures__/sidebarNavItems'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { useResourceDragStore, useResourcesStore, useSpacesStore } from '@ownclouders/web-pkg'
import { mock } from 'vitest-mock-extended'
import {
  defaultComponentMocks,
  defaultPlugins,
  mount,
  type RouteLocation
} from '@ownclouders/web-test-helpers'

const { deleteFiles, moveToSpace } = vi.hoisted(() => ({
  deleteFiles: vi.fn(),
  moveToSpace: vi.fn()
}))

vi.mock('../../../../../web-pkg/src/composables/spaces/useMoveFilesToSpace', async () => {
  const { ref } = await import('vue')
  return { useMoveFilesToSpace: () => ({ move: moveToSpace, moving: ref(false) }) }
})

vi.mock(
  '../../../../../web-pkg/src/composables/actions/helpers/useFileActionsDeleteResources',
  () => ({
    useFileActionsDeleteResources: () => ({ filesList_delete: deleteFiles })
  })
)

vi.mock('uuid', () => ({
  v4: () => {
    return '00000000-0000-0000-0000-000000000000'
  }
}))

const slots = {
  bottom: '<span class="footer">Footer</span>'
}

describe('OcSidebarNav', () => {
  afterEach(() => {
    useResourceDragStore().clear()
  })

  it('displays a bottom slot if given', () => {
    const { wrapper } = getWrapper()
    expect(wrapper.findAll('.footer').length).toBe(1)
  })
  it('renders navItems into a list', () => {
    const { wrapper } = getWrapper()
    expect(wrapper.html()).toMatchSnapshot()
  })
  it('opens the project space list from cache on each internal file drag hover', async () => {
    const { wrapper } = getWrapper({
      navItems: [
        { name: 'Spaces', icon: 'layout-grid', active: false, acceptsSpaceFileDrops: true }
      ]
    })
    const spacesStore = useSpacesStore()
    const fileDrag = useResourceDragStore()
    vi.useFakeTimers()
    const testSpace = (id: string, driveType: string, disabled = false) =>
      mock<SpaceResource>({
        id,
        type: 'space',
        thumbnail: undefined,
        driveType,
        disabled,
        name: id,
        canUpload: () => true
      })

    const personal = testSpace('Personal', 'personal')
    spacesStore.spaces = [
      personal,
      testSpace('Team A', 'project'),
      testSpace('Team B', 'project'),
      testSpace('Disabled', 'project', true)
    ]
    const navItem = wrapper.find('sidebar-nav-item-stub')
    const dataTransfer = { types: ['application/x-owncloud-resources'], dropEffect: 'none' }
    try {
      await navItem.trigger('dragenter', { dataTransfer: { types: ['Files'] } })
      expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(false)

      fileDrag.active = {
        space: personal,
        folder: { path: '/' } as Resource,
        resources: [],
        token: 'token',
        canCopy: true,
        canMove: true
      }
      for (let hover = 0; hover < 2; hover++) {
        await navItem.trigger(hover === 0 ? 'dragenter' : 'dragover', { dataTransfer })
        expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(false)
        await vi.advanceTimersByTimeAsync(250)
        expect(wrapper.findAll('[data-space-id]').map((item) => item.text())).toEqual([
          'Team A',
          'Team B'
        ])
        document.dispatchEvent(new Event('dragover'))
        await vi.advanceTimersByTimeAsync(150)
        expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(true)
        await vi.advanceTimersByTimeAsync(200)
        expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(false)
      }
      expect(spacesStore.loadSpaces).not.toHaveBeenCalled()
      expect(spacesStore.reloadProjectSpaces).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
      wrapper.unmount()
    }
  })
  describe('dropping on Deleted files', () => {
    function setupDrag() {
      deleteFiles.mockClear()
      const { wrapper } = getWrapper()
      const drag = useResourceDragStore()
      const [personal, , trash] = wrapper.findAll('sidebar-nav-item-stub')
      const types: string[] = []
      const data: Record<string, string> = {}
      const dataTransfer = {
        types,
        setData: (type: string, value: string) => {
          types.push(type)
          data[type] = value
        },
        getData: (type: string) => data[type] ?? '',
        dropEffect: 'none'
      }
      const resources: Resource[] = ['file', 'folder'].map((type) =>
        mock<Resource>({ id: type, type, locked: false, canBeDeleted: () => true })
      )
      useResourcesStore().resources = [...resources]
      drag.start(
        { dataTransfer } as unknown as DragEvent,
        mock<SpaceResource>({ driveType: 'personal' }),
        resources
      )
      return {
        wrapper,
        drag,
        personal,
        trash,
        dataTransfer,
        resources,
        status: wrapper.get('[role="status"]')
      }
    }

    it('deletes the dragged file and folder once, only on drop', async () => {
      const { drag, personal, trash, dataTransfer, resources } = setupDrag()
      await personal.trigger('drop', { dataTransfer })
      await trash.trigger('dragover', { dataTransfer })
      expect(dataTransfer.dropEffect).toBe('move')
      expect(trash.classes()).toContain('trash-drag-active')
      expect(deleteFiles).not.toHaveBeenCalled()
      await trash.trigger('drop', { dataTransfer })
      await trash.trigger('drop', { dataTransfer })
      expect(deleteFiles).toHaveBeenCalledExactlyOnceWith(resources)
      expect(drag.active).toBeUndefined()
      expect(trash.classes()).not.toContain('trash-drag-active')
    })

    it('announces the count for a single item', async () => {
      const { drag, trash, dataTransfer, resources, status } = setupDrag()
      drag.start(
        { dataTransfer } as unknown as DragEvent,
        mock<SpaceResource>({ driveType: 'personal' }),
        resources.slice(0, 1)
      )
      await nextTick()
      await trash.trigger('dragover', { dataTransfer })
      expect(status.text()).toBe('Release to move 1 item to Deleted files.')
    })

    it('announces eligible drops and clears the message on leave or cancellation', async () => {
      const { drag, trash, dataTransfer, status } = setupDrag()
      expect(status.attributes('aria-live')).toBe('polite')
      expect(status.text()).toBe('')
      await trash.trigger('dragover', { dataTransfer: { types: ['Files'] } })
      expect(status.text()).toBe('')
      await trash.trigger('dragover', { dataTransfer })
      expect(status.text()).toBe('Release to move 2 items to Deleted files.')
      await trash.trigger('dragleave')
      expect(status.text()).toBe('')
      await trash.trigger('dragover', { dataTransfer })
      await drag.clear()
      expect(status.text()).toBe('')
    })

    it('rejects a batch if any item enters the delete queue before drop', async () => {
      const { trash, dataTransfer, resources, status, wrapper } = setupDrag()
      const store = useResourcesStore()
      await wrapper.vm.$nextTick()
      await trash.trigger('dragover', { dataTransfer })
      expect(status.text()).toContain('2 items')
      store.addResourcesIntoDeleteQueue([resources[1].id])
      await trash.trigger('drop', { dataTransfer })
      expect(deleteFiles).not.toHaveBeenCalled()
      await trash.trigger('dragover', { dataTransfer })
      expect(status.text()).toBe('')
      expect(trash.classes()).not.toContain('trash-drag-active')
      store.removeResourcesFromDeleteQueue([resources[1].id])
      await trash.trigger('drop', { dataTransfer })
      expect(deleteFiles).toHaveBeenCalledExactlyOnceWith(resources)
    })

    it('ignores external, locked, unauthorized and cancelled drops', async () => {
      const { drag, trash, dataTransfer, resources } = setupDrag()
      await trash.trigger('drop', { dataTransfer: { types: ['Files'] } })
      resources[0].locked = true
      await trash.trigger('drop', { dataTransfer })
      resources[0].locked = false
      resources[1].canBeDeleted = () => false
      await trash.trigger('drop', { dataTransfer })
      resources[1].canBeDeleted = () => true
      drag.clear()
      await trash.trigger('drop', { dataTransfer })
      expect(deleteFiles).not.toHaveBeenCalled()
    })

    it('ignores and clears a drag when the drop comes from another window', () => {
      const { drag, trash, dataTransfer, resources } = setupDrag()
      // Clearing must not depend on the stale selection still being deletable.
      resources[0].locked = true
      const drop = new Event('drop', { bubbles: true, cancelable: true })
      Object.defineProperty(drop, 'dataTransfer', {
        value: { ...dataTransfer, getData: () => 'other-window' }
      })
      trash.element.dispatchEvent(drop)
      expect(drop.defaultPrevented).toBe(true)
      expect(deleteFiles).not.toHaveBeenCalled()
      expect(drag.active).toBeUndefined()
    })

    it('rejects a drag while its items are not in the current folder', async () => {
      const { drag, trash, dataTransfer, status, resources } = setupDrag()
      const store = useResourcesStore()
      // The folder reloads and briefly lists nothing.
      store.resources = []
      await trash.trigger('dragover', { dataTransfer })
      expect(dataTransfer.dropEffect).toBe('none')
      expect(trash.classes()).not.toContain('trash-drag-active')
      expect(status.text()).toBe('')
      // The reload lists the same items as new objects with current data.
      const reloaded = resources.map((r) =>
        mock<Resource>({ id: r.id, type: r.type, locked: false, canBeDeleted: () => true })
      )
      reloaded[0].locked = true
      store.resources = reloaded
      await trash.trigger('dragover', { dataTransfer })
      expect(dataTransfer.dropEffect).toBe('none')
      reloaded[0].locked = false
      await trash.trigger('dragover', { dataTransfer })
      expect(dataTransfer.dropEffect).toBe('move')
      await trash.trigger('drop', { dataTransfer })
      expect(deleteFiles).toHaveBeenCalledExactlyOnceWith(reloaded)
      expect(drag.active).toBeUndefined()
    })
  })
  describe('dropping on Spaces', () => {
    function setupDrag() {
      moveToSpace.mockClear()
      vi.useFakeTimers()
      const { wrapper } = getWrapper({
        navItems: [
          { name: 'Spaces', icon: 'layout-grid', active: false, acceptsSpaceFileDrops: true }
        ]
      })
      const target = mock<SpaceResource>({
        id: 'target',
        name: 'target',
        type: 'space',
        driveType: 'project',
        disabled: false,
        thumbnail: undefined,
        canUpload: () => true
      })
      useSpacesStore().spaces = [target]
      const types: string[] = []
      const data: Record<string, string> = {}
      const dataTransfer = {
        types,
        setData: (type: string, value: string) => {
          types.push(type)
          data[type] = value
        },
        getData: (type: string) => data[type] ?? '',
        dropEffect: 'none'
      }
      const file = (id: string) =>
        mock<Resource>({
          id,
          name: `${id}.txt`,
          type: 'file',
          locked: false,
          canDownload: () => true,
          canBeDeleted: () => true,
          isMounted: () => false,
          isReceivedShare: () => false
        })
      const resources = ['a', 'b'].map(file)
      const resourcesStore = useResourcesStore()
      resourcesStore.currentFolder = mock<Resource>({ id: 'folder', path: '/sub' })
      resourcesStore.resources = [...resources]
      const drag = useResourceDragStore()
      drag.start(
        { dataTransfer } as unknown as DragEvent,
        mock<SpaceResource>({ id: 'source' }),
        resources
      )
      const spaces = wrapper.get('sidebar-nav-item-stub')
      const openPanel = async () => {
        await spaces.trigger('dragenter', { dataTransfer })
        await vi.advanceTimersByTimeAsync(250)
        return wrapper.find('.oc-space-drop-targets').exists()
      }
      return { wrapper, drag, dataTransfer, resources, resourcesStore, spaces, openPanel, file }
    }

    afterEach(() => {
      vi.useRealTimers()
    })

    it('transfers the items as currently listed', async () => {
      const { wrapper, drag, dataTransfer, resources, resourcesStore, openPanel, file } =
        setupDrag()
      const reloaded = resources.map(({ id }) => file(id))
      resourcesStore.resources = reloaded
      expect(await openPanel()).toBe(true)
      await wrapper.get('[data-space-id="target"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ resources: reloaded }),
        expect.objectContaining({ id: 'target' })
      )
      expect(drag.active).toBeUndefined()
    })

    it.each([
      {
        reason: 'an item is being deleted',
        change: (store: ReturnType<typeof useResourcesStore>) =>
          store.addResourcesIntoDeleteQueue(['b'])
      },
      {
        reason: 'an item is no longer listed',
        change: (store: ReturnType<typeof useResourcesStore>) =>
          (store.resources = store.resources.slice(0, 1))
      }
    ])('rejects the drop when $reason', async ({ change }) => {
      const { wrapper, dataTransfer, resourcesStore, openPanel } = setupDrag()
      expect(await openPanel()).toBe(true)
      change(resourcesStore)
      await wrapper.get('[data-space-id="target"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).not.toHaveBeenCalled()
      expect(await openPanel()).toBe(false)
    })

    it('does not open the space list while an item is being deleted', async () => {
      const { resourcesStore, openPanel } = setupDrag()
      resourcesStore.addResourcesIntoDeleteQueue(['b'])
      expect(await openPanel()).toBe(false)
    })

    it('keeps the space list open and rejects drops while an item is being deleted', async () => {
      const { wrapper, dataTransfer, resourcesStore, openPanel } = setupDrag()
      expect(await openPanel()).toBe(true)
      resourcesStore.addResourcesIntoDeleteQueue(['b'])
      await nextTick()
      const panel = wrapper.get('.oc-space-drop-targets')
      expect(panel.text()).toContain('The dragged items are not available right now')
      await wrapper.get('[data-space-id="target"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).not.toHaveBeenCalled()
    })

    it('closes the space list and clears the drag once the drag has ended', async () => {
      const { wrapper, drag, openPanel } = setupDrag()
      expect(await openPanel()).toBe(true)
      // a button is still held, so the drag goes on
      window.dispatchEvent(new MouseEvent('mousemove', { buttons: 1 }))
      await nextTick()
      expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(true)
      // no dragend arrives when the source row was removed, mouse events only fire after the drag
      window.dispatchEvent(new MouseEvent('mousemove'))
      await nextTick()
      expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(false)
      expect(drag.active).toBeUndefined()
    })

    it('shows no drop where nothing can be dropped', async () => {
      const { wrapper, spaces, dataTransfer, openPanel } = setupDrag()
      expect(await openPanel()).toBe(true)
      const overLink = { dataTransfer: { ...dataTransfer, dropEffect: 'move' } }
      await spaces.trigger('dragover', overLink)
      expect(overLink.dataTransfer.dropEffect).toBe('none')
      const overHeader = { dataTransfer: { ...dataTransfer, dropEffect: 'move' } }
      await wrapper.get('.oc-space-drop-targets header').trigger('dragover', overHeader)
      expect(overHeader.dataTransfer.dropEffect).toBe('none')
      const overSpace = { dataTransfer: { ...dataTransfer, dropEffect: 'move' } }
      await wrapper.get('[data-space-id="target"]').trigger('dragover', overSpace)
      expect(overSpace.dataTransfer.dropEffect).toBe('copy')
    })

    it('says why drops are rejected when the items can no longer be copied', async () => {
      const { wrapper, resources, resourcesStore, openPanel } = setupDrag()
      expect(await openPanel()).toBe(true)
      const noDownload = mock<Resource>({
        id: resources[0].id,
        name: resources[0].name,
        type: 'file',
        locked: false,
        canDownload: () => false
      })
      resourcesStore.resources = [noDownload, resources[1]]
      await nextTick()
      const panel = wrapper.get('.oc-space-drop-targets')
      expect(panel.text()).toContain('The dragged items are not available right now')
      expect(panel.text()).not.toContain('Read only')
    })

    it('does not allow a move that was not allowed when the drag started', async () => {
      const { wrapper, resources, resourcesStore, openPanel, drag, file, dataTransfer } =
        setupDrag()
      const locked = file(resources[0].id)
      locked.locked = true
      drag.start(
        { dataTransfer } as unknown as DragEvent,
        mock<SpaceResource>({
          id: 'source',
          type: 'space',
          driveType: 'project',
          name: 'source',
          disabled: false,
          canUpload: () => true
        }),
        [locked, resources[1]]
      )
      useSpacesStore().spaces = [...useSpacesStore().spaces, drag.active.space]
      // the listing has the item unlocked again
      resourcesStore.resources = [...resources]
      expect(await openPanel()).toBe(true)
      expect(wrapper.get('[data-space-id="source"]').text()).toContain('Cannot be moved')
    })

    it('does not move an item into its own space that got locked during the drag', async () => {
      const { wrapper, dataTransfer, resources, resourcesStore, openPanel, drag, file } =
        setupDrag()
      Object.assign(drag.active.space, {
        type: 'space',
        driveType: 'project',
        name: 'source',
        disabled: false,
        canUpload: () => true
      })
      useSpacesStore().spaces = [...useSpacesStore().spaces, drag.active.space]
      const locked = file(resources[0].id)
      locked.locked = true
      resourcesStore.resources = [locked, resources[1]]
      expect(await openPanel()).toBe(true)
      expect(wrapper.get('[data-space-id="source"]').text()).toContain('Cannot be moved')
      await wrapper.get('[data-space-id="source"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).not.toHaveBeenCalled()
    })

    it('keeps the space list open and rejects drops while the folder reloads', async () => {
      const { wrapper, dataTransfer, resources, resourcesStore, openPanel, drag } = setupDrag()
      expect(await openPanel()).toBe(true)
      resourcesStore.clearResourceList()
      await nextTick()
      const target = wrapper.get('[data-space-id="target"]')
      expect(target.text()).not.toContain('Read only')
      expect(wrapper.get('.oc-space-drop-targets').text()).toContain('Copy or move 2 items to')
      expect(wrapper.get('.oc-space-drop-targets').text()).toContain(
        'The dragged items are not available right now'
      )
      const over = { dataTransfer: { ...dataTransfer, dropEffect: 'copy' } }
      await target.trigger('dragover', over)
      expect(over.dataTransfer.dropEffect).toBe('none')
      resourcesStore.resources = [...resources]
      await nextTick()
      expect(wrapper.find('.oc-space-drop-targets').exists()).toBe(true)
      const status = wrapper.get('.oc-space-drop-targets [role="status"]')
      expect(status.text()).toBe('')
      // hidden from view only, so the next message is announced
      expect(status.isVisible()).toBe(true)
      expect(status.classes()).toContain('oc-invisible-sr')
      resourcesStore.clearResourceList()
      await nextTick()
      await wrapper.get('[data-space-id="target"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).not.toHaveBeenCalled()
      resourcesStore.resources = [...resources]
      expect(await openPanel()).toBe(true)
      await wrapper.get('[data-space-id="target"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).toHaveBeenCalledOnce()
      expect(drag.active).toBeUndefined()
    })

    it('says why drops are rejected when an item is no longer listed', async () => {
      const { wrapper, dataTransfer, resourcesStore, openPanel } = setupDrag()
      expect(await openPanel()).toBe(true)
      // e.g. another client deleted it
      resourcesStore.resources = resourcesStore.resources.slice(0, 1)
      await nextTick()
      const panel = wrapper.get('.oc-space-drop-targets')
      expect(panel.text()).toContain('The dragged items are not available right now')
      expect(panel.text()).toContain('Copy or move 2 items to')
      await wrapper.get('[data-space-id="target"]').trigger('drop', { dataTransfer })
      expect(moveToSpace).not.toHaveBeenCalled()
    })

    it('does not offer a copy that was not allowed when the drag started', async () => {
      const { resources, resourcesStore, openPanel, drag, dataTransfer } = setupDrag()
      const noDownload = mock<Resource>({
        id: resources[0].id,
        name: resources[0].name,
        type: 'file',
        locked: false,
        canDownload: () => false
      })
      drag.start({ dataTransfer } as unknown as DragEvent, mock<SpaceResource>({ id: 'source' }), [
        noDownload,
        resources[1]
      ])
      // the listing now allows the download, the browser still only allows a move
      resourcesStore.resources = [...resources]
      expect(await openPanel()).toBe(false)
    })

    it('keeps the browser from opening a drop on the Spaces link', () => {
      const { spaces, dataTransfer } = setupDrag()
      const drop = new Event('drop', { bubbles: true, cancelable: true })
      Object.defineProperty(drop, 'dataTransfer', { value: dataTransfer })
      spaces.element.dispatchEvent(drop)
      expect(drop.defaultPrevented).toBe(true)
      expect(moveToSpace).not.toHaveBeenCalled()
    })
  })

  it('expands the navbar in open state', () => {
    const { wrapper } = getWrapper({ closed: false })
    expect(wrapper.find('.oc-app-navigation-expanded').exists).toBeTruthy()
  })
  it('collapses the navbar in closed state', () => {
    const { wrapper } = getWrapper({ closed: true })
    expect(wrapper.find('.oc-app-navigation-collapsed').exists).toBeTruthy()
  })
  it('emits "update:nav-bar-closed" upon button click', async () => {
    const { wrapper } = getWrapper()
    await wrapper.find('.toggle-sidebar-button').trigger('click')
    expect(wrapper.emitted('update:nav-bar-closed').length).toBeGreaterThan(0)
  })
  it('initially sets the highlighter to the active nav item', async () => {
    const { wrapper } = getWrapper()
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.highlighterAttrs).toEqual({
      style: {
        transform: 'translateY(0px)',
        'transition-duration': '0.2s'
      }
    })
  })
})

function getWrapper({
  closed = false,
  navItems = sidebarNavItemFixtures as InstanceType<typeof SidebarNav>['$props']['navItems']
} = {}) {
  const mocks = defaultComponentMocks({
    currentRoute: mock<RouteLocation>({ name: 'files-spaces-generic' })
  })
  return {
    wrapper: mount(SidebarNav, {
      slots,
      props: {
        navItems,
        closed
      },
      global: {
        renderStubDefaultSlot: true,
        provide: mocks,
        mocks,
        plugins: [...defaultPlugins({ piniaOptions: { stubActions: false } })],
        stubs: { SidebarNavItem: true, Teleport: true }
      }
    })
  }
}
