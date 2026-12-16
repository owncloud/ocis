import { test } from '../../environment/test'
import * as ui from '../../steps/ui/index'

// requires WEB_EXTENSIONS_INSTALL_ENABLED=true and WEB_EXTENSIONS_LOCAL_INSTALL_ENABLED=true on the server
test.describe('extensions', { tag: '@predefined-users' }, () => {
  test('local extensions can be uploaded and uninstalled without restart', async () => {
    // When "Admin" logs in
    await ui.userLogsIn({ stepUser: 'Admin' })

    // And "Admin" navigates to the app store
    await ui.userOpensAppStore({ stepUser: 'Admin' })

    // Then "Admin" should see the app store
    await ui.userShouldSeeAppStore({ stepUser: 'Admin' })

    // When "Admin" uploads the extension "e2e-extension.zip"
    await ui.userUploadsExtension({ stepUser: 'Admin', file: 'e2e-extension.zip' })

    // And "Admin" reloads the page
    await ui.userReloadsPage({ stepUser: 'Admin' })
    await ui.userShouldSeeAppStore({ stepUser: 'Admin' })

    // Then the extension should be loaded for "Admin"
    await ui.extensionShouldBeLoaded({ stepUser: 'Admin', loaded: true })

    // When "Admin" uninstalls the extension "e2e-extension"
    await ui.userUninstallsLocalExtension({ stepUser: 'Admin', id: 'e2e-extension' })

    // And "Admin" reloads the page
    await ui.userReloadsPage({ stepUser: 'Admin' })
    await ui.userShouldSeeAppStore({ stepUser: 'Admin' })

    // Then the extension should not be loaded for "Admin"
    await ui.extensionShouldBeLoaded({ stepUser: 'Admin', loaded: false })

    // And "Admin" logs out
    await ui.userLogsOut({ stepUser: 'Admin' })
  })
})
