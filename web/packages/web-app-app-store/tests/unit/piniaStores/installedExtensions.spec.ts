import { createPinia, setActivePinia } from 'pinia'
import { mockDeep } from 'vitest-mock-extended'
import { ClientService } from '@ownclouders/web-pkg'
import { mockHttpResponse } from '@ownclouders/web-test-helpers'
import { useInstalledExtensionsStore } from '../../../src/piniaStores'
import { marker } from '../helpers/extensionTestHelpers'

describe('useInstalledExtensionsStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('loads the installed extensions', async () => {
    const clientService = mockDeep<ClientService>()
    clientService.httpAuthenticated.get.mockResolvedValue(
      mockHttpResponse({ extensions: [marker('vim-nav')] })
    )
    const store = useInstalledExtensionsStore()
    await store.load(clientService)
    expect(clientService.httpAuthenticated.get).toHaveBeenCalledWith('/web/extensions')
    expect(store.extensions.map((e) => e.id)).toEqual(['vim-nav'])
  })

  it('adds and removes extensions', () => {
    const store = useInstalledExtensionsStore()
    store.upsert(marker('a'))
    store.upsert(marker('a'))
    expect(store.extensions).toHaveLength(1)
    store.remove('a')
    expect(store.extensions).toEqual([])
  })
})
