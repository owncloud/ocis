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
  installName: '.upload-extension-name',
  installNameError: '.upload-extension-name-error'
}

describe('UploadExtensionModal', () => {
  it('has no id field', () => {
    const { wrapper } = getWrapper({})
    expect(wrapper.find('#upload-extension-id').exists()).toBe(false)
  })

  it('shows the name derived from the file name', async () => {
    const { wrapper } = getWrapper({})
    await selectFile(wrapper, 'Vim_Nav 1.0.zip')
    expect(wrapper.find(selectors.installName).text()).toContain('vim-nav-1-0')
    expect(lastConfirmDisabled(wrapper)).toBe(false)
  })

  it('disables submit without a file', () => {
    const { wrapper } = getWrapper({})
    expect(lastConfirmDisabled(wrapper)).toBe(true)
  })

  it('disables submit when the name is already installed', async () => {
    const { wrapper } = getWrapper({ installed: ['vim-nav'] })
    await selectFile(wrapper, 'vim-nav.zip')
    expect(lastConfirmDisabled(wrapper)).toBe(true)
    expect(wrapper.find(selectors.installNameError).text()).toBe(
      'An extension with this name is already installed.'
    )
  })

  it('disables submit when the name belongs to a built-in app', async () => {
    const { wrapper } = getWrapper({ apps: ['files'] })
    await selectFile(wrapper, 'files.zip')
    expect(lastConfirmDisabled(wrapper)).toBe(true)
  })

  it('allows unusable file names, the server falls back to the folder name', async () => {
    const { wrapper } = getWrapper({})
    await selectFile(wrapper, '___.zip')
    expect(wrapper.find(selectors.installName).exists()).toBe(false)
    expect(lastConfirmDisabled(wrapper)).toBe(false)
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

  it('shows a translated error on failure', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const { wrapper, mocks } = getWrapper({})
    mocks.$clientService.httpAuthenticated.post.mockImplementation(() =>
      mockHttpError(400, { error: 'invalid_archive' })
    )
    await selectFile(wrapper, 'vim-nav.zip')
    await (wrapper.vm as unknown as { onConfirm: () => Promise<void> }).onConfirm()
    expect(useMessages().showErrorMessage).toHaveBeenCalledWith(
      expect.objectContaining({ desc: 'The file is not a valid extension archive.' })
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
