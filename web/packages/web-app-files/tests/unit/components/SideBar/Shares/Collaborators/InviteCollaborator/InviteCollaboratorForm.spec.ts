import { mock } from 'vitest-mock-extended'
import { DateTime } from 'luxon'
import { defineComponent } from 'vue'
import InviteCollaboratorForm from '../../../../../../../src/components/SideBar/Shares/Collaborators/InviteCollaborator/InviteCollaboratorForm.vue'
import {
  defaultComponentMocks,
  defaultPlugins,
  RouteLocation,
  shallowMount,
  VueWrapper
} from '@ownclouders/web-test-helpers'
import { Resource, SpaceResource, VAULT_STORAGE_PROVIDER_ID } from '@ownclouders/web-client'
import { useSharesStore } from '@ownclouders/web-pkg'
import {
  CollaboratorAutoCompleteItem,
  CollaboratorShare,
  ShareRole,
  ShareTypes
} from '@ownclouders/web-client'
import { Group, User } from '@ownclouders/web-client/graph/generated'
import { OcButton } from '@ownclouders/design-system/components'
import ExpirationDatepicker from '../../../../../../../src/components/SideBar/Shares/Collaborators/InviteCollaborator/ExpirationDatepicker.vue'
import RoleDropdown from '../../../../../../../src/components/SideBar/Shares/Collaborators/RoleDropdown.vue'
import { ShareRoleType } from '../../../../../../../src/components/SideBar/Shares/Collaborators/InviteCollaborator/InviteCollaboratorForm.vue'

vi.mock('lodash-es', () => ({ debounce: (fn: any) => fn() }))

const folderMock = {
  id: '1',
  type: 'folder',
  isFolder: true,
  mdate: 'Wed, 21 Oct 2015 07:28:00 GMT',
  size: '740',
  isMounted: vi.fn(() => true),
  name: 'lorem.txt',
  privateLink: 'some-link',
  canShare: vi.fn(() => true),
  path: '/documents',
  canDeny: () => false,
  spaceId: '1'
} as Resource

const spaceMock = {
  id: '1',
  type: 'space'
}

