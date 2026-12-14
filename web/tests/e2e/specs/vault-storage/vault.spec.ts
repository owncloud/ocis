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

  test('User with vault permission can access Vault mode with second factor authentication', async () => {
    await ui.userIsInDriveMode({
      stepUser: 'Alice'
    })

    await ui.userSwitchesToVaultMode({
      stepUser: 'Alice'
    })

    await ui.userIsRedirectedToAuthenticatorPage({
      stepUser: 'Alice'
    })

    await ui.userAuthenticatesWithOTP({ stepUser: 'Alice', deviceName: 'test' })

    await ui.userIsInVaultMode({
      stepUser: 'Alice'
    })

    await ui.userSwitchesToDriveMode({
      stepUser: 'Alice'
    })

    await ui.userIsInDriveMode({
      stepUser: 'Alice'
    })
  })

  test('Switching from Vault to Drive mode warns that the clipboard was cleared', async () => {
    await ui.userSwitchesToVaultMode({ stepUser: 'Alice' })
    await ui.userIsRedirectedToAuthenticatorPage({ stepUser: 'Alice' })
    await ui.userAuthenticatesWithOTP({ stepUser: 'Alice', deviceName: 'test' })
    await ui.userIsInVaultMode({ stepUser: 'Alice' })

    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'secret.txt', type: 'txtFile', content: 'some content' }]
    })
    await ui.userCopiesResourceWithKeyboard({ stepUser: 'Alice', resource: 'secret.txt' })

    await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
    await ui.userIsInDriveMode({ stepUser: 'Alice' })

    await ui.userShouldSeeClipboardClearedWarning({ stepUser: 'Alice' })

    // nothing is left to paste
    await ui.userPastesWithKeyboard({ stepUser: 'Alice' })
    await ui.userShouldNotSeeTheResources({
      listType: 'files list',
      stepUser: 'Alice',
      resources: ['secret.txt']
    })

    await ui.userLogsOut({ stepUser: 'Alice' })
  })
})
