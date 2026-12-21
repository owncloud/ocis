import { DateTime } from 'luxon'
import ResourceTable from '../../../../src/components/FilesList/ResourceTable.vue'
import {
  extractDomSelector,
  IncomingShareResource,
  OutgoingShareResource,
  Resource,
  ShareTypes,
  SpaceResource
} from '@ownclouders/web-client'
import { defaultPlugins, mount, PartialComponentProps } from '../../../../src/testing'
import {
  CapabilityStore,
  useResourceDragStore,
  useResourcesStore,
  WebThemeType
} from '../../../../src/composables/piniaStores'
import { useCanBeOpenedWithSecureView } from '../../../../src/composables/resources'
import { displayPositionedDropdown } from '../../../../src/helpers/contextMenuDropdown'
import { eventBus } from '../../../../src/services/eventBus'
import { mock } from 'vitest-mock-extended'
import { computed } from 'vue'
import { Identity } from '@ownclouders/web-client/graph/generated'
import { describe } from 'vitest'
import { useFileActionsRename } from '../../../../src/composables/actions/files'
import { useSpaceActionsRename } from '../../../../src/composables/actions'
import { FileAction, SpaceAction } from '../../../../src/composables/actions/types'
import { ResourceIndicator } from '../../../../src/helpers/statusIndicators'

const mockUseEmbedMode = vi.fn().mockReturnValue({
  isLocationPicker: computed(() => false),
  isFilePicker: computed(() => false),
  isEnabled: computed(() => false)
})

vi.mock('../../../../src/helpers/contextMenuDropdown')
vi.mock('../../../../src/composables/embedMode', () => ({
  useEmbedMode: vi.fn().mockImplementation(() => mockUseEmbedMode())
}))

vi.mock('../../../../src/composables/resources', async (importOriginal) => ({
  ...(await importOriginal<any>()),
  useCanBeOpenedWithSecureView: vi.fn()
}))

vi.mock('../../../../src/composables/actions/files', async (importOriginal) => ({
  ...(await importOriginal<any>()),
  useFileActionsRename: vi.fn(),
  useFileActions: vi.fn().mockReturnValue({
    getDefaultAction: vi.fn().mockReturnValue({ handler: vi.fn() })
  })
}))

vi.mock('../../../../src/composables/actions', async (importOriginal) => ({
  ...(await importOriginal<any>()),
  useSpaceActionsRename: vi.fn()
}))

const router = {
  push: vi.fn(),
  afterEach: vi.fn(),
  currentRoute: {
    name: 'some-route-name',
    query: {},
    params: {
      driveAliasAndItem: ''
    }
  },
  resolve: (r: { name: string }) => {
    return { href: r.name }
  }
}

const getCurrentDate = () => {
  return DateTime.fromJSDate(new Date()).minus({ days: 1 }).toFormat('EEE, dd MMM yyyy HH:mm:ss')
}

const tagColorsList = Array.from(
  { length: 30 },
  (_, i) => `#${i.toString(16).padStart(2, '0').repeat(3)}`
)

const fields = ['name', 'size', 'mdate', 'sdate', 'ddate', 'actions', 'sharedBy', 'sharedWith']

const sharedWith = [
  {
    id: 'bob',
    displayName: 'Bob',
    shareType: ShareTypes.user.value
  },
  {
    id: 'marie',
    displayName: 'Marie',
    shareType: ShareTypes.user.value
  },
  {
    id: 'john',
    displayName: 'John Richards Emperor of long names',
    shareType: ShareTypes.user.value
  }
] as Array<{ shareType: number } & Identity>

const owner = {
  id: 'bob',
  displayName: 'Bob'
} as Resource['owner']

const sharedBy = [
  {
    id: 'bob',
    displayName: 'Bob'
  }
] as Identity[]

const indicators = [
  {
    id: 'files-sharing',
    label: 'Shared with other people',
    icon: 'group',
    handler: (resource) => alert(`Resource: ${resource.name}`)
  },
  {
    id: 'file-link',
    label: 'Shared via link',
    icon: 'link'
  }
] as ResourceIndicator[]

