import Uppy, { State, UnknownPlugin } from '@uppy/core'
import { HandleUpload } from '../../src/HandleUpload'
import { mock, mockDeep } from 'vitest-mock-extended'
import { Resource, SpaceResource } from '@ownclouders/web-client'
import { RouteLocationNormalizedLoaded } from 'vue-router'
import { computed, ref, unref } from 'vue'
import {
  ClientService,
  UppyService,
  locationSpacesGeneric,
  useUserStore,
  useMessages,
  useSpacesStore,
  useResourcesStore,
  OcUppyFile,
  OcUppyMeta,
  OcUppyBody
} from '@ownclouders/web-pkg'
import { Language } from 'vue3-gettext'
import { UploadResourceConflict } from '../../src/helpers/resource/actions'
import { createTestingPinia } from '@ownclouders/web-test-helpers'

vi.mock('../../src/helpers/resource/actions')

type UppyPlugin = UnknownPlugin<OcUppyMeta, OcUppyBody, Record<string, unknown>>

describe('HandleUpload', () => {
  it('installs the handleUpload callback when files are being added', () => {
    const { instance, mocks } = getWrapper()
    instance.install()
    expect(mocks.uppy.on).toHaveBeenCalledWith('files-added', instance.handleUpload)
  })
  it('uninstalls the handleUpload callback when files are being added', () => {
    const { instance, mocks } = getWrapper()
    instance.uninstall()
    expect(mocks.uppy.off).toHaveBeenCalledWith('files-added', instance.handleUpload)
  })
  it('removes files from the uppy upload queue', () => {
    const { instance, mocks } = getWrapper()
    const filesToRemove = [mock<OcUppyFile>({ id: 'a' }), mock<OcUppyFile>({ id: 'b' })]
    instance.removeFilesFromUpload(filesToRemove)
    expect(mocks.uppy.removeFiles).toHaveBeenCalledTimes(1)
    expect(mocks.uppy.removeFiles).toHaveBeenCalledWith(['a', 'b'])
    expect(mocks.uppy.removeFile).not.toHaveBeenCalled()
  })
  it('does not touch the uppy state when there are no files to remove', () => {
    const { instance, mocks } = getWrapper()
    instance.removeFilesFromUpload([])
    expect(mocks.uppy.removeFiles).not.toHaveBeenCalled()
  })
  it('correctly prepares all files that need to be uploaded', () => {
    const { instance, mocks } = getWrapper()
    mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
    const fileToUpload = mock<OcUppyFile>({ name: 'name' })
    const uploadFolder = mock<Resource>({ id: '1', path: '/' })
    const processedFiles = instance.prepareFiles([fileToUpload], uploadFolder)

    const route = unref(mocks.opts.route)

    expect(processedFiles[0].tus.endpoint).toEqual('/')
    expect(processedFiles[0].meta.name).toEqual(fileToUpload.name)
    expect(processedFiles[0].meta.spaceId).toEqual(unref(mocks.opts.space).id)
    expect(processedFiles[0].meta.spaceName).toEqual(unref(mocks.opts.space).name)
    expect(processedFiles[0].meta.driveAlias).toEqual(unref(mocks.opts.space).driveAlias)
    expect(processedFiles[0].meta.driveType).toEqual(unref(mocks.opts.space).driveType)
    expect(processedFiles[0].meta.currentFolder).toEqual(uploadFolder.path)
    expect(processedFiles[0].meta.currentFolderId).toEqual(uploadFolder.id)
    expect(processedFiles[0].meta.tusEndpoint).toEqual(uploadFolder.path)
    expect(processedFiles[0].meta.relativeFolder).toEqual('')
    expect(processedFiles[0].meta.routeName).toEqual(route.name)
    expect(processedFiles[0].meta.routeDriveAliasAndItem).toEqual(route.params.driveAliasAndItem)
    expect(processedFiles[0].meta.routeShareId).toEqual(route.query.shareId)
  })
  describe('mtime', () => {
    it('omits the mtime key when the file data is a plain Blob without lastModified', () => {
      const { instance, mocks } = getWrapper()
      mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
      const fileToUpload = mock<OcUppyFile>({ name: 'name', data: new Blob() })
      const uploadFolder = mock<Resource>({ id: '1', path: '/' })

      const processedFiles = instance.prepareFiles([fileToUpload], uploadFolder)

      expect('mtime' in processedFiles[0].meta).toBe(false)
    })
    it('omits the mtime key when the file is a File with lastModified 0', () => {
      const { instance, mocks } = getWrapper()
      mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
      const fileToUpload = mock<OcUppyFile>({
        name: 'name',
        data: { lastModified: 0 } as File
      })
      const uploadFolder = mock<Resource>({ id: '1', path: '/' })

      const processedFiles = instance.prepareFiles([fileToUpload], uploadFolder)

      expect('mtime' in processedFiles[0].meta).toBe(false)
    })
    it('derives mtime in seconds from a File with a valid lastModified', () => {
      const { instance, mocks } = getWrapper()
      mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
      const lastModified = 1700000000000
      const fileToUpload = mock<OcUppyFile>({
        name: 'name',
        data: { lastModified } as File
      })
      const uploadFolder = mock<Resource>({ id: '1', path: '/' })

      const processedFiles = instance.prepareFiles([fileToUpload], uploadFolder)

      expect(processedFiles[0].meta.mtime).toEqual(lastModified / 1000)
    })
    it('deletes a pre-existing mtime key from file.meta when there is no valid lastModified', () => {
      const { instance, mocks } = getWrapper()
      mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
      const fileToUpload = mock<OcUppyFile>({
        name: 'name',
        data: new Blob(),
        meta: { relativePath: undefined, mtime: NaN }
      })
      const uploadFolder = mock<Resource>({ id: '1', path: '/' })

      const processedFiles = instance.prepareFiles([fileToUpload], uploadFolder)

      expect('mtime' in processedFiles[0].meta).toBe(false)
    })
  })
  describe('method createDirectoryTree', () => {
    it('creates a directory for a single file with a relative folder given', async () => {
      const { instance, mocks } = getWrapper()
      mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
      const relativeFolder = '/relativeFolder'
      const fileToUpload = mock<OcUppyFile>({ name: 'name', meta: { relativeFolder } })
      const createdFolder = mock<Resource>()
      mocks.opts.clientService.webdav.createFolder.mockResolvedValue(createdFolder)

      const uploadFolder = mock<Resource>({ id: '1', path: '/' })
      const result = await instance.createDirectoryTree([fileToUpload], uploadFolder)

      expect(mocks.opts.uppyService.publish).toHaveBeenCalledWith('addedForUpload', [
        expect.objectContaining({
          name: relativeFolder.split('/')[1],
          isFolder: true,
          type: 'folder',
          meta: expect.objectContaining({
            isFolder: true
          })
        })
      ])
      expect(mocks.opts.uppyService.publish).toHaveBeenCalledWith(
        'uploadSuccess',
        expect.objectContaining({
          name: relativeFolder.split('/')[1],
          isFolder: true,
          type: 'folder',
          meta: expect.objectContaining({
            isFolder: true,
            spaceId: unref(mocks.opts.space).id,
            spaceName: unref(mocks.opts.space).name,
            driveAlias: unref(mocks.opts.space).driveAlias,
            driveType: unref(mocks.opts.space).driveType,
            currentFolder: uploadFolder.path,
            currentFolderId: uploadFolder.id,
            relativeFolder: '',
            routeName: fileToUpload.meta.routeName,
            routeDriveAliasAndItem: fileToUpload.meta.routeDriveAliasAndItem,
            routeShareId: fileToUpload.meta.routeShareId,
            fileId: createdFolder.fileId
          })
        })
      )
      expect(mocks.opts.clientService.webdav.createFolder).toHaveBeenCalledTimes(1)
      expect(mocks.opts.clientService.webdav.createFolder).toHaveBeenCalledWith(
        unref(mocks.opts.space),
        {
          path: relativeFolder,
          fetchFolder: true
        }
      )
      expect(result.length).toBe(1)
    })
    it('filters out files whose folders could not be created', async () => {
      vi.spyOn(console, 'error').mockImplementation(() => undefined)

      const { instance, mocks } = getWrapper()
      mocks.uppy.getPlugin.mockReturnValue(mock<UppyPlugin>())
      const relativeFolder = '/relativeFolder'
      const fileToUpload = mock<OcUppyFile>({ name: 'name', meta: { relativeFolder } })
      mocks.opts.clientService.webdav.createFolder.mockRejectedValue({})

      const result = await instance.createDirectoryTree([fileToUpload], mock<Resource>())

      expect(mocks.opts.uppyService.publish).toHaveBeenCalledWith('uploadError', expect.anything())
      expect(mocks.uppy.removeFile).toHaveBeenCalled()
      expect(result.length).toBe(0)
    })
  })
  describe('method handleUpload', () => {
    it('prepares files and eventually triggers the upload in uppy', async () => {
      const { instance, mocks } = getWrapper()
      const prepareFilesSpy = vi.spyOn(instance, 'prepareFiles')
      await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
      expect(prepareFilesSpy).toHaveBeenCalledTimes(1)
      expect(mocks.opts.uppyService.publish).toHaveBeenCalledWith(
        'addedForUpload',
        expect.anything()
      )
      expect(mocks.opts.uppyService.uploadFiles).toHaveBeenCalledTimes(1)
    })
    describe('quota check', () => {
      it('checks quota if check enabled', async () => {
        const { instance } = getWrapper()
        const checkQuotaExceededSpy = vi.spyOn(instance, 'checkQuotaExceeded')
        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(checkQuotaExceededSpy).toHaveBeenCalled()
      })
      it('does not check quota if check disabled', async () => {
        const { instance } = getWrapper({ quotaCheckEnabled: false })
        const checkQuotaExceededSpy = vi.spyOn(instance, 'checkQuotaExceeded')
        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(checkQuotaExceededSpy).not.toHaveBeenCalled()
      })
      it.each([
        { size: 100, remaining: 90, driveType: 'project', quotaExceeded: true },
        { size: 10, remaining: 90, driveType: 'project', quotaExceeded: false },
        { size: 100, remaining: 90, driveType: 'personal', quotaExceeded: true },
        { size: 10, remaining: 90, driveType: 'personal', quotaExceeded: false }
      ])(
        'returns a correct result after quota has been checked for own personal and project spaces',
        async ({ size, remaining, driveType, quotaExceeded }) => {
          const space = mock<SpaceResource>({
            driveType,
            id: '1',
            spaceQuota: { remaining },
            isOwner: () => true
          })
          const { instance } = getWrapper({ spaces: [space] })
          const result = await instance.checkQuotaExceeded([
            mock<OcUppyFile>({
              name: 'name',
              meta: { spaceId: '1', routeName: locationSpacesGeneric.name as string },
              data: { size } as Blob
            })
          ])
          expect(result).toBe(quotaExceeded)
        }
      )
      it('tells the user what is left, what the upload needs and what to do about it', async () => {
        const { instance, mocks } = getWrapper({
          spaces: [
            quotaSpace({
              driveType: 'project',
              name: 'Group Space',
              remaining: 1000000,
              total: 5000000
            })
          ],
          language: translatingLanguage()
        })
        const showErrorMessageSpy = vi.spyOn(mocks.opts.messageStore, 'showErrorMessage')

        await instance.checkQuotaExceeded([uppyFileOfSize(3000000)])

        expect(showErrorMessageSpy).toHaveBeenCalledWith({
          title: 'Not enough space',
          desc:
            'The upload needs 3 MB, but "Group Space" has only 1 MB left of its 5 MB limit. ' +
            'Delete existing files or upload a smaller file.'
        })
      })
      it('refers to a personal space as "Personal" rather than by its name', async () => {
        const { instance, mocks } = getWrapper({
          spaces: [
            quotaSpace({ driveType: 'personal', name: 'Admin', remaining: 1000000, total: 5000000 })
          ],
          language: translatingLanguage()
        })
        const showErrorMessageSpy = vi.spyOn(mocks.opts.messageStore, 'showErrorMessage')

        await instance.checkQuotaExceeded([uppyFileOfSize(3000000)])

        expect(showErrorMessageSpy).toHaveBeenCalledWith({
          title: 'Not enough space',
          desc:
            'The upload needs 3 MB, but "Personal" has only 1 MB left of its 5 MB limit. ' +
            'Delete existing files or upload a smaller file.'
        })
      })
      it('adds up the sizes of all files going to the same space', async () => {
        const { instance, mocks } = getWrapper({
          spaces: [
            quotaSpace({
              driveType: 'project',
              name: 'Group Space',
              remaining: 1000000,
              total: 5000000
            })
          ],
          language: translatingLanguage()
        })
        const showErrorMessageSpy = vi.spyOn(mocks.opts.messageStore, 'showErrorMessage')

        // the last file on its own would fit, only the sum does not
        const result = await instance.checkQuotaExceeded([
          uppyFileOfSize(5000000),
          uppyFileOfSize(500000)
        ])

        expect(result).toBe(true)
        expect(showErrorMessageSpy).toHaveBeenCalledWith(
          expect.objectContaining({ desc: expect.stringContaining('needs 5.5 MB') })
        )
      })
      it('refuses the upload when the space is exactly full', async () => {
        const { instance } = getWrapper({
          spaces: [quotaSpace({ driveType: 'project', remaining: 0, total: 5000000 })]
        })

        const result = await instance.checkQuotaExceeded([uppyFileOfSize(1000)])

        expect(result).toBe(true)
      })
      it('does not check quota for share spaces', async () => {
        const size = 100
        const remaining = 90
        const space = mock<SpaceResource>({
          driveType: 'share',
          id: '1',
          spaceQuota: { remaining }
        })
        const { instance } = getWrapper({ spaces: [space] })
        const result = await instance.checkQuotaExceeded([
          mock<OcUppyFile>({
            name: 'name',
            meta: { spaceId: '1', routeName: locationSpacesGeneric.name as string },
            data: { size } as Blob
          })
        ])
        expect(result).toBeFalsy()
      })
      it("does not check quota for other's personal spaces", async () => {
        const size = 100
        const remaining = 90
        const space = mock<SpaceResource>({
          driveType: 'personal',
          id: '1',
          spaceQuota: { remaining },
          isOwner: () => false
        })
        const { instance } = getWrapper({ spaces: [space] })
        const result = await instance.checkQuotaExceeded([
          mock<OcUppyFile>({
            name: 'name',
            meta: { spaceId: '1', routeName: locationSpacesGeneric.name as string },
            data: { size } as Blob
          })
        ])
        expect(result).toBeFalsy()
      })
    })
    describe('conflict handling check', () => {
      it('checks for conflicts if check enabled', async () => {
        const { instance, mocks } = getWrapper()
        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(mocks.resourceConflict.getConflicts).toHaveBeenCalled()
      })
      it('does not check for conflicts if check disabled', async () => {
        const { instance, mocks } = getWrapper({ conflictHandlingEnabled: false })
        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(mocks.resourceConflict.getConflicts).not.toHaveBeenCalled()
      })
      it('does not start upload if all files were skipped in conflict handling', async () => {
        const { instance, mocks } = getWrapper({ conflicts: [{}], conflictHandlerResult: [] })
        const removeFilesFromUploadSpy = vi.spyOn(instance, 'removeFilesFromUpload')

        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(mocks.opts.uppyService.uploadFiles).not.toHaveBeenCalled()
        expect(mocks.opts.uppyService.clearInputs).toHaveBeenCalled()
        expect(removeFilesFromUploadSpy).toHaveBeenCalled()
      })
      it('sets the result of the conflict handler as uppy file state', async () => {
        const conflictHandlerResult = [mock<OcUppyFile>({ id: '1' })]
        const { instance, mocks } = getWrapper({ conflicts: [{}], conflictHandlerResult })
        await instance.handleUpload([mock<OcUppyFile>(), mock<OcUppyFile>()])

        expect(mocks.uppy.setState).toHaveBeenCalledWith({
          files: { [conflictHandlerResult[0].id]: conflictHandlerResult[0] }
        })
      })
      it('removes only skipped files from uppy state on partial conflict skip', async () => {
        const skippedFile1 = mock<OcUppyFile>({
          id: 'skipped-1',
          name: 'a.txt',
          meta: { relativePath: undefined }
        })
        const skippedFile2 = mock<OcUppyFile>({
          id: 'skipped-2',
          name: 'b.txt',
          meta: { relativePath: undefined }
        })
        const keptFile = mock<OcUppyFile>({
          id: 'kept-1',
          name: 'c.txt',
          meta: { relativePath: undefined }
        })
        const { instance, mocks } = getWrapper({
          conflicts: [{}],
          conflictHandlerResult: [keptFile],
          directoryTreeCreateEnabled: false
        })

        let filesState: State<OcUppyMeta, OcUppyBody>['files'] = {}
        mocks.uppy.getState.mockImplementation(() =>
          mock<State<OcUppyMeta, OcUppyBody>>({ files: { ...filesState } })
        )
        mocks.uppy.setState.mockImplementation((patch) => {
          if (patch?.files) {
            filesState = { ...patch.files }
          }
        })
        mocks.uppy.removeFiles.mockImplementation((fileIds: string[]) => {
          for (const fileId of fileIds) {
            delete filesState[fileId]
          }
        })

        await instance.handleUpload([skippedFile1, skippedFile2, keptFile])

        expect(mocks.uppy.removeFiles).toHaveBeenCalledTimes(1)
        expect(mocks.uppy.removeFiles).toHaveBeenCalledWith(['skipped-1', 'skipped-2'])
        expect(Object.keys(filesState)).toEqual(['kept-1'])
        expect(mocks.opts.uppyService.publish).toHaveBeenCalledWith('addedForUpload', [keptFile])
        expect(mocks.opts.uppyService.uploadFiles).toHaveBeenCalledTimes(1)
      })
    })
    describe('create directory tree', () => {
      it('creates the directly tree if enabled', async () => {
        const { instance } = getWrapper()
        const createDirectoryTreeSpy = vi.spyOn(instance, 'createDirectoryTree')
        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(createDirectoryTreeSpy).toHaveBeenCalled()
      })
      it('does not create the directly tree if disabled', async () => {
        const { instance } = getWrapper({ directoryTreeCreateEnabled: false })
        const createDirectoryTreeSpy = vi.spyOn(instance, 'createDirectoryTree')
        await instance.handleUpload([mock<OcUppyFile>({ name: 'name' })])
        expect(createDirectoryTreeSpy).not.toHaveBeenCalled()
      })
    })
  })
})

