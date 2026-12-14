import FileSideBar from '../../../../src/components/SideBar/FileSideBar.vue'
import { CollaboratorShare, LinkShare, Resource, SpaceResource } from '@ownclouders/web-client'
import { flushPromises } from '@vue/test-utils'
import { mock } from 'vitest-mock-extended'
import {
  defaultComponentMocks,
  defaultPlugins,
  RouteLocation,
  shallowMount
} from '../../../../src/testing'
import { defineComponent, ref } from 'vue'
import { useSelectedResources } from '../../../../src/composables/selection'
import {
  useAppsStore,
  useExtensionRegistry,
  useResourcesStore,
  useSharesStore
} from '../../../../src/composables/piniaStores'
import { AncestorMetaDataValue } from '../../../../src'

const InnerSideBarComponent = defineComponent({
  props: { availablePanels: { type: Array, required: true } },
  template: '<div id="foo"><slot name="rootHeader"></slot></div>'
})

vi.mock('../../../../src/composables/selection', () => ({ useSelectedResources: vi.fn() }))
vi.mock('../../../../src/composables/resources/useCanListVersions', () => ({
  useCanListVersions: () => ({ canListVersions: vi.fn() })
}))

const selectors = {
  sideBar: '.files-side-bar',
  fileInfoStub: 'file-info-stub',
  spaceInfoStub: 'space-info-stub'
}