const resourcesWithAllFields = [
  {
    id: 'forest',
    spaceId: '1',
    driveId: 'forest',
    name: 'forest.jpg',
    path: 'images/nature/forest.jpg',
    extension: 'jpg',
    thumbnail: 'https://cdn.pixabay.com/photo/2015/09/09/16/05/forest-931706_960_720.jpg',
    indicators,
    isFolder: false,
    type: 'file',
    tags: ['space', 'tag', 'moon'],
    size: '111000234',
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    ddate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('forest'),
    canDownload: () => true
  },
  {
    id: 'notes',
    spaceId: '1',
    driveId: 'notes',
    name: 'notes.txt',
    path: '/Documents/notes.txt',
    extension: 'txt',
    indicators,
    isFolder: false,
    type: 'file',
    size: 'big',
    tags: ['space', 'tag'],
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('notes'),
    canDownload: () => true
  },
  {
    id: 'documents',
    spaceId: '1',
    driveId: 'documents',
    name: 'Documents',
    path: '/Documents',
    isFolder: true,
    type: 'folder',
    size: '-1',
    tags: [],
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('documents'),
    canDownload: () => true,
    canListVersions: () => true
  },
  {
    id: 'another-one==',
    driveId: 'another-one==',
    name: 'Another one',
    path: '/Another one',
    isFolder: true,
    type: 'folder',
    size: '237895',
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    tags: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('another-one=='),
    canDownload: () => true,
    canListVersions: () => true
  },
  {
    id: 'in-delete-queue==',
    driveId: 'another-one==',
    name: 'In delete queue',
    path: '/In delete queue',
    isFolder: true,
    type: 'folder',
    size: '237895',
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    tags: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('in-delete-queue=='),
    canDownload: () => true,
    canListVersions: () => true
  }
] as IncomingShareResource[]

const processingResourcesWithAllFields = [
  {
    id: 'rainforest',
    driveId: 'rainforest',
    name: 'rainforest.jpg',
    path: 'images/nature/rainforest.jpg',
    extension: 'jpg',
    thumbnail: 'https://cdn.pixabay.com/photo/2015/09/09/16/05/forest-931706_960_720.jpg',
    indicators,
    isFolder: false,
    type: 'file',
    tags: ['space', 'tag', 'moon'],
    size: '111000234',
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    ddate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('forest'),
    canDownload: () => true,
    canListVersions: () => true,
    processing: true,
    spaceId: '1'
  },
  {
    id: 'personalnotes',
    driveId: 'personalnotes',
    name: 'personalnotes.txt',
    path: '/Documents/personalnotes.txt',
    extension: 'txt',
    isFolder: false,
    type: 'file',
    size: 'big',
    tags: ['space', 'tag'],
    mdate: getCurrentDate(),
    sdate: getCurrentDate(),
    owner,
    sharedBy,
    sharedWith,
    hidden: false,
    syncEnabled: true,
    outgoing: false,
    shareRoles: [],
    sharePermissions: [],
    shareTypes: [],
    canRename: vi.fn(),
    getDomSelector: () => extractDomSelector('notes'),
    canDownload: () => true,
    canListVersions: () => true,
    processing: true,
    spaceId: '1'
  }
] as IncomingShareResource[]

