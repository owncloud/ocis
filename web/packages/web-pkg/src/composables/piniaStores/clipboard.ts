import { defineStore } from 'pinia'
import { computed, ref, unref } from 'vue'
import { Resource, SpaceResource } from '@ownclouders/web-client'
import { ClipboardActions } from '../../helpers'
import { useGettext } from 'vue3-gettext'
import { useMessages } from './messages'
import { useConfigStore } from './config'
import { useGetMatchingSpace } from '../spaces'

const clipboardStorageKey = 'oc-clipboard'
// Kept in localStorage (not sessionStorage) so it is shared between tabs. It marks that the most
// recent copy/cut happened in the vault, so a paste attempt in the default mode can be explained.
const vaultClipboardMarkerKey = 'oc-vault-clipboard'

export enum ClipboardMode {
  Default = 'default',
  Vault = 'vault'
}

type ClipboardResourceSnapshot = Pick<
  Resource,
  | 'id'
  | 'fileId'
  | 'extension'
  | 'isFolder'
  | 'name'
  | 'mimeType'
  | 'parentFolderId'
  | 'path'
  | 'remoteItemId'
  | 'remoteItemPath'
  | 'shareTypes'
  | 'spaceId'
  | 'storageId'
  | 'type'
  | 'webDavPath'
>

type ClipboardSpaceSnapshot = Pick<SpaceResource, 'driveType' | 'id' | 'storageId' | 'webDavPath'>

type PersistedClipboardPayload = {
  action: ClipboardActions
  resources: ClipboardResourceSnapshot[]
  sourceMode: ClipboardMode
  sourceSpaces: Record<string, ClipboardSpaceSnapshot>
}

