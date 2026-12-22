import {
  ResolveConflict,
  ResolveStrategy,
  ResourceTransfer,
  TransferType,
  resolveFileNameDuplicate,
  getResourcesAtTarget,
  type IncompleteCopy
} from '../../../../../src/helpers/resource/conflictHandling'
import { mock, mockDeep, mockReset } from 'vitest-mock-extended'
import { buildSpace, createHttpError, Resource, SpaceResource } from '@ownclouders/web-client'
import { ListFilesResult } from '@ownclouders/web-client/webdav'
import { Drive } from '@ownclouders/web-client/graph/generated'
import { createTestingPinia } from '../../../../../src/testing'
import { ClientService } from '../../../../../src/services'
import { useMessages } from '../../../../../src/composables'
import { computed } from 'vue'
import { join } from 'path'

/**
 * Unlike a plain spy, this interpolates the message, so that assertions can be made on what
 * the user actually reads.
 */
const interpolate = (msgid: string, params: Record<string, unknown> = {}) =>
  Object.entries(params).reduce(
    (message, [key, value]) => message.replace(`%{${key}}`, String(value)),
    msgid
  )

/** Picks the form English asks for, so assertions read like the English messages do. */
const interpolatePlural = (
  singular: string,
  plural: string,
  count: number,
  params: Record<string, unknown> = {}
) => interpolate(count === 1 ? singular : plural, params)

const clientServiceMock = mockDeep<ClientService>()
let resourcesToMove: Resource[]
let sourceSpace: SpaceResource
let targetSpace: SpaceResource
let targetFolder: Resource

