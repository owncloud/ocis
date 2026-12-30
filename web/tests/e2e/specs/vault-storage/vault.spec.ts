import { test } from '../../environment/test'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

test.describe('Vault Mode', { tag: '@predefined-users' }, () => {
  test.beforeEach(async () => {
    await api.usersHaveBeenCreated({
      stepUser: 'Admin',
      users: ['Alice']
    })
    await api.userHasAssignedRolesToUsers({
      stepUser: 'Admin',
      users: [{ id: 'Alice', role: 'Space Admin' }]
    })
    await ui.userLogsIn({ stepUser: 'Alice' })
  })

  test('Switching between Drive and Vault modes', async () => {
    await ui.userIsInDriveMode({ stepUser: 'Alice' })

    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'test.txt', type: 'txtFile', content: 'some content' }]
    })
    await ui.userShouldSeeResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['test.txt']
    })

    await ui.userSwitchesToVaultMode({ stepUser: 'Alice' })
    await ui.userIsRedirectedToAuthenticatorPage({ stepUser: 'Alice' })
    await ui.userAuthenticatesWithOTP({ stepUser: 'Alice', deviceName: 'test' })
    await ui.userIsInVaultMode({ stepUser: 'Alice' })

    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'lorem.txt', type: 'txtFile', content: 'some content' }]
    })
    await ui.userShouldNotSeeTheResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['test.txt']
    })
    await ui.userShouldSeeResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['lorem.txt']
    })

    await ui.userShouldNotBeAbleToCreatePublicLink({
      stepUser: 'Alice',
      resource: 'lorem.txt'
    })

    await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
    await ui.userIsInDriveMode({ stepUser: 'Alice' })

    await ui.userShouldNotSeeTheResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['lorem.txt']
    })

    await ui.userLogsOut({ stepUser: 'Alice' })
  })

  test('Unidirectional copy from Drive to Vault succeeds while Vault to Drive is blocked', async () => {
    await ui.userIsInDriveMode({ stepUser: 'Alice' })
    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'file.txt', type: 'txtFile', content: 'drive content' }]
    })

    await ui.userSwitchesToVaultMode({ stepUser: 'Alice' })
    await ui.userIsRedirectedToAuthenticatorPage({ stepUser: 'Alice' })
    await ui.userAuthenticatesWithOTP({ stepUser: 'Alice', deviceName: 'test' })
    await ui.userIsInVaultMode({ stepUser: 'Alice' })

    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'secret.txt', type: 'txtFile', content: 'vault content' }]
    })

    // Action Negative: Vault to Drive copy is blocked with clipboard cleared warning
    await ui.userCopiesResourceWithKeyboard({ stepUser: 'Alice', resource: 'secret.txt' })

    await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
    await ui.userIsInDriveMode({ stepUser: 'Alice' })

    await ui.userShouldSeeClipboardClearedWarning({ stepUser: 'Alice' })

    await ui.userPastesWithKeyboard({ stepUser: 'Alice' })
    await ui.userShouldNotSeeTheResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['secret.txt']
    })

    // Action Positive: Drive to Vault copy succeeds
    await ui.userCopiesResourceWithKeyboard({ stepUser: 'Alice', resource: 'file.txt' })

    await ui.userSwitchesToVaultMode({ stepUser: 'Alice' })
    await ui.userIsInVaultMode({ stepUser: 'Alice' })

    await ui.userPastesWithKeyboard({ stepUser: 'Alice' })
    await ui.userShouldSeeCopySuccessNotification({
      stepUser: 'Alice',
      expectedText: '1 item was copied successfully'
    })
    await ui.userShouldSeeResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['file.txt', 'secret.txt']
    })

    await ui.userLogsOut({ stepUser: 'Alice' })
  })

  test('Breadcrumbs include Drive or Vault in Spaces', async () => {
    await ui.userNavigatesToSpacesPage({ stepUser: 'Alice' })
    await ui.userCreatesProjectSpaces({
      stepUser: 'Alice',
      spaces: [{ name: 'd-space', id: 'd-space.1' }]
    })
    await ui.userNavigatesToSpace({ stepUser: 'Alice', space: 'd-space.1' })
    await ui.userSeesModeInBreadcrumb({ stepUser: 'Alice', mode: 'Drive' })

    await ui.userSwitchesToVaultMode({ stepUser: 'Alice' })
    await ui.userIsRedirectedToAuthenticatorPage({ stepUser: 'Alice' })
    await ui.userAuthenticatesWithOTP({ stepUser: 'Alice', deviceName: 'test' })
    await ui.userIsInVaultMode({ stepUser: 'Alice' })

    await ui.userNavigatesToSpacesPage({ stepUser: 'Alice' })
    await ui.userCreatesProjectSpaces({
      stepUser: 'Alice',
      spaces: [{ name: 'v-space', id: 'v-space.1' }]
    })
    await ui.userNavigatesToSpace({ stepUser: 'Alice', space: 'v-space.1' })
    await ui.userSeesModeInBreadcrumb({ stepUser: 'Alice', mode: 'Vault' })

    await ui.userLogsOut({ stepUser: 'Alice' })
  })
})
