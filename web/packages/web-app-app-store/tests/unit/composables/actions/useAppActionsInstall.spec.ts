import { useMessages } from '@ownclouders/web-pkg'
import { mockHttpError, mockHttpResponse } from '@ownclouders/web-test-helpers'
import { useAppActionsInstall } from '../../../../src/composables'
import { useInstalledExtensionsStore } from '../../../../src/piniaStores'
import {
  ExtensionEnv,
  getExtensionComposableWrapper,
  makeApp,
  marker
} from '../../helpers/extensionTestHelpers'

const run = (env: ExtensionEnv, setup: Parameters<typeof getExtensionComposableWrapper>[2]) =>
  getExtensionComposableWrapper(useAppActionsInstall, env, setup).done

describe('useAppActionsInstall', () => {
  describe('isVisible', () => {
    it.each<[string, ExtensionEnv, boolean]>([
      ['enabled with ability', {}, true],
      ['install disabled', { installEnabled: false }, false],
      ['no ability', { canManage: false }, false]
    ])('%s', (_, env, expected) => {
      run(env, ({ installAppAction }) => {
        expect(installAppAction.isVisible({ app: makeApp() })).toBe(expected)
      })
    })
  })

  describe('apps without versions', () => {
    it('is hidden and does not install', async () => {
      await run({}, async ({ installAppAction }, mocks) => {
        const app = makeApp('vim-nav', [])
        expect(installAppAction.isVisible({ app })).toBe(false)
        await installAppAction.handler({ app })
        expect(mocks.$clientService.httpAuthenticated.post).not.toHaveBeenCalled()
        expect(useMessages().showErrorMessage).not.toHaveBeenCalled()
      })
    })
  })

  describe('already available apps', () => {
    const marketplaceApp = () => makeApp('com.github.owncloud.web-extensions.draw-io')
    it('is hidden for an installed app', () => {
      run({ installed: ['vim-nav'] }, ({ installAppAction }) => {
        expect(installAppAction.isVisible({ app: makeApp() })).toBe(false)
      })
    })
    it('is hidden for an installed app with a marketplace id', () => {
      run({}, ({ installAppAction }) => {
        const app = marketplaceApp()
        useInstalledExtensionsStore().extensions = [{ ...marker('draw-io'), marketplaceId: app.id }]
        expect(installAppAction.isVisible({ app })).toBe(false)
      })
    })
    it('is hidden for an app that is part of the build', () => {
      run({ externalApps: [{ id: 'draw-io', path: 'x.js' }] }, ({ installAppAction }) => {
        expect(installAppAction.isVisible({ app: marketplaceApp() })).toBe(false)
      })
    })
    it('is visible for an app that is not available yet', () => {
      run({ externalApps: [{ id: 'unzip', path: 'x.js' }] }, ({ installAppAction }) => {
        expect(installAppAction.isVisible({ app: marketplaceApp() })).toBe(true)
      })
    })
  })

  describe('version rows', () => {
    const versions = [
      { version: '2.0.0', url: 'https://example.com/2.zip' },
      { version: '1.0.0', url: 'https://example.com/1.zip' }
    ]
    it('is visible but disabled for every version while one is installed', () => {
      // marker() installs version 1.0.0
      run({ installed: ['vim-nav'] }, ({ installAppAction }) => {
        const app = makeApp('vim-nav', versions)
        for (const version of versions) {
          expect(installAppAction.isVisible({ app, version })).toBe(true)
          expect(installAppAction.isDisabled({ app, version })).toBe(true)
        }
        expect(installAppAction.disabledTooltip({ app, version: versions[1] })).toBe(
          'This version is installed'
        )
        expect(installAppAction.disabledTooltip({ app, version: versions[0] })).toBe(
          'Uninstall version 1.0.0 first to install another version'
        )
      })
    })
    it('is disabled for every version of an app that is part of the build', () => {
      run({ externalApps: [{ id: 'vim-nav', path: 'x.js' }] }, ({ installAppAction }) => {
        const app = makeApp('vim-nav', versions)
        expect(installAppAction.isVisible({ app, version: versions[0] })).toBe(true)
        expect(installAppAction.isDisabled({ app, version: versions[0] })).toBe(true)
        expect(installAppAction.disabledTooltip({ app, version: versions[0] })).toBe(
          'This extension is provided by the server configuration'
        )
      })
    })
    it('has a tooltip for an installed app without versions', () => {
      run({ installed: ['vim-nav'] }, ({ installAppAction }) => {
        const app = { ...makeApp('vim-nav'), versions: [], mostRecentVersion: undefined }
        expect(installAppAction.disabledTooltip({ app })).toBe(
          'Uninstall version 1.0.0 first to install another version'
        )
      })
    })
    it('is enabled for every version when nothing is installed', () => {
      run({}, ({ installAppAction }) => {
        const app = makeApp('vim-nav', versions)
        expect(installAppAction.isDisabled({ app, version: versions[1] })).toBe(false)
      })
    })
  })

  describe('isDisabled', () => {
    it('is enabled for a not installed app', () => {
      run({}, ({ installAppAction }) => {
        expect(installAppAction.isDisabled({ app: makeApp() })).toBe(false)
      })
    })
    it('is disabled with a hint when the version requires a newer oCIS', () => {
      const app = makeApp('vim-nav', [
        { version: '2.0.0', minOCIS: '9.1.0', url: 'https://example.com/a.zip' }
      ])
      run({ productversion: '8.0.0' }, ({ installAppAction }) => {
        expect(installAppAction.isDisabled({ app })).toBe(true)
        expect(installAppAction.disabledTooltip({ app })).toBe('Requires oCIS ≥ 9.1.0')
      })
    })
    it('is enabled when the running oCIS version is new enough', () => {
      const app = makeApp('vim-nav', [
        { version: '2.0.0', minOCIS: '8.0.0', url: 'https://example.com/a.zip' }
      ])
      run({ productversion: '8.0.1' }, ({ installAppAction }) => {
        expect(installAppAction.isDisabled({ app })).toBe(false)
      })
    })
  })

  describe('handler', () => {
    it('installs the given version and shows a refresh notification', async () => {
      await run({}, async ({ installAppAction }, mocks) => {
        mocks.$clientService.httpAuthenticated.post.mockResolvedValue(
          mockHttpResponse(marker('vim-nav'))
        )
        await installAppAction.handler({ app: makeApp() })
        expect(mocks.$clientService.httpAuthenticated.post).toHaveBeenCalledWith(
          '/web/extensions',
          { id: 'vim-nav', version: '1.0.0' }
        )
        const { showMessage } = useMessages()
        expect(showMessage).toHaveBeenCalledWith(
          expect.objectContaining({ title: 'Installed. Refresh to apply.' })
        )
        expect(useInstalledExtensionsStore().upsert).toHaveBeenCalled()
      })
    })
    it.each([
      ['succeeds', () => Promise.resolve(mockHttpResponse(marker('vim-nav')))],
      ['fails', () => mockHttpError(500)]
    ])('ignores repeated clicks while the install runs and it %s', async (_, response) => {
      vi.spyOn(console, 'error').mockImplementation(() => undefined)
      await run({}, async ({ installAppAction }, mocks) => {
        let finish: () => void
        mocks.$clientService.httpAuthenticated.post.mockImplementation(
          () => new Promise((resolve) => (finish = () => resolve(response()))) as never
        )
        const app = makeApp()
        const first = installAppAction.handler({ app })
        expect(installAppAction.isDisabled({ app })).toBe(true)
        expect(installAppAction.isDisabled({ app, version: app.versions[0] })).toBe(true)
        await installAppAction.handler({ app })
        finish()
        await first
        expect(mocks.$clientService.httpAuthenticated.post).toHaveBeenCalledTimes(1)
        useInstalledExtensionsStore().extensions = []
        expect(installAppAction.isDisabled({ app })).toBe(false)
      })
    })
    it.each([
      [409, 'already_installed', 'An extension with this ID is already installed.'],
      [400, 'incompatible_version', 'This version requires a newer oCIS version.'],
      [413, undefined, 'The extension archive is too large.']
    ])('maps %s %s to a message', async (status, code, desc) => {
      vi.spyOn(console, 'error').mockImplementation(() => undefined)
      await run({}, async ({ installAppAction }, mocks) => {
        mocks.$clientService.httpAuthenticated.post.mockImplementation(() =>
          mockHttpError(status, code ? { error: code } : undefined)
        )
        await installAppAction.handler({ app: makeApp() })
        const { showErrorMessage } = useMessages()
        expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ desc }))
      })
    })
  })
})
