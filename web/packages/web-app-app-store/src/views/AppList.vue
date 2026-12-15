<template>
  <div class="app-list oc-mb-m">
    <div class="app-list-header">
      <h2 class="oc-my-rm app-list-headline">
        {{ $gettext('App Store') }}
        <app-contextual-helper />
      </h2>
      <oc-button
        v-if="canUpload"
        id="app-store-upload-extension"
        appearance="outline"
        @click="openUploadModal"
      >
        <oc-icon name="upload-cloud-2" fill-type="line" />
        <span v-text="$gettext('Upload extension')" />
      </oc-button>
    </div>
    <div class="app-list-toolbar">
      <oc-text-input
        id="apps-filter"
        class="app-list-search"
        :model-value="filterTermInput"
        :label="$gettext('Search')"
        :clear-button-enabled="true"
        autocomplete="off"
        @update:model-value="setFilterTerm"
      />
      <oc-checkbox
        v-if="canManage"
        id="app-store-installed-filter"
        v-model="showInstalledOnly"
        class="app-list-installed-filter"
        :label="$gettext('Installed only')"
      />
    </div>
    <local-extensions-list />
    <no-content-message v-if="!filteredApps.length" icon="store">
      <template #message>
        <span v-text="$gettext('No apps found matching your search')" />
      </template>
    </no-content-message>
    <oc-list v-else class="app-tiles">
      <app-tile
        v-for="app in filteredApps"
        :key="`app-${app.repository.name}-${app.id}`"
        :app="app"
        class="oc-my-m"
        @search="setFilterTerm"
      />
    </oc-list>
  </div>
</template>

<script lang="ts" setup>
import { computed, nextTick, onMounted, ref, unref, watch } from 'vue'
import Mark from 'mark.js'
import Fuse from 'fuse.js'
import { useAppsStore } from '../piniaStores'
import AppTile from '../components/AppTile.vue'
import { storeToRefs } from 'pinia'
import { App } from '../types'
import {
  defaultFuseOptions,
  NoContentMessage,
  queryItemAsString,
  useModals,
  useRouteQuery,
  useRouter
} from '@ownclouders/web-pkg'
import { useGettext } from 'vue3-gettext'
import AppContextualHelper from '../components/AppContextualHelper.vue'
import UploadExtensionModal from '../components/UploadExtensionModal.vue'
import LocalExtensionsList from '../components/LocalExtensionsList.vue'
import { useExtensionManagement } from '../composables'

const appsStore = useAppsStore()
const { apps } = storeToRefs(appsStore)
const router = useRouter()
const { $gettext } = useGettext()
const { dispatchModal } = useModals()
const { canManage, canUpload, isInstalled, isConfigured } = useExtensionManagement()

const showInstalledOnly = ref(false)

const openUploadModal = () => {
  dispatchModal({
    title: $gettext('Upload extension'),
    confirmText: $gettext('Install'),
    customComponent: UploadExtensionModal
  })
}

const filterTermQueryItem = useRouteQuery('filter', '')
const filterTerm = computed(() => {
  return queryItemAsString(unref(filterTermQueryItem))
})
const filterTermInput = ref('')

const setFilterTerm = (term: string) => {
  return router.replace({
    query: {
      ...(term && { filter: term.trim() })
    }
  })
}
const filter = (apps: App[], filterTerm: string) => {
  if (!(filterTerm || '').trim()) {
    return apps
  }
  const searchEngine = new Fuse(apps, {
    ...defaultFuseOptions,
    keys: ['name', 'subtitle', 'tags']
  })
  return searchEngine.search(filterTerm).map((r) => r.item)
}
const filteredApps = computed(() => {
  // TODO: debounce the filtering by 100-300ms
  const filteredByInstallation = unref(showInstalledOnly)
    ? unref(apps).filter((app) => isInstalled(app.id) || isConfigured(app.id))
    : unref(apps)
  return filter(filteredByInstallation, unref(filterTerm))
})

const markInstance = ref<Mark>(null)
onMounted(async () => {
  await nextTick()
  markInstance.value = new Mark('.mark-element')
})
watch([filterTerm, markInstance], () => {
  filterTermInput.value = unref(filterTerm)
  unref(markInstance)?.unmark()
  if (unref(filterTerm)) {
    unref(markInstance)?.mark(unref(filterTerm), {
      element: 'span',
      className: 'mark-highlight'
    })
  }
})
</script>

<style lang="scss">
.app-list {
  .app-list-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: var(--oc-space-medium);
    margin-bottom: var(--oc-space-medium);
  }

  .app-list-toolbar {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: var(--oc-space-medium) var(--oc-space-large);
  }

  .app-list-search {
    width: 100%;
    max-width: 360px;
  }

  .app-list-installed-filter {
    // align the checkbox with the input field, not with its label
    padding-bottom: var(--oc-space-small);
  }

  .app-tiles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
    gap: 2rem;
  }
}
</style>
