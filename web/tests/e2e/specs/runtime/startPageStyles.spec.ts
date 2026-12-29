import { expect, request, test } from '@playwright/test'
import { config } from '../../config.js'

test('start page has no inline styles and links splash.css', async () => {
  const api = await request.newContext({ baseURL: config.baseUrl, ignoreHTTPSErrors: true })

  try {
    const response = await api.get('/')
    expect(response.status()).toBe(200)

    const html = await response.text()
    expect(html).not.toMatch(/<style\b/i)
    expect(html).not.toMatch(/\sstyle=/i)

    const link = html.match(/href="(css\/splash\.css[^"]*)"/)
    expect(link).not.toBeNull()

    const css = await api.get(link![1])
    expect(css.status()).toBe(200)
    expect(css.headers()['content-type']).toContain('text/css')
    expect(await css.text()).toContain('.splash-banner')
  } finally {
    await api.dispose()
  }
})
