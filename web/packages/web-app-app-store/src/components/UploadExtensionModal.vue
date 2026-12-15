<template>
  <div class="upload-extension-modal">
    <label for="upload-extension-file" class="oc-label" v-text="$gettext('Extension archive')" />
    <input
      id="upload-extension-file"
      type="file"
      accept=".zip,application/zip"
      class="oc-display-block"
      @change="onFileChange"
    />
    <p
      v-if="installName"
      class="upload-extension-name oc-text-muted oc-text-small oc-mt-s oc-mb-rm"
      v-text="$gettext('Will be installed as “%{name}”.', { name: installName })"
    />
    <p
      v-if="nameError"
      class="upload-extension-name-error oc-text-input-danger oc-text-small oc-mt-xs oc-mb-rm"
      v-text="nameError"
    />
  </div>
</template>

<script lang="ts" setup>
import { computed, ref, unref, watch } from 'vue'
import { useGettext } from 'vue3-gettext'
import { Modal, useClientService, useMessages } from '@ownclouders/web-pkg'
import { useExtensionManagement } from '../composables'
import { EXTENSIONS_API_PATH, useInstalledExtensionsStore } from '../piniaStores'
import { ExtensionMarker, extensionIdFromFilename } from '../types'

interface Props {
  modal: Modal
}
defineProps<Props>()
const emit = defineEmits<{ (e: 'update:confirmDisabled', value: boolean): void }>()

const { $gettext } = useGettext()
const clientService = useClientService()
const { showErrorMessage } = useMessages()
const installedExtensionsStore = useInstalledExtensionsStore()
const { isInstalled, isReserved, isConfigured, getErrorMessage, showRefreshMessage } =
  useExtensionManagement()

const file = ref<File>(null)

const onFileChange = (event: Event) => {
  file.value = (event.target as HTMLInputElement).files?.[0] || null
}

// mirrors the server, if the file name is unusable the server uses the top-level folder of the zip
const installName = computed(() => (unref(file) ? extensionIdFromFilename(unref(file).name) : ''))

const nameError = computed(() => {
  const name = unref(installName)
  if (!name) {
    return ''
  }
  if (isReserved(name)) {
    return $gettext('This name belongs to a built-in app. Please rename the file.')
  }
  if (isInstalled(name) || isConfigured(name)) {
    return $gettext('An extension with this name is already installed.')
  }
  return ''
})

const confirmDisabled = computed(() => !unref(file) || !!unref(nameError))
watch(confirmDisabled, (value) => emit('update:confirmDisabled', value), { immediate: true })

const onConfirm = async () => {
  const formData = new FormData()
  formData.append('file', unref(file))
  try {
    const { data } = await clientService.httpAuthenticated.post<ExtensionMarker>(
      `${EXTENSIONS_API_PATH}/upload`,
      formData
    )
    installedExtensionsStore.upsert(data)
    showRefreshMessage($gettext('Installed. Refresh to apply.'))
  } catch (e) {
    console.error(e)
    showErrorMessage({
      title: $gettext('Failed to upload extension'),
      desc: getErrorMessage(e),
      errors: [e]
    })
  }
}

defineExpose({ onConfirm })
</script>
