import { Router } from 'vue-router'
import { NextApplication } from './next'
import { convertClassicApplication } from './classic'
import { RuntimeError, ConfigStore } from '@ownclouders/web-pkg'
import { applicationStore } from '../store'
import { isObject } from 'lodash-es'

// import modules to provide them to applications
import * as vue from 'vue'
import * as luxon from 'luxon'
import * as vueGettext from 'vue3-gettext'
import * as pinia from 'pinia'
import * as webPkg from '@ownclouders/web-pkg'
import * as webClient from '@ownclouders/web-client'
import * as webClientGraph from '@ownclouders/web-client/graph'
import * as webClientGraphGenerated from '@ownclouders/web-client/graph/generated'
import * as webClientOcs from '@ownclouders/web-client/ocs'
import * as webClientSse from '@ownclouders/web-client/sse'
import * as webClientWebdav from '@ownclouders/web-client/webdav'

import { urlJoin } from '@ownclouders/web-client'
import { isModuleScript } from './scriptType'
import { App } from 'vue'
import { AppConfigObject, ClassicApplicationScript } from '@ownclouders/web-pkg'

export { NextApplication } from './next'

/**
 * returns the import map of the apps built within this mono repo, which is injected into
 * index.html as a JSON data block at build time (see the `import-map` plugin in vite.config.ts)
 */
export const getWebAppsMap = (): Record<string, string> => {
  const mapElement = document.getElementById('web-apps-map')
  return mapElement ? JSON.parse(mapElement.textContent) : {}
}

// shim requirejs, trust me it's there... :
const { requirejs, define } = window as any

// register modules with requirejs to provide them to applications
// keep in sync with packages/extension-sdk/index.mjs
const injectionMap = {
  luxon,
  pinia,
  vue,
  'vue3-gettext': vueGettext,
  '@ownclouders/web-pkg': webPkg,
  '@ownclouders/web-client': webClient,
  '@ownclouders/web-client/graph': webClientGraph,
  '@ownclouders/web-client/graph/generated': webClientGraphGenerated,
  '@ownclouders/web-client/ocs': webClientOcs,
  '@ownclouders/web-client/sse': webClientSse,
  '@ownclouders/web-client/webdav': webClientWebdav,
  'web-pkg': webPkg,
  'web-client': webClient
}

for (const [key, value] of Object.entries(injectionMap)) {
  define(key, () => value)
}

const loadScriptDynamicImport = async <T>(moduleUri: string) => {
  return ((await import(/* @vite-ignore */ moduleUri)) as any).default as T
}

const loadScriptRequireJS = <T>(moduleUri: string) => {
  return new Promise<T>((resolve, reject) =>
    requirejs(
      [moduleUri],
      (app: T) => resolve(app),
      (err: Error) => reject(err)
    )
  )
}
/**
 * sniffs arguments and decides if given manifest is of next or current application style.
 */
export const buildApplication = async ({
  app,
  appName,
  applicationKey,
  applicationPath,
  applicationConfig,
  router,
  configStore
}: {
  app: App
  appName?: string
  applicationKey: string
  applicationPath: string
  applicationConfig: AppConfigObject
  router: Router
  configStore: ConfigStore
}) => {
  if (applicationStore.has(applicationKey)) {
    throw new RuntimeError('application already announced', applicationKey, applicationPath)
  }

  let applicationScript: ClassicApplicationScript
  try {
    if (applicationPath.includes('/')) {
      if (
        !applicationPath.startsWith('http://') &&
        !applicationPath.startsWith('https://') &&
        !applicationPath.startsWith('//')
      ) {
        applicationPath = urlJoin(configStore.serverUrl, applicationPath)
      }

      if (isModuleScript(applicationPath)) {
        applicationScript = await loadScriptDynamicImport<ClassicApplicationScript>(applicationPath)
      } else {
        applicationScript = await loadScriptRequireJS<ClassicApplicationScript>(applicationPath)
      }
    } else {
      const productionModule = getWebAppsMap()[applicationPath]
      if (productionModule) {
        applicationScript =
          await loadScriptDynamicImport<ClassicApplicationScript>(productionModule)
      } else {
        throw new RuntimeError(
          'cannot load application as only a name (and no path) is given and that name is not known to the application import map'
        )
      }
    }
  } catch (e) {
    console.trace(e)
    throw new RuntimeError('cannot load application', applicationPath, e)
  }

  let application: NextApplication

  try {
    /** add valuable sniffer to detect next applications, then implement next application factory */
    if (!isObject(applicationScript.appInfo) && !applicationScript.setup) {
      throw new RuntimeError('next applications not implemented yet, stay tuned')
    } else {
      application = convertClassicApplication({
        app,
        appName,
        applicationScript,
        applicationConfig,
        router
      })
    }
  } catch (err) {
    throw new RuntimeError('cannot create application', err.message, applicationPath)
  }

  applicationStore.set(applicationKey, application)

  return application
}