export const useClipboardStore = defineStore('clipboard', () => {
  const { $gettext } = useGettext()
  const { showMessage } = useMessages()
  const configStore = useConfigStore()
  const { getMatchingSpace } = useGetMatchingSpace()

  const action = ref<ClipboardActions>()
  const resources = ref<Resource[]>([])
  const sourceMode = ref<ClipboardMode>()
  const sourceSpaces = ref<Record<string, ClipboardSpaceSnapshot>>({})

  const currentMode = computed(() =>
    unref(configStore.isInVault) ? ClipboardMode.Vault : ClipboardMode.Default
  )

  const toClipboardSnapshot = (resource: Resource): ClipboardResourceSnapshot => ({
    id: resource.id,
    fileId: resource.fileId,
    extension: resource.extension,
    isFolder: resource.isFolder,
    name: resource.name,
    mimeType: resource.mimeType,
    parentFolderId: resource.parentFolderId,
    path: resource.path,
    remoteItemId: resource.remoteItemId,
    remoteItemPath: resource.remoteItemPath,
    shareTypes: resource.shareTypes,
    spaceId: resource.spaceId,
    storageId: resource.storageId,
    type: resource.type,
    webDavPath: resource.webDavPath
  })

  const getClipboardSourceSpaceKey = (resource: Pick<Resource, 'spaceId' | 'storageId'>) => {
    return resource.storageId || resource.spaceId
  }

  const buildSourceSpaces = (spaces: SpaceResource[] = []) =>
    spaces.reduce<Record<string, ClipboardSpaceSnapshot>>((acc, space) => {
      const key = space && getClipboardSourceSpaceKey(space)
      if (key)
        acc[key] = {
          driveType: space.driveType,
          id: space.id,
          storageId: space.storageId,
          webDavPath: space.webDavPath
        }
      return acc
    }, {})

  const removePersistedClipboard = () => {
    try {
      sessionStorage.removeItem(clipboardStorageKey)
    } catch (e) {
      console.log('error removing session item: ', e)
    }
  }

  const setVaultClipboardMarker = () => {
    try {
      localStorage.setItem(vaultClipboardMarkerKey, 'true')
    } catch (e) {
      console.log('error setting local item: ', e)
    }
  }

  const removeVaultClipboardMarker = () => {
    try {
      localStorage.removeItem(vaultClipboardMarkerKey)
    } catch (e) {
      console.log('error removing local item: ', e)
    }
  }

  const hasVaultClipboardMarker = () => {
    try {
      return localStorage.getItem(vaultClipboardMarkerKey) !== null
    } catch {
      return false
    }
  }

  const updateVaultClipboardMarker = () => {
    if (unref(currentMode) === ClipboardMode.Vault) {
      setVaultClipboardMarker()
      return
    }
    removeVaultClipboardMarker()
  }

  const persistClipboard = () => {
    if (!action.value || resources.value.length === 0) {
      removePersistedClipboard()
      return
    }

    const payload: PersistedClipboardPayload = {
      action: action.value,
      resources: resources.value.map(toClipboardSnapshot),
      sourceMode: sourceMode.value,
      sourceSpaces: sourceSpaces.value
    }

    try {
      sessionStorage.setItem(clipboardStorageKey, JSON.stringify(payload))
    } catch (e) {
      console.log('error setting session item: ', e)
    }
  }

  const hydrateClipboard = () => {
    try {
      const stored = sessionStorage.getItem(clipboardStorageKey)
      if (!stored) return
      const payload = JSON.parse(stored) as PersistedClipboardPayload
      if (!payload.action || !Array.isArray(payload.resources)) {
        removePersistedClipboard()
        return
      }
      action.value = payload.action
      resources.value = payload.resources as Resource[]
      sourceMode.value = payload.sourceMode
      sourceSpaces.value = payload.sourceSpaces || {}
    } catch {
      removePersistedClipboard()
    }
  }

  const copyResources = (r: Resource[]) => {
    if (!r.length || !r[0].canDownload?.()) {
      return
    }

    action.value = ClipboardActions.Copy
    resources.value = r
    sourceMode.value = unref(currentMode)
    sourceSpaces.value = buildSourceSpaces(r.map(getMatchingSpace))
    persistClipboard()
    updateVaultClipboardMarker()

    showMessage({ title: $gettext('Copied to clipboard!'), status: 'success' })
  }

  const cutResources = (r: Resource[]) => {
    if (!r.length || !r[0].canDownload?.()) {
      return
    }

    action.value = ClipboardActions.Cut
    resources.value = r
    sourceMode.value = unref(currentMode)
    sourceSpaces.value = buildSourceSpaces(r.map(getMatchingSpace))
    persistClipboard()
    updateVaultClipboardMarker()

    showMessage({ title: $gettext('Cut to clipboard!'), status: 'success' })
  }

  /**
   * Empties the clipboard. Pass `keepVaultMarker` when the clipboard is emptied because the user
   * leaves the vault, so a later paste attempt in the default mode can still tell them why.
   */
  const clearClipboard = ({ keepVaultMarker = false }: { keepVaultMarker?: boolean } = {}) => {
    action.value = undefined
    resources.value = []
    sourceMode.value = undefined
    sourceSpaces.value = {}
    removePersistedClipboard()
    if (!keepVaultMarker) {
      removeVaultClipboardMarker()
    }
  }

  /**
   * Whether vault files are still in the clipboard although the user is not in the vault.
   * The tab's own clipboard decides. The vault marker is shared between tabs, so it is only used
   * when this tab has nothing in its clipboard, e.g. after switching from the vault to the drive.
   */
  const isVaultClipboardOutsideVault = () => {
    if (unref(configStore.isInVault)) {
      return false
    }
    if (resources.value.length > 0) {
      return sourceMode.value === ClipboardMode.Vault
    }
    return hasVaultClipboardMarker()
  }

  /**
   * Empties the clipboard and tells the user why, if it still holds vault files outside the vault.
   * Returns whether the clipboard was cleared.
   */
  const clearVaultClipboardOutsideVault = (): boolean => {
    if (!isVaultClipboardOutsideVault()) {
      return false
    }

    clearClipboard()
    showMessage({
      title: $gettext('To protect your data, the clipboard was cleared when switching context.'),
      status: 'warning'
    })
    return true
  }

  hydrateClipboard()

  return {
    action,
    resources,
    sourceMode,
    sourceSpaces,
    getClipboardSourceSpaceKey,
    hasVaultClipboardMarker,
    clearVaultClipboardOutsideVault,

    copyResources,
    cutResources,
    clearClipboard
  }
})

export type ClipboardStore = ReturnType<typeof useClipboardStore>
