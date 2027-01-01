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
    test.beforeEach(async () => {
      await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
    })

    test('Drive and Vault files appear only in their own mode in search results', async () => {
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

    test('Drive and Vault project space files appear only in their own mode in search results', async () => {
      await api.userHasAssignedRolesToUsers({
        stepUser: 'Admin',
        users: [{ id: 'Alice', role: 'Space Admin' }]
      })

      await ui.userLogsIn({ stepUser: 'Alice' })

      await api.userHasCreatedProjectSpaces({
        stepUser: 'Alice',
        spaces: [{ name: 'team', id: 'team.1' }]
      })
      await ui.userNavigatesToSpace({ stepUser: 'Alice', space: 'team.1' })
      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          {
            name: 'drive-search-file.txt',
            type: 'txtFile',
            content: 'This is the Drive test file.'
          }
        ]
      })

      await userEntersVault('Alice')

      await ui.userNavigatesToSpacesPage({ stepUser: 'Alice' })
      await ui.userCreatesProjectSpaces({
        stepUser: 'Alice',
        spaces: [{ name: 'team', id: 'team.2' }]
      })

      await ui.userNavigatesToSpace({ stepUser: 'Alice', space: 'team.2' })
      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          {
            name: 'vault-search-file.txt',
            type: 'txtFile',
            content: 'This is the Vault test file.'
          }
        ]
      })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'search-file',
        filter: searchScope.allFiles
      })
      await ui.userShouldSeeResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['vault-search-file.txt']
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['drive-search-file.txt']
      })

      await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
      await ui.userIsInDriveMode({ stepUser: 'Alice' })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'search-file',
        filter: searchScope.allFiles
      })
      await ui.userShouldSeeResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['drive-search-file.txt']
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['vault-search-file.txt']
      })
    })

    test('Full text search results are isolated between Drive and Vault', async () => {
      await api.userHasAssignedRolesToUsers({
        stepUser: 'Admin',
        users: [{ id: 'Alice', role: 'Admin' }]
      })

      await ui.userLogsIn({ stepUser: 'Alice' })
      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          { name: 'report.txt', type: 'txtFile', content: 'This is the test file of Drive.' },
          {
            name: 'report-drive-only.txt',
            type: 'txtFile',
            content: 'This is the test file of Drive.'
          }
        ]
      })

      await userEntersVault('Alice')
      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          { name: 'report.txt', type: 'txtFile', content: 'This is the test file of Vault.' },
          {
            name: 'report-vault-only.txt',
            type: 'txtFile',
            content: 'This is the test file of Vault.'
          }
        ]
      })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'This is the test file.',
        filter: searchScope.allFiles
      })
      await ui.userShouldSeeResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['report.txt', 'report-vault-only.txt']
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['report-drive-only.txt']
      })

      await ui.userOpensResourceInViewer({
        stepUser: 'Alice',
        resource: 'report.txt',
        viewer: application.textEditor
      })
      await ui.userShouldSeeContentInEditor({
        stepUser: 'Alice',
        expectedContent: 'This is the test file of Vault.',
        editor: application.textEditor
      })
      await ui.userClosesFileViewer({ stepUser: 'Alice' })

      await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
      await ui.userIsInDriveMode({ stepUser: 'Alice' })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'This is the test file.',
        filter: searchScope.allFiles
      })
      await ui.userShouldSeeResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['report.txt', 'report-drive-only.txt']
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.searchList,
        stepUser: 'Alice',
        resources: ['report-vault-only.txt']
      })

      await ui.userOpensResourceInViewer({
        stepUser: 'Alice',
        resource: 'report.txt',
        viewer: application.textEditor
      })
      await ui.userShouldSeeContentInEditor({
        stepUser: 'Alice',
        expectedContent: 'This is the test file of Drive.',
        editor: application.textEditor
      })
      await ui.userClosesFileViewer({ stepUser: 'Alice' })
    })
  }
)
