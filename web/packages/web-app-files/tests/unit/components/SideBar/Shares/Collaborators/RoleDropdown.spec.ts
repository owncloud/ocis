import RoleDropdown from '../../../../../../src/components/SideBar/Shares/Collaborators/RoleDropdown.vue'
import { ShareRole } from '@ownclouders/web-client'
import { defaultPlugins, mount, shallowMount } from '@ownclouders/web-test-helpers'
import { mock } from 'vitest-mock-extended'
import { Resource } from '@ownclouders/web-client'
import { User } from '@ownclouders/web-client/graph/generated'

const selectors = {
  recipientRoleBtn: '.files-recipient-role-select-btn',
  roleButton: '.files-recipient-role-drop-btn',
  filesPermissionActionsList: '.files-permission-actions-list',
  selectedRoleIcon: '.files-recipient-role-select-btn oc-icon-stub.oc-mr-s'
}

describe('RoleDropdown', () => {
  it('renders a button with invite text if no existing role given', () => {
    const { wrapper } = getWrapper({ mountType: shallowMount })
    expect(wrapper.find(selectors.recipientRoleBtn).exists()).toBeTruthy()
    expect(wrapper.find(`${selectors.recipientRoleBtn} span`).text()).toEqual('Can view')
  })
  it('renders a button with existing role if given', () => {
    const { wrapper } = getWrapper({
      mountType: shallowMount,
      existingShareRole: mock<ShareRole>({ displayName: 'Can edit' })
    })
    expect(wrapper.find(selectors.recipientRoleBtn).exists()).toBeTruthy()
    expect(wrapper.find(`${selectors.recipientRoleBtn} span`).text()).toEqual('Can edit')
    expect(wrapper.find(selectors.filesPermissionActionsList).exists()).toBeFalsy()
  })
  it('lists permission actions if a role is unknown', () => {
    const { wrapper } = getWrapper({
      mountType: shallowMount,
      existingSharePermissions: ['read', 'update']
    })
    expect(wrapper.find(selectors.recipientRoleBtn).exists()).toBeTruthy()
    expect(wrapper.find(selectors.filesPermissionActionsList).exists()).toBeTruthy()
  })
  it('does not render a role icon for custom permissions, which have no icon', () => {
    const { wrapper } = getWrapper({
      mountType: shallowMount,
      existingSharePermissions: ['read', 'update'],
      showIcon: true
    })
    expect(wrapper.find(selectors.selectedRoleIcon).exists()).toBeFalsy()
  })
  it('renders the role icon if showIcon is given and the role has an icon', () => {
    const { wrapper } = getWrapper({
      mountType: shallowMount,
      existingShareRole: mock<ShareRole>({ displayName: 'Can edit', icon: 'pencil' }),
      showIcon: true
    })
    expect(wrapper.find(selectors.selectedRoleIcon).attributes('name')).toEqual('pencil')
  })
  it('shows the full role name as tooltip on the button', () => {
    const { tooltip } = getWrapper({
      mountType: shallowMount,
      existingShareRole: mock<ShareRole>({
        displayName: 'Can edit with trashbin, versions and show invitees'
      })
    })
    expect(tooltip.mock.calls[0][1].value).toEqual(
      'Can edit with trashbin, versions and show invitees'
    )
  })
  it('shows the locked message as tooltip if the resource is locked', () => {
    const { tooltip } = getWrapper({
      mountType: shallowMount,
      existingShareRole: mock<ShareRole>({ displayName: 'Can edit' }),
      isLocked: true
    })
    expect(tooltip.mock.calls[0][1].value).toEqual(
      'Resource is temporarily locked, unable to manage share'
    )
  })
  it('does not render a button if only one role is available', () => {
    const { wrapper } = getWrapper({
      mountType: shallowMount,
      availableInternalShareRoles: [mock<ShareRole>({ displayName: 'Can view', description: '' })]
    })
    expect(wrapper.find(selectors.recipientRoleBtn).exists()).toBeFalsy()
  })
  it('emits "optionChange"-event on role click', async () => {
    const { wrapper } = getWrapper()
    ;(wrapper.vm.$refs.rolesDrop as any).tippy = { hide: vi.fn() }
    await wrapper.find(selectors.roleButton).trigger('click')
    expect(wrapper.emitted('optionChange')).toBeTruthy()
  })
  it('renders a button for each available role', () => {
    const { wrapper } = getWrapper({ mountType: shallowMount })
    expect(wrapper.findAll(selectors.roleButton).length).toBe(2)
  })
  it('uses available external share roles if "isExternal" is given', () => {
    const externalShareRole2 = mock<ShareRole>({ id: 'external1', displayName: '' })
    const externalShareRole1 = mock<ShareRole>({ id: 'external2', displayName: '' })
    const { wrapper } = getWrapper({
      mountType: shallowMount,
      isExternal: true,
      availableExternalShareRoles: [externalShareRole1, externalShareRole2]
    })

    expect(
      wrapper.find(`oc-button-stub#files-recipient-role-drop-btn-${externalShareRole1.id}`).exists()
    ).toBeTruthy()
  })
})

function getWrapper({
  mountType = mount,
  existingShareRole = null,
  existingSharePermissions = null,
  isExternal = false,
  isLocked = false,
  showIcon = false,
  availableInternalShareRoles = [
    mock<ShareRole>({ displayName: 'Can view', description: '' }),
    mock<ShareRole>({ displayName: 'Can edit', description: '' })
  ],
  availableExternalShareRoles = []
}: {
  mountType?: typeof mount
  existingShareRole?: ShareRole
  existingSharePermissions?: string[]
  isExternal?: boolean
  isLocked?: boolean
  showIcon?: boolean
  availableInternalShareRoles?: ShareRole[]
  availableExternalShareRoles?: ShareRole[]
} = {}) {
  const tooltip = vi.fn()
  return {
    tooltip,
    wrapper: mountType(RoleDropdown, {
      props: {
        existingShareRole,
        existingSharePermissions: existingSharePermissions ?? [],
        isExternal,
        isLocked,
        showIcon
      },
      global: {
        directives: { OcTooltip: tooltip },
        plugins: [
          ...defaultPlugins({
            piniaOptions: { userState: { user: { onPremisesSamAccountName: 'name' } as User } }
          })
        ],
        renderStubDefaultSlot: true,
        provide: {
          resource: mock<Resource>(),
          availableInternalShareRoles,
          availableExternalShareRoles
        }
      }
    })
  }
}
