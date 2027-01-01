import { test } from '../../environment/test'
import {
  application,
  resourcePage,
  searchScope,
  searchFilter,
  storageMode
} from '../../environment/constants'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

const userEntersVault = async (stepUser: string): Promise<void> => {
  await ui.userSwitchesToVaultMode({ stepUser })
  await ui.userAuthenticatesWithOTP({ stepUser, deviceName: 'test' })
  await ui.userIsInVaultMode({ stepUser })
}

const mediaTypes = [
  { mediaType: 'Document', drive: 'drive-media.txt', vault: 'vault-media.txt' },
  { mediaType: 'PDF', drive: 'drive-media.pdf', vault: 'vault-media.pdf' },
  { mediaType: 'Audio', drive: 'drive-media.mp3', vault: 'vault-media.mp3' },
  { mediaType: 'Archive', drive: 'drive-media.zip', vault: 'vault-media.zip' },
  { mediaType: 'Image', drive: 'drive-media.jpg', vault: 'vault-media.jpg' },
  { mediaType: 'Folder', drive: 'drive-media', vault: 'vault-media' }
]

const userFiltersAndChecksByMediaType = async ({
  stepUser,
  mode
}: {
  stepUser: string
  mode: typeof storageMode.drive | typeof storageMode.vault
}): Promise<void> => {
  const otherMode = mode === storageMode.drive ? storageMode.vault : storageMode.drive
  for (const item of mediaTypes) {
    await test.step(`${mode} search with media type ${item.mediaType}`, async () => {
      await ui.userFiltersSearchByMediaType({ stepUser, mediaType: item.mediaType })
      await ui.userShouldSeeResources({
        listType: resourcePage.filesList,
        stepUser,
        resources: [item[mode]]
      })
      await ui.userShouldNotSeeTheResources({
        listType: resourcePage.filesList,
        stepUser,
        resources: [item[otherMode]]
      })
      await ui.userClearsFilter({ stepUser, filter: searchFilter.mediaType })
    })
  }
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

    test('Drive and Vault project space files appear only in their own mode in search results', async () => {
      await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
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

    test('Search results are filtered by mediaType within the current storage mode', async () => {
      await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
      await api.userHasAssignedRolesToUsers({
        stepUser: 'Admin',
        users: [{ id: 'Alice', role: 'Admin' }]
      })

      await ui.userLogsIn({ stepUser: 'Alice' })
      await api.userHasCreatedFolder({ stepUser: 'Alice', folderName: 'drive-media' })
      await api.userHasCreatedFiles({
        stepUser: 'Alice',
        files: [
          { pathToFile: 'drive-media.txt', content: "I'm a Document" },
          { pathToFile: 'drive-media.pdf', content: "I'm a PDF" },
          { pathToFile: 'drive-media.mp3', content: "I'm a Audio" },
          { pathToFile: 'drive-media.zip', content: "I'm a Archive" },
          { pathToFile: 'drive-media.jpg', content: "I'm an Image" }
        ]
      })

      await userEntersVault('Alice')
      await ui.userStoresVaultAccessToken({ stepUser: 'Alice' })

      await ui.userCreatesResources({
        stepUser: 'Alice',
        resources: [
          {
            name: 'vault-media',
            type: 'folder'
          }
        ]
      })

      await api.userHasCreatedFiles({
        stepUser: 'Alice',
        files: [
          { pathToFile: 'vault-media.txt', content: "I'm a Document" },
          { pathToFile: 'vault-media.pdf', content: "I'm a PDF" },
          { pathToFile: 'vault-media.mp3', content: "I'm a Audio" },
          { pathToFile: 'vault-media.zip', content: "I'm a Archive" },
          { pathToFile: 'vault-media.jpg', content: "I'm an Image" }
        ],
        vault: true
      })

      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'media',
        filter: searchScope.allFiles,
        command: 'presses enter'
      })

      await ui.userEnablesTitleOnlySearch({ stepUser: 'Alice' })
      await userFiltersAndChecksByMediaType({ stepUser: 'Alice', mode: storageMode.vault })

      await ui.userSwitchesToDriveMode({ stepUser: 'Alice' })
      await ui.userIsInDriveMode({ stepUser: 'Alice' })
      await ui.userSearchesGloballyWithFilter({
        stepUser: 'Alice',
        keyword: 'media',
        filter: searchScope.allFiles,
        command: 'presses enter'
      })
      await ui.userEnablesTitleOnlySearch({ stepUser: 'Alice' })
      await userFiltersAndChecksByMediaType({ stepUser: 'Alice', mode: storageMode.drive })
    })
  }
)