const quotaSpace = ({ driveType = 'project', name = 'space', remaining = 0, total = 0 } = {}) =>
  mock<SpaceResource>({
    driveType,
    id: '1',
    name,
    spaceQuota: { remaining, total },
    isOwner: () => true
  })

const uppyFileOfSize = (size: number) =>
  mock<OcUppyFile>({
    name: 'name',
    meta: { spaceId: '1', routeName: locationSpacesGeneric.name as string },
    data: { size } as Blob
  })

/**
 * Unlike the auto mock, this one interpolates the message, so that assertions can be made
 * on what the user actually reads.
 */
const translatingLanguage = () =>
  mock<Language>({
    current: 'en',
    $gettext: (msgid: string, params: Record<string, unknown> = {}) =>
      Object.entries(params).reduce(
        (message, [key, value]) => message.replace(`%{${key}}`, String(value)),
        msgid
      )
  })

const getWrapper = ({
  conflictHandlingEnabled = true,
  directoryTreeCreateEnabled = true,
  quotaCheckEnabled = true,
  conflicts = [],
  conflictHandlerResult = [],
  spaces = [],
  language = mock<Language>({ current: 'en' })
} = {}) => {
  const resourceConflict = mock<UploadResourceConflict>()
  resourceConflict.getConflicts.mockReturnValue(conflicts)
  resourceConflict.displayOverwriteDialog.mockResolvedValue(conflictHandlerResult)
  vi.mocked(UploadResourceConflict).mockImplementation(function () {
    return resourceConflict
  })

  const route = mock<RouteLocationNormalizedLoaded>()
  route.params.driveAliasAndItem = '1'
  route.query.shareId = '1'

  const uppy = mockDeep<Uppy<OcUppyMeta, OcUppyBody>>()
  uppy.getState.mockReturnValue(mock<State<OcUppyMeta, OcUppyBody>>({ files: {} }))

  createTestingPinia({
    initialState: {
      spaces: { spaces },
      resources: { currentFolder: mock<Resource>({ path: '/' }), resources: [mock<Resource>()] }
    }
  })

  const opts = {
    clientService: mockDeep<ClientService>(),
    language,
    route: computed(() => route),
    userStore: useUserStore(),
    messageStore: useMessages(),
    spacesStore: useSpacesStore(),
    resourcesStore: useResourcesStore(),
    space: ref(mock<SpaceResource>()),
    uppyService: mock<UppyService>(),
    conflictHandlingEnabled,
    directoryTreeCreateEnabled,
    quotaCheckEnabled
  }

  const mocks = { uppy, opts, resourceConflict }
  const instance = new HandleUpload(uppy, opts)
  return { instance, mocks }
}
