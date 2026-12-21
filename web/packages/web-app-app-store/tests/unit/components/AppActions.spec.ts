import { defaultPlugins, mount } from '@ownclouders/web-test-helpers'
import AppActions from '../../../src/components/AppActions.vue'
import { App, AppVersion } from '../../../src/types'
import { mock } from 'vitest-mock-extended'
import { ExtensionEnv, pluginOptions } from '../helpers/extensionTestHelpers'
import { useInstalledExtensionsStore } from '../../../src/piniaStores'

const version1: AppVersion = {
  version: '1.0.0',
  url: 'https://example.com/app-1.0.0.zip'
}
const version2: AppVersion = {
  version: '1.1.0',
  url: 'https://example.com/app-1.1.0.zip'
}
const versions = [version1, version2]
const mostRecentVersion = version2

const selectors = {
  downloadButton: 'button'
}

describe('AppActions', () => {
  it('renders a "Download" button', () => {
    const { wrapper } = getWrapper({})
    expect(wrapper.find(selectors.downloadButton).text()).toBe('Download')
  })
  describe('extension management', () => {
    const labels = (wrapper: ReturnType<typeof getWrapper>['wrapper']) =>
      wrapper.findAll('button').map((b) => b.text())

    it('hides install and uninstall when installation is disabled', () => {
      const { wrapper } = getWrapper({ env: { installEnabled: false } })
      expect(labels(wrapper)).toEqual(['Download'])
    })
    it('hides install and uninstall without the permission', () => {
      const { wrapper } = getWrapper({ env: { canManage: false } })
      expect(labels(wrapper)).toEqual(['Download'])
    })
    it('shows install for a not installed app', () => {
      const { wrapper } = getWrapper({ env: {} })
      expect(labels(wrapper)).toEqual(['Install', 'Download'])
    })
    it('shows a disabled uninstall for an app that is part of the build', () => {
      const { wrapper } = getWrapper({ env: { externalApps: [{ id: 'app', path: 'x.js' }] } })
      expect(labels(wrapper)).toEqual(['Uninstall', 'Download'])
      expect(wrapper.findAll('button')[0].attributes('disabled')).toBeDefined()
    })
    it('does not show uninstall in a version row', async () => {
      const { wrapper } = getWrapper({ env: { installed: ['app'] }, version: version1 })
      await wrapper.vm.$nextTick()
      expect(labels(wrapper)).toEqual(['Install', 'Download'])
      expect(wrapper.findAll('button')[0].attributes('disabled')).toBeDefined()
    })
    it('shows uninstall for an installed app', async () => {
      const { wrapper } = getWrapper({ env: { installed: ['app'] } })
      await wrapper.vm.$nextTick()
      expect(labels(wrapper)).toEqual(['Uninstall', 'Download'])
    })
  })
  describe('calling the "download" handler', () => {
    it('uses the most recent version when none is specified', async () => {
      const { wrapper } = getWrapper({})
      await wrapper.find(selectors.downloadButton).trigger('click')
      expect(window.location.href).toBe(mostRecentVersion.url)
    })
    it('uses the version provided via props', async () => {
      const { wrapper } = getWrapper({ version: version1 })
      await wrapper.find(selectors.downloadButton).trigger('click')
      expect(window.location.href).toBe(version1.url)
    })
  })
})

const getWrapper = ({ version, env }: { version?: AppVersion; env?: ExtensionEnv }) => {
  const app = { ...mock<App>({}), id: 'app', name: 'app', versions, mostRecentVersion }
  const plugins = env
    ? defaultPlugins(pluginOptions(env))
    : defaultPlugins({ piniaOptions: { configState: { options: {} } } })
  useInstalledExtensionsStore().extensions = (env?.installed || []).map((id) => ({
    id,
    source: 'marketplace' as const,
    installedAt: '',
    installedBy: ''
  }))

  return {
    wrapper: mount(AppActions, {
      props: {
        app,
        version
      },
      global: {
        plugins
      }
    })
  }
}
