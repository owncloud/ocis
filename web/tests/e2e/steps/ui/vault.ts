import { expect } from '@playwright/test'
import { getWorld } from '../../environment/world'
import { config } from '../../config'
import { VaultActions, VaultPage } from '../../support/objects/vault'
import { setVaultAccessToken } from '../../support/api/token/vaultToken'

/**
 * Switch user from Drive → Vault mode
 */
export async function userSwitchesToVaultMode({ stepUser }: { stepUser: string }): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultActions = new VaultActions({ page })
  await vaultActions.userEntersVaultMode()
}

/**
 * Assert user is redirected to the MFA authenticator page
 */
export async function userIsRedirectedToAuthenticatorPage({
  stepUser
}: {
  stepUser: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await expect(page).toHaveURL((url) => url.href.startsWith(config.keycloakUrl))
  await expect(vaultPage.authenticatorHeading).toBeVisible()
}

/**
 * Assert user is in Vault mode
 */
export async function userIsInVaultMode({ stepUser }: { stepUser: string }): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  const vaultPageUrl = `${config.baseUrl}/vault`
  await expect(page).toHaveURL((url) => url.href.startsWith(vaultPageUrl))
  await expect(vaultPage.vaultBreadcrumb).toBeVisible()
}

/**
 * Store the vault access token (acr "advanced") issued after the OTP login
 */
export async function userStoresVaultAccessToken({
  stepUser
}: {
  stepUser: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const user = world.usersEnvironment.getUser({ key: stepUser })
  await setVaultAccessToken({ user, page })
}

/**
 * Switch user from Vault → Drive mode
 */
export async function userSwitchesToDriveMode({ stepUser }: { stepUser: string }): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultActions = new VaultActions({ page })
  await vaultActions.userEntersDriveMode()
}

/**
 * Assert user is in Drive mode
 */
export async function userIsInDriveMode({ stepUser }: { stepUser: string }): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  const drivePageUrl = `${config.baseUrl}/files`
  await expect(page).toHaveURL((url) => url.href.startsWith(drivePageUrl))
  await expect(vaultPage.driveBreadcrumb).toBeVisible()
}

/**
 * Assert the breadcrumb bar displays the expected mode (Drive or Vault)
 */
export async function userSeesModeInBreadcrumb({
  stepUser,
  mode
}: {
  stepUser: string
  mode: 'Drive' | 'Vault'
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await expect(vaultPage.breadcrumbModeItem).toHaveText(mode)
}

/**
 * Navigate straight to a vault URL, simulating URL manipulation
 */
export async function userNavigatesToVaultViaUrl({
  stepUser
}: {
  stepUser: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  await page.goto(`${config.baseUrl}/vault/account`)
}

/**
 * Assert user was denied and landed on the access-denied page
 */
export async function userIsOnAccessDeniedPage({ stepUser }: { stepUser: string }): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await expect(page).toHaveURL((url) => url.pathname.startsWith('/access-denied'))
  await expect(vaultPage.accessDeniedLoginButton).toBeVisible()
  await expect(vaultPage.accessDeniedCardTitle).toHaveText('Access denied')
  await expect(vaultPage.accessDeniedCardHint).toHaveText(
    'You do not have permission to access this area. You are still logged in.'
  )
}

export async function userContinuesFromAccessDeniedPage({
  stepUser
}: {
  stepUser: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await vaultPage.accessDeniedLoginButton.click()
  await page.locator('#web-content').waitFor()
}

/**
 * Select a resource and copy it with the keyboard shortcut, without pasting it
 */
export async function userCopiesResourceWithKeyboard({
  stepUser,
  resource
}: {
  stepUser: string
  resource: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await vaultPage.resourceCheckbox(resource).click()
  await page.keyboard.press('ControlOrMeta+c')
  await expect(vaultPage.notification('Copied to clipboard!')).toBeVisible()
}

/**
 * Paste the clipboard with the keyboard shortcut
 */
export async function userPastesWithKeyboard({ stepUser }: { stepUser: string }): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  await page.keyboard.press('ControlOrMeta+v')
}

/**
 * Assert the warning shown when pasting the vault clipboard outside the vault
 */
export async function userShouldSeeClipboardClearedWarning({
  stepUser
}: {
  stepUser: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await expect(
    vaultPage.notification(
      'To protect your data, the clipboard was cleared when switching context.'
    )
  ).toBeVisible()
}

/**
 * Assert the notification shown when copying a resource succeeds
 */
export async function userShouldSeeCopySuccessNotification({
  stepUser,
  expectedText
}: {
  stepUser: string
  expectedText: string
}): Promise<void> {
  const world = getWorld()
  const { page } = world.actorsEnvironment.getActor({ key: stepUser })
  const vaultPage = new VaultPage({ page })
  await expect(vaultPage.notification(expectedText)).toBeVisible()
}
