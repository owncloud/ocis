import { expect } from '@playwright/test'
import {
  fillOnlyOfficeDocumentContent,
  waitForOnlyOfficeEditor
} from '../../support/objects/app-files/resource/webOffice'
import { analyzeAccessibilityConformityViolations } from '../../support/objects/a11y/actions'
import { test } from '../../environment/test'
import { application } from '../../environment/constants'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

test('Rename a Word document while editing in OnlyOffice', async ({ world }) => {
  const stepUser = 'Alice'
  await api.usersHaveBeenCreated({ stepUser: 'Admin', users: [stepUser] })
  await ui.userLogsIn({ stepUser })
  await ui.userCreatesResources({
    stepUser,
    resources: [{ name: 'Report.docx', type: 'Microsoft Word', content: 'First draft' }]
  })
  await ui.resourceShouldNotBeLockedForUser({ stepUser, resource: 'Report.docx' })
  await ui.userOpensResourceInViewer({
    stepUser,
    resource: 'Report.docx',
    viewer: application.onlyOffice
  })
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  // A second tab uses the same account, provider and file, but has a distinct editing session.
  const second = await page.context().newPage()
  try {
    await second.goto(page.url())
    await waitForOnlyOfficeEditor(second)
    await second.locator('#oc-openfile-contextmenu-trigger').click()
    await second.locator('#oc-openfile-contextmenu').getByRole('button', { name: 'Rename' }).click()
    await second.getByRole('textbox', { name: 'File name' }).fill('Other session.docx')
    await second.locator('.oc-modal-body-actions-confirm').click()
    await expect(second.locator('.oc-notification-message-danger')).toContainText('file is locked')
    await expect(second.locator('#app-top-bar-resource')).toContainText('Report.docx')
  } finally {
    await second.close()
    await page.bringToFront()
  }
  const documentFrame = page.frameLocator('iframe[name="app-iframe"]')
  const body = await documentFrame.locator('body').elementHandle()
  await page.locator('#oc-openfile-contextmenu-trigger').click()
  await expect(
    page.locator('#oc-openfile-contextmenu').getByText('Rename', { exact: true })
  ).toBeVisible()
  expect(
    await analyzeAccessibilityConformityViolations({ page, include: '#oc-openfile-contextmenu' })
  ).toEqual([])
  await page.locator('#oc-openfile-contextmenu').getByText('Rename', { exact: true }).click()
  await expect(page.getByRole('textbox', { name: 'File name' })).toBeFocused()
  expect(await analyzeAccessibilityConformityViolations({ page, include: '.oc-modal' })).toEqual([])
  await page.locator('.oc-modal input').fill('Revised.docx')
  await page.locator('.oc-modal-body-actions-confirm').click()
  await expect(page.locator('#app-top-bar-resource')).toContainText('Revised')
  await expect(page).toHaveURL(/Revised\.docx/)
  expect(await body.evaluate((element) => element.isConnected)).toBe(true)
  await ui.userShouldSeeContentInEditor({
    stepUser,
    expectedContent: 'First draft',
    editor: 'OnlyOffice'
  })
  await fillOnlyOfficeDocumentContent(page, 'Second draft')
  await ui.userClosesFileViewer({ stepUser })
  await expect(page.locator('[data-test-resource-name="Revised.docx"]')).toBeVisible()
  await ui.resourceShouldNotBeLockedForUser({ stepUser, resource: 'Revised.docx' })
  await ui.userOpensResourceInViewer({
    stepUser,
    resource: 'Revised.docx',
    viewer: application.onlyOffice
  })
  await ui.userShouldSeeContentInEditor({
    stepUser,
    expectedContent: 'Second draft',
    editor: 'OnlyOffice'
  })
  await ui.userClosesFileViewer({ stepUser })
  await ui.userLogsOut({ stepUser })
})
