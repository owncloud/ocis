import { expect } from '@playwright/test'
import { analyzeAccessibilityConformityViolations } from '../../support/objects/a11y/actions'
import { test } from '../../environment/test'
import { application } from '../../environment/constants'
import * as api from '../../steps/api/api'
import * as ui from '../../steps/ui/index'

test(
  'Rename an open Markdown file without losing edits',
  { tag: '@predefined-users' },
  async ({ world }) => {
    const stepUser = 'Alice'
    await api.usersHaveBeenCreated({ stepUser: 'Admin', users: [stepUser] })
    await ui.userLogsIn({ stepUser })
    await ui.userCreatesResources({
      stepUser,
      resources: [{ name: 'draft.md', type: 'mdFile', content: 'Original' }]
    })
    const { page } = world.actorsEnvironment.getActor({ key: stepUser })
    const open = (resource: string) =>
      ui.userOpensResourceInViewer({ stepUser, resource, viewer: application.textEditor })
    await open('draft.md')
    const editor = page.locator('#text-editor-component .cm-content')
    await expect(editor).toContainText('Original')
    await editor.click()
    await page.keyboard.type('Unsaved')
    const trigger = page.getByRole('button', { name: 'Show context menu', exact: true })
    const menu = page.locator('#oc-openfile-contextmenu')
    const action = menu.getByRole('button', { name: 'Rename', exact: true })
    const input = page.getByRole('textbox', { name: 'File name' })
    const checkAccessibility = async (include: string) => {
      const violations = await analyzeAccessibilityConformityViolations({ page, include })
      expect(violations.map(({ id }) => id)).toEqual([])
    }
    await trigger.focus()
    await page.keyboard.press('Enter')
    await expect(action).toBeVisible()
    await checkAccessibility('#oc-openfile-contextmenu')
    const count = await menu.locator('.action-menu-item').count()
    for (
      let i = 0;
      i < count && !(await action.evaluate((el) => el === document.activeElement));
      i++
    ) {
      await page.keyboard.press('ArrowDown')
    }
    await expect(action).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(input).toBeFocused()
    await checkAccessibility('.oc-modal')
    await input.fill('bad/name.md')
    await expect(page.locator('.oc-modal-body-actions-confirm')).toBeDisabled()
    await expect(input).toHaveAttribute('aria-invalid', 'true')
    await expect(input).toHaveAccessibleDescription(/cannot contain/)
    await expect(page.locator('.oc-modal [role="alert"]')).toContainText('cannot contain')
    await checkAccessibility('.oc-modal')
    await page.keyboard.press('Escape')
    await expect(trigger).toBeFocused()
    await expect(page.locator('#app-top-bar-resource')).toContainText('draft')
    await trigger.click()
    await action.click()
    await input.fill('Team notes.md')
    await input.press('Enter')
    await expect(page.locator('#app-top-bar-resource')).toContainText('Team notes')
    await expect(page).toHaveURL(/Team%20notes\.md/)
    await expect(editor).toContainText('Unsaved')
    await page.locator('#app-save-action').click()
    await expect(page.locator('#app-save-action')).toBeDisabled()
    await ui.userClosesFileViewer({ stepUser })
    await expect(page.locator('[data-test-resource-name="Team notes.md"]')).toBeVisible()
    await expect(page.locator('[data-test-resource-name="draft.md"]')).toHaveCount(0)
    await open('Team notes.md')
    await expect(editor).toContainText('Unsaved')
    await ui.userClosesFileViewer({ stepUser })
    await ui.userLogsOut({ stepUser })
  }
)
