import { defineStore } from 'pinia'
import { shallowRef } from 'vue'
import { v4 as uuidV4 } from 'uuid'
import type { Resource, SpaceResource } from '@ownclouders/web-client'

const dragType = 'application/x-owncloud-resources'

export const useResourceDragStore = defineStore('resourceDrag', () => {
  const active = shallowRef<{ space: SpaceResource; resources: Resource[]; token: string }>()

  const clear = () => {
    active.value = undefined
  }

  const start = (event: DragEvent, space: SpaceResource, resources: Resource[]) => {
    clear()
    if (!space || !event.dataTransfer || !resources.length) {
      return
    }

    const token = uuidV4()
    event.dataTransfer.setData(dragType, token)
    active.value = { space, resources, token }
  }

  const accepts = (event: DragEvent) =>
    !!active.value && event.dataTransfer?.types.includes(dragType)

  // The data is only readable on drop. Other windows can't know the token.
  const owns = (event: DragEvent) =>
    accepts(event) && event.dataTransfer.getData(dragType) === active.value.token

  return { active, start, accepts, owns, clear }
})
