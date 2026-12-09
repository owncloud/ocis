import UploadBar from '../../../src/components/UploadBar.vue'
import { defaultPlugins, shallowMount, defaultComponentMocks } from '@ownclouders/web-test-helpers'
import { ResourceListItem, OcUppyFile, UppyService } from '@ownclouders/web-pkg'
import { nextTick } from 'vue'
import { HttpError } from '@ownclouders/web-client'
import { mockDeep } from 'vitest-mock-extended'

const selectors = {
  overlay: '#upload-bar',
  title: '.upload-bar-title p',
  progress: '.upload-bar-progress',
  success: '.upload-bar-success',
  error: '.upload-bar-danger',
  message: '.upload-bar-message',
  info: {
    items: '.upload-bar-items',
    item: '.upload-bar-items li'
  }
}

describe('UploadBar component', () => {
  it('should render the component in a hidden state per default', () => {
    const { wrapper } = getShallowWrapper()
    const overlay = wrapper.find(selectors.overlay)
    expect(overlay.exists()).toBeFalsy()
  })
  it('should show the component', async () => {
    const { wrapper } = getShallowWrapper()
    wrapper.vm.showInfo = true
    await nextTick()
    const overlay = wrapper.find(selectors.overlay)
    expect(overlay.exists()).toBeTruthy()
  })
  describe('title', () => {
    it('should show that an upload is in progress', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.inPreparation = false
      wrapper.vm.filesInProgressCount = 1
      wrapper.vm.runningUploads = 1
      await nextTick()

      const uploadTitle = wrapper.find(selectors.title).text()
      expect(uploadTitle).toBe('1 item uploading...')
    })
    it('should show that an upload was successful', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.successful = ['1']
      await nextTick()

      const uploadTitle = wrapper.find(selectors.title).text()
      expect(uploadTitle).toBe('Upload complete')
    })
    it('should show that an upload failed', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      ;((wrapper.vm.errors = { '1': new HttpError('', undefined) }), await nextTick())

      const uploadTitle = wrapper.find(selectors.title).text()
      expect(uploadTitle).toBe('Upload failed')
    })
    it('should show that an upload was cancelled', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.uploadsCancelled = true
      await nextTick()

      const uploadTitle = wrapper.find(selectors.title).text()
      expect(uploadTitle).toBe('Upload cancelled')
    })
    it('should show that an upload is preparing', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.runningUploads = 1
      wrapper.vm.inPreparation = true
      await nextTick()

      const uploadTitle = wrapper.find(selectors.title).text()
      expect(uploadTitle).toBe('Preparing upload...')
    })
    it('should show that an upload is being finalized', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.filesInProgressCount = 1
      wrapper.vm.runningUploads = 1
      wrapper.vm.inFinalization = true
      await nextTick()

      const uploadTitle = wrapper.find(selectors.title).text()
      expect(uploadTitle).toBe('Finalizing upload...')
    })
  })
  describe('progress bar', () => {
    it('should show the progress bar when an upload is in progress', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.filesInProgressCount = 1
      wrapper.vm.runningUploads = 1
      await nextTick()

      const progressBar = wrapper.find(selectors.progress)
      expect(progressBar.exists()).toBeTruthy()
    })
  })
  describe('info', () => {
    it('should show the number of successful items', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.successful = ['1', '2']
      await nextTick()

      const info = wrapper.find(selectors.success).text()
      expect(info).toBe('2 items uploaded')
    })
    it('should show the number of failed items', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.errors = { '1': new HttpError('', undefined) }
      wrapper.vm.successful = ['1']
      await nextTick()

      const info = wrapper.find(selectors.error).text()
      expect(info).toBe('1 of 2 items failed')
    })
  })
  describe('details', () => {
    it('should hide the info by default', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      await nextTick()

      const info = wrapper.find(selectors.info.items)
      expect(info.exists()).toBeFalsy()
    })
    it('should list all the uploaded files when the info is displayed', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.infoExpanded = true
      wrapper.vm.uploads = {
        '1': {
          name: 'file',
          path: '/',
          type: 'file',
          meta: { uploadId: '1' }
        } as unknown as OcUppyFile,
        '2': {
          name: 'file2',
          path: '/',
          type: 'file',
          meta: { uploadId: '2' }
        } as unknown as OcUppyFile
      }

      await nextTick()

      const info = wrapper.find(selectors.info.items)
      expect(info.exists()).toBeTruthy()

      const uploadedItems = wrapper.findAll(selectors.info.item)
      expect(uploadedItems.length).toBe(2)
    })
    it('should show a message on the failed uploaded files', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.infoExpanded = true
      ;((wrapper.vm.uploads = {
        '1': {
          name: 'file',
          path: '/',
          type: 'file',
          meta: { uploadId: '1' }
        } as unknown as OcUppyFile,
        '2': {
          name: 'file2',
          path: '/',
          type: 'file',
          meta: { uploadId: '2' }
        } as unknown as OcUppyFile,
        '3': {
          name: 'file3',
          path: '/',
          type: 'file',
          meta: { uploadId: '3' }
        } as unknown as OcUppyFile
      }),
        (wrapper.vm.errors = {
          1: new HttpError('', undefined),
          2: new HttpError('', undefined)
        }))
      await nextTick()

      const info = wrapper.find(selectors.info.items)
      expect(info.exists()).toBeTruthy()

      const infoMessages = wrapper.findAll(selectors.message)
      expect(infoMessages.length).toBe(2)
      expect(infoMessages.at(0).text()).toBe('Unknown error')
      expect(infoMessages.at(1).text()).toBe('Unknown error')
    })
    it('folder is clickable', async () => {
      const { wrapper } = getShallowWrapper()
      wrapper.vm.showInfo = true
      wrapper.vm.infoExpanded = true
      wrapper.vm.uploads = {
        '1': {
          name: 'file',
          type: 'folder',
          targetRoute: { params: { driveAliasAndItem: 'some/drive/alias' } },
          path: '',
          meta: { uploadId: '1', isFolder: true },
          isFolder: true
        } as unknown as OcUppyFile
      }
      await nextTick()

      const info = wrapper.find(selectors.info.items)
      expect(info.exists()).toBeTruthy()
      const resourceStub = wrapper.findComponent<typeof ResourceListItem>(
        `${selectors.info.item} resource-list-item-stub`
      )
      expect(resourceStub.props().isResourceClickable).toBeTruthy()
    })
  })
  describe('getRemainingTime method', () => {
    it.each([
      { ms: 1000, expected: 'Few seconds left' },
      { ms: 1000 * 60 * 30, expected: '30 minutes left' },
      { ms: 1000 * 60 * 60, expected: '1 hour left' },
      { ms: 1000 * 60 * 60 * 2, expected: '2 hours left' }
    ])('should return the proper string', ({ ms, expected }) => {
      const { wrapper } = getShallowWrapper()
      const estimatedTime = wrapper.vm.getRemainingTime(ms)
      expect(estimatedTime).toBe(expected)
    })
  })
})

