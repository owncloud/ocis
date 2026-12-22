import type { Resource } from '@ownclouders/web-client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  metadataFromCachedRecord,
  resourceCacheId,
  resourceFingerprint
} from '../../src/utils/cache'

function resource(overrides: Partial<Resource> = {}): Resource {
  return {
    id: 'resource-id',
    name: 'book.epub',
    path: '/Books/book.epub',
    type: 'file',
    ...overrides
  } as Resource
}

describe('EPUB metadata cache keys', () => {
  it('prefers the stable file id', () => {
    expect(resourceCacheId(resource({ fileId: 'file-id' }))).toBe('file-id')
  })

  it('changes the fingerprint when file metadata changes', () => {
    const original = resourceFingerprint(resource({ etag: 'one', size: 100 }))
    const changed = resourceFingerprint(resource({ etag: 'two', size: 100 }))

    expect(changed).not.toBe(original)
  })
})

describe('EPUB metadata cache records', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  const metadata = {
    title: 'Title',
    authors: [],
    description: '',
    language: '',
    publisher: '',
    published: '',
    subjects: [],
    spineItemCount: 1
  }

  it('uses a data url for a cached svg cover', async () => {
    const createObjectURL = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:cover')
    const coverBlob = new Blob(['<svg/>'], { type: 'image/svg+xml' })

    const result = await metadataFromCachedRecord({ id: '1', fingerprint: '', metadata, coverBlob })

    expect(result.coverUrl).toBe(`data:image/svg+xml;base64,${btoa('<svg/>')}`)
    expect(createObjectURL).not.toHaveBeenCalled()
  })

  it('does not keep a document type of a cached cover', async () => {
    const createObjectURL = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:cover')
    const coverBlob = new Blob(['<p/>'], { type: 'text/html' })

    await metadataFromCachedRecord({ id: '1', fingerprint: '', metadata, coverBlob })

    expect((createObjectURL.mock.calls[0][0] as Blob).type).toBe('application/octet-stream')
  })

  it('has no cover url without a cached cover', async () => {
    const result = await metadataFromCachedRecord({ id: '1', fingerprint: '', metadata })

    expect(result.coverUrl).toBeUndefined()
  })
})
