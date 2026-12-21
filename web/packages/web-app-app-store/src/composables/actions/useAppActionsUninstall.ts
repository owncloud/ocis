import { unref } from 'vue'
import { useGettext } from 'vue3-gettext'
import {
  Action,
  useClientService,
  useConfigStore,
  useMessages,
  useModals
} from '@ownclouders/web-pkg'
import { AppActionOptions } from './useAppActionsDownload'
import { useExtensionManagement } from '../useExtensionManagement'
import { EXTENSIONS_API_PATH, useInstalledExtensionsStore } from '../../piniaStores'

export const useAppActionsUninstall = () => {
  const { $gettext } = useGettext()
  const clientService = useClientService()
  const { showErrorMessage } = useMessages()
  const { dispatchModal } = useModals()
  const installedExtensionsStore = useInstalledExtensionsStore()
  const configStore = useConfigStore()
  const {
    canManage,
    findInstalled,
    isConfigured,
    getErrorCode,
    getErrorMessage,
    showRefreshMessage
  } = useExtensionManagement()

  const uninstall = async (options: AppActionOptions) => {
    const id = findInstalled(options.app.id)?.id
    if (!id) {
      // already removed while the confirmation was open
      return
    }
    try {
      await clientService.httpAuthenticated
        .delete(`${EXTENSIONS_API_PATH}/${encodeURIComponent(id)}`)
        .catch((e) => {
          // already removed, e.g. by another admin
          if (getErrorCode(e) !== 'not_found') {
            throw e
          }
        })
      installedExtensionsStore.remove(id)
      // installed apps are listed in the server config as well
      configStore.externalApps = (configStore.externalApps || []).filter((app) => app.id !== id)
      showRefreshMessage($gettext('Uninstalled. Refresh to apply.'))
    } catch (e) {
      console.error(e)
      showErrorMessage({
        title: $gettext('Failed to uninstall "%{name}"', { name: options.app.name }),
        desc: getErrorMessage(e),
        errors: [e]
      })
    }
  }

  const uninstallAppAction: Action<AppActionOptions> = {
    name: 'uninstall-app',
    icon: 'delete-bin-2',
    label: () => $gettext('Uninstall'),
    // apps provided by the server configuration are shown as installed, but can't be uninstalled here
    isVisible: (options) =>
      unref(canManage) && (!!findInstalled(options.app.id) || isConfigured(options.app.id)),
    isDisabled: (options) => !findInstalled(options.app.id),
    disabledTooltip: () =>
      $gettext(
        'This extension is provided by the server configuration and cannot be uninstalled here.'
      ),
    handler: (options) => {
      dispatchModal({
        variation: 'danger',
        title: $gettext('Uninstall "%{name}"?', { name: options.app.name }),
        message: $gettext('The extension will be removed for all users.'),
        confirmText: $gettext('Uninstall'),
        onConfirm: () => uninstall(options)
      })
    },
    appearance: 'outline'
  }

  return {
    uninstallAppAction
  }
}
