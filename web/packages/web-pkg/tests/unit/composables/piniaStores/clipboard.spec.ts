import { mock } from 'vitest-mock-extended'
import { Resource } from '@ownclouders/web-client'
import { getComposableWrapper } from '../../../../src/testing'
import {
  ClipboardStore,
  useClipboardStore,
  useConfigStore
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
