import { defineStore } from 'pinia'
import { shallowRef } from 'vue'
import type { Resource, SpaceResource } from '@ownclouders/web-client'
import { useResourcesStore } from './resources'
import { canBeMoved } from '../../helpers/permissions'

const fileDragType = 'application/x-owncloud-space-file-drag'

export type SpaceFileDrag = {
  sourceSpace: SpaceResource
  sourceFolder: Resource
  files: Resource[]
}

export const useSpaceFileDragStore = defineStore('spaceFileDrag', () => {
  const active = shallowRef<SpaceFileDrag>()
  const resourcesStore = useResourcesStore()

  const clear = () => {
    active.value = undefined
  }

  const start = (sourceSpace: SpaceResource, dragged: Resource, event: DragEvent) => {
    clear()
    const sourceFolder = resourcesStore.currentFolder
    const selection = resourcesStore.selectedResources
    const files = selection.some(({ id }) => id === dragged.id)
      ? selection
      : [...selection, dragged]
    if (
      !sourceSpace ||
      !sourceFolder ||
      !event.dataTransfer ||
      files.some(
        (file) =>
          (file.type !== 'file' && file.type !== 'folder') ||
          file.locked ||
          !file.canDownload?.() ||
          !canBeMoved(file, sourceFolder.path)
      )
    ) {
      return
    }

    event.dataTransfer.setData(fileDragType, '')
    event.dataTransfer.effectAllowed = 'copyMove'
    active.value = { sourceSpace, sourceFolder, files: files.map((file) => ({ ...file })) }
  }

  const accepts = (event: DragEvent) =>
    !!active.value && event.dataTransfer?.types.includes(fileDragType)

  return { active, start, clear, accepts }
})
