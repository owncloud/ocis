import { test } from '../../environment/test'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'
import { fileAction, resourcePage } from '../../environment/constants'

test.describe('Undo delete action', { tag: '@predefined-users' }, () => {
  test.beforeEach(async () => {
    await api.usersHaveBeenCreated({ stepUser: 'Admin', users: ['Alice'] })
    await ui.userLogsIn({ stepUser: 'Alice' })
  })

  test.afterEach(async () => {
    await ui.userLogsOut({ stepUser: 'Alice' })
  })

  test('undo deleting a file', async () => {
    await api.userHasCreatedFiles({
      stepUser: 'Alice',
      files: [{ pathToFile: 'file.txt', content: 'some content' }]
    })

    await ui.userOpensApplication({ stepUser: 'Alice', name: 'files' })

    await ui.userDeletesResources({
      stepUser: 'Alice',
      actionType: fileAction.sideBarPanel,
      resources: [{ name: 'file.txt' }],
      navigateBackToStartURl: false
    })

    await ui.userUndoesDelete({
      stepUser: 'Alice',
      resource: 'file.txt',
      via: fileAction.toast
    })

    await ui.userShouldSeeResources({
      listType: resourcePage.filesList,
      stepUser: 'Alice',
      resources: ['file.txt']
    })

    await ui.userDeletesResources({
      stepUser: 'Alice',
      actionType: fileAction.batchAction,
      resources: [{ name: 'file.txt' }],
      navigateBackToStartURl: false
    })

    await ui.userUndoesDelete({
      stepUser: 'Alice',
      resource: 'file.txt',
      via: fileAction.keyboard
    })

    await ui.userShouldSeeResources({
      listType: resourcePage.filesList,
      stepUser: 'Alice',
      resources: ['file.txt']
    })

    await ui.userNavigatesToTrashbin({ stepUser: 'Alice' })
    await ui.userShouldNotSeeTheResources({
      listType: resourcePage.trashbin,
      stepUser: 'Alice',
      resources: ['file.txt']
    })
  })

  test('undo deleting a folder', async () => {
    await api.userHasCreatedFolders({
      stepUser: 'Alice',
      folderNames: ['folder_to_share']
    })
    await api.userHasCreatedFiles({
      stepUser: 'Alice',
      files: [{ pathToFile: 'folder_to_share/inner.txt', content: 'inside folder' }]
    })

    await ui.userOpensApplication({ stepUser: 'Alice', name: 'files' })

    await ui.userDeletesResources({
      stepUser: 'Alice',
      actionType: fileAction.sideBarPanel,
      resources: [{ name: 'folder_to_share' }],
      navigateBackToStartURl: false
    })

    await ui.userUndoesDelete({
      stepUser: 'Alice',
      resource: 'folder_to_share',
      via: fileAction.toast
    })

    await ui.userShouldSeeResources({
      listType: resourcePage.filesList,
      stepUser: 'Alice',
      resources: ['folder_to_share']
    })

    await ui.userDeletesResources({
      stepUser: 'Alice',
      actionType: fileAction.batchAction,
      resources: [{ name: 'folder_to_share' }],
      navigateBackToStartURl: false
    })

    await ui.userUndoesDelete({
      stepUser: 'Alice',
      resource: 'folder_to_share',
      via: fileAction.keyboard
    })

    await ui.userShouldSeeResources({
      listType: resourcePage.filesList,
      stepUser: 'Alice',
      resources: ['folder_to_share']
    })

    await ui.userOpensResource({ stepUser: 'Alice', resource: 'folder_to_share' })
    await ui.userShouldSeeResources({
      listType: resourcePage.filesList,
      stepUser: 'Alice',
      resources: ['inner.txt']
    })

    await ui.userNavigatesToTrashbin({ stepUser: 'Alice' })
    await ui.userShouldNotSeeTheResources({
      listType: resourcePage.trashbin,
      stepUser: 'Alice',
      resources: ['folder_to_share']
    })
  })
})
