import { test } from '../../environment/test'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'
import { fileAction } from '../../environment/constants'

test.describe(
  'file action - duplicate and paste refresh sizes',
  { tag: '@predefined-users' },
  () => {
    test.beforeEach(async () => {
      await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
      await ui.userLogsIn({ stepUser: 'Alice' })
    })

    test.afterEach(async () => {
      await ui.userLogsOut({ stepUser: 'Alice' })
    })

    test('footer total size is updated after duplicating a file in personal space', async () => {
      // Given "Alice" creates the following files into personal space using API
      //   | pathToFile | content        |
      //   | file.txt   | 10000 x "a"    |
      await api.userHasCreatedFiles({
        stepUser: 'Alice',
        files: [{ pathToFile: 'file.txt', content: 'a'.repeat(10000) }]
      })

      // Then "Alice" should see the text "1 item with 10 kB in total (1 file, 0 folders)" at the footer of the page
      await ui.userShouldSeeFooterText({
        stepUser: 'Alice',
        expectedText: '1 item with 10 kB in total (1 file, 0 folders)'
      })

      // When "Alice" duplicates the following resource using dropdown-menu
      //   | file.txt |
      await ui.userDuplicatesResources({
        stepUser: 'Alice',
        method: fileAction.dropDownMenu,
        resources: ['file.txt']
      })

      // Then "Alice" should see the text "2 items with 20 kB in total (2 files, 0 folders)" at the footer of the page
      await ui.userShouldSeeFooterText({
        stepUser: 'Alice',
        expectedText: '2 items with 20 kB in total (2 files, 0 folders)'
      })
    })

    test('footer total size is updated after duplicating a file in a project space', async () => {
      // Given "Admin" assigns the following roles to the users using API
      //   | id    | role        |
      //   | Alice | Space Admin |
      await api.userHasAssignedRolesToUsers({
        stepUser: 'Admin',
        users: [{ id: 'Alice', role: 'Space Admin' }]
      })
      // And "Alice" creates the following project space using API
      //   | name       | id    |
      //   | Developers | dev.1 |
      await api.userHasCreatedProjectSpaces({
        stepUser: 'Alice',
        spaces: [{ name: 'Developers', id: 'dev.1' }]
      })
      // And "Alice" creates the following file in space "Developers" using API
      //   | name     | content     |
      //   | file.txt | 10000 x "a" |
      await api.userHasCreatedFilesInsideSpace({
        stepUser: 'Alice',
        files: [{ name: 'file.txt', space: 'Developers', content: 'a'.repeat(10000) }]
      })

      // When "Alice" navigates to the project space "dev.1"
      await ui.userNavigatesToSpace({ stepUser: 'Alice', space: 'dev.1' })
      // Then "Alice" should see the text "2 items with 10 kB in total (1 file, 1 folder including 1 hidden)" at the footer of the page
      await ui.userShouldSeeFooterText({
        stepUser: 'Alice',
        expectedText: '2 items with 10 kB in total (1 file, 1 folder including 1 hidden)'
      })

      // When "Alice" duplicates the following resource using dropdown-menu
      //   | file.txt |
      await ui.userDuplicatesResources({
        stepUser: 'Alice',
        method: fileAction.dropDownMenu,
        resources: ['file.txt']
      })

      // Then "Alice" should see the text "3 items with 20 kB in total (2 files, 1 folder including 1 hidden)" at the footer of the page
      await ui.userShouldSeeFooterText({
        stepUser: 'Alice',
        expectedText: '3 items with 20 kB in total (2 files, 1 folder including 1 hidden)'
      })
    })

    test('footer total size is updated after pasting a file in personal space', async () => {
      // Given "Alice" creates the following folder in personal space using API
      //   | name   |
      //   | folder |
      await api.userHasCreatedFolder({ stepUser: 'Alice', folderName: 'folder' })
      // And "Alice" creates the following files into personal space using API
      //   | pathToFile       | content     |
      //   | file.txt         | 10000 x "a" |
      //   | folder/other.txt | 10000 x "a" |
      await api.userHasCreatedFiles({
        stepUser: 'Alice',
        files: [
          { pathToFile: 'file.txt', content: 'a'.repeat(10000) },
          { pathToFile: 'folder/other.txt', content: 'a'.repeat(10000) }
        ]
      })

      // When "Alice" copies the following resource using dropdown-menu
      //   | resource | to     |
      //   | file.txt | folder |
      // (after pasting, the view is back at the root of the personal space)
      await ui.userCopiesResources({
        stepUser: 'Alice',
        actionType: fileAction.dropDownMenu,
        resources: [{ resource: 'file.txt', to: 'folder' }]
      })

      // Then "Alice" should see the text "2 items with 30 kB in total (1 file, 1 folder)" at the footer of the page
      await ui.userShouldSeeFooterText({
        stepUser: 'Alice',
        expectedText: '2 items with 30 kB in total (1 file, 1 folder)'
      })
    })
  }
)
