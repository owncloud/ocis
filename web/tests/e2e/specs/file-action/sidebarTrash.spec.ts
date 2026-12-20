import { expect } from '@playwright/test'
import { Accessibility } from '../../support/objects/a11y'
import type { World } from '../../environment/world'
import { test } from '../../environment/test'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

const stepUser = 'Alice'

async function openFolderList(
  world: World,
  view: string,
  folderNames: string[],
  itemsPerPage?: string
) {
  await api.usersHaveBeenCreated({ stepUser: 'Admin', users: [stepUser] })
  await api.userHasCreatedFolders({ stepUser, folderNames })
  await ui.userLogsIn({ stepUser })
  await ui.userNavigatesToPersonalSpacePage({ stepUser })
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  if (itemsPerPage) {
    await ui.userChangesItemsPerPage({ stepUser, itemsPerPage })
  }
  if (view === 'tiles') {
    await ui.userSwitchesToTilesViewMode({ stepUser })
  }
  const item = (name: string) =>
    page
      .locator(view === 'tiles' ? '.oc-tiles-item' : '.files-table tbody tr')
      .filter({ has: page.locator(`[data-test-resource-name="${name}"]`) })
  const target = page.locator('#web-nav-sidebar').getByRole('link', { name: 'Deleted files' })
  const status = page.locator('#web-nav-sidebar [role="status"]')
  const dragToTrash = async (name: string) => {
    await item(name).hover()
    await page.mouse.down()
    await target.hover()
    await target.hover()
  }
  return { page, item, status, dragToTrash }
}

for (const view of ['list', 'tiles']) {
  test(`Deleted files moves the entire selection across pages in ${view} view`, async ({
    world
  }) => {
    const folders = Array.from({ length: 23 }, (_, i) => `folder${i + 10}`)
    const { page, item, status, dragToTrash } = await openFolderList(world, view, folders, '20')
    await ui.userSelectsResource({ stepUser, resource: 'folder10' })
    await ui.userNavigatesToPageNumber({ stepUser, pageNumber: '2' })
    await dragToTrash('folder32')
    await expect(status).toHaveText('Release to move 2 items to Deleted files.')
    await page.mouse.up()
    await expect(item('folder32')).toHaveCount(0)
    await expect(item('folder31')).toBeVisible()
    await ui.userNavigatesToPageNumber({ stepUser, pageNumber: '1' })
    await expect(item('folder11')).toBeVisible()
    await expect(item('folder10')).toHaveCount(0)
  })

  test(`Deleted files announces drops and preserves keyboard focus in ${view} view`, async ({
    world
  }) => {
    const { page, item, status, dragToTrash } = await openFolderList(world, view, [
      'folder1',
      'folder2',
      'folder3',
      'folder4'
    ])
    await expect(status).toHaveText('')
    await Accessibility.assertNoSevereA11yViolations(
      page,
      ['sidebarNavigationMenu'],
      'Deleted files drop target'
    )
    const first = item('folder1')
    await dragToTrash('folder1')
    await expect(status).toHaveText('Release to move one item to Deleted files.')
    await page.mouse.up()
    await expect(status).toHaveText('')
    await expect(first).toHaveCount(0)
    const deleteByKeyboard = async (name: string) => {
      const row = item(name)
      await row.locator('.context-menu-quick-action').press('Enter')
      const remove = page.locator('.oc-drop .oc-files-actions-delete-trigger:visible')
      await expect(remove).toBeVisible()
      await expect(page.locator('.oc-drop .action-menu-item:focus')).toHaveCount(1)
      const actions = await page.locator('.oc-drop .action-menu-item:visible').count()
      for (
        let i = 0;
        i < actions && !(await page.locator('.oc-files-actions-delete-trigger:focus').count());
        i++
      ) {
        await page.keyboard.press('ArrowDown')
      }
      await expect(remove).toBeFocused()
      await page.keyboard.press('Enter')
      await expect(row).toHaveCount(0)
    }
    await deleteByKeyboard('folder2')
    await expect(item('folder3').locator('.oc-resource-details .oc-resource-link')).toBeFocused()
    await deleteByKeyboard('folder4')
    await expect(item('folder3').locator('.oc-resource-details .oc-resource-link')).toBeFocused()
    await deleteByKeyboard('folder3')
    await expect(page.locator('#files-breadcrumb button[aria-current="page"]')).toBeFocused()
  })
}

test('Deleted files rejects a second drag while a tile is being deleted', async ({ world }) => {
  const { page, item, status, dragToTrash } = await openFolderList(world, 'tiles', ['folder1'])
  let releaseDelete: () => void
  const pending = new Promise<void>((resolve) => {
    releaseDelete = resolve
  })
  let deletes = 0
  await page.route('**/dav/**', async (route) => {
    if (route.request().method() === 'DELETE') {
      deletes++
      await pending
    }
    await route.continue()
  })
  try {
    await dragToTrash('folder1')
    await expect(status).toHaveText('Release to move one item to Deleted files.')
    await page.mouse.up()
    await expect.poll(() => deletes).toBe(1)
    await expect(status).toHaveText('')
    await dragToTrash('folder1')
    await expect(item('folder1').getByRole('checkbox')).not.toBeChecked()
    await expect(status).toHaveText('')
    await page.mouse.up()
  } finally {
    releaseDelete()
  }
  await expect(item('folder1')).toHaveCount(0)
  expect(deletes).toBe(1)
})
