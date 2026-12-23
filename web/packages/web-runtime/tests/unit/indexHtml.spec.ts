import { readFileSync } from 'fs'
import { resolve } from 'path'

const webRoot = resolve(__dirname, '../../../../')

const shippedHtmlFiles = ['index.html', 'oidc-callback.html', 'oidc-silent-redirect.html']

const parseShippedHtml = (fileName: string) => {
  // Strip only the `href` off `<link>` tags before parsing, so the DOM parser has nothing left
  // to fetch over the network, while the rest of the tag (and any other attribute, such as a
  // stray `style`) stays in place for the checks below to see.
  const html = readFileSync(resolve(webRoot, fileName), 'utf-8').replace(
    /(<link\b[^>]*?)\s+href=["'][^"']*["']/gi,
    '$1'
  )
  return new DOMParser().parseFromString(html, 'text/html')
}

describe('shipped HTML files', () => {
  it.each(shippedHtmlFiles)('contains no inline script in %s', (fileName) => {
    const document = parseShippedHtml(fileName)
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

  it.each(shippedHtmlFiles)('contains no inline style in %s', (fileName) => {
    const document = parseShippedHtml(fileName)

    expect(document.querySelectorAll('style').length).toBe(0)

    const elementsWithStyleAttribute = Array.from(document.querySelectorAll('[style]'))
    expect(elementsWithStyleAttribute.length).toBe(0)
  })
})

describe('index.html', () => {
  it('links css/splash.css as a same-origin, relative stylesheet', () => {
    // Read the raw file instead of going through the DOM parser, because the parser would
    // attempt to load the `<link>`'s href over the network, and `parseShippedHtml` strips it.
    const html = readFileSync(resolve(webRoot, 'index.html'), 'utf-8')
    const linkTagMatch = html.match(/<link[^>]*href=["']([^"']*splash\.css[^"']*)["'][^>]*>/)

    expect(linkTagMatch).not.toBeNull()

    const [linkTag, href] = linkTagMatch as RegExpMatchArray
    expect(linkTag).toMatch(/rel=["']stylesheet["']/)
    expect(href).toMatch(/^css\/splash\.css(\?|$)/)
  })
})
