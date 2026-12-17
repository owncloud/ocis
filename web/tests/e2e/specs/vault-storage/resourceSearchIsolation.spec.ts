import { test } from '../../environment/test'
import { application, resourcePage, searchScope } from '../../environment/constants'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

const userEntersVault = async (stepUser: string): Promise<void> => {
  await ui.userSwitchesToVaultMode({ stepUser })
  await ui.userAuthenticatesWithOTP({ stepUser, deviceName: 'test' })
  await ui.userIsInVaultMode({ stepUser })
}

test.describe(
  'Resource search isolation between Drive and Vault',
  { tag: '@predefined-users' },
  () => {
    test('Drive and Vault files appear only in their own mode in search results', async () => {
      await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
      await api.userHasAssignedRolesToUsers({
        stepUser: 'Admin',
        users: [{ id: 'Alice', role: 'Admin' }]
      })

      await ui.userLogsIn({ stepUser: 'Alice' })
      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          { name: 'search-file.txt', type: 'txtFile', content: 'This is the Drive test file.' },
          { name: 'search-drive-only.txt', type: 'txtFile', content: 'Drive only file content.' }
        ]
      })

      await userEntersVault('Alice')
      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          { name: 'search-file.txt', type: 'txtFile', content: 'This is the Vault test file.' },
          { name: 'search-vault-only.txt', type: 'txtFile', content: 'Vault only file content.' }
        ]
      })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'search',
        filter: searchScope.allFiles
      })
      await ui.userShouldSeeResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['search-file.txt', 'search-vault-only.txt']
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['search-drive-only.txt']
      })

      await ui.userOpensResourceInViewer({
        stepUser: 'Alice',
        resource: 'search-file.txt',
        viewer: application.textEditor
      })
      await ui.userShouldSeeContentInEditor({
        stepUser: 'Alice',
        expectedContent: 'This is the Vault test file.',
        editor: application.textEditor
      })
      await ui.userClosesFileViewer({ stepUser: 'Alice' })

      await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
      await ui.userIsInDriveMode({ stepUser: 'Alice' })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'search',
        filter: searchScope.allFiles
      })
      await ui.userShouldSeeResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['search-file.txt', 'search-drive-only.txt']
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['search-vault-only.txt']
      })

      await ui.userOpensResourceInViewer({
        stepUser: 'Alice',
        resource: 'search-file.txt',
        viewer: application.textEditor
      })
      await ui.userShouldSeeContentInEditor({
        stepUser: 'Alice',
        expectedContent: 'This is the Drive test file.',
        editor: application.textEditor
      })

      await ui.userClosesFileViewer({ stepUser: 'Alice' })
    })
  }
)