describe('ResourceTable', () => {
  it('displays all known fields of the resources', () => {
    const { wrapper } = getMountedWrapper()
    for (const field of fields) {
      expect(wrapper.findAll('.oc-table-header-cell-' + field).length).toEqual(1)
      expect(wrapper.findAll('.oc-table-data-cell-' + field).length).toEqual(
        resourcesWithAllFields.length
      )
    }
  })

  it('accepts resourceDomId closure', () => {
    const { wrapper } = getMountedWrapper({
      props: {
        resourceDomSelector: (resource: Resource) => ['custom', resource.getDomSelector()].join('-')
      }
    })
    resourcesWithAllFields.slice(0, -1).forEach((resource) => {
      ;['.oc-tbody-tr', '#resource-table-select', '#context-menu-drop'].forEach((baseSelector) => {
        expect(
          wrapper.find([baseSelector, 'custom', resource.getDomSelector()].join('-')).exists()
        ).toBeTruthy()
      })
    })
  })

  it('formats the resource size to a human readable format', () => {
    const { wrapper } = getMountedWrapper()
    expect(wrapper.find('.oc-tbody-tr-forest .oc-table-data-cell-size').text()).toEqual('111 MB')
    expect(wrapper.find('.oc-tbody-tr-documents .oc-table-data-cell-size').text()).toEqual('--')
    expect(wrapper.find('.oc-tbody-tr-notes .oc-table-data-cell-size').text()).toEqual('?')
  })

  it('includes selected rows from other pages and clears the drag on dragend', async () => {
    const file = mock<Resource>({ id: '1', type: 'file' })
    const folder = mock<Resource>({ id: '2', type: 'folder' })
    const { wrapper } = getMountedWrapper({
      resources: [file],
      props: { dragDrop: true, selectedIds: [folder.id] }
    })
    const store = useResourcesStore()
    store.resources = [file, folder]
    store.selectedIds = [folder.id]
    const drag = useResourceDragStore()
    const row = wrapper.get('[data-item-id="1"]')
    await row.trigger('dragstart', { dataTransfer: { setDragImage: vi.fn(), setData: vi.fn() } })
    expect(drag.start).toHaveBeenCalledWith(expect.anything(), wrapper.props('space'), [
      file,
      folder
    ])
    await row.trigger('dragend')
    expect(drag.clear).toHaveBeenCalled()
  })

  it('cancels the drag without reselecting a row queued for deletion', async () => {
    const file = mock<Resource>({ id: '1', type: 'file' })
    const { wrapper } = getMountedWrapper({ resources: [file], props: { dragDrop: true } })
    const store = useResourcesStore()
    store.deleteQueue = [file.id]
    const event = new Event('dragstart', { bubbles: true, cancelable: true })
    Object.defineProperty(event, 'dataTransfer', {
      value: { setDragImage: vi.fn(), setData: vi.fn() }
    })
    wrapper.get('[data-item-id="1"]').element.dispatchEvent(event)
    await wrapper.vm.$nextTick()
    expect(event.defaultPrevented).toBe(true)
    expect(useResourceDragStore().start).not.toHaveBeenCalled()
    expect(store.toggleSelection).not.toHaveBeenCalled()
  })

  describe('resource selection', () => {
    it('adds resources to selection model via checkboxes', async () => {
      const { wrapper } = getMountedWrapper()
      await wrapper.find('.resource-table-select-all .oc-checkbox').trigger('click')
      await wrapper.find('.oc-tbody-tr-documents .oc-checkbox').trigger('click')
      expect(wrapper.emitted('update:selectedIds').length).toBe(2)
    })
    it('does not add resources that are disabled to selection model via checkboxes', async () => {
      const { wrapper } = getMountedWrapper({ addProcessingResources: true })
      await wrapper.find('.resource-table-select-all .oc-checkbox').trigger('click')
      expect(wrapper.emitted('update:selectedIds')[0][0]).not.toContain(
        processingResourcesWithAllFields[0].id
      )
      expect(wrapper.emitted('update:selectedIds')[0][0]).not.toContain(
        processingResourcesWithAllFields[1].id
      )
    })
    it('should replace checkbox with spinner when resource is in delete queue', () => {
      const { wrapper } = getMountedWrapper()
      expect(wrapper.find('.oc-tbody-tr-in-delete-queue .oc-checkbox').exists()).toBe(false)
      expect(wrapper.find('.oc-tbody-tr-in-delete-queue .oc-spinner').exists()).toBe(true)
    })
    it('publishes a shift-click event instead of toggling when shift is held on a checkbox', async () => {
      const { wrapper } = getMountedWrapper()
      const publishSpy = vi.spyOn(eventBus, 'publish')
      await wrapper.find('.oc-tbody-tr-documents .oc-checkbox').trigger('click', { shiftKey: true })
      expect(publishSpy).toHaveBeenCalledWith(
        'app.files.list.clicked.shift',
        expect.objectContaining({ resource: expect.objectContaining({ id: 'documents' }) })
      )
      expect(wrapper.emitted('update:selectedIds')).toBeUndefined()
    })
    it('publishes a meta-click event instead of toggling when meta is held on a checkbox', async () => {
      const { wrapper } = getMountedWrapper()
      const publishSpy = vi.spyOn(eventBus, 'publish')
      await wrapper.find('.oc-tbody-tr-documents .oc-checkbox').trigger('click', { metaKey: true })
      expect(publishSpy).toHaveBeenCalledWith(
        'app.files.list.clicked.meta',
        expect.objectContaining({ id: 'documents' })
      )
      expect(wrapper.emitted('update:selectedIds')).toBeUndefined()
    })

    describe('all rows already selected', () => {
      it('de-selects all resources via the select-all checkbox', async () => {
        const { wrapper } = getMountedWrapper({
          props: {
            selectedIds: resourcesWithAllFields.map((resource) => resource.id),
            resources: resourcesWithAllFields.slice(0, -1)
          }
        })

        await wrapper.find('.resource-table-select-all .oc-checkbox').trigger('click')
        expect(wrapper.emitted<string>('update:selectedIds')[0][0].length).toBe(0)
      })
    })

    describe('embed mode file types', () => {
      it('does not set folders disabled ', async () => {
        mockUseEmbedMode.mockReturnValue({
          isEnabled: computed(() => true),
          fileTypes: computed(() => ['txt'])
        })

        const { wrapper } = getMountedWrapper()
        const trFolder = await wrapper.find('.oc-tbody-tr-documents')
        expect(trFolder.attributes('class').includes('oc-table-disabled')).toBeFalsy()
      })
      it('sets files disabled if does not occur in it', async () => {
        mockUseEmbedMode.mockReturnValue({
          isEnabled: computed(() => true),
          fileTypes: computed(() => ['txt'])
        })

        const { wrapper } = getMountedWrapper()
        const trTxt = await wrapper.find('.oc-tbody-tr-notes')
        const trJpg = await wrapper.find('.oc-tbody-tr-forest')
        expect(trTxt.attributes('class').includes('oc-table-disabled')).toBeFalsy()
        expect(trJpg.attributes('class').includes('oc-table-disabled')).toBeTruthy()
      })
    })

    describe('embed mode location target', () => {
      it('should not hide checkboxes when embed mode does not have location as target', () => {
        mockUseEmbedMode.mockReturnValue({
          isLocationPicker: computed(() => false)
        })

        const { wrapper } = getMountedWrapper()

        expect(wrapper.find('.resource-table-select-all').exists()).toBe(true)
        expect(wrapper.find('.resource-table-select-all .oc-checkbox').exists()).toBe(true)
      })
      it('should not hide checkboxes when embed mode does not have file as target', () => {
        mockUseEmbedMode.mockReturnValue({
          isFilePicker: computed(() => false)
        })

        const { wrapper } = getMountedWrapper()

        expect(wrapper.find('.resource-table-select-all').exists()).toBe(true)
        expect(wrapper.find('.resource-table-select-all .oc-checkbox').exists()).toBe(true)
      })

      it('should hide checkboxes when embed mode has location as target', () => {
        mockUseEmbedMode.mockReturnValue({
          isLocationPicker: computed(() => true)
        })

        const { wrapper } = getMountedWrapper()

        expect(wrapper.find('.resource-table-select-all').exists()).toBe(false)
        expect(wrapper.find('.resource-table-select-all .oc-checkbox').exists()).toBe(false)
      })
      it('should hide checkboxes when embed mode has file as target', () => {
        mockUseEmbedMode.mockReturnValue({
          isFilePicker: computed(() => true)
        })

        const { wrapper } = getMountedWrapper()

        expect(wrapper.find('.resource-table-select-all').exists()).toBe(false)
        expect(wrapper.find('.resource-table-select-all .oc-checkbox').exists()).toBe(false)
      })
    })
  })

  describe('resource activation', () => {
    it('emits fileClick upon clicking on a resource name', async () => {
      const { wrapper } = getMountedWrapper()
      const tr = await wrapper.find('.oc-tbody-tr-forest .oc-resource-name')
      await tr.trigger('click')

      expect(
        wrapper.emitted<{ resources: Resource[] }[]>('fileClick')[0][0].resources[0].name
      ).toMatch('forest.jpg')
    })

    it('does not emit fileClick upon clicking on a disabled resource name', async () => {
      const { wrapper } = getMountedWrapper({ addProcessingResources: true })
      const tr = await wrapper.find('.oc-tbody-tr-rainforest .oc-resource-name')
      await tr.trigger('click')

      expect(wrapper.emitted().fileClick).toBeUndefined()
    })

    it('does not emit fileClick upon clicking on a resource when embed mode is enabled', async () => {
      mockUseEmbedMode.mockReturnValue({
        isEnabled: computed(() => true)
      })
      const { wrapper } = getMountedWrapper()
      const tr = await wrapper.find('.oc-tbody-tr-forest .oc-resource-name')
      await tr.trigger('click')
      expect(wrapper.emitted().fileClick).toBeUndefined()
    })

    it('does not emit fileClick event if file can not be opened via secure view', async () => {
      const { wrapper } = getMountedWrapper({
        canBeOpenedWithSecureView: false,
        resources: [
          {
            ...resourcesWithAllFields[0],
            isFolder: false,
            canDownload: () => false
          }
        ]
      })
      const tr = await wrapper.find('.oc-tbody-tr-forest .oc-resource-name')
      await tr.trigger('click')
      expect(wrapper.emitted().fileClick).toBeUndefined()
    })

    it('should emit "fileClick" when psec file is clicked', async () => {
      const resource = mock<Resource>({
        id: 'psec-file',
        name: 'psec-file.psec',
        path: '/psec-file.psec',
        remoteItemPath: '/psec-file.psec',
        canDownload: () => false,
        isFolder: false,
        getDomSelector: () => extractDomSelector('psec-file')
      })

      const { wrapper } = getMountedWrapper({
        canBeOpenedWithSecureView: false,
        resources: [resource]
      })
      await wrapper.find('.oc-tbody-tr-psec-file .oc-resource-name').trigger('click')

      expect(
        wrapper.emitted<{ resources: Resource[] }[]>('fileClick')[0][0].resources[0].name
      ).toMatch('psec-file.psec')
    })

    it('does not link a password-protected folder without a resolvable link', async () => {
      const resource = mock<OutgoingShareResource>({
        id: 'secret',
        name: 'secret',
        path: '/.PasswordProtectedFolders/projects/Personal/secret',
        isFolder: true,
        type: 'folder',
        getDomSelector: () => extractDomSelector('secret')
      })
      resource.outgoing = true
      resource.sharedWith = []
      resource.shareLinks = []

      const { wrapper } = getMountedWrapper({ resources: [resource] })
      const row = wrapper.find('.oc-tbody-tr-secret')
      await row.find('.oc-resource-name').trigger('click')

      expect(row.find('.oc-resource-link').exists()).toBeFalsy()
      expect(wrapper.emitted().fileClick).toBeUndefined()
    })
  })

  describe('resource details', () => {
    it('emits select event when clicking on the row', async () => {
      const { wrapper } = getMountedWrapper()
      const setLastSelectedIdSpy = vi.spyOn(useResourcesStore(), 'setLastSelectedId')
      const tableRow = await wrapper.find('.oc-tbody-tr-forest .oc-table-data-cell-size')
      await tableRow.trigger('click')
      expect(wrapper.emitted('update:selectedIds')).toBeTruthy()
      expect(setLastSelectedIdSpy).toHaveBeenCalledWith('forest')
    })

    it('does not emit select event when clicking on the row of a disabled resource', async () => {
      const { wrapper } = getMountedWrapper({ addProcessingResources: true })
      const tableRow = await wrapper.find('.oc-tbody-tr-rainforest .oc-table-data-cell-size')
      await tableRow.trigger('click')

      expect(wrapper.emitted('update:selectedIds')).toBeUndefined()
    })

    it('should disable resource when it is in delete queue', () => {
      const { wrapper } = getMountedWrapper()
      expect(wrapper.find('.oc-tbody-tr-in-delete-queue.oc-table-disabled').exists()).toBe(true)
    })

    it('should not emit select event when clicking on the row of an already selected resource', async () => {
      const { wrapper } = getMountedWrapper({ props: { selectedIds: ['forest'] } })
      const tableRow = wrapper.find('.oc-tbody-tr-forest .oc-table-data-cell-size')
      await tableRow.trigger('click')

      expect(wrapper.emitted('update:selectedIds')).toBeUndefined()
    })
  })

  describe('context menu', () => {
    it('emits select event on contextmenu click', async () => {
      const spyDisplayPositionedDropdown = vi.mocked(displayPositionedDropdown)
      const { wrapper } = getMountedWrapper()
      await wrapper.find('.oc-tbody-tr').trigger('contextmenu')
      expect(wrapper.emitted('update:selectedIds').length).toBe(1)
      expect(spyDisplayPositionedDropdown).toHaveBeenCalledTimes(1)
    })

    it('does not emit select event on contextmenu click of disabled resource', async () => {
      const spyDisplayPositionedDropdown = vi.mocked(displayPositionedDropdown)
      const { wrapper } = getMountedWrapper({ addProcessingResources: true })
      await wrapper.find('.oc-tbody-tr-rainforest').trigger('contextmenu')
      expect(wrapper.emitted('update:selectedIds')).toBeUndefined()
      expect(spyDisplayPositionedDropdown).not.toHaveBeenCalled()
    })

    it('emits select event on clicking the three-dot icon in table row', async () => {
      const spyDisplayPositionedDropdown = vi.mocked(displayPositionedDropdown)
      const { wrapper } = getMountedWrapper()
      await wrapper
        .find('.oc-table-data-cell-actions .resource-table-btn-action-dropdown')
        .trigger('click')
      expect(wrapper.emitted('update:selectedIds').length).toBe(1)
      expect(spyDisplayPositionedDropdown).toHaveBeenCalledTimes(1)
    })

    it('does not show the three-dot icon in table row of a disabled resource', () => {
      const { wrapper } = getMountedWrapper({ addProcessingResources: true })
      expect(
        wrapper
          .find(
            '.oc-tbody-tr-rainforest .oc-table-data-cell-actions .resource-table-btn-action-dropdown'
          )
          .exists()
      ).toBeFalsy()
    })

    it('removes invalid chars from item ids for usage in html template', async () => {
      const { wrapper } = getMountedWrapper()
      const contextMenuTriggers = await wrapper.findAll('.resource-table-btn-action-dropdown')
      for (let i = 0; i < contextMenuTriggers.length; i++) {
        const id = contextMenuTriggers.at(i).attributes().id
        expect(id).not.toBeUndefined()
        expect(id).toEqual(expect.not.stringContaining('='))
      }
    })
  })

  describe('hover effect', () => {
    it('is disabled by default', () => {
      const { wrapper } = getMountedWrapper({ props: { hover: false } })
      expect(wrapper.find('table').attributes('class')).not.toContain('oc-table-hover')
    })

    it('can be enabled', () => {
      const { wrapper } = getMountedWrapper({ props: { hover: true } })
      expect(wrapper.find('table').attributes('class')).toContain('oc-table-hover')
    })
  })

  describe('tags', () => {
    describe('inline', () => {
      it.each([
        { tags: [], tagCount: 0 },
        { tags: ['1'], tagCount: 1 },
        { tags: ['1', '2'], tagCount: 2 },
        { tags: ['1', '2', '3'], tagCount: 2 },
        { tags: ['1', '2', '3', '4'], tagCount: 2 }
      ])('render 2 tags max', (data) => {
        const { tags, tagCount } = data
        const resource = mock<Resource>({ id: '1', tags })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const resourceRow = wrapper.find(`[data-item-id="${resource.id}"]`)
        // Count visible tags: iterate through tag wrappers and skip those inside oc-drop
        const cell = resourceRow.find('.oc-table-data-cell-tags')
        const allWrappers = cell.findAll('.resource-table-tag-wrapper')
        const visibleWrappers = allWrappers.filter((w) => !w.element.closest('.oc-drop'))
        expect(visibleWrappers.length).toBe(tagCount)
      })
      it('render router link if user is authenticated', () => {
        const resource = mock<Resource>({ id: '1', tags: ['1'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const resourceRow = wrapper.find(`[data-item-id="${resource.id}"]`)
        expect(resourceRow.find('.resource-table-tag-wrapper').element.tagName).toEqual(
          'ROUTER-LINK-STUB'
        )
      })
      it('do not render router link if user is not authenticated', () => {
        const resource = mock<Resource>({ id: '1', tags: ['1'] })
        const { wrapper } = getMountedWrapper({
          props: { resources: [resource] },
          userContextReady: false
        })
        const resourceRow = wrapper.find(`[data-item-id="${resource.id}"]`)
        expect(resourceRow.find('.resource-table-tag-wrapper').element.tagName).toEqual('SPAN')
      })

      it('fills a chip from the theme slot its tag name hashes to', () => {
        // The wiring under test is name -> slot -> theme css vars; which slot a name lands on is
        // pinned in the `hashToIndex` specs, so this only asserts the chip takes both halves of
        // one slot's pair, and that the overflow counter stays a plain badge.
        const resource = mock<Resource>({ id: '1', tags: ['physics', 'invoice', 'spare'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const cell = wrapper.find(`[data-item-id="${resource.id}"] .oc-table-data-cell-tags`)

        const style = cell.find('.resource-table-tag').attributes('style')
        const slot = /--oc-color-tag-(\d+)\)/.exec(style)?.[1]
        expect(slot).toBeDefined()
        expect(style).toContain(`background-color: var(--oc-color-tag-${slot})`)
        expect(style).toContain(`color: var(--oc-color-tag-${slot}-text, currentColor)`)

        expect(cell.find('.resource-table-tag-more').attributes('style')).toBeUndefined()
      })

      it('keeps the price-tag-3 icon and the rounded corners of the chip', () => {
        const resource = mock<Resource>({ id: '1', tags: ['physics'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const cell = wrapper.find(`[data-item-id="${resource.id}"] .oc-table-data-cell-tags`)

        expect(cell.find('.resource-table-tag').classes()).toContain('oc-tag-rounded')

        // OcIcon renders the svg through inline-svg, which resolves to nothing in the test
        // environment, so the icon name is only observable on the component's props.
        const iconNames = cell
          .findAllComponents({ name: 'OcIcon' })
          .map((icon) => icon.props('name'))
        expect(iconNames).toContain('price-tag-3')
      })
    })
    describe('"more"-button', () => {
      it.each([
        { tags: [], renderButton: false },
        { tags: ['1'], renderButton: false },
        { tags: ['1', '2'], renderButton: false },
        { tags: ['1', '2', '3'], renderButton: true },
        { tags: ['1', '2', '3', '4'], renderButton: true }
      ])('does only render when the resource has 3 tags or more', (data) => {
        const { tags, renderButton } = data
        const resource = mock<Resource>({ id: '1', tags })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const resourceRow = wrapper.find(`[data-item-id="${resource.id}"]`)
        expect(resourceRow.find('.resource-table-tag-more').exists()).toBe(renderButton)
      })
      it('renders the more button as a focusable button', () => {
        const resource = mock<Resource>({ id: '1', tags: ['1', '2', '3'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const resourceRow = wrapper.find(`[data-item-id="${resource.id}"]`)
        const moreButton = resourceRow.find('.resource-table-tag-more')
        expect(moreButton.exists()).toBe(true)
        // OcTag renders as a button element when type='button' is set
        expect(moreButton.element.tagName).toBe('BUTTON')
        expect(moreButton.attributes('aria-label')).toBeTruthy()
      })

      it('keeps the visible "+ N" inside the accessible name', () => {
        const resource = mock<Resource>({ id: '1', tags: ['1', '2', '3', '4'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const moreButton = wrapper.find(`[data-item-id="${resource.id}"] .resource-table-tag-more`)

        expect(moreButton.text()).toBe('+ 2')
        expect(moreButton.attributes('aria-label')).toContain('+ 2')
      })

      it('announces the overflow button as a disclosure and follows the popover state', async () => {
        const resource = mock<Resource>({ id: '1', tags: ['1', '2', '3'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const row = wrapper.find(`[data-item-id="${resource.id}"]`)
        const drop = row.findComponent({ name: 'OcDrop' })

        expect(drop.props('mode')).toBe('click')

        expect(row.find('.resource-table-tag-more').attributes('aria-haspopup')).toBe('true')
        expect(row.find('.resource-table-tag-more').attributes('aria-expanded')).toBe('false')

        await drop.vm.$emit('showDrop')
        expect(row.find('.resource-table-tag-more').attributes('aria-expanded')).toBe('true')

        await drop.vm.$emit('hideDrop')
        expect(row.find('.resource-table-tag-more').attributes('aria-expanded')).toBe('false')
      })

      it('does not select the row when the overflow button is clicked', async () => {
        const resource = mock<Resource>({ id: '1', tags: ['1', '2', '3'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })

        await wrapper
          .find(`[data-item-id="${resource.id}"] .resource-table-tag-more`)
          .trigger('click')

        expect(wrapper.emitted('update:selectedIds')).toBeUndefined()
      })

      it('marks the overflow popover so it can be sized to the tags it holds', () => {
        // `OcDrop` is a fixed 300px wide, which leaves most of the popover empty when the
        // overflow holds a single short tag. The class is what the stylesheet hangs the
        // content-sized width and the left alignment on — jsdom computes no layout, so the
        // class is all a unit test can observe.
        const resource = mock<Resource>({ id: '1', tags: ['1', '2', '3'] })
        const { wrapper } = getMountedWrapper({ props: { resources: [resource] } })
        const drop = wrapper.find(`[data-item-id="${resource.id}"] .oc-drop`)
        expect(drop.exists()).toBe(true)
        expect(drop.classes()).toContain('resource-table-tag-overflow')
      })
    })
  })
  describe('"shared with" field', () => {
    it('only displays authenticated shares', () => {
      const resource = mock<OutgoingShareResource>({ id: '1' })
      resource.sharedWith = [
        {
          id: 'bob',
          displayName: 'Bob',
          shareType: ShareTypes.user.value
        },
        { displayName: 'Link', shareType: ShareTypes.link.value }
      ]

      const { wrapper } = getMountedWrapper({ resources: [resource] })

      expect(wrapper.find('.resource-table-shared-with').exists()).toBeTruthy()
      expect(wrapper.findAll('.resource-table-shared-with .oc-avatar').length).toBe(1)
    })
  })
  describe('"shared by" field', () => {
    it('can be sorted, A to Z first', async () => {
      const { wrapper } = getMountedWrapper()

      await wrapper.find('.oc-table-header-cell-sharedBy .oc-button-sort').trigger('click')

      expect(wrapper.emitted('sort')).toEqual([[{ sortBy: 'sharedBy', sortDir: 'asc' }]])
    })
  })
  describe('rename action', () => {
    it('shows if available', () => {
      const { wrapper } = getMountedWrapper()
      expect(wrapper.find('.resource-table-edit-name').exists()).toBeTruthy()
    })
    it('does not show if not available', () => {
      const { wrapper } = getMountedWrapper({ hasRenameAction: false })
      expect(wrapper.find('.resource-table-edit-name').exists()).toBeFalsy()
    })
  })

  describe('getRenameButtonAriaLabel', () => {
    it('returns "Rename space" for space resources', () => {
      const spaceResource = mock<SpaceResource>({
        id: 'space-1',
        name: 'My Space',
        path: '/My Space',
        type: 'space',
        driveType: 'project',
        getDomSelector: () => 'space-1',
        canDownload: () => true
      })
      const { wrapper } = getMountedWrapper({ resources: [spaceResource] })
      const editButton = wrapper.find('.resource-table-edit-name')
      expect(editButton.attributes('aria-label')).toBe('Rename space')
    })

    it('returns "Rename folder" for folder resources', () => {
      const folderResource = mock<Resource>({
        id: 'folder-1',
        name: 'My Folder',
        path: '/My Folder',
        isFolder: true,
        type: 'folder',
        getDomSelector: () => 'folder-1',
        canDownload: () => true
      })
      const { wrapper } = getMountedWrapper({ resources: [folderResource] })
      const editButton = wrapper.find('.resource-table-edit-name')
      expect(editButton.attributes('aria-label')).toBe('Rename folder')
    })

    it('returns "Rename file" for file resources', () => {
      const fileResource = mock<Resource>({
        id: 'file-1',
        name: 'document.txt',
        path: '/document.txt',
        isFolder: false,
        type: 'file',
        getDomSelector: () => 'file-1',
        canDownload: () => true
      })
      const { wrapper } = getMountedWrapper({ resources: [fileResource] })
      const editButton = wrapper.find('.resource-table-edit-name')
      expect(editButton.attributes('aria-label')).toBe('Rename file')
    })
  })
})

function getMountedWrapper({
  props = {},
  userContextReady = true,
  addProcessingResources = false,
  canBeOpenedWithSecureView = true,
  hasRenameAction = true,
  resources = resourcesWithAllFields
}: {
  props?: PartialComponentProps<typeof ResourceTable>
  userContextReady?: boolean
  addProcessingResources?: boolean
  canBeOpenedWithSecureView?: boolean
  hasRenameAction?: boolean
  resources?: Resource[]
} = {}) {
  const capabilities = {
    files: { tags: true }
  } satisfies Partial<CapabilityStore['capabilities']>

  vi.mocked(useCanBeOpenedWithSecureView).mockReturnValue({
    canBeOpenedWithSecureView: () => canBeOpenedWithSecureView
  })

  const useFileActionsRenameMock = mock<ReturnType<typeof useFileActionsRename>>()
  useFileActionsRenameMock.actions = computed(() => [
    mock<FileAction>({ isVisible: () => hasRenameAction })
  ])
  vi.mocked(useFileActionsRename).mockReturnValue(useFileActionsRenameMock)

  const useSpaceActionsRenameMock = mock<ReturnType<typeof useSpaceActionsRename>>()
  useSpaceActionsRenameMock.actions = computed(() => [
    mock<SpaceAction>({ isVisible: () => hasRenameAction })
  ])
  vi.mocked(useSpaceActionsRename).mockReturnValue(useSpaceActionsRenameMock)

  return {
    wrapper: mount(ResourceTable, {
      props: {
        resources: [
          ...resources,
          ...(addProcessingResources ? processingResourcesWithAllFields : [])
        ],
        selection: [],
        hover: false,
        lazy: false,
        space: mock<SpaceResource>({
          getDriveAliasAndItem: vi.fn()
        }),
        ...props
      },
      global: {
        renderStubDefaultSlot: true,
        plugins: [
          ...defaultPlugins({
            piniaOptions: {
              authState: { userContextReady },
              capabilityState: { capabilities },
              resourcesStore: { deleteQueue: ['in-delete-queue=='] },
              themeState: {
                currentTheme: mock<WebThemeType>({
                  // 30 distinct colours, matching the count the theme is specced to ship, so
                  // hashed slots spread the way they will in production.
                  designTokens: {
                    tagColorsList: tagColorsList
                  }
                })
              }
            }
          })
        ],
        stubs: {
          OcButton: false,
          'router-link': true
        },
        mocks: {
          $route: router.currentRoute,
          $router: router
        },
        provide: {
          $router: router,
          $route: router.currentRoute
        }
      }
    })
  }
}
