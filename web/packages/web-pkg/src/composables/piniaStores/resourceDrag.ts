import { defineStore } from 'pinia'
import { shallowRef } from 'vue'
import { v4 as uuidV4 } from 'uuid'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { useResourcesStore } from './resources'
import { canBeMoved } from '../../helpers/permissions'

const dragType = 'application/x-owncloud-resources'

export type ResourceDrag = {
  space: SpaceResource
  /** the folder the drag started in */
  folder: Resource
  resources: Resource[]
  token: string
  /** true when the resources can be copied, which only needs read access */
  canCopy: boolean
  /** false when the resources can only be copied, e.g. into another space */
  canMove: boolean
}

/** What the resources allow, `folder` is the folder they are listed in. */
export const getDragPermissions = (resources: Resource[], folder: Resource) => {
  const canCopy =
    !!folder &&
    resources.every((r) => (r.type === 'file' || r.type === 'folder') && r.canDownload?.())
  const canMove = canCopy && resources.every((r) => !r.locked && canBeMoved(r, folder.path))
  return { canCopy, canMove }
}

export const useResourceDragStore = defineStore('resourceDrag', () => {
  const active = shallowRef<ResourceDrag>()
  const resourcesStore = useResourcesStore()

  // Drops on folders always move, so show the move cursor even when a modifier key asks for a copy.
  // Targets that copy, like other spaces, set their own drop effect afterwards.
  const showMoveEffect = (event: DragEvent) => {
    if (accepts(event)) {
      event.dataTransfer.dropEffect = 'move'
    }
  }

  const clear = () => {
    active.value = undefined
    document.removeEventListener('dragenter', showMoveEffect, true)
    document.removeEventListener('dragover', showMoveEffect, true)
  }

  const start = (event: DragEvent, space: SpaceResource, resources: Resource[]) => {
    clear()
    if (!space || !event.dataTransfer || !resources.length) {
      return
    }

    const folder = resourcesStore.currentFolder
    const { canCopy, canMove } = getDragPermissions(resources, folder)

    const token = uuidV4()
    event.dataTransfer.setData(dragType, token)
    active.value = {
      space,
      folder,
      resources: resources.map((r) => ({ ...r })),
      token,
      canCopy,
      canMove
    }
    document.addEventListener('dragenter', showMoveEffect, true)
    document.addEventListener('dragover', showMoveEffect, true)
  }

  const accepts = (event: DragEvent) =>
    !!active.value && event.dataTransfer?.types.includes(dragType)

  // The data is only readable on drop. Other windows can't know the token.
  const owns = (event: DragEvent) =>
    accepts(event) && event.dataTransfer.getData(dragType) === active.value.token

  return { active, start, accepts, owns, clear }
})
