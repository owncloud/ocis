import { defineStore } from 'pinia'
import { shallowRef } from 'vue'
import type { Resource, SpaceResource } from '@ownclouders/web-client'

const dragType = 'application/x-owncloud-resources'

export const useResourceDragStore = defineStore('resourceDrag', () => {
  const active = shallowRef<{ space: SpaceResource; resources: Resource[] }>()

  const clear = () => {
    active.value = undefined
  }

  const start = (event: DragEvent, space: SpaceResource, resources: Resource[]) => {
    clear()
    if (!space || !event.dataTransfer || !resources.length) {
      return
    }

    event.dataTransfer.setData(dragType, '')
    active.value = { space, resources }
  }

  const accepts = (event: DragEvent) =>
    !!active.value && event.dataTransfer?.types.includes(dragType)

  return { active, start, accepts, clear }
})
