import { mock } from 'vitest-mock-extended'
import { Resource } from '@ownclouders/web-client'
import { getComposableWrapper } from '../../../../src/testing'
import {
  ClipboardStore,
  useClipboardStore,
  useConfigStore,
  useMessages
} from '../../../../src/composables/piniaStores'

vi.mock('../../../../src/composables/spaces/useGetMatchingSpace', () => ({
  useGetMatchingSpace: () => ({ getMatchingSpace: () => undefined })
}))

const markerKey = 'oc-vault-clipboard'
const resource = () => mock<Resource>({ canDownload: () => true })

describe('clipboard store', () => {
  beforeEach(() => {
    localStorage.clear()
    sessionStorage.clear()
  })

  describe('vault clipboard marker', () => {
    it('is set when copying in the vault', () => {
      getWrapper({
        isInVault: true,
        setup: (store) => {
          store.copyResources([resource()])
          expect(localStorage.getItem(markerKey)).not.toBeNull()
          expect(store.hasVaultClipboardMarker()).toBe(true)
        }
      })
    })

    it('is set when cutting in the vault', () => {
      getWrapper({
        isInVault: true,
        setup: (store) => {
          store.cutResources([resource()])
          expect(store.hasVaultClipboardMarker()).toBe(true)
        }
      })
    })

    it('is removed when copying in the default mode', () => {
      localStorage.setItem(markerKey, 'true')
      getWrapper({
        setup: (store) => {
          store.copyResources([resource()])
          expect(store.hasVaultClipboardMarker()).toBe(false)
        }
      })
    })

    it('is removed when the clipboard is cleared', () => {
      localStorage.setItem(markerKey, 'true')
      getWrapper({
        setup: (store) => {
          store.clearClipboard()
          expect(store.hasVaultClipboardMarker()).toBe(false)
        }
      })
    })

    it('is kept when the clipboard is cleared on leaving the vault', () => {
      localStorage.setItem(markerKey, 'true')
      getWrapper({
        isInVault: true,
        setup: (store) => {
          store.clearClipboard({ keepVaultMarker: true })
          expect(store.hasVaultClipboardMarker()).toBe(true)
          expect(store.resources).toEqual([])
        }
      })
    })
  })

  describe('method "clearVaultClipboardOutsideVault"', () => {
    const warning = 'To protect your data, the clipboard was cleared when switching context.'

    it('warns and removes the marker if the clipboard is empty and the last copy was in the vault', () => {
      localStorage.setItem(markerKey, 'true')
      getWrapper({
        setup: (store) => {
          expect(store.clearVaultClipboardOutsideVault()).toBe(true)

          expect(useMessages().messages.map(({ title }) => title)).toEqual([warning])
          expect(store.hasVaultClipboardMarker()).toBe(false)
        }
      })
    })

    it('warns and empties a clipboard that still holds vault files', () => {
      getWrapper({
        isInVault: true,
        setup: (store) => {
          store.copyResources([resource()])
          useMessages().messages.splice(0)
          useConfigStore().setIsInVault(false)

          expect(store.clearVaultClipboardOutsideVault()).toBe(true)

          expect(store.resources).toEqual([])
          expect(useMessages().messages.map(({ title }) => title)).toEqual([warning])
          expect(store.hasVaultClipboardMarker()).toBe(false)
        }
      })
    })

    it('keeps the own drive clipboard even if another tab copied in the vault', () => {
      getWrapper({
        setup: (store) => {
          store.copyResources([resource()])
          useMessages().messages.splice(0)
          localStorage.setItem(markerKey, 'true')

          expect(store.clearVaultClipboardOutsideVault()).toBe(false)

          expect(store.resources).toHaveLength(1)
          expect(useMessages().messages).toEqual([])
        }
      })
    })

    it('does nothing inside the vault', () => {
      localStorage.setItem(markerKey, 'true')
      getWrapper({
        isInVault: true,
        setup: (store) => {
          expect(store.clearVaultClipboardOutsideVault()).toBe(false)

          expect(useMessages().messages).toEqual([])
          expect(store.hasVaultClipboardMarker()).toBe(true)
        }
      })
    })

    it('does nothing without a vault clipboard', () => {
      getWrapper({
        setup: (store) => {
          expect(store.clearVaultClipboardOutsideVault()).toBe(false)

          expect(useMessages().messages).toEqual([])
        }
      })
    })
  })
})

function getWrapper({
  setup,
  isInVault = false
}: {
  setup: (store: ClipboardStore) => void
  isInVault?: boolean
}) {
  return getComposableWrapper(
    () => {
      useConfigStore().setIsInVault(isInVault)
      setup(useClipboardStore())
    },
    { pluginOptions: { piniaOptions: { stubActions: false } } }
  )
}