describe('FileSideBar', () => {
  describe('isOpen', () => {
    it.each([true, false])(
      'should show or hide the sidebar according to the isOpen prop',
      (isOpen) => {
        const { wrapper } = createWrapper({ isOpen })
        expect(wrapper.find(selectors.sideBar).exists()).toBe(isOpen)
      }
    )
  })
  describe('file info header', () => {
    it('should show when one resource selected', async () => {
      const item = mock<Resource>({ path: '/someFolder' })
      const { wrapper } = createWrapper({ item })
      ;(wrapper.vm as any).loadedResource = item
      await wrapper.vm.$nextTick()
      expect(wrapper.find(selectors.fileInfoStub).exists()).toBeTruthy()
    })
    it('not show when no resource selected', () => {
      const { wrapper } = createWrapper()
      expect(wrapper.find(selectors.fileInfoStub).exists()).toBeFalsy()
    })
    it('should not show when selected resource is a project space', async () => {
      const item = mock<SpaceResource>({ path: '/someFolder', driveType: 'project' })
      const { wrapper } = createWrapper({ item })
      ;(wrapper.vm as any).loadedResource = item
      await wrapper.vm.$nextTick()
      expect(wrapper.find(selectors.fileInfoStub).exists()).toBeFalsy()
    })
  })
  describe('loaded resource in share locations', () => {
    const deferred = <T>() => {
      let resolve: (value: T) => void
      let reject: (reason?: unknown) => void
      const promise = new Promise<T>((res, rej) => {
        resolve = res
        reject = rej
      })
      return { promise, resolve, reject }
    }
    const resourceA = { id: 'a', path: '/a.txt', name: 'a.txt' } as Resource
    const resourceB = { id: 'b', path: '/b.txt', name: 'b.txt' } as Resource

    it('keeps the latest selection when an earlier file info request finishes last', async () => {
      const { wrapper, mocks, selectedResources } = createWrapper({
        item: resourceA,
        currentRouteName: 'files-shares-with-me'
      })
      const requestA = deferred<Resource>()
      const requestB = deferred<Resource>()
      mocks.$clientService.webdav.getFileInfo.mockReset()
      mocks.$clientService.webdav.getFileInfo
        .mockReturnValueOnce(requestA.promise)
        .mockReturnValueOnce(requestB.promise)

      // re-trigger the watcher for A, then switch to B before A has answered
      selectedResources.value = [{ ...resourceA }]
      await wrapper.vm.$nextTick()
      selectedResources.value = [resourceB]
      await wrapper.vm.$nextTick()

      requestB.resolve({ ...resourceB, tags: [] } as Resource)
      await flushPromises()
      requestA.resolve({ ...resourceA, tags: [] } as Resource)
      await flushPromises()

      expect((wrapper.vm as any).loadedResource.id).toBe(resourceB.id)
    })
    it('ignores a late failure of an earlier file info request', async () => {
      const { wrapper, mocks, selectedResources } = createWrapper({
        item: resourceA,
        currentRouteName: 'files-shares-with-me'
      })
      const requestA = deferred<Resource>()
      const requestB = deferred<Resource>()
      mocks.$clientService.webdav.getFileInfo.mockReset()
      mocks.$clientService.webdav.getFileInfo
        .mockReturnValueOnce(requestA.promise)
        .mockReturnValueOnce(requestB.promise)
      vi.spyOn(console, 'error').mockImplementation(() => undefined)

      selectedResources.value = [{ ...resourceA }]
      await wrapper.vm.$nextTick()
      selectedResources.value = [resourceB]
      await wrapper.vm.$nextTick()

      requestB.resolve({ ...resourceB, tags: [] } as Resource)
      await flushPromises()
      requestA.reject(new Error('failed'))
      await flushPromises()

      expect((wrapper.vm as any).loadedResource.id).toBe(resourceB.id)
    })
    it('keeps the loading state until the latest file info request is done', async () => {
      const { wrapper, mocks, selectedResources } = createWrapper({
        item: resourceA,
        currentRouteName: 'files-shares-with-me'
      })
      const requestA = deferred<Resource>()
      const requestB = deferred<Resource>()
      mocks.$clientService.webdav.getFileInfo.mockReset()
      mocks.$clientService.webdav.getFileInfo
        .mockReturnValueOnce(requestA.promise)
        .mockReturnValueOnce(requestB.promise)

      selectedResources.value = [{ ...resourceA }]
      await wrapper.vm.$nextTick()
      selectedResources.value = [resourceB]
      await wrapper.vm.$nextTick()

      requestA.resolve({ ...resourceA, tags: [] } as Resource)
      await flushPromises()
      expect((wrapper.vm as any).isMetaDataLoading).toBe(true)

      requestB.resolve({ ...resourceB, tags: [] } as Resource)
      await flushPromises()
      expect((wrapper.vm as any).isMetaDataLoading).toBe(false)
    })
  })
  describe('space info header', () => {
    it('should show when one project space resource selected', async () => {
      const item = mock<SpaceResource>({ path: '/someFolder', driveType: 'project' })
      const { wrapper } = createWrapper({ item })
      ;(wrapper.vm as any).loadedResource = item
      await wrapper.vm.$nextTick()
      expect(wrapper.find(selectors.spaceInfoStub).exists()).toBeTruthy()
    })
    it('not show when no resource selected', () => {
      const { wrapper } = createWrapper()
      expect(wrapper.find(selectors.spaceInfoStub).exists()).toBeFalsy()
    })
    it('should not show when selected resource is not a project space', async () => {
      const item = mock<Resource>({ path: '/someFolder' })
      const { wrapper } = createWrapper({ item })
      ;(wrapper.vm as any).loadedResource = item
      await wrapper.vm.$nextTick()
      expect(wrapper.find(selectors.spaceInfoStub).exists()).toBeFalsy()
    })
  })
  describe('loadSharesTask', () => {
    it('sets the loading state correctly', async () => {
      const resource = mock<Resource>()
      const { wrapper } = createWrapper()

      const { setLoading } = useSharesStore()
      await (wrapper.vm as any).loadSharesTask.perform(resource)

      expect(setLoading).toHaveBeenCalledTimes(2)
    })
    it('sets direct collaborator and link shares', async () => {
      const resource = mock<Resource>()

      const collaboratorShare = { id: '1', role: {} } as unknown as CollaboratorShare
      const linkShare = { id: '2' } as unknown as LinkShare

      const mockedResponse = {
        shares: [collaboratorShare, linkShare],
        allowedActions: [],
        allowedRoles: []
      }

      const { wrapper } = createWrapper({ mockedResponse })

      const { setCollaboratorShares, setLinkShares } = useSharesStore()
      await (wrapper.vm as any).loadSharesTask.perform(resource)

      expect(setCollaboratorShares).toHaveBeenCalledWith([expect.anything()])
      expect(setLinkShares).toHaveBeenCalledWith([expect.anything()])
    })
    it('sets indirect shares', async () => {
      const resource = mock<Resource>()

      const collaboratorShare = { id: '1', role: {} } as unknown as CollaboratorShare
      const mockedResponse = {
        shares: [collaboratorShare],
        allowedActions: [],
        allowedRoles: []
      }
      const { wrapper } = createWrapper({ mockedResponse })

      const resourcesStore = useResourcesStore()
      resourcesStore.ancestorMetaData = { '/foo': mock<AncestorMetaDataValue>({ id: '1' }) }

      await (wrapper.vm as any).loadSharesTask.perform(resource)

      expect(
        wrapper.vm.$clientService.graphAuthenticated.permissions.listPermissions
      ).toHaveBeenCalledTimes(2)
    })
    it('loads available external share roles if the ocm app is enabled', async () => {
      const resource = mock<Resource>()
      const { wrapper, mocks } = createWrapper()

      const { isAppEnabled } = useAppsStore()
      vi.mocked(isAppEnabled).mockReturnValue(true)
      await (wrapper.vm as any).loadSharesTask.perform(resource)

      expect(
        mocks.$clientService.graphAuthenticated.permissions.listPermissions
      ).toHaveBeenCalledTimes(2)
    })

    it('should load ancestor meta data to get indirect shares when on search page', async () => {
      const resource = mock<Resource>()
      const { wrapper, mocks } = createWrapper({ currentRouteName: 'files-common-search' })
      const { loadAncestorMetaData } = useResourcesStore()

      await (wrapper.vm as any).loadSharesTask.perform(resource)
      expect(loadAncestorMetaData).toHaveBeenCalled()
    })

    describe('cache', () => {
      it('is being used in non-flat file lists', async () => {
        const resource = mock<Resource>()
        const { wrapper, mocks } = createWrapper()

        const sharesStore = useSharesStore()
        sharesStore.collaboratorShares = [mock<CollaboratorShare>()]

        await (wrapper.vm as any).loadSharesTask.perform(resource)

        expect(sharesStore.setCollaboratorShares).toHaveBeenCalledWith([expect.anything()])
      })
      it('is not being used in flat file lists', async () => {
        const resource = mock<Resource>()
        const { wrapper, mocks } = createWrapper({ currentRouteName: 'files-shares-with-me' })

        const sharesStore = useSharesStore()
        sharesStore.collaboratorShares = [mock<CollaboratorShare>()]

        await (wrapper.vm as any).loadSharesTask.perform(resource)

        expect(sharesStore.setCollaboratorShares).toHaveBeenCalledWith([])
      })
      it('is not being used on projects overview', async () => {
        const resource = mock<Resource>()
        const { wrapper, mocks } = createWrapper({ currentRouteName: 'files-spaces-projects' })

        const sharesStore = useSharesStore()
        sharesStore.collaboratorShares = [mock<CollaboratorShare>()]

        await (wrapper.vm as any).loadSharesTask.perform(resource)

        expect(sharesStore.setCollaboratorShares).toHaveBeenCalledWith([])
      })
    })
    describe('loadVersionsTask', () => {
      beforeEach(() => {
        vi.mock('../../../../src/composables/resources/useCanListVersions', () => ({
          useCanListVersions: () => ({ canListVersions: vi.fn().mockReturnValue(true) })
        }))
      })

      it('is called when resource is selected and sidebar is opened', () => {
        const resource = mock<Resource>({ id: 'some-image', path: '/someImage.jpg' })
        const { mocks } = createWrapper({
          item: resource
        })

        expect(mocks.$clientService.webdav.listFileVersions).toHaveBeenCalledWith('some-image', {
          signal: expect.any(AbortSignal)
        })
      })

      it('is not called if resource is selected and sidebar is not opened', () => {
        const resource = mock<Resource>({ id: 'some-image', path: '/someImage.jpg' })
        const { mocks } = createWrapper({
          item: resource,
          isOpen: false
        })

        expect(mocks.$clientService.webdav.listFileVersions).not.toHaveBeenCalled()
      })
    })
  })
})

