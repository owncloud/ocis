<template>
  <section
    v-if="canManage && localExtensions.length"
    class="local-extensions oc-card oc-card-default oc-card-rounded oc-mt-m"
  >
    <h3 class="oc-card-header oc-my-rm oc-p-m" v-text="$gettext('Uploaded extensions')" />
    <oc-list class="oc-px-m">
      <li
        v-for="extension in localExtensions"
        :key="`local-extension-${extension.id}`"
        class="local-extensions-item oc-flex oc-flex-middle oc-flex-between oc-py-s"
      >
        <span>
          <span class="oc-text-bold" v-text="extension.id" />
          <span
            v-if="extension.version"
            class="oc-ml-s oc-text-muted oc-text-small"
            v-text="`v${extension.version}`"
          />
        </span>
        <oc-list class="local-extensions-actions">
          <action-menu-item
            size="small"
            :action="uninstallAppAction"
            :action-options="{ app: toApp(extension) }"
          />
        </oc-list>
      </li>
    </oc-list>
  </section>
</template>

<script lang="ts" setup>
import { computed, unref } from 'vue'
import { storeToRefs } from 'pinia'
import { ActionMenuItem } from '@ownclouders/web-pkg'
import { useAppActionsUninstall, useExtensionManagement } from '../composables'
import { useAppsStore, useInstalledExtensionsStore } from '../piniaStores'
import { App, ExtensionMarker, toExtensionId } from '../types'

const appsStore = useAppsStore()
const { apps } = storeToRefs(appsStore)
const { extensions } = storeToRefs(useInstalledExtensionsStore())
const { canManage } = useExtensionManagement()
const { uninstallAppAction } = useAppActionsUninstall()

// uploaded extensions are always listed here, marketplace installs are managed on their tile
const localExtensions = computed(() => {
  const marketplaceIds = new Set(unref(apps).map((app) => app.id))
  const installIds = new Set(unref(apps).map((app) => toExtensionId(app.id)))
  return unref(extensions).filter(
    (extension) =>
      extension.source === 'upload' ||
      (!(extension.marketplaceId && marketplaceIds.has(extension.marketplaceId)) &&
        !installIds.has(extension.id))
  )
})

const toApp = (extension: ExtensionMarker) => ({ id: extension.id, name: extension.id }) as App
</script>

<style lang="scss">
.local-extensions {
  .local-extensions-item + .local-extensions-item {
    border-top: 1px solid var(--oc-color-border);
  }
}
</style>