describe('InviteCollaboratorForm', () => {
  describe('renders correctly', () => {
    it.todo('renders a select field for share receivers')
    it.todo('renders an inviteDescriptionMessage')
    it.todo('renders a role selector component')
    it.todo('renders an expiration datepicker component')
    it.todo('renders an hidden-announcer')
  })
  describe('share button', () => {
    it('is present', () => {
      const { wrapper } = getWrapper()
      expect(wrapper.find('#new-collaborators-form-create-button').exists()).toBeTruthy()
    })
    it('is disabled when no collaborators selected', () => {
      const { wrapper } = getWrapper()
      const btn = wrapper.findComponent<typeof OcButton>('#new-collaborators-form-create-button')
      expect(btn.props('disabled')).toBeTruthy()
    })
    it('is disabled when currently saving', async () => {
      const { wrapper } = getWrapper()
      wrapper.vm.selectedCollaborators = [mock<CollaboratorAutoCompleteItem>()]
      wrapper.vm.saving = true
      await wrapper.vm.$nextTick()
      const btn = wrapper.findComponent<typeof OcButton>('#new-collaborators-form-create-button')
      expect(btn.props('disabled')).toBeTruthy()
    })
    it('is enabled when collaborators selected and not saving', async () => {
      const { wrapper } = getWrapper()
      wrapper.vm.selectedCollaborators = [mock<CollaboratorAutoCompleteItem>()]
      wrapper.vm.saving = false
      await wrapper.vm.$nextTick()
      const btn = wrapper.findComponent<typeof OcButton>('#new-collaborators-form-create-button')
      expect(btn.props('disabled')).toBeFalsy()
    })
  })
  describe('fetching recipients', () => {
    it('fetches recipients upon mount', async () => {
      const { wrapper, mocks } = getWrapper()
      await wrapper.vm.fetchRecipientsTask.last

      expect(mocks.$clientService.graphAuthenticated.users.listUsers).toHaveBeenCalledTimes(1)
      expect(mocks.$clientService.graphAuthenticated.groups.listGroups).toHaveBeenCalledTimes(1)
    })
    it('fetches users and groups returned from the server', async () => {
      const { wrapper } = getWrapper({ users: [{ id: '2' } as User], groups: [{ id: '3' }] })
      await wrapper.vm.fetchRecipientsTask.last

      expect(wrapper.vm.autocompleteResults.length).toBe(2)
    })
    it('filters out the current user', async () => {
      const { wrapper } = getWrapper({ users: [{ id: '1' } as User], groups: [{ id: '3' }] })
      await wrapper.vm.fetchRecipientsTask.last

      expect(wrapper.vm.autocompleteResults.length).toBe(1)
    })
    it('filters out selected users', async () => {
      const { wrapper } = getWrapper({ users: [{ id: '2' } as User], groups: [{ id: '3' }] })
      wrapper.vm.selectedCollaborators = [mock<CollaboratorAutoCompleteItem>({ id: '2' })]
      await wrapper.vm.fetchRecipientsTask.last

      expect(wrapper.vm.autocompleteResults.length).toBe(1)
    })
    it('filters out existing direct shares', async () => {
      const { wrapper } = getWrapper({
        users: [{ id: '2' } as User],
        groups: [{ id: '3' }],
        existingCollaborators: [
          mock<CollaboratorShare>({ sharedWith: { id: '2' }, indirect: false })
        ]
      })

      await wrapper.vm.fetchRecipientsTask.last

      expect(wrapper.vm.autocompleteResults.length).toBe(1)
    })
  })
  describe('fetching recipients for a vault resource', () => {
    // vault resources are recognized by the fixed vault storage provider id, not by the
    // `vault_storage_provider` capability, which a drive-mode session receives empty
    const vaultCapabilities = {
      files_sharing: { federation: { incoming: true, outgoing: true } },
      vault: { enabled: true, vault_storage_provider: '' }
    }

    it('asks for users that may access the vault, and for groups', async () => {
      const { wrapper, mocks } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })
      await wrapper.vm.fetchRecipientsTask.last

      expect(mocks.$clientService.graphAuthenticated.users.listUsers).toHaveBeenCalledWith(
        expect.objectContaining({ filter: 'vaultEligible eq true' }),
        expect.anything()
      )
      expect(mocks.$clientService.graphAuthenticated.groups.listGroups).toHaveBeenCalled()
    })
    it('recognizes a vault space resource, which carries the full drive id', async () => {
      const { wrapper, mocks } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<SpaceResource>({
          ...spaceMock,
          storageId: `${VAULT_STORAGE_PROVIDER_ID}$some-space-id`
        })
      })
      await wrapper.vm.fetchRecipientsTask.last

      expect(mocks.$clientService.graphAuthenticated.users.listUsers).toHaveBeenCalledWith(
        expect.objectContaining({ filter: 'vaultEligible eq true' }),
        expect.anything()
      )
    })
    it('does not filter for a resource outside the vault', async () => {
      const { wrapper, mocks } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: 'some-other-provider' })
      })
      await wrapper.vm.fetchRecipientsTask.last

      expect(mocks.$clientService.graphAuthenticated.users.listUsers).toHaveBeenCalledWith(
        expect.objectContaining({ filter: undefined }),
        expect.anything()
      )
      expect(mocks.$clientService.graphAuthenticated.groups.listGroups).toHaveBeenCalledTimes(1)
    })
    it('does not filter while vault mode is disabled', async () => {
      const { wrapper, mocks } = getWrapper({
        capabilities: {
          ...vaultCapabilities,
          vault: { enabled: false }
        },
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })
      await wrapper.vm.fetchRecipientsTask.last

      expect(mocks.$clientService.graphAuthenticated.users.listUsers).toHaveBeenCalledWith(
        expect.objectContaining({ filter: undefined }),
        expect.anything()
      )
    })
  })
  describe('vault group notice', () => {
    const vaultCapabilities = {
      files_sharing: { federation: { incoming: true, outgoing: true } },
      vault: { enabled: true, vault_storage_provider: '' }
    }

    it('shows when a group is selected for a vault resource', async () => {
      const { wrapper } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })
      wrapper.vm.selectedCollaborators = [
        mock<CollaboratorAutoCompleteItem>({ shareType: ShareTypes.group.value })
      ]
      await wrapper.vm.$nextTick()

      expect(wrapper.find('[data-testid="vault-group-notice"]').exists()).toBeTruthy()
    })
    it('does not show when only users are selected', async () => {
      const { wrapper } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })
      wrapper.vm.selectedCollaborators = [
        mock<CollaboratorAutoCompleteItem>({ shareType: ShareTypes.user.value })
      ]
      await wrapper.vm.$nextTick()

      expect(wrapper.find('[data-testid="vault-group-notice"]').exists()).toBeFalsy()
    })
    it('does not show for a group outside the vault', async () => {
      const { wrapper } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: 'some-other-provider' })
      })
      wrapper.vm.selectedCollaborators = [
        mock<CollaboratorAutoCompleteItem>({ shareType: ShareTypes.group.value })
      ]
      await wrapper.vm.$nextTick()

      expect(wrapper.find('[data-testid="vault-group-notice"]').exists()).toBeFalsy()
    })
  })
  describe('vault default expiration notice', () => {
    const vaultCapabilities = {
      files_sharing: { federation: { incoming: true, outgoing: true } },
      vault: { enabled: true, vault_storage_provider: '', default_share_expiration_days: 30 }
    }

    it('shows for a vault resource without an explicit expiration', () => {
      const { wrapper } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })

      const notice = wrapper.find('[data-testid="vault-default-expiration-notice"]')
      expect(notice.exists()).toBeTruthy()
      expect(notice.attributes('tabindex')).toBeUndefined()
      expect(notice.find('oc-icon-stub').attributes('aria-hidden')).toBe('true')
    })
    it('keeps the status region mounted so screen readers pick up the announcement', () => {
      // role="status" must stay mounted; a freshly-inserted one isn't reliably announced
      const { wrapper } = getWrapper({
        resource: mock<Resource>({ ...folderMock, storageId: 'some-other-provider' })
      })

      const statusRegion = wrapper.find('#vault-default-expiration-notice-status')
      expect(statusRegion.exists()).toBeTruthy()
      expect(statusRegion.attributes('role')).toBe('status')
      expect(wrapper.find('[data-testid="vault-default-expiration-notice"]').exists()).toBeFalsy()
    })
    it('describes the "Show more actions" toggle only while the notice applies', () => {
      const { wrapper } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })

      expect(wrapper.find('#show-more-share-options-btn').attributes('aria-describedby')).toBe(
        'vault-default-expiration-notice-status'
      )
    })
    it('does not describe the "Show more actions" toggle for a resource outside the vault', () => {
      const { wrapper } = getWrapper({
        resource: mock<Resource>({ ...folderMock, storageId: 'some-other-provider' })
      })

      expect(
        wrapper.find('#show-more-share-options-btn').attributes('aria-describedby')
      ).toBeUndefined()
    })
    it('does not show for a resource outside the vault', () => {
      const { wrapper } = getWrapper({
        resource: mock<Resource>({ ...folderMock, storageId: 'some-other-provider' })
      })

      expect(wrapper.find('[data-testid="vault-default-expiration-notice"]').exists()).toBeFalsy()
    })
    it('does not show or suggest a date when the server omits the capability', () => {
      const { wrapper } = getWrapper({
        capabilities: {
          ...vaultCapabilities,
          vault: {
            enabled: true,
            vault_storage_provider: '',
            default_share_expiration_days: undefined
          }
        },
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })

      expect(wrapper.find('[data-testid="vault-default-expiration-notice"]').exists()).toBeFalsy()
      expect(wrapper.vm.suggestedExpirationDate()).toBeUndefined()
    })
    it('hides once an explicit expiration date is set', async () => {
      const { wrapper } = getWrapper({
        capabilities: vaultCapabilities,
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })

      wrapper.vm.expirationDate = '2026-01-01'
      await wrapper.vm.$nextTick()

      expect(wrapper.find('[data-testid="vault-default-expiration-notice"]').exists()).toBeFalsy()
    })
    it('renders the expiration days reported by the vault capability', () => {
      const { wrapper } = getWrapper({
        capabilities: {
          ...vaultCapabilities,
          vault: { ...vaultCapabilities.vault, default_share_expiration_days: 7 }
        },
        resource: mock<Resource>({ ...folderMock, storageId: VAULT_STORAGE_PROVIDER_ID })
      })

      expect(wrapper.find('[data-testid="vault-default-expiration-notice"]').text()).toContain('7')
      expect(wrapper.vm.suggestedExpirationDate().diff(DateTime.now(), 'days').days).toBeCloseTo(
        7,
        0
      )
    })
  })
  describe('share action', () => {
    it('clicking the invite-sharees button calls the "share"-action', async () => {
      const { wrapper } = getWrapper()
      const shareSpy = vi.spyOn(wrapper.vm, 'share')
      const shareBtn = wrapper.find('#new-collaborators-form-create-button')
      expect(shareBtn.exists()).toBeTruthy()

      await wrapper.vm.$nextTick()
      await shareBtn.trigger('click')
      expect(shareSpy).toHaveBeenCalledTimes(0)
    })
    it.each([
      { storageId: undefined, resource: mock<Resource>(folderMock) },
      { storageId: undefined, resource: mock<SpaceResource>(spaceMock) },
      { storageId: '1', resource: mock<Resource>(folderMock) }
    ] as const)('calls the "addShare" action', async (dataSet) => {
      const { wrapper } = getWrapper({
        storageId: dataSet.storageId,
        resource: dataSet.resource
      })

      wrapper.vm.selectedCollaborators = [mock<CollaboratorAutoCompleteItem>()]

      const { addShare } = useSharesStore()
      vi.mocked(addShare).mockResolvedValue(undefined)

      await wrapper.vm.$nextTick()
      await wrapper.vm.share()

      expect(addShare).toHaveBeenCalled()
    })
    it.each([
      {
        name: 'set',
        expirationDate: DateTime.fromISO('2030-01-01T12:00:00.000Z', { setZone: true })
      },
      { name: 'cleared', expirationDate: null }
    ])('sends the $name expiration date as ISO string', async ({ expirationDate }) => {
      const { wrapper } = getWrapper({ renderDrop: true })
      wrapper.vm.selectedCollaborators = [
        mock<CollaboratorAutoCompleteItem>({ shareType: ShareTypes.user.value })
      ]
      wrapper.findComponent(ExpirationDatepicker).vm.$emit('optionChange', {
        expirationDate
      })

      const { addShare } = useSharesStore()
      vi.mocked(addShare).mockResolvedValue(undefined)

      await wrapper.vm.$nextTick()
      await wrapper.vm.share()

      expect(addShare).toHaveBeenCalledWith(
        expect.objectContaining({
          options: expect.objectContaining({
            expirationDateTime: expirationDate ? expirationDate.toISO() : null
          })
        })
      )
    })
    it.todo('resets focus upon selecting an invitee')
  })
  describe('role dropdown icon', () => {
    it('always passes showIcon to the role dropdown', () => {
      const { wrapper } = getWrapper()
      const roleDropdown = wrapper.findComponent<typeof RoleDropdown>('role-dropdown-stub')
      expect(roleDropdown.props('showIcon')).toBeTruthy()
    })
  })
  describe('share role type filter', () => {
    it.each([
      { externalRoles: [], available: false },
      { externalRoles: [mock<ShareRole>()], available: true }
    ])(
      'is present depending on the available external share roles',
      ({ externalRoles, available }) => {
        const { wrapper } = getWrapper({ externalShareRoles: externalRoles })
        expect(wrapper.find('.invite-form-share-role-type').exists()).toBe(available)
      }
    )
    it('correctly passes the external prop to the role dropdown component', async () => {
      const externalRoles = [mock<ShareRole>()]
      const { wrapper } = getWrapper({ externalShareRoles: externalRoles })
      wrapper.vm.currentShareRoleType = mock<ShareRoleType>({ id: '2' })
      await wrapper.vm.$nextTick()

      const roleDropdown = wrapper.findComponent<typeof RoleDropdown>('role-dropdown-stub')
      expect(roleDropdown.props('isExternal')).toBeTruthy()
    })
    it('is not present for project space resources', () => {
      const space = mock<SpaceResource>({ driveType: 'project' })
      const externalRoles = [mock<ShareRole>()]
      const { wrapper } = getWrapper({ externalShareRoles: externalRoles, resource: space })

      expect(wrapper.find('.invite-form-share-role-type').exists()).toBeFalsy()
    })
  })
})