function createWrapper({
  item = undefined,
  isOpen = true,
  currentRouteName = 'files-spaces-generic',
  space = undefined,
  mockedResponse = {
    shares: [],
    allowedActions: [],
    allowedRoles: []
  }
}: {
  item?: Resource
  isOpen?: boolean
  currentRouteName?: string
  space?: SpaceResource
  mockedResponse?: {
    shares: any
    allowedActions: any
    allowedRoles: any
  }
} = {}) {
  const plugins = defaultPlugins()

  const { requestExtensions } = useExtensionRegistry()
  vi.mocked(requestExtensions).mockReturnValue([])

  const useSelectedResourcesMock = mock<ReturnType<typeof useSelectedResources>>()
  const selectedResources = ref<Resource[]>(item ? [item] : [])
  useSelectedResourcesMock.selectedResources = selectedResources
  vi.mocked(useSelectedResources).mockReturnValue(useSelectedResourcesMock)

  const mocks = defaultComponentMocks({
    currentRoute: mock<RouteLocation>({ name: currentRouteName })
  })
  mocks.$clientService.graphAuthenticated.permissions.listPermissions.mockResolvedValue(
    mockedResponse
  )
  return {
    mocks,
    selectedResources,
    wrapper: shallowMount(FileSideBar, {
      props: {
        isOpen,
        space
      },
      global: {
        plugins,
        renderStubDefaultSlot: true,
        stubs: {
          InnerSideBar: InnerSideBarComponent
        },
        mocks,
        provide: mocks
      }
    })
  }
}
