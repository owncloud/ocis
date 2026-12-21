import { defaultComponentMocks, defaultPlugins, mount } from '@ownclouders/web-test-helpers'
import { useModals } from '@ownclouders/web-pkg'
import LocalExtensionsList from '../../../src/components/LocalExtensionsList.vue'
import { useAppsStore, useInstalledExtensionsStore } from '../../../src/piniaStores'
import { ExtensionEnv, makeApp, marker, pluginOptions } from '../helpers/extensionTestHelpers'
import { App, ExtensionMarker } from '../../../src/types'

describe('LocalExtensionsList', () => {
  it('lists installed extensions that are not in the marketplace', () => {
    const { wrapper } = getWrapper({ installed: ['a', 'local-ext'] })
    const items = wrapper.findAll('.local-extensions-item')
    expect(items).toHaveLength(1)
    expect(items[0].text()).toContain('local-ext')
  })

  it('does not nest list items directly', () => {
    const { wrapper } = getWrapper({ installed: ['local-ext'] })
    expect(wrapper.findAll('.local-extensions-item > li')).toHaveLength(0)
  })

  it('does not list marketplace installs', () => {
    const { wrapper } = getWrapper({
      installed: ['draw-io'],
      marketplaceIds: ['com.example.draw-io']
    })
    expect(wrapper.find('.local-extensions').exists()).toBe(false)
  })

  it('lists uploaded extensions named like a marketplace app', () => {
    const { wrapper } = getWrapper({
      installed: ['draw-io'],
      source: 'upload',
      marketplaceIds: ['com.example.draw-io']
    })
    const items = wrapper.findAll('.local-extensions-item')
    expect(items).toHaveLength(1)
    expect(items[0].text()).toContain('draw-io')
  })

  it('renders nothing without local extensions', () => {
    const { wrapper } = getWrapper({ installed: ['a'] })
    expect(wrapper.find('.local-extensions').exists()).toBe(false)
  })

  it('renders nothing without management rights', () => {
    const { wrapper } = getWrapper({ installed: ['local-ext'], canManage: false })
    expect(wrapper.find('.local-extensions').exists()).toBe(false)
  })

  it('uninstalls a local extension', async () => {
    const { wrapper } = getWrapper({ installed: ['local-ext'] })
    await wrapper.find('.local-extensions-item button').trigger('click')
    expect(useModals().dispatchModal).toHaveBeenCalledTimes(1)
  })
})

function getWrapper(
  env: ExtensionEnv & { marketplaceIds?: string[]; source?: ExtensionMarker['source'] }
) {
  const mocks = defaultComponentMocks()
  const plugins = defaultPlugins(pluginOptions(env))
  useAppsStore().apps = [
    makeApp('a'),
    ...(env.marketplaceIds || []).map((id) => makeApp(id))
  ] as App[]
  useInstalledExtensionsStore().extensions = (env.installed || []).map((id) => ({
    ...marker(id),
    ...(env.source && { source: env.source })
  }))
  return {
    wrapper: mount(LocalExtensionsList, { global: { plugins, mocks, provide: mocks } })
  }
}
