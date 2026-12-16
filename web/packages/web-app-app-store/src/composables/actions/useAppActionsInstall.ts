import { reactive, unref } from 'vue'
import { useGettext } from 'vue3-gettext'
import { Action, useClientService, useMessages } from '@ownclouders/web-pkg'
import { AppActionOptions } from './useAppActionsDownload'
import { useExtensionManagement } from '../useExtensionManagement'
import { EXTENSIONS_API_PATH, useInstalledExtensionsStore } from '../../piniaStores'
import { isVersionLower } from '../../helpers/version'
import { ExtensionMarker } from '../../types'

// apps with a running install, shared by the tile, the details header and the version rows
const pendingInstalls = reactive(new Set<string>())

export const useAppActionsInstall = () => {
  const { $gettext } = useGettext()
  const clientService = useClientService()
  const { showErrorMessage } = useMessages()
  const installedExtensionsStore = useInstalledExtensionsStore()
  const {
    canManage,
    ocisVersion,
    findInstalled,
    isConfigured,
    getErrorMessage,
    showRefreshMessage
  } = useExtensionManagement()

  const getVersion = (options: AppActionOptions) => options.version || options.app.mostRecentVersion

  const requiresNewerOcis = (options: AppActionOptions) => {
    const minOCIS = getVersion(options)?.minOCIS
    return !!minOCIS && isVersionLower(unref(ocisVersion), minOCIS)
  }

  const isAlreadyAvailable = (options: AppActionOptions) =>
    !!findInstalled(options.app.id) || isConfigured(options.app.id)

  const installAppAction: Action<AppActionOptions> = {
    name: 'install-app',
    icon: 'install',
    label: () => $gettext('Install'),
    // the tile and the details header hide install for available apps, they offer uninstall instead.
    // version rows keep it visible but disabled, so it is clear why another version can't be installed.
    isVisible: (options) =>
      unref(canManage) &&
      !!getVersion(options) &&
      (!!options.version || !isAlreadyAvailable(options)),
    isDisabled: (options) =>
      pendingInstalls.has(options.app.id) ||
      isAlreadyAvailable(options) ||
      requiresNewerOcis(options),
    disabledTooltip: (options) => {
      if (pendingInstalls.has(options.app.id)) {
        return $gettext('Installing…')
      }
      const installed = findInstalled(options.app.id)
      if (installed) {
        if (installed.version && installed.version === getVersion(options)?.version) {
          return $gettext('This version is installed')
        }
        if (installed.version) {
          return $gettext('Uninstall version %{version} first to install another version', {
            version: installed.version
          })
        }
        return $gettext('Uninstall the installed version first to install another version')
      }
      if (isConfigured(options.app.id)) {
        return $gettext('This extension is provided by the server configuration')
      }
      return $gettext('Requires oCIS ≥ %{version}', { version: getVersion(options)?.minOCIS })
    },
    handler: async (options) => {
      const version = getVersion(options)
      if (!version || pendingInstalls.has(options.app.id)) {
        return
      }
      pendingInstalls.add(options.app.id)
      try {
        const { data } = await clientService.httpAuthenticated.post<ExtensionMarker>(
          EXTENSIONS_API_PATH,
          { id: options.app.id, version: version.version }
        )
        installedExtensionsStore.upsert(data)
        showRefreshMessage($gettext('Installed. Refresh to apply.'))
      } catch (e) {
        console.error(e)
        showErrorMessage({
          title: $gettext('Failed to install "%{name}"', { name: options.app.name }),
          desc: getErrorMessage(e),
          errors: [e]
        })
      } finally {
        pendingInstalls.delete(options.app.id)
      }
    },
    appearance: 'filled'
  }

  return {
    installAppAction
  }
}
