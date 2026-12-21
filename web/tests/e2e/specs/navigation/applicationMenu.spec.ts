import { test } from '../../environment/test'
import * as ui from '../../steps/ui/index'
import * as api from '../../steps/api/api'
import { resourcePage, quotaType } from '../../environment/constants'

test.describe('Application menu', { tag: '@predefined-users' }, () => {
  test.beforeEach(async () => {
    await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
    await ui.userLogsIn({ stepUser: 'Alice' })
  })

  test('Open text editor via application menu', async () => {
    await ui.userOpensApplication({ stepUser: 'Alice', name: 'text-editor' })
    await ui.userAddsContentInTextEditor({ stepUser: 'Alice', text: 'Hello world' })
    await ui.userSavesTextEditor({ stepUser: 'Alice' })
    await ui.userClosesFileViewer({ stepUser: 'Alice' })
    await ui.userShouldSeeResources({
      listType: resourcePage.filesList,
      stepUser: 'Alice',
      resources: ['New file.txt']
    })
    // the used quota is updated after saving, without reloading the page
    await ui.userShouldHaveQuota({
      stepUser: 'Alice',
      quota: '11',
      type: quotaType.used,
      reload: false
    })
    await ui.userLogsOut({ stepUser: 'Alice' })
  })
})
