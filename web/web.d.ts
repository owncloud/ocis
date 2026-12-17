/// <reference types="vite/client" />

import { UppyService } from '@ownclouders/web-pkg'
import { Route, Router } from 'vue-router'

// This file must have at least one export or import on top-level
export {}

declare module 'vue' {
  interface ComponentCustomProperties {
    $uppyService: UppyService

    $router: Router
    $route: Route
  }

  interface GlobalComponents {
    // https://github.com/LinusBorg/portal-vue/issues/380
    Portal: (typeof import('portal-vue'))['Portal']
    PortalTarget: (typeof import('portal-vue'))['PortalTarget']
  }
}
