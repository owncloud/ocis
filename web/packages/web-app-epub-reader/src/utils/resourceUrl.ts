import type Archive from 'epubjs/types/archive'

const SVG_TYPE = 'image/svg+xml'
const DOWNLOAD_ONLY_TYPE = 'application/octet-stream'

const PASSIVE_TYPE_PREFIXES = ['image/', 'audio/', 'video/', 'font/']
const PASSIVE_TYPES = new Set([
  'text/css',
  'application/font-sfnt',
  'application/font-woff',
  'application/vnd.ms-opentype',
  'application/x-font-otf',
  'application/x-font-ttf',
  'application/x-font-woff'
])

/**
 * Returns the media type a book resource may be exposed with.
 *
 * Resource urls created by the reader belong to the web origin. Only types that browsers
 * never render as a document are kept. SVG is kept as well but must only be exposed as a
 * data url (see createResourceUrl). Everything else becomes a download-only type.
 */
export function safeResourceMediaType(type: string): string {
  const mediaType = type.split(';')[0].trim().toLowerCase()
  if (!/^[a-z0-9.+-]+\/[a-z0-9.+-]+$/.test(mediaType)) {
    return DOWNLOAD_ONLY_TYPE
  }
  if (mediaType === SVG_TYPE || PASSIVE_TYPES.has(mediaType)) {
    return mediaType
  }
  if (mediaType.endsWith('+xml')) {
    return DOWNLOAD_ONLY_TYPE
  }
  if (PASSIVE_TYPE_PREFIXES.some((prefix) => mediaType.startsWith(prefix))) {
    return mediaType
  }
  return DOWNLOAD_ONLY_TYPE
}

function toDataUrl(blob: Blob, type: string): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(new Blob([blob], { type }))
  })
}

/**
 * Creates a url for a resource taken from a book.
 *
 * SVG gets a data url, which has an opaque origin when opened as a document. All other
 * types get a blob url with a type from safeResourceMediaType.
 */
export function createResourceUrl(blob: Blob): Promise<string> {
  const type = safeResourceMediaType(blob.type)
  if (type === SVG_TYPE) {
    return toDataUrl(blob, type)
  }
  return Promise.resolve(
    URL.createObjectURL(blob.type === type ? blob : new Blob([blob], { type }))
  )
}

type ArchiveInternals = Archive & { urlCache: Record<string, string> }

/**
 * Makes an epub.js archive create all resource urls through createResourceUrl.
 *
 * epub.js creates the urls for book resources (images, fonts, styles, media, the cover)
 * in Archive.createUrl, with a type derived from the file name inside the book. Must be
 * called right after ePub(), before the book is unpacked.
 */
export function restrictArchiveUrls(archive: Archive): void {
  if (!archive) {
    throw new Error('EPUB archive is missing')
  }
  const internals = archive as ArchiveInternals
  // epub.js passes options.base64, which is ignored on purpose: the media type alone decides
  // between a data url and a blob url. Archived books never request base64 urls anyway.
  internals.createUrl = async (url: string) => {
    if (url in internals.urlCache) {
      return internals.urlCache[url]
    }
    const blob = internals.getBlob(url)
    if (!blob) {
      throw new Error(`File not found in the epub: ${url}`)
    }
    const resourceUrl = await createResourceUrl(await blob)
    internals.urlCache[url] = resourceUrl
    return resourceUrl
  }
}
