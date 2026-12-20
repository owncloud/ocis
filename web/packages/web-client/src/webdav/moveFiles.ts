import { HttpError } from '../errors'
import { DavProperty } from './constants'
import { isPersonalSpaceResource, isProjectSpaceResource, SpaceResource } from '../helpers'
import { OpenEditor, WebDavOptions } from './types'
import { DAV, DAVRequestOptions } from './client'
import { getWebDavPath } from './utils'

export const MoveFilesFactory = (dav: DAV, options: WebDavOptions) => {
  return {
    async moveFiles(
      sourceSpace: SpaceResource,
      { path: sourcePath, fileId: sourceFileId }: { path?: string; fileId?: string },
      targetSpace: SpaceResource,
      {
        path: targetPath,
        parentFolderId,
        name
      }: { path?: string; parentFolderId?: string; name?: string },
      {
        overwrite,
        openEditor,
        ...opts
      }: { overwrite?: boolean; openEditor?: OpenEditor } & DAVRequestOptions = {}
    ) {
      let sourceWebDavPath = getWebDavPath(sourceSpace, {
        fileId: sourceFileId,
        path: sourcePath
      })

      const targetWebDavPath = getWebDavPath(targetSpace, {
        fileId: parentFolderId,
        path: targetPath,
        name
      })

      if (openEditor) {
        // A different file could now occupy the path shown in the editor.
        const [current] = await dav.propfind(sourceWebDavPath, {
          depth: 0,
          properties: [DavProperty.FileId, DavProperty.LockDiscovery],
          signal: opts.signal
        })
        if (!sourceFileId || current?.props[DavProperty.FileId] !== sourceFileId) {
          throw new HttpError('The open file has changed', null, 412)
        }

        // Address the original item even if the path changes again after PROPFIND.
        if (isPersonalSpaceResource(sourceSpace) || isProjectSpaceResource(sourceSpace)) {
          sourceWebDavPath = getWebDavPath(sourceSpace, { fileId: sourceFileId })
        }

        const lock = current.props[DavProperty.LockDiscovery]?.[DavProperty.ActiveLock] as {
          owner?: string
        }
        if (lock) {
          const { provider, session } = openEditor
          if (!provider || lock.owner !== provider || !session) {
            throw new HttpError('The file is locked', null, 423)
          }
          // The server verifies the opening session against the active lock.
          // Never forward the lock token advertised by lockdiscovery.
          opts.headers = { ...opts.headers, 'Lock-Token': `<urn:ocis:edit:${session}>` }
        }
      }

      return dav.move(sourceWebDavPath, targetWebDavPath, {
        overwrite: overwrite || false,
        ...opts
      })
    }
  }
}
