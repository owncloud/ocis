// Side-effect module: sets up the `Buffer` global.
//
// External apps loaded via requirejs may read `window.Buffer` directly, so the global
// assignment is kept even though bundled runtime code gets `Buffer` through the module
// graph already.
import { Buffer } from 'buffer'

declare global {
  interface Window {
    Buffer: typeof Buffer
  }
}

window.Buffer = Buffer
