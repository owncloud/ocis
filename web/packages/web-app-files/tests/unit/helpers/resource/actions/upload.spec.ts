import { mock, mockDeep } from 'vitest-mock-extended'
import { Language } from 'vue3-gettext'
import { UploadResourceConflict } from '../../../../../src/helpers/resource'
import { ResolveStrategy, OcUppyFile, useResourcesStore } from '@ownclouders/web-pkg'
import { Resource } from '@ownclouders/web-client'
import { createTestingPinia } from '@ownclouders/web-test-helpers'

const getResourceConflictInstance = ({
  currentFiles = [mockDeep<Resource>()]
}: {
  currentFiles?: Resource[]
} = {}) => {
  createTestingPinia({ initialState: { resources: { resources: currentFiles } } })
  const resourcesStore = useResourcesStore()
  return new UploadResourceConflict(resourcesStore, mock<Language>())
}

describe('upload helper', () => {
  describe('method "getConflicts"', () => {
    it('should return file and folder conflicts', () => {
      const fileName = 'someFile.txt'
      const folderName = 'someFolder'
      const currentFiles = [
        mockDeep<Resource>({ name: fileName }),
        mockDeep<Resource>({ name: folderName })
      ]
      const filesToUpload = [
        mockDeep<OcUppyFile>({ name: fileName, meta: { relativePath: '', relativeFolder: '' } }),
        mockDeep<OcUppyFile>({
          name: 'anotherFile',
          meta: { relativePath: `/${folderName}/anotherFile` }
        })
      ]
      const instance = getResourceConflictInstance({ currentFiles })
      const conflicts = instance.getConflicts(filesToUpload)

      expect(conflicts.length).toBe(2)
      expect(conflicts).toContainEqual({ name: fileName, type: 'file' })
      expect(conflicts).toContainEqual({ name: folderName, type: 'folder' })
    })
  })
  describe('method "displayOverwriteDialog"', () => {
    it.each([ResolveStrategy.REPLACE, ResolveStrategy.KEEP_BOTH])(
      'should return all files if user chooses replace or keep both for all',
      async (strategy) => {
        const OcUppyFile = mockDeep<OcUppyFile>({
          name: 'test',
          meta: {
            relativeFolder: ''
          },
          xhrUpload: { endpoint: 'https://example.com/upload' }
        })
        const conflict = {
          name: OcUppyFile.name,
          type: 'file'
        }

        const instance = getResourceConflictInstance()
        const resolveFileConflictMethod = vi.fn(() =>
          Promise.resolve({ strategy, doForAllConflicts: true })
        )
        instance.resolveFileExists = resolveFileConflictMethod

        const result = await instance.displayOverwriteDialog([OcUppyFile], [conflict])
        expect(result.length).toBe(1)
        expect(result).toEqual([OcUppyFile])
      }
    )
    it('should return no files if user chooses skip for all', async () => {
      const OcUppyFile = mockDeep<OcUppyFile>({ name: 'test', meta: { relativeFolder: '' } })
      const conflict = { name: OcUppyFile.name, type: 'file' }

      const instance = getResourceConflictInstance()

      const resolveFileConflictMethod = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.SKIP, doForAllConflicts: true })
      )
      instance.resolveFileExists = resolveFileConflictMethod

      const result = await instance.displayOverwriteDialog([OcUppyFile], [conflict])
      expect(result.length).toBe(0)
    })
    it('should show dialog once if do for all conflicts is ticked', async () => {
      const OcUppyFileOne = mockDeep<OcUppyFile>({ name: 'test' })
      const OcUppyFileTwo = mockDeep<OcUppyFile>({ name: 'test2' })
      const conflictOne = { name: OcUppyFileOne.name, type: 'file' }
      const conflictTwo = { name: OcUppyFileTwo.name, type: 'file' }

      const instance = getResourceConflictInstance()
      const resolveFileConflictMethod = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.REPLACE, doForAllConflicts: true })
      )
      instance.resolveFileExists = resolveFileConflictMethod

      await instance.displayOverwriteDialog(
        [OcUppyFileOne, OcUppyFileTwo],
        [conflictOne, conflictTwo]
      )

      expect(resolveFileConflictMethod).toHaveBeenCalledTimes(1)
    })
    it('should show dialog twice if do for all conflicts is ticked and folders and files are uploaded', async () => {
      const OcUppyFileOne = mockDeep<OcUppyFile>({ name: 'test' })
      const OcUppyFileTwo = mockDeep<OcUppyFile>({ name: 'folder' })
      const conflictOne = {
        name: OcUppyFileOne.name,
        type: 'file',
        meta: { relativeFolder: '/' }
      }
      const conflictTwo = { name: OcUppyFileTwo.name, type: 'folder' }

      const instance = getResourceConflictInstance()
      instance.resolveFileExists = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.REPLACE, doForAllConflicts: true })
      )

      await instance.displayOverwriteDialog(
        [OcUppyFileOne, OcUppyFileTwo],
        [conflictOne, conflictTwo]
      )

      expect(instance.resolveFileExists).toHaveBeenCalledTimes(2)
    })
    it.each([
      {
        label: 'with leading slashes',
        skippedRoot: '/FolderA',
        skippedNested: '/FolderA/sub',
        keptRoot: '/FolderC'
      },
      {
        label: 'without leading slashes',
        skippedRoot: 'FolderA',
        skippedNested: 'FolderA/sub',
        keptRoot: 'FolderC'
      }
    ])(
      'should filter out only skipped folders on partial folder skip ($label)',
      async ({ skippedRoot, skippedNested, keptRoot }) => {
        const skippedRootFile = mockDeep<OcUppyFile>({
          name: 'root.txt',
          meta: { relativeFolder: skippedRoot, relativePath: `${skippedRoot}/root.txt` }
        })
        const skippedNestedFile = mockDeep<OcUppyFile>({
          name: 'nested.txt',
          meta: { relativeFolder: skippedNested, relativePath: `${skippedNested}/nested.txt` }
        })
        const keptFile = mockDeep<OcUppyFile>({
          name: 'kept.txt',
          meta: { relativeFolder: keptRoot, relativePath: `${keptRoot}/kept.txt` }
        })

        const instance = getResourceConflictInstance({
          currentFiles: [mockDeep<Resource>({ name: 'FolderA' })]
        })
        instance.resolveFileExists = vi.fn(() =>
          Promise.resolve({ strategy: ResolveStrategy.SKIP, doForAllConflicts: false })
        )

        const result = await instance.displayOverwriteDialog(
          [skippedRootFile, skippedNestedFile, keptFile],
          [{ name: 'FolderA', type: 'folder' }]
        )

        expect(result).toEqual([keptFile])
      }
    )
    it('should rename relativeFolder, relativePath and endpoints by path segment for KEEP_BOTH', async () => {
      // the upload folder is itself called "Folder (1)", only the uploaded root folder gets renamed
      const base = 'https://example.com/dav/Folder%20(1)'
      const rootFile = mockDeep<OcUppyFile>({
        name: 'a.txt',
        meta: {
          relativeFolder: 'Folder (1)',
          relativePath: 'Folder (1)/a.txt',
          tusEndpoint: `${base}/Folder%20(1)`
        },
        xhrUpload: { endpoint: `${base}/Folder%20(1)/a.txt` },
        tus: { endpoint: `${base}/Folder%20(1)` }
      })
      const nestedFile = mockDeep<OcUppyFile>({
        name: 'b.txt',
        meta: {
          relativeFolder: '/Folder (1)/sub',
          relativePath: '/Folder (1)/sub/b.txt',
          tusEndpoint: `${base}/Folder%20(1)/sub`
        },
        xhrUpload: { endpoint: `${base}/Folder%20(1)/sub/b.txt` },
        tus: { endpoint: `${base}/Folder%20(1)/sub` }
      })

      const instance = getResourceConflictInstance({
        currentFiles: [mockDeep<Resource>({ name: 'Folder (1)' })]
      })
      instance.resolveFileExists = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.KEEP_BOTH, doForAllConflicts: false })
      )

      const result = await instance.displayOverwriteDialog(
        [rootFile, nestedFile],
        [{ name: 'Folder (1)', type: 'folder' }]
      )

      expect(result).toHaveLength(2)
      expect(result[0].meta.relativeFolder).toBe('Folder (1) (1)')
      expect(result[0].meta.relativePath).toBe('Folder (1) (1)/a.txt')
      expect(result[0].meta.tusEndpoint).toBe(`${base}/Folder%20(1)%20(1)`)
      expect(result[0].xhrUpload.endpoint).toBe(`${base}/Folder%20(1)%20(1)/a.txt`)
      expect(result[0].tus.endpoint).toBe(`${base}/Folder%20(1)%20(1)`)
      expect(result[1].meta.relativeFolder).toBe('/Folder (1) (1)/sub')
      expect(result[1].meta.relativePath).toBe('/Folder (1) (1)/sub/b.txt')
      expect(result[1].meta.tusEndpoint).toBe(`${base}/Folder%20(1)%20(1)/sub`)
      expect(result[1].xhrUpload.endpoint).toBe(`${base}/Folder%20(1)%20(1)/sub/b.txt`)
      expect(result[1].tus.endpoint).toBe(`${base}/Folder%20(1)%20(1)/sub`)
    })
    it('should keep a nested file with the same name when a root file is skipped', async () => {
      const rootFile = mockDeep<OcUppyFile>({
        name: 'notes.txt',
        meta: { relativeFolder: '', relativePath: '' }
      })
      const nestedFile = mockDeep<OcUppyFile>({
        name: 'notes.txt',
        meta: { relativeFolder: '/Docs', relativePath: '/Docs/notes.txt' }
      })

      const instance = getResourceConflictInstance({
        currentFiles: [mockDeep<Resource>({ name: 'notes.txt' })]
      })
      instance.resolveFileExists = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.SKIP, doForAllConflicts: false })
      )

      const result = await instance.displayOverwriteDialog(
        [rootFile, nestedFile],
        [{ name: 'notes.txt', type: 'file' }]
      )

      expect(result).toEqual([nestedFile])
    })
    it('should rename the folder segment, not the file name, of an xhr endpoint for KEEP_BOTH', async () => {
      // the file has the same name as its root folder, so the endpoint ends in ".../A/A"
      const base = 'https://example.com/dav'
      const file = mockDeep<OcUppyFile>({
        name: 'A',
        meta: { relativeFolder: '/A', relativePath: '/A/A', tusEndpoint: `${base}/A/A` },
        xhrUpload: { endpoint: `${base}/A/A` }
      })

      const instance = getResourceConflictInstance({
        currentFiles: [mockDeep<Resource>({ name: 'A' })]
      })
      instance.resolveFileExists = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.KEEP_BOTH, doForAllConflicts: false })
      )

      const result = await instance.displayOverwriteDialog([file], [{ name: 'A', type: 'folder' }])

      expect(result).toHaveLength(1)
      expect(result[0].meta.relativeFolder).toBe('/A (1)')
      expect(result[0].meta.tusEndpoint).toBe(`${base}/A%20(1)/A`)
      expect(result[0].xhrUpload.endpoint).toBe(`${base}/A%20(1)/A`)
    })
    it('should rename the xhr endpoint of a file with special characters for KEEP_BOTH', async () => {
      const file = mockDeep<OcUppyFile>({
        name: 'a (1).txt',
        meta: { relativeFolder: '', relativePath: '' },
        xhrUpload: { endpoint: 'https://example.com/dav/a%20(1).txt' }
      })

      const instance = getResourceConflictInstance({
        currentFiles: [mockDeep<Resource>({ name: 'a (1).txt' })]
      })
      instance.resolveFileExists = vi.fn(() =>
        Promise.resolve({ strategy: ResolveStrategy.KEEP_BOTH, doForAllConflicts: false })
      )

      const result = await instance.displayOverwriteDialog(
        [file],
        [{ name: 'a (1).txt', type: 'file' }]
      )

      expect(result).toHaveLength(1)
      expect(result[0].name).toBe('a (1) (1).txt')
      expect(result[0].xhrUpload.endpoint).toBe('https://example.com/dav/a%20(1)%20(1).txt')
    })
  })
})
