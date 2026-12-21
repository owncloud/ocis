import { defaultComponentMocks, defaultPlugins, mount } from '@ownclouders/web-test-helpers'
import { useModals } from '@ownclouders/web-pkg'
import AppList from '../../../src/views/AppList.vue'
import { useAppsStore, useInstalledExtensionsStore } from '../../../src/piniaStores'
import { ExtensionEnv, makeApp, marker, pluginOptions } from '../helpers/extensionTestHelpers'
import { App } from '../../../src/types'

const selectors = {
  uploadButton: '#app-store-upload-extension',
  installedFilter: '#app-store-installed-filter',
  tile: '.app-tile'
}

describe('AppList', () => {
  it.each<[string, ExtensionEnv, boolean]>([
    ['all enabled', {}, true],
    ['local install disabled', { localInstallEnabled: false }, false],
    ['install disabled', { installEnabled: false }, false],
    ['no ability', { canManage: false }, false]
  ])('upload button visibility: %s', (_, env, visible) => {
    const { wrapper } = getWrapper(env)
    expect(wrapper.find(selectors.uploadButton).exists()).toBe(visible)
  })

  it('opens the upload modal', async () => {
    const { wrapper } = getWrapper({})
    await wrapper.find(selectors.uploadButton).trigger('click')
    expect(useModals().dispatchModal).toHaveBeenCalledTimes(1)
  })

  it('hides the installed filter without management rights', () => {
    const { wrapper } = getWrapper({ installEnabled: false })
    expect(wrapper.find(selectors.installedFilter).exists()).toBe(false)
  })

  it('includes apps that are part of the build in the installed filter', async () => {
    const { wrapper } = getWrapper({ externalApps: [{ id: 'a', path: 'x.js' }] })
    await wrapper.find(selectors.installedFilter).setValue(true)
    expect(wrapper.findAll(selectors.tile)).toHaveLength(1)
  })

  it('shows uploaded extensions above the app tiles', () => {
    const { wrapper } = getWrapper({ installed: ['local-ext'] })
    const html = wrapper.html()
    expect(html.indexOf('local-extensions')).toBeGreaterThan(-1)
    expect(html.indexOf('local-extensions')).toBeLessThan(html.indexOf('app-tiles'))
  })

  it('keeps uploaded extensions visible with the installed filter', async () => {
    const { wrapper } = getWrapper({ installed: ['local-ext'] })
    await wrapper.find(selectors.installedFilter).setValue(true)
    expect(wrapper.find('.local-extensions').exists()).toBe(true)
  })

  it('filters for installed apps', async () => {
    const { wrapper } = getWrapper({ installed: ['b'] })
    expect(wrapper.findAll(selectors.tile)).toHaveLength(2)
    await wrapper.find(selectors.installedFilter).setValue(true)
    expect(wrapper.findAll(selectors.tile)).toHaveLength(1)
  })
})

function getWrapper(env: ExtensionEnv) {
  const mocks = defaultComponentMocks()
  const plugins = defaultPlugins(pluginOptions(env))
  const apps: App[] = [makeApp('a'), makeApp('b')].map((app) => ({
    ...app,
    repository: { name: 'repo', url: 'https://example.com' },
    tags: [],
    screenshots: []
  }))
  useAppsStore().apps = apps
  useInstalledExtensionsStore().extensions = (env.installed || []).map(marker)

  return {
    wrapper: mount(AppList, {
      global: {
        plugins,
        mocks,
        provide: mocks,
        stubs: { 'app-tile': { template: '<li class="app-tile" />' } }
      }
    })
  }
}