describe('upload events', () => {
  const quotaError = () =>
    new HttpError('tus: unexpected response, response code: 507, request id: 1', undefined)

  const file = (uploadId: string) =>
    ({
      name: `file${uploadId}`,
      data: { size: 10 },
      meta: { uploadId, currentFolder: '/' }
    }) as unknown as OcUppyFile

  const startBatch = (emit: EmitFn, files: OcUppyFile[]) => {
    emit('uploadStarted')
    emit('addedForUpload', files)
    for (const f of files) {
      emit('upload-progress', { file: f, progress: { bytesUploaded: 10 } })
    }
  }

  it('stops finalizing when all files of a batch fail', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const files = [file('1'), file('2')]
    startBatch(emit, files)
    expect(wrapper.vm.inFinalization).toBe(true)

    emit('uploadError', { file: files[0], error: quotaError() })
    emit('uploadError', { file: files[1], error: quotaError() })
    emit('uploadCompleted', { successful: [], failed: files })
    await nextTick()

    expect(wrapper.vm.runningUploads).toBe(0)
    expect(wrapper.vm.inFinalization).toBe(false)
    expect(wrapper.find(selectors.title).text()).toBe('Upload failed')
    expect(wrapper.find(selectors.error).text()).toBe('Quota exceeded: 2 of 2 items failed')
  })

  it('does not drop the running uploads below zero for a partially failed batch', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const files = [file('1'), file('2')]
    startBatch(emit, files)

    emit('uploadSuccess', files[0])
    emit('uploadError', { file: files[1], error: quotaError() })
    emit('uploadCompleted', { successful: [files[0]], failed: [files[1]] })
    await nextTick()

    expect(wrapper.vm.runningUploads).toBe(0)
    expect(wrapper.find(selectors.title).text()).toBe('Upload failed')
    expect(wrapper.find(selectors.error).text()).toBe('Quota exceeded: 1 of 2 items failed')
  })

  it('does not blame the quota when other errors occurred too', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const files = [file('1'), file('2')]
    startBatch(emit, files)

    emit('uploadError', { file: files[0], error: quotaError() })
    emit('uploadError', { file: files[1], error: new HttpError('', undefined, 412) })
    emit('uploadCompleted', { successful: [], failed: files })
    await nextTick()

    expect(wrapper.find(selectors.error).text()).toBe('2 of 2 items failed')
  })

  it('completes a folder upload lifecycle with accurate counts and folder status', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const folderId = 'folder-1'
    const folder = {
      id: 'uppy-folder-1',
      name: 'Photos',
      isFolder: true,
      type: 'folder',
      meta: {
        uploadId: folderId,
        isFolder: true,
        currentFolder: '/',
        relativeFolder: ''
      }
    } as unknown as OcUppyFile

    const childFile1 = {
      id: 'uppy-file-1',
      name: 'a.jpg',
      data: { size: 10 },
      meta: {
        uploadId: 'file-1',
        currentFolder: '/',
        relativeFolder: '/Photos',
        relativePath: '/Photos/a.jpg',
        topLevelFolderId: folderId
      }
    } as unknown as OcUppyFile

    const childFile2 = {
      id: 'uppy-file-2',
      name: 'b.jpg',
      data: { size: 20 },
      meta: {
        uploadId: 'file-2',
        currentFolder: '/',
        relativeFolder: '/Photos/sub',
        relativePath: '/Photos/sub/b.jpg',
        topLevelFolderId: folderId
      }
    } as unknown as OcUppyFile

    emit('uploadStarted')
    emit('addedForUpload', [folder])
    expect(wrapper.vm.filesInProgressCount).toBe(0)

    emit('uploadSuccess', { ...folder, meta: { ...folder.meta, fileId: 'remote-folder-id' } })
    expect(wrapper.vm.filesInProgressCount).toBe(0)
    expect(wrapper.vm.uploads[folderId].filesCount).toBe(0)

    emit('addedForUpload', [childFile1, childFile2])
    expect(wrapper.vm.filesInProgressCount).toBe(2)
    expect(wrapper.vm.uploads[folderId].filesCount).toBe(2)

    emit('upload-progress', { file: childFile1, progress: { bytesUploaded: 10 } })
    emit('uploadSuccess', childFile1)
    expect(wrapper.vm.filesInProgressCount).toBe(1)

    emit('upload-progress', { file: childFile2, progress: { bytesUploaded: 20 } })
    emit('uploadSuccess', childFile2)
    emit('uploadCompleted', { successful: [childFile1, childFile2], failed: [] })
    await nextTick()

    expect(wrapper.vm.filesInProgressCount).toBe(0)
    expect(wrapper.vm.uploads[folderId].status).toBe('success')
    expect(wrapper.vm.uploads[folderId].meta.fileId).toBe('remote-folder-id')
    expect(wrapper.find(selectors.title).text()).toBe('Upload complete')
    expect(wrapper.find('#close-upload-bar-btn').exists()).toBe(true)
  })

  it('does not throw when uploadSuccess or uploadError references an unknown topLevelFolderId', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const orphanSuccessFile = {
      name: 'ok.txt',
      data: { size: 10 },
      meta: {
        uploadId: 'orphan-1',
        currentFolder: '/',
        relativeFolder: '/MissingFolder',
        relativePath: '/MissingFolder/ok.txt',
        topLevelFolderId: 'unknown-folder-id'
      }
    } as unknown as OcUppyFile
    const orphanErrorFile = {
      name: 'err.txt',
      data: { size: 10 },
      meta: {
        uploadId: 'orphan-2',
        currentFolder: '/',
        relativeFolder: '/MissingFolder',
        relativePath: '/MissingFolder/err.txt',
        topLevelFolderId: 'unknown-folder-id'
      }
    } as unknown as OcUppyFile

    emit('uploadStarted')
    emit('addedForUpload', [orphanSuccessFile, orphanErrorFile])

    expect(() => emit('uploadSuccess', orphanSuccessFile)).not.toThrow()
    expect(() =>
      emit('uploadError', { file: orphanErrorFile, error: new HttpError('', undefined, 500) })
    ).not.toThrow()

    emit('uploadCompleted', { successful: [orphanSuccessFile], failed: [orphanErrorFile] })
    await nextTick()

    expect(wrapper.vm.filesInProgressCount).toBe(0)
    expect(wrapper.find('#close-upload-bar-btn').exists()).toBe(true)
  })

  it('never decrements filesInProgressCount below zero on folder errors or excess completions', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const folder = {
      name: 'BrokenFolder',
      isFolder: true,
      type: 'folder',
      meta: {
        uploadId: 'folder-err-1',
        isFolder: true,
        currentFolder: '/',
        relativeFolder: ''
      }
    } as unknown as OcUppyFile
    const extraFile = file('extra-1')

    emit('uploadStarted')
    emit('addedForUpload', [folder])
    emit('uploadError', { file: folder, error: new HttpError('', undefined, 500) })
    emit('uploadSuccess', extraFile)
    emit('uploadCompleted', { successful: [], failed: [] })
    await nextTick()

    expect(wrapper.vm.filesInProgressCount).toBe(0)
    expect(wrapper.find('#close-upload-bar-btn').exists()).toBe(true)
  })

  it('counts successful folders like failed folders without touching filesInProgressCount', async () => {
    const { wrapper, emit } = getShallowWrapper()
    const folder = (id: string) =>
      ({
        name: id,
        isFolder: true,
        type: 'folder',
        meta: { uploadId: id, isFolder: true, currentFolder: '/', relativeFolder: '' }
      }) as unknown as OcUppyFile
    const okFolder = folder('folder-ok')
    const failedFolder = folder('folder-failed')

    emit('uploadStarted')
    emit('addedForUpload', [okFolder, failedFolder])
    emit('uploadSuccess', okFolder)
    emit('uploadError', { file: failedFolder, error: new HttpError('', undefined, 500) })
    emit('uploadCompleted', { successful: [okFolder], failed: [failedFolder] })
    await nextTick()

    expect(wrapper.vm.successful).toEqual(['folder-ok'])
    expect(wrapper.vm.filesInProgressCount).toBe(0)
    expect(wrapper.find(selectors.error).text()).toBe('1 of 2 items failed')
  })

  it('returns the count to zero after retrying a failed folder', async () => {
    const { wrapper, emit, mocks } = getShallowWrapper()
    const folder = {
      name: 'RetryFolder',
      isFolder: true,
      type: 'folder',
      meta: { uploadId: 'folder-retry', isFolder: true, currentFolder: '/', relativeFolder: '' }
    } as unknown as OcUppyFile

    emit('uploadStarted')
    emit('addedForUpload', [folder])
    emit('uploadError', { file: folder, error: new HttpError('', undefined, 500) })
    emit('uploadCompleted', { successful: [], failed: [folder] })
    await nextTick()

    wrapper.vm.retryUploads()
    expect(mocks.$uppyService.retryAllUploads).toHaveBeenCalled()
    expect(wrapper.vm.filesInProgressCount).toBe(0)

    emit('uploadSuccess', folder)
    emit('uploadCompleted', { successful: [folder], failed: [] })
    await nextTick()

    expect(wrapper.vm.filesInProgressCount).toBe(0)
    expect(wrapper.find('#close-upload-bar-btn').exists()).toBe(true)
  })
})

type EmitFn = (topic: string, data?: unknown) => void

function getShallowWrapper() {
  const handlers: Record<string, ((data?: unknown) => void)[]> = {}
  const uppyService = mockDeep<UppyService>()
  uppyService.subscribe.mockImplementation((topic: string, cb: (data?: unknown) => void) => {
    ;(handlers[topic] ||= []).push(cb)
    return topic
  })
  const emit: EmitFn = (topic, data) => (handlers[topic] || []).forEach((cb) => cb(data))

  const mocks = {
    ...defaultComponentMocks(),
    $uppyService: uppyService
  }

  return {
    mocks,
    emit,
    wrapper: shallowMount(UploadBar, {
      global: {
        plugins: defaultPlugins(),
        mocks,
        provide: { ...mocks }
      }
    })
  }
}
