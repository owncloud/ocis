import { setActivePinia, createPinia } from 'pinia'
import { mock } from 'vitest-mock-extended'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { useResourceDragStore, useResourcesStore } from '../../../../src/composables/piniaStores'

describe('resource drag', () => {
  const file = (id: string) =>
    mock<Resource>({
      id,
      name: id + '.txt',
      type: 'file',
      locked: false,
      canDownload: () => true,
      canBeDeleted: () => true,
      isMounted: () => false,
      isReceivedShare: () => false
    })

  const dragEvent = () => mock<DragEvent>({ dataTransfer: mock<DataTransfer>() })

  beforeEach(() => {
    setActivePinia(createPinia())
    useResourcesStore().currentFolder = mock<Resource>({ path: '/' })
  })

  afterEach(() => {
    useResourceDragStore().clear()
  })

  it('stores the dragged resources with their space and folder', () => {
    const drag = useResourceDragStore()
    const space = mock<SpaceResource>()
    drag.start(dragEvent(), space, [file('a'), file('b')])
    expect(drag.active.resources.map(({ id }) => id)).toEqual(['a', 'b'])
    expect(drag.active.space).toBe(space)
    expect(drag.active.folder).toBe(useResourcesStore().currentFolder)
    drag.clear()
    expect(drag.active).toBeUndefined()
  })

  it('allows copying and moving when every resource can be moved', () => {
    const drag = useResourceDragStore()
    drag.start(dragEvent(), mock<SpaceResource>(), [file('a'), file('b')])
    expect(drag.active.canCopy).toBe(true)
    expect(drag.active.canMove).toBe(true)
  })

  it.each([
    { reason: 'is locked', change: (resource: Resource) => (resource.locked = true) },
    {
      reason: 'cannot be deleted',
      change: (resource: Resource) => (resource.canBeDeleted = () => false)
    }
  ])('only allows copying when a resource $reason', ({ change }) => {
    const resources = [file('a'), file('b')]
    change(resources[0])
    const drag = useResourceDragStore()
    drag.start(dragEvent(), mock<SpaceResource>(), resources)
    expect(drag.active.canCopy).toBe(true)
    expect(drag.active.canMove).toBe(false)
  })

  it.each([
    {
      reason: 'a resource cannot be downloaded',
      change: (resources: Resource[]) => (resources[0].canDownload = () => false)
    },
    {
      reason: 'a resource is neither file nor folder',
      change: (resources: Resource[]) => (resources[0].type = 'space')
    },
    {
      reason: 'there is no current folder',
      change: () => (useResourcesStore().currentFolder = undefined)
    }
  ])('allows neither copying nor moving when $reason', ({ change }) => {
    const resources = [file('a'), file('b')]
    change(resources)
    const drag = useResourceDragStore()
    drag.start(dragEvent(), mock<SpaceResource>(), resources)
    // The drag still starts, e.g. for dropping on Deleted files.
    expect(drag.active.resources).toHaveLength(2)
    expect(drag.active.canCopy).toBe(false)
    expect(drag.active.canMove).toBe(false)
  })
  it('shows the move effect for its own drag until it is cleared', () => {
    const drag = useResourceDragStore()
    const dragOver = (types: string[]) => {
      const event = new Event('dragover')
      const dataTransfer = { types, dropEffect: 'copy' }
      Object.defineProperty(event, 'dataTransfer', { value: dataTransfer })
      document.dispatchEvent(event)
      return dataTransfer.dropEffect
    }
    drag.start(dragEvent(), mock<SpaceResource>(), [file('a')])
    expect(dragOver(['application/x-owncloud-resources'])).toBe('move')
    expect(dragOver(['Files'])).toBe('copy')
    drag.clear()
    expect(dragOver(['application/x-owncloud-resources'])).toBe('copy')
  })
  it('removes its listeners on clear', () => {
    const drag = useResourceDragStore()
    drag.start(dragEvent(), mock<SpaceResource>(), [file('a')])
    drag.clear()
    drag.active = mock()
    const event = new Event('dragover')
    const dataTransfer = { types: ['application/x-owncloud-resources'], dropEffect: 'copy' }
    Object.defineProperty(event, 'dataTransfer', { value: dataTransfer })
    document.dispatchEvent(event)
    expect(dataTransfer.dropEffect).toBe('copy')
  })
})
