import { useMessages, useModals } from '@ownclouders/web-pkg'
import { mockHttpError, mockHttpResponse } from '@ownclouders/web-test-helpers'
import { useAppActionsUninstall } from '../../../../src/composables'
import { useInstalledExtensionsStore } from '../../../../src/piniaStores'
import {
  ExtensionEnv,
  getExtensionComposableWrapper,
  makeApp,
  marker
} from '../../helpers/extensionTestHelpers'

const run = (env: ExtensionEnv, setup: Parameters<typeof getExtensionComposableWrapper>[2]) =>
  getExtensionComposableWrapper(useAppActionsUninstall, env, setup).done

describe('useAppActionsUninstall', () => {
  it.each<[string, ExtensionEnv, boolean]>([
    ['installed app', { installed: ['vim-nav'] }, true],
    ['not installed app', {}, false],
    ['app that is part of the build', { externalApps: [{ id: 'vim-nav', path: 'x.js' }] }, true],
    ['install disabled', { installed: ['vim-nav'], installEnabled: false }, false],
    ['no ability', { installed: ['vim-nav'], canManage: false }, false]
  ])('visibility: %s', (_, env, expected) => {
    run(env, ({ uninstallAppAction }) => {
      expect(uninstallAppAction.isVisible({ app: makeApp() })).toBe(expected)
    })
  })

  describe('isDisabled', () => {
    it('is enabled for an app installed via the app store', () => {
      run({ installed: ['vim-nav'] }, ({ uninstallAppAction }) => {
        expect(uninstallAppAction.isDisabled({ app: makeApp() })).toBe(false)
      })
    })
    it('is disabled with a hint for an app that is part of the build', () => {
      run({ externalApps: [{ id: 'draw-io', path: 'x.js' }] }, ({ uninstallAppAction }) => {
        const app = makeApp('com.github.owncloud.web-extensions.draw-io')
        expect(uninstallAppAction.isDisabled({ app })).toBe(true)
        expect(uninstallAppAction.disabledTooltip({ app })).toBe(
          'This extension is provided by the server configuration and cannot be uninstalled here.'
        )
      })
    })
  })

  it('uninstalls a marketplace app by its install id', async () => {
    await run({}, async ({ uninstallAppAction }, mocks) => {
      mocks.$clientService.httpAuthenticated.delete.mockResolvedValue(mockHttpResponse())
      const app = makeApp('com.github.owncloud.web-extensions.draw-io')
      useInstalledExtensionsStore().extensions = [{ ...marker('draw-io'), marketplaceId: app.id }]
      expect(uninstallAppAction.isVisible({ app })).toBe(true)
      await uninstallAppAction.handler({ app })
      const { dispatchModal } = useModals()
      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      expect(mocks.$clientService.httpAuthenticated.delete).toHaveBeenCalledWith(
        '/web/extensions/draw-io'
      )
      expect(useInstalledExtensionsStore().remove).toHaveBeenCalledWith('draw-io')
    })
  })

  it('does not treat a different marketplace app with the same last id segment as installed', () => {
    run({}, ({ uninstallAppAction }) => {
      useInstalledExtensionsStore().extensions = [
        { ...marker('foo'), marketplaceId: 'a.vendor.foo' }
      ]
      expect(uninstallAppAction.isVisible({ app: makeApp('a.vendor.foo') })).toBe(true)
      expect(uninstallAppAction.isVisible({ app: makeApp('b.other.foo') })).toBe(false)
    })
  })

  it('asks for confirmation and uninstalls', async () => {
    await run({ installed: ['vim-nav'] }, async ({ uninstallAppAction }, mocks) => {
      mocks.$clientService.httpAuthenticated.delete.mockResolvedValue(mockHttpResponse())
      await uninstallAppAction.handler({ app: makeApp() })
      const { dispatchModal } = useModals()
      expect(dispatchModal).toHaveBeenCalledTimes(1)

      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      expect(mocks.$clientService.httpAuthenticated.delete).toHaveBeenCalledWith(
        '/web/extensions/vim-nav'
      )
      expect(useInstalledExtensionsStore().remove).toHaveBeenCalledWith('vim-nav')
      const { showMessage } = useMessages()
      expect(showMessage).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Uninstalled. Refresh to apply.' })
      )
    })
  })

  it('no longer treats an uninstalled app as provided by the server configuration', async () => {
    const env = { installed: ['vim-nav'], externalApps: [{ id: 'vim-nav', path: 'x.js' }] }
    await run(env, async ({ uninstallAppAction }, mocks) => {
      mocks.$clientService.httpAuthenticated.delete.mockResolvedValue(mockHttpResponse())
      await uninstallAppAction.handler({ app: makeApp() })
      const { dispatchModal } = useModals()
      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      // remove is stubbed by the testing pinia
      useInstalledExtensionsStore().extensions = []
      expect(uninstallAppAction.isVisible({ app: makeApp() })).toBe(false)
    })
  })

  it('shows an error when uninstalling fails', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await run({ installed: ['vim-nav'] }, async ({ uninstallAppAction }, mocks) => {
      mocks.$clientService.httpAuthenticated.delete.mockImplementation(() =>
        mockHttpError(403, { error: 'not_managed' })
      )
      await uninstallAppAction.handler({ app: makeApp() })
      const { dispatchModal } = useModals()
      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      const { showErrorMessage } = useMessages()
      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({
          desc: 'This extension was not installed via the App Store and cannot be uninstalled here.'
        })
      )
    })
  })

  it('drops an extension that was already removed on the server', async () => {
    await run({ installed: ['vim-nav'] }, async ({ uninstallAppAction }, mocks) => {
      mocks.$clientService.httpAuthenticated.delete.mockImplementation(() =>
        mockHttpError(404, { error: 'not_found' })
      )
      await uninstallAppAction.handler({ app: makeApp() })
      const { dispatchModal } = useModals()
      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      expect(useInstalledExtensionsStore().remove).toHaveBeenCalledWith('vim-nav')
      const { showMessage, showErrorMessage } = useMessages()
      expect(showErrorMessage).not.toHaveBeenCalled()
      expect(showMessage).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Uninstalled. Refresh to apply.' })
      )
    })
  })

  it('keeps the extension when managing extensions is disabled on the server', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await run({ installed: ['vim-nav'] }, async ({ uninstallAppAction }, mocks) => {
      mocks.$clientService.httpAuthenticated.delete.mockImplementation(() =>
        mockHttpError(404, { error: 'disabled' })
      )
      await uninstallAppAction.handler({ app: makeApp() })
      const { dispatchModal } = useModals()
      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      expect(useInstalledExtensionsStore().remove).not.toHaveBeenCalled()
      const { showErrorMessage } = useMessages()
      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({
          desc: 'Managing extensions is disabled on this server.'
        })
      )
    })
  })

  it('does not send a request when the extension is gone before confirming', async () => {
    await run({ installed: ['vim-nav'] }, async ({ uninstallAppAction }, mocks) => {
      await uninstallAppAction.handler({ app: makeApp() })
      // e.g. removed in another tab while the modal was open
      useInstalledExtensionsStore().extensions = []
      const { dispatchModal } = useModals()
      await vi.mocked(dispatchModal).mock.calls[0][0].onConfirm(undefined)
      expect(mocks.$clientService.httpAuthenticated.delete).not.toHaveBeenCalled()
    })
  })
})
