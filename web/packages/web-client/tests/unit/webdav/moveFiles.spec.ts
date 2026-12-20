import { mock } from 'vitest-mock-extended'
import { SpaceResource, WebDavResponseResource } from '../../../src/helpers'
import { DAV } from '../../../src/webdav/client'
import { MoveFilesFactory } from '../../../src/webdav/moveFiles'
import { WebDavOptions } from '../../../src/webdav/types'

describe('Renaming an open document', () => {
  const space = mock<SpaceResource>({ webDavPath: '/spaces/personal' })
  const file = { path: '/draft.docx', fileId: 'original' }
  const target = { path: '/final.docx' }

  function setup(owner?: string, fileid = file.fileId) {
    const dav = mock<DAV>()
    dav.propfind.mockResolvedValue([
      mock<WebDavResponseResource>({
        props: {
          fileid,
          lockdiscovery: owner
            ? { activelock: { owner, locktoken: { href: 'foreign-lock' } } }
            : undefined
        }
      })
    ])
    const client = MoveFilesFactory(dav, mock<WebDavOptions>())
    return {
      dav,
      rename: (session?: string) =>
        client.moveFiles(space, file, space, target, {
          openEditor: { provider: 'OnlyOffice', session }
        }),
      client
    }
  }

  it('does not borrow a lock from another session of the same provider', async () => {
    const { dav, rename } = setup('OnlyOffice')
    await expect(rename()).rejects.toMatchObject({ statusCode: 423 })
    expect(dav.move).not.toHaveBeenCalled()
  })

  it('only submits the credential supplied at open, never a discovered token', async () => {
    const { dav, rename } = setup('OnlyOffice')
    await rename('own-session')
    expect(dav.move).toHaveBeenCalledWith(
      '/spaces/personal/draft.docx',
      '/spaces/personal/final.docx',
      expect.objectContaining({
        overwrite: false,
        headers: { 'Lock-Token': '<urn:ocis:edit:own-session>' }
      })
    )
  })

  it.each(['Collabora', 'another user via OnlyOffice'])(
    'leaves a lock owned by %s alone',
    async (owner) => {
      const { dav, rename } = setup(owner)
      await expect(rename('own-session')).rejects.toMatchObject({ statusCode: 423 })
      expect(dav.move).not.toHaveBeenCalled()
    }
  )

  it('does not rename a replacement at the old path', async () => {
    const { dav, rename } = setup('OnlyOffice', 'replacement')
    await expect(rename('own-session')).rejects.toMatchObject({ statusCode: 412 })
    expect(dav.move).not.toHaveBeenCalled()
  })

  it('refuses to rename a replacement Markdown file at the old path', async () => {
    const { dav, client } = setup(undefined, 'replacement')
    await expect(
      client.moveFiles(
        space,
        { path: '/draft.md', fileId: 'original' },
        space,
        { path: '/final.md' },
        { openEditor: {} }
      )
    ).rejects.toMatchObject({ statusCode: 412 })
    expect(dav.move).not.toHaveBeenCalled()
  })

  it('never sends the editor lock for an ordinary move', async () => {
    const { dav, client } = setup('OnlyOffice')
    await client.moveFiles(space, file, space, target)
    expect(dav.propfind).not.toHaveBeenCalled()
    expect(dav.move.mock.calls[0][2]?.headers).toBeUndefined()
  })
})
