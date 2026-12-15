import { defaultComponentMocks, getComposableWrapper } from '@ownclouders/web-test-helpers'
import { mock } from 'vitest-mock-extended'
import { App, AppVersion, ExtensionMarker } from '../../../src/types'
import { useInstalledExtensionsStore } from '../../../src/piniaStores'

export const manageAbility = [{ action: 'update-all' as const, subject: 'Extension' as const }]

export const makeApp = (id = 'vim-nav', versions?: AppVersion[]): App => {
  const v = versions || [{ version: '1.0.0', url: `https://example.com/${id}-1.0.0.zip` }]
  return { ...mock<App>({}), id, name: id, versions: v, mostRecentVersion: v[0] }
}

export const marker = (id: string): ExtensionMarker => ({
  id,
  version: '1.0.0',
  source: 'marketplace',
  installedAt: '2026-12-15T10:00:00Z',
  installedBy: 'admin'
})

export type ExtensionEnv = {
  installEnabled?: boolean
  localInstallEnabled?: boolean
  canManage?: boolean
  installed?: string[]
  productversion?: string
  apps?: string[]
  externalApps?: { id: string; path: string }[]
}

export const pluginOptions = ({
  installEnabled = true,
  localInstallEnabled = true,
  canManage = true,
  productversion = '8.0.0',
  apps = [],
  externalApps = []
}: ExtensionEnv) => ({
  abilities: canManage ? manageAbility : [],
  piniaOptions: {
    configState: {
      apps,
      externalApps,
      options: { extensions: { installEnabled, localInstallEnabled } }
    } as never,
    capabilityState: {
      capabilities: { core: { status: { productversion } } } as never
    }
  }
})

export const getExtensionComposableWrapper = <T>(
  composable: () => T,
  env: ExtensionEnv,
  setup: (instance: T, mocks: ReturnType<typeof defaultComponentMocks>) => void | Promise<void>
) => {
  const mocks = defaultComponentMocks()
  let done: Promise<void> = Promise.resolve()
  const wrapper = getComposableWrapper(
    () => {
      const store = useInstalledExtensionsStore()
      store.extensions = (env.installed || []).map(marker)
      const instance = composable()
      done = Promise.resolve(setup(instance, mocks))
    },
    { mocks, provide: mocks, pluginOptions: pluginOptions(env) }
  )
  return { mocks, wrapper, done }
}
