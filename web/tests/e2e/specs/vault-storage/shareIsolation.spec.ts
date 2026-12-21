import { fileAction, resourcePage } from '../../environment/constants'
import { test } from '../../environment/test'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

const userEntersVault = async (stepUser: string): Promise<void> => {
  await ui.userSwitchesToVaultMode({ stepUser })
  await ui.userAuthenticatesWithOTP({ stepUser, deviceName: 'test' })
  await ui.userIsInVaultMode({ stepUser })
}

test.describe('Drive and vault share isolation', { tag: '@predefined-users' }, () => {
  test('Drive and vault shares appear only in their own mode in Shared with me', async () => {
    await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice', 'Brian'] })
    await api.userHasAssignedRolesToUsers({
      stepUser: 'Admin',
      users: [
        { id: 'Alice', role: 'Admin' },
        { id: 'Brian', role: 'Space Admin' }
      ]
    })

    await ui.userLogsIn({ stepUser: 'Alice' })
    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'drive-file.txt', type: 'txtFile', content: 'some content' }]
    })
    await ui.userSharesResources({
      stepUser: 'Alice',
      actionType: fileAction.sideBarPanel,
      shares: [
        {
          resource: 'drive-file.txt',
          recipient: 'Brian',
          type: 'user',
          role: 'Can view',
          resourceType: 'file'
        }
      ]
    })

    // Brian's new role reaches oCIS only on login; without it he is not offered as a vault recipient
    await ui.userLogsIn({ stepUser: 'Brian' })
    await userEntersVault('Brian')

    await userEntersVault('Alice')
    await ui.userCreatesResources({
      stepUser: 'Alice',
      resources: [{ name: 'vault-file.txt', type: 'txtFile', content: 'some content' }]
    })
    await ui.userSharesResources({
      stepUser: 'Alice',
      actionType: fileAction.sideBarPanel,
      shares: [
        {
          resource: 'vault-file.txt',
          recipient: 'Brian',
          type: 'user',
          role: 'Can view',
          resourceType: 'file'
        }
      ]
    })

    await ui.userNavigatesToSharedWithMePage({ stepUser: 'Brian' })
    await ui.userShouldSeeResources({
      listType: resourcePage.shares,
      stepUser: 'Brian',
      resources: ['vault-file.txt']
    })
    await ui.userShouldNotSeeTheResources({
      listType: resourcePage.shares,
      stepUser: 'Brian',
      resources: ['drive-file.txt']
    })

    await ui.userSwitchesToDriveMode({ stepUser: 'Brian' })
    await ui.userNavigatesToSharedWithMePage({ stepUser: 'Brian' })
    await ui.userShouldSeeResources({
      listType: resourcePage.shares,
      stepUser: 'Brian',
      resources: ['drive-file.txt']
    })
    await ui.userShouldNotSeeTheResources({
      listType: resourcePage.shares,
      stepUser: 'Brian',
      resources: ['vault-file.txt']
    })
  })
})
