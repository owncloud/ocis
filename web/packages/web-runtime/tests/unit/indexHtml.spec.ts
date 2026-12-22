import { readFileSync } from 'fs'
import { resolve } from 'path'

const webRoot = resolve(__dirname, '../../../../')

const shippedHtmlFiles = ['index.html', 'oidc-callback.html', 'oidc-silent-redirect.html']

describe('shipped HTML files', () => {
  it.each(shippedHtmlFiles)('contains no inline script in %s', (fileName) => {
    // Strip resource-fetching tags unrelated to this assertion (e.g. stylesheet links) before
    // parsing, so the DOM parser doesn't attempt to load them over the network.
    const html = readFileSync(resolve(webRoot, fileName), 'utf-8').replace(/<link[^>]*>/g, '')
    const document = new DOMParser().parseFromString(html, 'text/html')
    const scripts = Array.from(document.querySelectorAll('script'))

    expect(scripts.length).toBeGreaterThan(0)

    for (const script of scripts) {
      const src = script.getAttribute('src')
      const type = script.getAttribute('type')

      // `application/json` script blocks are non-executable data (e.g. the built-in apps map
      // injected at build time, see OCISDEV-561), not script content, so they're exempt from
      // the src/inline checks below.
      if (type === 'application/json') {
        continue
      }

      expect(src).toBeTruthy()
      // Reject both protocol-relative (`//...`) and scheme-qualified (`http(s)://...`) external
      // sources; only a same-origin, bundled `src` is allowed.
      expect(src).not.toMatch(/^(https?:)?\/\//)
      expect(script.textContent?.trim()).toBe('')
    }
  })
})