describe('resourcesTransfer', () => {
  beforeEach(() => {
    createTestingPinia()
    mockReset(clientServiceMock)
    resourcesToMove = [
      {
        id: 'a',
        name: 'a',
        path: '/a',
        type: 'folder',
        spaceId: '1'
      },
      {
        id: 'b',
        name: 'b',
        path: '/b',
        spaceId: '1'
      }
    ]
    const spaceOptions = {
      id: 'c42c9504-2c19-44fd-87cc-b4fc20ecbb54'
    } as unknown as Drive
    sourceSpace = buildSpace(spaceOptions, {})
    targetSpace = buildSpace(spaceOptions, {})
    targetFolder = {
      id: 'target',
      path: 'target',
      webDavPath: '/target',
      spaceId: '1'
    }
  })
  it.each([
    { name: 'a', extension: '', expectName: 'a (1)' },
    { name: 'a', extension: '', expectName: 'a (2)', existing: [{ name: 'a (1)' }] },
    { name: 'a (1)', extension: '', expectName: 'a (1) (1)' },
    { name: 'b.png', extension: 'png', expectName: 'b (1).png' },
    { name: 'b.png', extension: 'png', expectName: 'b (2).png', existing: [{ name: 'b (1).png' }] }
  ])('should name duplicate file correctly', (dataSet) => {
    const existing = dataSet.existing ? [...resourcesToMove, ...dataSet.existing] : resourcesToMove
    const result = resolveFileNameDuplicate(dataSet.name, dataSet.extension, existing as Resource[])
    expect(result).toEqual(dataSet.expectName)
  })

  it('should prevent recursive paste', async () => {
    const resourcesTransfer = new ResourceTransfer(
      sourceSpace,
      resourcesToMove,
      targetSpace,
      resourcesToMove[0],
      computed(() => mock<Resource>()),
      clientServiceMock,
      vi.fn(),
      vi.fn()
    )
    const result = await resourcesTransfer.getTransferData(TransferType.COPY)
    expect(result.length).toBe(0)
  })

  describe('copyMoveResource without conflicts', () => {
    it.each([TransferType.COPY, TransferType.MOVE])(
      'should copy / move files without renaming them if no conflicts exist',
      async (action: TransferType) => {
        const listFilesResult: ListFilesResult = {
          resource: {} as Resource,
          children: []
        }
        clientServiceMock.webdav.listFiles.mockReturnValueOnce(
          new Promise((resolve) => resolve(listFilesResult))
        )
        const resourcesTransfer = new ResourceTransfer(
          sourceSpace,
          resourcesToMove,
          targetSpace,
          targetFolder,
          computed(() => mock<Resource>()),
          clientServiceMock,
          vi.fn(),
          vi.fn()
        )
        const transferData = await resourcesTransfer.getTransferData(action)

        expect(transferData.length).toBe(resourcesToMove.length)

        for (let i = 0; i < resourcesToMove.length; i++) {
          const input = resourcesToMove[i]
          const output = transferData[i]
          expect(input.name).toBe(output.resource.name)
        }
      }
    )
  })
  it('should show message if conflict exists', async () => {
    const targetFolderItems = [
      {
        id: 'a',
        path: 'target/a',
        webDavPath: '/target/a',
        name: '/target/a',
        spaceId: '1'
      }
    ]
    const resourcesTransfer = new ResourceTransfer(
      sourceSpace,
      resourcesToMove,
      targetSpace,
      resourcesToMove[0],
      computed(() => mock<Resource>()),
      clientServiceMock,
      vi.fn(),
      vi.fn()
    )
    resourcesTransfer.resolveFileExists = vi
      .fn()
      .mockImplementation(() => Promise.resolve({ strategy: 0 } as ResolveConflict))
    await resourcesTransfer.resolveAllConflicts(resourcesToMove, targetFolder, targetFolderItems)

    expect(resourcesTransfer.resolveFileExists).toHaveBeenCalled()
  })
  describe('showResultMessage', () => {
    const buildTransfer = (space: SpaceResource) =>
      new ResourceTransfer(
        sourceSpace,
        resourcesToMove,
        space,
        targetFolder,
        computed(() => mock<Resource>()),
        clientServiceMock,
        interpolate,
        interpolatePlural
      )

    const projectSpace = () =>
      mock<SpaceResource>({ id: '1', name: 'Group Space', driveType: 'project' })

    const quotaError = () =>
      createHttpError({ message: 'Insufficient Storage', statusCode: 507, xReqId: '1' })

    it.each([
      { transferType: TransferType.DUPLICATE, title: '1 item was copied successfully' },
      { transferType: TransferType.COPY, title: '1 item was copied successfully' },
      { transferType: TransferType.MOVE, title: '1 item was moved successfully' }
    ])('names the action that succeeded', ({ transferType, title }) => {
      const showMessage = vi.spyOn(useMessages(), 'showMessage')

      buildTransfer(projectSpace()).showResultMessage([], [mock<Resource>()], transferType)

      expect(showMessage).toHaveBeenCalledWith(expect.objectContaining({ title }))
    })

    it.each([
      { transferType: TransferType.DUPLICATE, title: 'Failed to duplicate "a"' },
      { transferType: TransferType.COPY, title: 'Failed to copy "a"' },
      { transferType: TransferType.MOVE, title: 'Failed to move "a"' }
    ])('names the action that failed for a single resource', ({ transferType, title }) => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [{ resourceName: 'a', error: new Error() }],
        [],
        transferType
      )

      expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ title }))
    })

    it.each([
      { transferType: TransferType.DUPLICATE, title: 'Failed to duplicate 2 resources' },
      { transferType: TransferType.COPY, title: 'Failed to copy 2 resources' },
      { transferType: TransferType.MOVE, title: 'Failed to move 2 resources' }
    ])('names the action that failed for several resources', ({ transferType, title }) => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          { resourceName: 'a', error: new Error() },
          { resourceName: 'b', error: new Error() }
        ],
        [],
        transferType
      )

      expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ title }))
    })

    // what the paste worker reports for a request that got no answer, e.g. cut off by a timeout
    const noAnswerError = () =>
      createHttpError({ message: 'Failed to fetch', statusCode: undefined, xReqId: undefined })

    // what the paste worker reports for a folder that misses some of its content
    const incompleteCopy = (copy: Partial<IncompleteCopy> = {}): IncompleteCopy => ({
      path: '/a',
      copiedItems: 1,
      totalItems: 2,
      notCopied: ['a/b.txt'],
      ...copy
    })

    it.each([
      { resourceNames: ['a'], title: 'Duplication of "a" incomplete' },
      { resourceNames: ['a', 'b'], title: 'Duplication of 2 resources incomplete' }
    ])(
      'says the duplication is incomplete when the folders miss some of their content',
      ({ resourceNames, title }) => {
        const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

        buildTransfer(projectSpace()).showResultMessage(
          resourceNames.map((resourceName) => ({
            resourceName,
            incomplete: incompleteCopy(),
            error: noAnswerError()
          })),
          [],
          TransferType.DUPLICATE
        )

        expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ title }))
      }
    )

    it('says the duplication failed when it got no answer and nothing was created', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [{ resourceName: 'a', error: noAnswerError() }],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Failed to duplicate "a"' })
      )
    })

    it('says the duplication failed when the server answered with an error', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          {
            resourceName: 'a',
            error: createHttpError({ message: 'nope', statusCode: 403, xReqId: '1' })
          }
        ],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Failed to duplicate "a"' })
      )
    })

    it('says the duplication failed when only some of the resources are incomplete', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          { resourceName: 'a', incomplete: incompleteCopy(), error: noAnswerError() },
          { resourceName: 'b', error: quotaError() }
        ],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Failed to duplicate 2 resources' })
      )
    })

    it.each([
      { resourceNames: ['a'], title: 'Copy of "a" incomplete' },
      { resourceNames: ['a', 'b'], title: 'Copy of 2 resources incomplete' }
    ])(
      'says the copy is incomplete when the folders miss some of their content',
      ({ resourceNames, title }) => {
        const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

        buildTransfer(projectSpace()).showResultMessage(
          resourceNames.map((resourceName) => ({
            resourceName,
            incomplete: incompleteCopy(),
            error: noAnswerError()
          })),
          [],
          TransferType.COPY
        )

        expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ title }))
      }
    )

    it('keeps saying the move failed, a move is never incomplete', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [{ resourceName: 'a', incomplete: incompleteCopy(), error: noAnswerError() }],
        [],
        TransferType.MOVE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Failed to move "a"' })
      )
      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.not.objectContaining({ errorLogContent: expect.anything() })
      )
    })

    it.each([
      {
        copies: [incompleteCopy({ copiedItems: 87, totalItems: 100 })],
        desc: '87 of 100 items copied.'
      },
      {
        copies: [incompleteCopy({ copiedItems: 0, totalItems: 1 })],
        desc: '0 of 1 item copied.'
      },
      {
        copies: [
          incompleteCopy({ copiedItems: 1, totalItems: 2 }),
          incompleteCopy({ copiedItems: 3, totalItems: 4 })
        ],
        desc: '4 of 6 items copied.'
      }
    ])('says how many files were copied: $desc', ({ copies, desc }) => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        copies.map((incomplete, i) => ({
          resourceName: `folder${i}`,
          incomplete,
          error: noAnswerError()
        })),
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ desc }))
    })

    it('leaves the count out when the folder contains no known item', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          {
            resourceName: 'a',
            incomplete: incompleteCopy({ copiedItems: 0, totalItems: 0, notCopied: ['a/empty/'] }),
            error: noAnswerError()
          }
        ],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.not.objectContaining({ desc: expect.anything() })
      )
    })

    it('adds why the files could not be copied when the storage is full', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          {
            resourceName: 'a',
            incomplete: incompleteCopy({ copiedItems: 87, totalItems: 100 }),
            error: quotaError()
          }
        ],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({
          desc: '87 of 100 items copied. The file cannot be duplicated because there is not enough storage left in "Group Space".'
        })
      )
    })

    it('lists what was not copied in the details, followed by the request ids', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          {
            resourceName: 'b',
            incomplete: incompleteCopy({ notCopied: ['b/z.txt'] }),
            error: createHttpError({ message: 'nope', statusCode: 502, xReqId: 'req-2' })
          },
          {
            resourceName: 'a',
            incomplete: incompleteCopy({ notCopied: ['a/sub/', 'a/a.txt', 'a/old/'] }),
            error: createHttpError({ message: 'nope', statusCode: 502, xReqId: 'req-1' })
          }
        ],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({
          errorLogContent: [
            'Not copied:',
            'a/a.txt',
            'a/old/',
            'a/sub/',
            'b/z.txt',
            '',
            'X-Request-Id: req-2',
            'X-Request-Id: req-1'
          ].join('\r\n')
        })
      )
    })

    it('shows at most 100 lines of what was not copied, and counts the rest', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')
      const notCopied = Array.from({ length: 105 }, (_, i) => `a/${String(i).padStart(3, '0')}.txt`)

      buildTransfer(projectSpace()).showResultMessage(
        [{ resourceName: 'a', incomplete: incompleteCopy({ notCopied }), error: noAnswerError() }],
        [],
        TransferType.DUPLICATE
      )

      const [[message]] = showErrorMessage.mock.calls
      const lines = message.errorLogContent.split('\r\n')
      expect(lines).toHaveLength(1 + 100 + 1)
      expect(lines[1]).toBe('a/000.txt')
      expect(lines[100]).toBe('a/099.txt')
      expect(lines[101]).toBe('…and 5 more items')
    })

    it.each([TransferType.DUPLICATE, TransferType.COPY])(
      'lists the resources that were not copied at all by their original names when several failed',
      (transferType) => {
        const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')
        const quotaErrorWithId = (xReqId: string) =>
          createHttpError({ message: 'Insufficient Storage', statusCode: 507, xReqId })

        buildTransfer(projectSpace()).showResultMessage(
          [
            { resourceName: 'b (1).txt', originalName: 'b.txt', error: quotaErrorWithId('req-1') },
            { resourceName: 'a (1).txt', originalName: 'a.txt', error: quotaErrorWithId('req-2') },
            {
              resourceName: 'folder (1)',
              originalName: 'folder',
              isFolder: true,
              error: quotaErrorWithId('req-3')
            }
          ],
          [],
          transferType
        )

        expect(showErrorMessage).toHaveBeenCalledWith(
          expect.objectContaining({
            errorLogContent: [
              'Not copied:',
              'a.txt',
              'b.txt',
              'folder/',
              '',
              'X-Request-Id: req-1',
              'X-Request-Id: req-2',
              'X-Request-Id: req-3'
            ].join('\r\n')
          })
        )
      }
    )

    it('names a resource that was not copied by its name at the target when the original name is unknown', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          { resourceName: 'a', error: noAnswerError() },
          { resourceName: 'b', error: noAnswerError() }
        ],
        [],
        TransferType.COPY
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({ errorLogContent: ['Not copied:', 'a', 'b'].join('\r\n') })
      )
    })

    it('lists what was not copied of the incomplete folders and the resources that failed', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          { resourceName: 'a', incomplete: incompleteCopy(), error: noAnswerError() },
          { resourceName: 'b (1)', originalName: 'b', error: quotaError() }
        ],
        [],
        TransferType.DUPLICATE
      )

      const [[message]] = showErrorMessage.mock.calls
      expect(message.errorLogContent).toBe(
        ['Not copied:', 'a/b.txt', 'b', '', 'X-Request-Id: 1'].join('\r\n')
      )
      expect(message.desc).toBe(
        'The file cannot be duplicated because there is not enough storage left in "Group Space".'
      )
    })

    it('leaves the details to the request ids when the title names the one resource that failed', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [{ resourceName: 'a (1).txt', originalName: 'a.txt', error: quotaError() }],
        [],
        TransferType.DUPLICATE
      )

      const [[message]] = showErrorMessage.mock.calls
      expect(message.title).toBe('Failed to duplicate "a (1).txt"')
      expect(message.errorLogContent).toBeUndefined()
    })

    it('leaves the details of a failed move to the request ids', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          { resourceName: 'a', originalName: 'a', error: quotaError() },
          { resourceName: 'b', originalName: 'b', error: quotaError() }
        ],
        [],
        TransferType.MOVE
      )

      const [[message]] = showErrorMessage.mock.calls
      expect(message.errorLogContent).toBeUndefined()
    })

    it.each([
      {
        transferType: TransferType.DUPLICATE,
        desc: 'The file cannot be duplicated because there is not enough storage left in "Group Space".'
      },
      {
        transferType: TransferType.COPY,
        desc: 'The file cannot be copied because there is not enough storage left in "Group Space".'
      },
      {
        transferType: TransferType.MOVE,
        desc: 'The file cannot be moved because there is not enough storage left in "Group Space".'
      }
    ])('says why the action failed', ({ transferType, desc }) => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [{ resourceName: 'a', error: quotaError() }],
        [],
        transferType
      )

      expect(showErrorMessage).toHaveBeenCalledWith(expect.objectContaining({ desc }))
    })

    it('refers to a personal space as "Personal" rather than by its name', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(
        mock<SpaceResource>({ id: '1', name: 'Admin', driveType: 'personal' })
      ).showResultMessage([{ resourceName: 'a', error: quotaError() }], [], TransferType.DUPLICATE)

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.objectContaining({
          desc: 'The file cannot be duplicated because there is not enough storage left in "Personal".'
        })
      )
    })

    it('leaves the description out when the failure was not about quota', () => {
      const showErrorMessage = vi.spyOn(useMessages(), 'showErrorMessage')

      buildTransfer(projectSpace()).showResultMessage(
        [
          {
            resourceName: 'a',
            error: createHttpError({ message: 'nope', statusCode: 403, xReqId: '1' })
          }
        ],
        [],
        TransferType.DUPLICATE
      )

      expect(showErrorMessage).toHaveBeenCalledWith(
        expect.not.objectContaining({ desc: expect.anything() })
      )
    })
  })

  it('should show error message if trying to overwrite parent', async () => {
    const targetFolderItems = [
      {
        id: 'a',
        path: 'target/a',
        webDavPath: '/target/a',
        name: '/target/a',
        spaceId: '1'
      }
    ]
    const resourcesTransfer = new ResourceTransfer(
      sourceSpace,
      resourcesToMove,
      targetSpace,
      resourcesToMove[0],
      computed(() => mock<Resource>()),
      clientServiceMock,
      vi.fn(),
      vi.fn()
    )
    const namingClash = await resourcesTransfer.isOverwritingParentFolder(
      resourcesToMove[0],
      targetFolder,
      targetFolderItems
    )
    const noNamingClash = await resourcesTransfer.isOverwritingParentFolder(
      resourcesToMove[1],
      targetFolder,
      targetFolderItems
    )

    expect(namingClash).toBeTruthy()
    expect(noNamingClash).toBeFalsy()
  })
  describe('replacing a folder with the same name in another space', () => {
    const getReplaceTransferData = (
      draggedId: string,
      sourceFolder = { id: 'storage$project!sub', path: '/Sub' }
    ) => {
      const dragged = mock<Resource>({
        id: draggedId,
        name: 'Foo',
        path: join(sourceFolder.path, 'Foo'),
        type: 'folder',
        isFolder: true
      })
      const existing = mock<Resource>({
        id: 'storage$project!foo',
        name: 'Foo',
        path: '/Foo',
        type: 'folder',
        isFolder: true
      })
      const targetRoot = mock<Resource>({ id: 'storage$project!project', path: '/' })
      clientServiceMock.webdav.listFiles.mockResolvedValue({
        resource: targetRoot,
        children: [existing]
      })
      const resourcesTransfer = new ResourceTransfer(
        buildSpace({ id: 'storage$share' } as Drive, {}),
        [dragged],
        buildSpace({ id: 'storage$project' } as Drive, {}),
        targetRoot,
        computed(() => mock<Resource>(sourceFolder)),
        clientServiceMock,
        vi.fn(),
        vi.fn()
      )
      vi.spyOn(resourcesTransfer, 'resolveAllConflicts').mockResolvedValue([
        { resource: dragged, strategy: ResolveStrategy.REPLACE }
      ])
      vi.spyOn(resourcesTransfer, 'showResultMessage').mockImplementation(() => undefined)
      return resourcesTransfer.getTransferData(TransferType.COPY)
    }

    it('blocks it when the source is stored in the target space, e.g. in a share of it', async () => {
      expect(await getReplaceTransferData('storage$project!foo2')).toEqual([])
    })
    it('blocks it when the source sits in the root of a share of the target space', async () => {
      const shareRoot = { id: 'storage$project!foo', path: '/' }
      expect(await getReplaceTransferData('storage$project!foo2', shareRoot)).toEqual([])
    })
    it('allows it when the source is stored elsewhere', async () => {
      const transferData = await getReplaceTransferData('storage$other!foo2')
      expect(transferData.map(({ overwrite }) => overwrite)).toEqual([true])
    })
  })
})

describe('getResourcesAtTarget', () => {
  it('returns the completely transferred resources and the incomplete folder copies', () => {
    const incomplete: IncompleteCopy = {
      path: '/partly (1)',
      copiedItems: 1,
      totalItems: 2,
      notCopied: ['partly (1)/b.txt']
    }

    const resources = getResourcesAtTarget(
      [mock<Resource>({ path: '/done (1)' })],
      [
        { resourceName: 'partly (1)', incomplete, error: new Error() },
        { resourceName: 'nothing (1)', error: new Error() }
      ]
    )

    expect(resources.map(({ path }) => path)).toEqual(['/done (1)', '/partly (1)'])
  })
})
