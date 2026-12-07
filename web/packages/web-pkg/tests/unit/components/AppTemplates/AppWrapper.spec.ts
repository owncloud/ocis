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
import { useMessages, useSpacesStore } from '../../../../src/composables/piniaStores'

vi.mock('../../../../src/composables/appDefaults/useAppDefaults')

const personalSpace = mock<SpaceResource>({
  id: 'personal-1',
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
  getDriveError
}: {
  putFileContents?: ReturnType<typeof useAppDefaults>['putFileContents']
  getDriveError?: Error
} = {}) {
  vi.mocked(useAppDefaults).mockReturnValue(
    useAppDefaultsMock({
      currentFileContext: ref(
        mock<FileContext>({
          space: personalSpace,
          item: '/file.txt',
          fileName: 'file.txt'
        })
      ),
      getFileInfo: vi
        .fn()
        .mockResolvedValue(
          mock<Resource>({ id: 'file-1', name: 'file.txt', permissions: 'W', size: 10 })
        ),
      putFileContents
    })
  )

  const mocks = defaultComponentMocks({
    currentRoute: mock<RouteLocation>({
      name: 'text-editor',
      path: '/text-editor/personal/admin/file.txt',
      params: { driveAliasAndItem: 'personal/admin/file.txt' },
      query: {}
    })
  })
  if (getDriveError) {
    mocks.$clientService.graphAuthenticated.drives.getDrive.mockRejectedValue(getDriveError)
  } else {
    mocks.$clientService.graphAuthenticated.drives.getDrive.mockResolvedValue(updatedDrive)
  }

  let slotProps: { onSave: () => Promise<void> }
  const wrapper = shallowMount(AppWrapper, {
    props: { applicationId: 'text-editor', wrappedComponent: Editor },
    slots: {
      default: (props: { onSave: () => Promise<void> }) => {
        slotProps = props
        return h('div')
      }
    },
    global: {
      plugins: [
        ...defaultPlugins({
          piniaOptions: {
            appsState: {
              apps: {
                'text-editor': mock<ApplicationInformation>({
                  id: 'text-editor',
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
      provide: mocks
    }
  })
  await flushPromises()

  return { wrapper, mocks, save: () => slotProps.onSave() }
}
