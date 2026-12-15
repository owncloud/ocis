<template>
  <main id="app-store">
    <app-loading-spinner v-if="areAppsLoading" />
    <template v-else>
      <router-view data-testid="app-store-router-view" />
    </template>
  </main>
</template>

<script lang="ts" setup>
import { onMounted, ref, unref } from 'vue'
import { useAppsStore, useInstalledExtensionsStore } from './piniaStores'
import { AppLoadingSpinner, useClientService } from '@ownclouders/web-pkg'
import { useExtensionManagement } from './composables'
const appsStore = useAppsStore()
const installedExtensionsStore = useInstalledExtensionsStore()
const clientService = useClientService()
const { canManage } = useExtensionManagement()
const areAppsLoading = ref(true)
const appsLoadingPromise = Promise.all([
  appsStore.loadApps(),
  unref(canManage)
    ? installedExtensionsStore.load(clientService).catch((e) => console.error(e))
    : Promise.resolve()
])
onMounted(async () => {
  try {
    await appsLoadingPromise
  } catch (e) {
    console.error(e)
  } finally {
    areAppsLoading.value = false
  }
})
</script>

<style lang="scss">
#app-store {
  overflow: auto;
  padding: var(--oc-space-medium) !important;
}
</style>
