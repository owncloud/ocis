import {
  defaultComponentMocks,
  mount,
  mockHttpResponse,
  mockHttpError
} from '@ownclouders/web-test-helpers'
import { mock } from 'vitest-mock-extended'
import { Modal, useMessages } from '@ownclouders/web-pkg'
import UploadExtensionModal from '../../../src/components/UploadExtensionModal.vue'
import { useInstalledExtensionsStore } from '../../../src/piniaStores'
import { ExtensionEnv, marker, pluginOptions } from '../helpers/extensionTestHelpers'

const selectors = {
  fileInput: '#upload-extension-file',
  uploadError: '.upload-extension-error'
}

describe('UploadExtensionModal', () => {
  it('has no id field', () => {
    const { wrapper } = getWrapper({})
    expect(wrapper.find('#upload-extension-id').exists()).toBe(false)
  })

  it('disables submit without a file', () => {
    const { wrapper } = getWrapper({})
    expect(lastConfirmDisabled(wrapper)).toBe(true)
  })

  it('leaves the install name to the server', async () => {
    // the server installs under the top-level folder of the archive, the file name says nothing about it
    const { wrapper } = getWrapper({ installed: ['vim-nav'], apps: ['files'] })
    for (const name of ['vim-nav.zip', 'files.zip']) {
      await selectFile(wrapper, name)
      expect(lastConfirmDisabled(wrapper)).toBe(false)
    }
  })

  it('uploads the file and shows a refresh notification', async () => {
    const { wrapper, mocks } = getWrapper({})
    mocks.$clientService.httpAuthenticated.post.mockResolvedValue(
      mockHttpResponse(marker('vim-nav'))
    )
    await selectFile(wrapper, 'vim-nav.zip')
    await (wrapper.vm as unknown as { onConfirm: () => Promise<void> }).onConfirm()

    const [url, body] = mocks.$clientService.httpAuthenticated.post.mock.calls[0]
    expect(url).toBe('/web/extensions/upload')
    expect((body as FormData).get('id')).toBeNull()
    expect(((body as FormData).get('file') as File).name).toBe('vim-nav.zip')
    expect(useInstalledExtensionsStore().upsert).toHaveBeenCalled()
    expect(useMessages().showMessage).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'Installed. Refresh to apply.' })
    )
  })

  it('keeps the modal open and shows known errors inline', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const { wrapper, mocks } = getWrapper({})
    mocks.$clientService.httpAuthenticated.post.mockImplementation(() =>
      mockHttpError(409, { error: 'already_installed' })
    )
    await selectFile(wrapper, 'vim-nav.zip')
    await expect(
      (wrapper.vm as unknown as { onConfirm: () => Promise<void> }).onConfirm()
    ).rejects.toBeDefined()
    expect(wrapper.find(selectors.uploadError).text()).toBe(
      'An extension with this ID is already installed.'
    )
    expect(useMessages().showErrorMessage).not.toHaveBeenCalled()

    // picking another file clears the error
    await selectFile(wrapper, 'other.zip')
    expect(wrapper.find(selectors.uploadError).exists()).toBe(false)
  })

  it('shows unexpected errors as a message and closes', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const { wrapper, mocks } = getWrapper({})
    mocks.$clientService.httpAuthenticated.post.mockImplementation(() => mockHttpError(500, {}))
    await selectFile(wrapper, 'vim-nav.zip')
    await (wrapper.vm as unknown as { onConfirm: () => Promise<void> }).onConfirm()
    expect(useMessages().showErrorMessage).toHaveBeenCalledWith(
      expect.objectContaining({ desc: 'An unexpected error occurred.' })
    )
  })
})

const selectFile = async (wrapper: ReturnType<typeof getWrapper>['wrapper'], name: string) => {
  const input = wrapper.find(selectors.fileInput)
  const file = new File(['zip'], name, { type: 'application/zip' })
  Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
  await input.trigger('change')
}

const lastConfirmDisabled = (wrapper: ReturnType<typeof getWrapper>['wrapper']) => {
  const events = wrapper.emitted('update:confirmDisabled') || []
  return events.length ? events[events.length - 1][0] : undefined
}

function getWrapper(env: ExtensionEnv) {
  const mocks = defaultComponentMocks()
  const options = pluginOptions(env)
  const wrapper = mount(UploadExtensionModal, {
    props: { modal: mock<Modal>() },
    global: {
      plugins: [...defaultPluginsWithStore(options, env.installed || [])],
      mocks,
      provide: mocks
    }
  })
  return { wrapper, mocks }
}

import { defaultPlugins } from '@ownclouders/web-test-helpers'
import { Plugin } from 'vue'
const defaultPluginsWithStore = (
  options: ReturnType<typeof pluginOptions>,
  installed: string[]
): Plugin[] => [
  ...defaultPlugins(options),
  {
    install() {
      useInstalledExtensionsStore().extensions = installed.map(marker)
    }
  }
]