function getWrapper({
  storageId = 'fake-storage-id',
  resource = mock<Resource>(folderMock),
  users = [],
  groups = [],
  existingCollaborators = [],
  externalShareRoles = [],
  user = mock<User>({ id: '1' }),
  capabilities = { files_sharing: { federation: { incoming: true, outgoing: true } } },
  renderDrop = false
}: {
  storageId?: string
  resource?: Resource
  users?: User[]
  groups?: Group[]
  existingCollaborators?: CollaboratorShare[]
  externalShareRoles?: ShareRole[]
  user?: User
  capabilities?: Record<string, unknown>
  renderDrop?: boolean
} = {}) {
  const mocks = defaultComponentMocks({
    currentRoute: mock<RouteLocation>({ params: { storageId } })
  })

  mocks.$clientService.graphAuthenticated.users.listUsers.mockResolvedValue(users)
  mocks.$clientService.graphAuthenticated.groups.listGroups.mockResolvedValue(groups)

  return {
    mocks,
    wrapper: shallowMount(InviteCollaboratorForm, {
      global: {
        plugins: [
          ...defaultPlugins({
            piniaOptions: {
              userState: { user },
              capabilityState: { capabilities },
              configState: { options: { concurrentRequests: { shares: { create: 1 } } } },
              sharesState: {
                collaboratorShares: existingCollaborators
              }
            }
          })
        ],
        provide: {
          ...mocks,
          resource,
          availableExternalShareRoles: externalShareRoles,
          availableInternalShareRoles: [mock<ShareRole>()]
        },
        mocks,
        stubs: {
          OcSelect: false,
          VueSelect: false,
          ...(renderDrop && {
            OcDrop: defineComponent({
              methods: { hide: vi.fn() },
              template: '<div><slot /></div>'
            }),
            OcButton: defineComponent({ template: '<button><slot /></button>' }),
            OcList: defineComponent({ template: '<ul><slot /></ul>' })
          })
        }
      }
    }) as VueWrapper<any, any>
  }
}
