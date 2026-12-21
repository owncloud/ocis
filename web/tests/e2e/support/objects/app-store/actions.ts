import { Download, Page } from '@playwright/test'
import util from 'util'
import { objects } from '../../index'

const selectors = {
  appLoadingSpinner: '#app-loading-spinner',
  appSwitcherButton: '#_appSwitcherButton',
  appStoreMenuButton: 'data-test-id=app.app-store.menuItem',
  downloadButton: '//a[contains(., "%s")]/ancestor::li//button[.//span[text()="Download"]]',
  downloadVersionButton: '//tr[@data-item-id="%s"]//button[.//span[text()="Download"]]',
  appStoreHeadline: '.app-list-headline',
  appList: '.app-list',
  appTileTitle: '.app-tile-title',
  selectAppTitle: '//a[contains(.,"%s")]',
  appDetailsBack: '.app-details-back',
  appDetailsTitle: '//h2[contains(@class, "app-details-title")][text()="%s"]',
  appsFilter: '#apps-filter',
  tag: '//button[contains(@class,"oc-tag")][span[text()="%s"]]',
  appTag: '//a[contains(.,"%s")]/following::button[contains(@class,"oc-tag")][span[text()="%s"]][1]'
}

export const openAppStore = async (args: { page: Page }): Promise<void> => {
  const { page } = args
  await page.locator(selectors.appSwitcherButton).click()
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appSwitcherDropdown'],
    'app switcher dropdown'
  )
  await page.locator(selectors.appStoreMenuButton).click()
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
  await page.locator(selectors.appLoadingSpinner).waitFor({ state: 'detached' })
}
export const navigateToAppStoreOverview = async (args: { page: Page }): Promise<void> => {
  const { page } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appDetails'],
    'app details page'
  )
  await page.locator(selectors.appDetailsBack).click()
  await page.locator(selectors.appDetailsBack).waitFor({ state: 'detached' })
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
}

export const waitForAppStoreToBeVisible = async (args: { page: Page }): Promise<void> => {
  const { page } = args
  await page.locator(selectors.appStoreHeadline).waitFor()
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
}

export const getAppsList = async (args: { page: Page }): Promise<string[]> => {
  const { page } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
  return page.locator(selectors.appTileTitle).allTextContents()
}

export const setSearchTerm = async (args: { page: Page; searchTerm: string }): Promise<void> => {
  const { page, searchTerm } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
  return page.locator(selectors.appsFilter).fill(searchTerm)
}

export const selectAppTag = async (args: {
  page: Page
  app: string
  tag: string
}): Promise<void> => {
  const { page, app, tag } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
  return page.locator(util.format(selectors.appTag, app, tag)).click()
}
export const selectTag = async (args: { page: Page; tag: string }): Promise<void> => {
  const { page, tag } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
  return page.locator(util.format(selectors.tag, tag)).click()
}

export const selectApp = async (args: { page: Page; app: string }): Promise<void> => {
  const { page, app } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appStore'],
    'app store page'
  )
  await page.locator(util.format(selectors.selectAppTitle, app)).click()
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appDetails'],
    'app details page'
  )
}

export const waitForAppDetailsToBeVisible = async (args: { page: Page; app }): Promise<void> => {
  const { page, app } = args
  await page.locator(util.format(selectors.appDetailsTitle, app)).waitFor()
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appDetails'],
    'app details page'
  )
}

export const downloadAppVersion = async (args: {
  page: Page
  version: string
}): Promise<string> => {
  const { page, version } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    ['appDetails'],
    'app details page'
  )
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.locator(util.format(selectors.downloadVersionButton, version)).click()
  ])
  return download.suggestedFilename()
}

export const downloadApp = async (args: { page: Page; app: string }): Promise<Download> => {
  const { page, app } = args
  await objects.a11y.Accessibility.assertNoSevereA11yViolations(
    page,
    [selectors.appList],
    'app list page'
  )
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.locator(util.format(selectors.downloadButton, app)).click()
  ])

  return download
}

const extensionSelectors = {
  uploadButton: '#app-store-upload-extension',
  uploadFileInput: '#upload-extension-file',
  modalConfirm: '.oc-modal-body-actions-confirm',
  localExtension: '//li[contains(@class,"local-extensions-item")][.//span[text()="%s"]]',
  uninstallButton: '//button[.//span[text()="Uninstall"]]'
}

export const uploadExtension = async (args: { page: Page; path: string }): Promise<void> => {
  const { page, path } = args
  await page.locator(extensionSelectors.uploadButton).click()
  await page.locator(extensionSelectors.uploadFileInput).setInputFiles(path)
  await Promise.all([
    page.waitForResponse(
      (resp) =>
        resp.url().endsWith('/web/extensions/upload') &&
        resp.request().method() === 'POST' &&
        resp.status() === 201
    ),
    page.locator(extensionSelectors.modalConfirm).click()
  ])
}

export const uninstallLocalExtension = async (args: { page: Page; id: string }): Promise<void> => {
  const { page, id } = args
  const item = page.locator(util.format(extensionSelectors.localExtension, id))
  await item.locator(extensionSelectors.uninstallButton).click()
  await Promise.all([
    page.waitForResponse(
      (resp) =>
        resp.url().endsWith(`/web/extensions/${id}`) &&
        resp.request().method() === 'DELETE' &&
        resp.status() === 204
    ),
    page.locator(extensionSelectors.modalConfirm).click()
  ])
}

export const isExtensionScriptLoaded = (args: { page: Page }): Promise<boolean> => {
  const { page } = args
  return page.evaluate(
    () => (window as unknown as { __e2eExtensionLoaded?: boolean }).__e2eExtensionLoaded === true
  )
}
