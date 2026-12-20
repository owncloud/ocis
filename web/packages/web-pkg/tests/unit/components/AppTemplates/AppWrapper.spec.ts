import { routerKey } from 'vue-router'
import { mock } from 'vitest-mock-extended'
import { h, ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { ApplicationInformation } from '../../../../src/apps'
import { FileResource, Resource, SpaceResource } from '@ownclouders/web-client'
import {
  defaultComponentMocks,
  defaultPlugins,
  RouteLocation,
  shallowMount,
  useAppDefaultsMock
} from '../../../../src/testing'
import AppWrapper from '../../../../src/components/AppTemplates/AppWrapper.vue'
import { FileContext, useAppDefaults } from '../../../../src/composables/appDefaults'
import {
  useMessages,
  useSpacesStore,
  useModals,
  useResourcesStore
} from '../../../../src/composables/piniaStores'

vi.mock('../../../../src/composables/appDefaults/useAppDefaults')

const personalSpace = mock<SpaceResource>({
  id: 'personal-1',
  webDavPath: '/dav',
  getDriveAliasAndItem: (r) => 'personal/admin' + r.path,
  driveType: 'personal',
  isOwner: () => true
})
const updatedDrive = mock<SpaceResource>({ id: 'personal-1', size: 200000 })

// an editor: it emits content updates and receives the content as a prop
const Editor = {
  name: 'Editor',
  props: { currentContent: { type: String, default: '' } },
  emits: ['update:currentContent'],
  render: () => h('div')
}

describe('AppWrapper', () => {
  describe('renaming the open file', () => {
    it.each(['file.md', 'letter.doc', 'letter.docx', 'file.txt'])(
      'offers Rename for %s',
      async (name) => {
        const { rename } = await getWrapper({ name })
        expect(rename?.label()).toBe('Rename')
      }
    )

    it.each([
      ['OnlyOffice', true],
      ['Collabora', false],
      ['someone via OnlyOffice', false]
    ] as const)('handles a DOCX lock owned by %s', async (lockOwner, visible) => {
      const { rename } = await getWrapper({
        name: 'letter.docx',
        overrides: { locked: true, lockOwner }
      })
      expect(Boolean(rename)).toBe(visible)
    })

    it.each([
      { locked: true },
      { processing: true },
      { canRename: () => false },
      { permissions: 'R' }
    ])('hides Rename for a restricted file %o', async (overrides) => {
      const { rename } = await getWrapper({ overrides })
      expect(rename).toBeUndefined()
    })

    it.each([
      ['file.md', 'notes.md'],
      ['README', 'notes']
    ])('preserves the suffix of %s with extensions hidden', async (name, expected) => {
      const { rename, topBar, mocks } = await getWrapper({ name })
      useResourcesStore().areFileExtensionsShown = false
      await rename.handler(topBar.props('dropDownActionOptions'))
      const modal = vi.mocked(useModals().dispatchModal).mock.calls[0][0]
      await modal.onConfirm('notes')
      await flushPromises()
      expect(mocks.$clientService.webdav.moveFiles.mock.calls[0][3].path).toBe('/' + expected)
      expect(topBar.props('resource').name).toBe(expected)
    })

    it('follows metadata changes after renaming and saving', async () => {
      const { topBar, rename, save, edit } = await getWrapper({
        realStore: true,
        putFileContents: vi.fn().mockResolvedValue({ id: 'file-1', size: 99, etag: 'saved' })
      })
      await rename.handler(topBar.props('dropDownActionOptions'))
      await vi.mocked(useModals().dispatchModal).mock.calls[0][0].onConfirm('other.txt')
      edit('edited after rename')
      await save()
      await flushPromises()
      expect(topBar.props('resource')).toMatchObject({ name: 'other.txt', size: 99, etag: 'saved' })
      expect(topBar.props('dropDownActionOptions').resources[0]).toBe(
        useResourcesStore().resources[0]
      )
    })

    it('keeps the original name and draft if the server rejects the move', async () => {
      const { rename, topBar, mocks, edit, content } = await getWrapper()
      edit('draft')
      mocks.$clientService.webdav.moveFiles.mockRejectedValue({ statusCode: 423 })
      await rename.handler(topBar.props('dropDownActionOptions'))
      const modal = vi.mocked(useModals().dispatchModal).mock.calls[0][0]
      await modal.onConfirm('other.txt')
      await flushPromises()
      expect(useMessages().showErrorMessage).toHaveBeenCalled()
      expect(topBar.props('resource').name).toBe('file.txt')
      expect(content()).toBe('draft')
    })
  })

  describe('saving a file', () => {
    it('refreshes the quota of the space', async () => {
      const { mocks, save } = await getWrapper()
      await save()
      await flushPromises()

      expect(mocks.$clientService.graphAuthenticated.drives.getDrive).toHaveBeenCalledWith(
        personalSpace.id,
        expect.anything()
      )
      expect(useSpacesStore().updateSpaceUsage).toHaveBeenCalledWith(updatedDrive)
    })

    it('leaves the quota alone when the save fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined)
      const { mocks, save } = await getWrapper({
        putFileContents: vi.fn().mockRejectedValue({ statusCode: 507 })
      })
      await save()
      await flushPromises()

      expect(mocks.$clientService.graphAuthenticated.drives.getDrive).not.toHaveBeenCalled()
      expect(useSpacesStore().updateSpaceUsage).not.toHaveBeenCalled()
      consoleError.mockRestore()
    })

    it('saves without an error message when refreshing the quota fails', async () => {
      const error = new Error('graph unavailable')
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined)
      const { mocks, save } = await getWrapper({ getDriveError: error })
      await save()
      await flushPromises()

      expect(consoleError).toHaveBeenCalledWith(error)
      expect(mocks.$clientService.graphAuthenticated.drives.getDrive).toHaveBeenCalled()
      expect(useMessages().showErrorMessage).not.toHaveBeenCalled()
      consoleError.mockRestore()
    })
  })
})

