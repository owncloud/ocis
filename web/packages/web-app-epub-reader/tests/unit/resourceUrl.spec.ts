import * as zip from '@zip.js/zip.js'
import ePub from 'epubjs'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  createResourceUrl,
  restrictArchiveUrls,
  safeResourceMediaType
} from '../../src/utils/resourceUrl'

const createdBlobs = new Map<string, Blob>()

beforeEach(() => {
  let counter = 0
  vi.spyOn(URL, 'createObjectURL').mockImplementation((object) => {
    const url = `blob:test/${++counter}`
    createdBlobs.set(url, object as Blob)
    return url
  })
})

afterEach(() => {
  createdBlobs.clear()
  vi.restoreAllMocks()
})

// The reader opens books from a Blob (see App.vue), which the epub.js types don't declare
async function openBook() {
  return ePub((await buildBook()) as unknown as ArrayBuffer)
}

async function buildBook(): Promise<Blob> {
  zip.configure({ useWebWorkers: false })
  const writer = new zip.ZipWriter(new zip.BlobWriter('application/epub+zip'))
  await writer.add('mimetype', new zip.TextReader('application/epub+zip'), { level: 0 })
  await writer.add(
    'META-INF/container.xml',
    new zip.TextReader(
      '<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>'
    )
  )
  await writer.add(
    'OEBPS/content.opf',
    new zip.TextReader(
      `<?xml version="1.0"?>
      <package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
        <metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">test</dc:identifier><dc:title>Test</dc:title></metadata>
        <manifest>
          <item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/>
          <item id="figure" href="figure.svg" media-type="image/svg+xml"/>
          <item id="page" href="page.html" media-type="image/png"/>
          <item id="photo" href="photo.png" media-type="image/png"/>
          <item id="font" href="font.woff" media-type="font/woff"/>
        </manifest>
        <spine><itemref idref="chapter"/></spine>
      </package>`
    )
  )
  await writer.add(
    'OEBPS/chapter.xhtml',
    new zip.TextReader(
      '<html xmlns="http://www.w3.org/1999/xhtml"><body><p><a href="figure.svg">Figure</a></p></body></html>'
    )
  )
  await writer.add(
    'OEBPS/figure.svg',
    new zip.TextReader('<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>')
  )
  await writer.add('OEBPS/page.html', new zip.TextReader('<p>page</p>'))
  await writer.add('OEBPS/photo.png', new zip.TextReader('png'))
  await writer.add('OEBPS/font.woff', new zip.TextReader('font'))
  return writer.close()
}

describe('safeResourceMediaType', () => {
  it.each([
    ['image/png', 'image/png'],
    ['image/jpeg', 'image/jpeg'],
    ['IMAGE/GIF', 'image/gif'],
    ['text/css', 'text/css'],
    ['font/woff2', 'font/woff2'],
    ['application/vnd.ms-opentype', 'application/vnd.ms-opentype'],
    ['audio/mpeg', 'audio/mpeg'],
    ['video/mp4', 'video/mp4'],
    ['image/svg+xml', 'image/svg+xml'],
    ['image/svg+xml; charset=utf-8', 'image/svg+xml']
  ])('keeps %s', (input, expected) => {
    expect(safeResourceMediaType(input)).toBe(expected)
  })

  it.each([
    'text/html',
    'application/xhtml+xml',
    'application/xml',
    'text/xml',
    'text/javascript',
    'application/pdf',
    'text/plain',
    'image/png, text/html',
    'image/foo+xml',
    'video/foo+xml',
    ''
  ])('replaces %s with a download-only type', (input) => {
    expect(safeResourceMediaType(input)).toBe('application/octet-stream')
  })
})

describe('createResourceUrl', () => {
  it('creates a blob url for passive types', async () => {
    const url = await createResourceUrl(new Blob(['png'], { type: 'image/png' }))
    expect(url).toMatch(/^blob:/)
    expect(createdBlobs.get(url).type).toBe('image/png')
  })

  it('creates a data url for svg', async () => {
    const url = await createResourceUrl(new Blob(['<svg/>'], { type: 'image/svg+xml' }))
    expect(url).toBe(`data:image/svg+xml;base64,${btoa('<svg/>')}`)
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })

  it('never creates a blob url with a document type', async () => {
    const url = await createResourceUrl(new Blob(['<p/>'], { type: 'text/html' }))
    expect(createdBlobs.get(url).type).toBe('application/octet-stream')
  })
})

describe('restrictArchiveUrls', () => {
  it('only hands out non-document urls for book resources', async () => {
    const book = await openBook()
    restrictArchiveUrls(book.archive)
    await book.opened

    const resources = book.resources as typeof book.resources & { urls: string[] }
    const urls = await resources.replacements()
    const byHref = Object.fromEntries(resources.urls.map((href, i) => [href, urls[i]]))

    expect(byHref['figure.svg']).toMatch(/^data:image\/svg\+xml;base64,/)
    expect(createdBlobs.get(byHref['page.html']).type).toBe('application/octet-stream')
    expect(createdBlobs.get(byHref['photo.png']).type).toBe('image/png')
    expect(createdBlobs.get(byHref['font.woff']).type).toBe('application/x-font-woff')
    for (const blob of createdBlobs.values()) {
      expect(['image/svg+xml', 'text/html', 'application/xhtml+xml']).not.toContain(blob.type)
    }
  })

  it('rejects resources that are missing from the book', async () => {
    const book = await openBook()
    restrictArchiveUrls(book.archive)
    await book.opened

    await expect(book.archive.createUrl('/OEBPS/missing.png', { base64: false })).rejects.toThrow(
      'missing.png'
    )
  })
})
