import { join, resolve } from 'path'
import { defineConfig, searchForWorkspaceRoot } from 'vite'
import dts from 'vite-plugin-dts'
import { nodePolyfills } from 'vite-plugin-node-polyfills'

const projectRootDir = searchForWorkspaceRoot(process.cwd())

export default defineConfig({
  resolve: {
    alias: {
      crypto: join(projectRootDir, 'polyfills/crypto.js')
    }
  },
  build: {
    lib: {
      entry: {
        'web-client': resolve(import.meta.dirname, 'src/index.ts'),
        'web-client/graph': resolve(import.meta.dirname, 'src/graph/index.ts'),
        'web-client/graph/generated': resolve(import.meta.dirname, 'src/graph/generated/index.ts'),
        'web-client/ocs': resolve(import.meta.dirname, 'src/ocs/index.ts'),
        'web-client/sse': resolve(import.meta.dirname, 'src/sse/index.ts'),
        'web-client/webdav': resolve(import.meta.dirname, 'src/webdav/index.ts')
      }
    }
  },
  plugins: [
    nodePolyfills({
      exclude: ['crypto']
    }),
    dts({
      include: ['src'],
      outDir: 'dist/types',
      insertTypesEntry: true
    })
  ]
})