async function getWrapper({
  putFileContents = vi.fn().mockResolvedValue(mock<FileResource>({ etag: 'new-etag' })),
  getDriveError,
  name = 'file.txt',
  realStore = false,
  overrides = {}
}: {
  putFileContents?: ReturnType<typeof useAppDefaults>['putFileContents']
  name?: string
  realStore?: boolean
  overrides?: Partial<Resource>
  getDriveError?: Error
} = {}) {
  const external = /\.docx?$/.test(name)
  const applicationId = external ? 'external-office' : 'text-editor'
  vi.mocked(useAppDefaults).mockReturnValue(
    useAppDefaultsMock({
      currentFileContext: ref(
        mock<FileContext>({
          space: personalSpace,
          item: '/' + name,
          fileName: name
        })
      ),
      getFileInfo: vi.fn().mockResolvedValue(
        mock<Resource>({
          id: 'file-1',
          name,
          path: '/' + name,
          extension: name.includes('.') ? name.split('.').pop() : '',
          permissions: 'W',
          size: 10,
          canRename: () => true,
          locked: false,
          processing: false,
          isFolder: false,
          remoteItemPath: '',
          remoteItemId: '',
          ...overrides
        })
      ),
      putFileContents
    })
  )

  const mocks = defaultComponentMocks({
    currentRoute: mock<RouteLocation>({
      name: applicationId,
      path: '/' + applicationId + '/personal/admin/' + name,
      params: { driveAliasAndItem: 'personal/admin/' + name },
      query: {}
    })
  })
  if (getDriveError) {
    mocks.$clientService.graphAuthenticated.drives.getDrive.mockRejectedValue(getDriveError)
  } else {
    mocks.$clientService.graphAuthenticated.drives.getDrive.mockResolvedValue(updatedDrive)
  }

  type Slot = {
    'onUpdate:openEditor': (editor: { provider: string; session: string }) => void
    onSave: () => Promise<void>
    'onUpdate:currentContent': (value: string) => void
    currentContent: string
  }
  let slotProps: Slot
  const wrapper = shallowMount(AppWrapper, {
    props: {
      applicationId,
      wrappedComponent: external ? { ...Editor, emits: [], props: {} } : Editor
    },
    slots: {
      default: (props: Slot) => {
        slotProps = props
        return h('div')
      }
    },
    global: {
      plugins: [
        ...defaultPlugins({
          piniaOptions: {
            stubActions: !realStore,
            appsState: {
              apps: {
                [applicationId]: mock<ApplicationInformation>({
                  id: applicationId,
                  name: 'Text Editor',
                  meta: {}
                })
              }
            },
            configState: { options: { editor: { autosaveEnabled: false } } }
          }
        })
      ],
      mocks,
      provide: { ...mocks, [routerKey]: mocks.$router }
    }
  })
  await flushPromises()

  if (external) {
    slotProps['onUpdate:openEditor']({ provider: 'OnlyOffice', session: 'own-session' })
    await flushPromises()
  }
  const topBar = wrapper.findComponent({ name: 'AppTopBar' })
  const rename = topBar
    .props('dropDownMenuSections')
    .flatMap((section) => section.items)
    .find((action) => action.name === 'rename')
  return {
    wrapper,
    mocks,
    topBar,
    rename,
    edit: (value: string) => slotProps['onUpdate:currentContent'](value),
    content: () => slotProps.currentContent,
    save: () => slotProps.onSave()
  }
}
