import { setActivePinia, createPinia } from 'pinia'
import { mock } from 'vitest-mock-extended'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { useResourcesStore, useSpaceFileDragStore } from '../../../../src/composables/piniaStores'

describe('space file drag', () => {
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

  beforeEach(() => {
    setActivePinia(createPinia())
    const store = useResourcesStore()
    store.currentFolder = mock<Resource>({ path: '/' })
    store.resources = [file('a'), file('b'), file('c')]
    store.setSelection(['a', 'b'])
  })

  it.each([
    { dragged: 'a', expected: ['a', 'b'] },
    { dragged: 'c', expected: ['a', 'b', 'c'] }
  ])('includes the selection and $dragged exactly once', ({ dragged, expected }) => {
    const drag = useSpaceFileDragStore()
    const event = mock<DragEvent>({ dataTransfer: mock<DataTransfer>() })
    drag.start(mock<SpaceResource>(), file(dragged), event)
    expect(drag.active.files.map(({ id }) => id)).toEqual(expected)
    expect(event.dataTransfer.effectAllowed).toBe('copyMove')
    drag.clear()
    expect(drag.active).toBeUndefined()
  })

  it('allows moving when every file can be moved', () => {
    const drag = useSpaceFileDragStore()
    drag.start(
      mock<SpaceResource>(),
      file('c'),
      mock<DragEvent>({ dataTransfer: mock<DataTransfer>() })
    )
    expect(drag.active.canMove).toBe(true)
  })

  it.each([
    { reason: 'is locked', change: (resource: Resource) => (resource.locked = true) },
    {
      reason: 'cannot be deleted',
      change: (resource: Resource) => (resource.canBeDeleted = () => false)
    }
  ])('only allows copying when a selected file $reason', ({ change }) => {
    change(useResourcesStore().resources[0])
    const drag = useSpaceFileDragStore()
    drag.start(
      mock<SpaceResource>(),
      file('c'),
      mock<DragEvent>({ dataTransfer: mock<DataTransfer>() })
    )
    expect(drag.active.files.map(({ id }) => id)).toEqual(['a', 'b', 'c'])
    expect(drag.active.canMove).toBe(false)
  })

  it('rejects the whole drag when a selected file cannot be downloaded', () => {
    useResourcesStore().resources[0].canDownload = () => false
    const drag = useSpaceFileDragStore()
    const event = mock<DragEvent>({ dataTransfer: mock<DataTransfer>() })
    drag.start(mock<SpaceResource>(), file('c'), event)
    expect(drag.active).toBeUndefined()
    expect(event.dataTransfer.setData).not.toHaveBeenCalled()
  })
})
