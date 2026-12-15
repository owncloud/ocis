import { defineStore } from 'pinia'
import { ref, unref } from 'vue'
import { ClientService } from '@ownclouders/web-pkg'
import { APPID } from '../appid'
import { ExtensionMarker } from '../types'

export const EXTENSIONS_API_PATH = '/web/extensions'

export const useInstalledExtensionsStore = defineStore(`${APPID}-installed-extensions`, () => {
  const extensions = ref<ExtensionMarker[]>([])

  const load = async (clientService: ClientService) => {
    const { data } = await clientService.httpAuthenticated.get<{ extensions: ExtensionMarker[] }>(
      EXTENSIONS_API_PATH
    )
    extensions.value = data?.extensions || []
  }

  const isInstalled = (id: string) => unref(extensions).some((e) => e.id === id)

  const upsert = (marker: ExtensionMarker) => {
    extensions.value = [...unref(extensions).filter((e) => e.id !== marker.id), marker]
  }

  const remove = (id: string) => {
    extensions.value = unref(extensions).filter((e) => e.id !== id)
  }

  return {
    extensions,
    load,
    isInstalled,
    upsert,
    remove
  }
})
