import { readdirSync, readFileSync } from 'fs'
import { resolve } from 'path'

// `OcIcon` renders these files with `vue-inline-svg`, which puts the SVG markup into the page.
// A Content-Security-Policy without `'unsafe-inline'` in `style-src` then blocks any `style`
// attribute or `<style>` element inside them, so the icons must use presentation attributes
// (for example `fill="…"` or `stroke-width="…"`) instead.
const iconsDir = resolve(__dirname, 'icons')
const iconFiles = readdirSync(iconsDir).filter((file) => file.endsWith('.svg'))

describe('design-system icons', () => {
  it('finds the icon files', () => {
    expect(iconFiles.length).toBeGreaterThan(0)
  })

  it('contain no inline styles', () => {
    const withInlineStyles = iconFiles.filter((file) => {
      const svg = readFileSync(resolve(iconsDir, file), 'utf-8')
      return /\sstyle\s*=/i.test(svg) || /<style[\s>]/i.test(svg)
    })

    expect(withInlineStyles).toEqual([])
  })
})
