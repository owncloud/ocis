import { computed, unref } from 'vue'
import { storeToRefs } from 'pinia'
import { useGettext } from 'vue3-gettext'
import { HttpError } from '@ownclouders/web-client'
import { useAbility, useCapabilityStore, useConfigStore, useMessages } from '@ownclouders/web-pkg'
import { useInstalledExtensionsStore } from '../piniaStores'
import { toExtensionId } from '../types'

export const useExtensionManagement = () => {
  const { $gettext } = useGettext()
  const { can } = useAbility()
  const configStore = useConfigStore()
  const capabilityStore = useCapabilityStore()
  const installedExtensionsStore = useInstalledExtensionsStore()
  const { extensions } = storeToRefs(installedExtensionsStore)
  const { showMessage } = useMessages()

  const canManage = computed(
    () => !!configStore.options?.extensions?.installEnabled && can('update-all', 'Extension')
  )
  const canUpload = computed(
    () => unref(canManage) && !!configStore.options?.extensions?.localInstallEnabled
  )

  const ocisVersion = computed(() => {
    const status = capabilityStore.status
    const version = status?.productversion || status?.version
    return typeof version === 'string' ? version : ''
  })

  // accepts both, marketplace ids and install ids
  const findInstalled = (appId: string) =>
    unref(extensions).find((e) => e.marketplaceId === appId || e.id === appId)
  const isInstalled = (appId: string) => !!findInstalled(appId)
  const isReserved = (appId: string) => (configStore.apps || []).includes(toExtensionId(appId))
  // apps that are part of the build or provided by the administrator
  const isConfigured = (appId: string) =>
    (configStore.externalApps || []).some((app) => app.id === toExtensionId(appId))

  const errorMessages = computed<Record<string, string>>(() => ({
    invalid_id: $gettext('The extension ID is invalid.'),
    reserved_id: $gettext('This ID belongs to a built-in app.'),
    id_required: $gettext(
      'The extension name could not be derived from the file. Please rename the file.'
    ),
    already_installed: $gettext('An extension with this ID is already installed.'),
    invalid_archive: $gettext('The file is not a valid extension archive.'),
    too_large: $gettext('The extension archive is too large.'),
    not_managed: $gettext(
      'This extension was not installed via the App Store and cannot be uninstalled here.'
    ),
    not_found: $gettext('The extension was not found.'),
    unknown_extension: $gettext('The extension was not found in the marketplace.'),
    incompatible_version: $gettext('This version requires a newer oCIS version.'),
    download_failed: $gettext('The extension could not be downloaded from the marketplace.'),
    disabled: $gettext('Managing extensions is disabled on this server.')
  }))

  const getErrorCode = (error: unknown) => ((error as HttpError)?.data as { error?: string })?.error

  // errors the user can act on, like picking another file
  const isKnownError = (error: unknown) =>
    !!unref(errorMessages)[getErrorCode(error)] || (error as HttpError)?.statusCode === 413

  const getErrorMessage = (error: unknown) => {
    const httpError = error as HttpError
    const code = getErrorCode(error)
    if (code && unref(errorMessages)[code]) {
      return unref(errorMessages)[code]
    }
    if (httpError?.statusCode === 413) {
      return unref(errorMessages).too_large
    }
    return $gettext('An unexpected error occurred.')
  }

  const showRefreshMessage = (title: string) => {
    showMessage({
      title,
      actions: [
        {
          label: $gettext('Reload'),
          onClick: () => window.location.reload()
        }
      ]
    })
  }

  return {
    canManage,
    canUpload,
    ocisVersion,
    findInstalled,
    isInstalled,
    isReserved,
    isConfigured,
    getErrorCode,
    isKnownError,
    getErrorMessage,
    showRefreshMessage
  }
}
