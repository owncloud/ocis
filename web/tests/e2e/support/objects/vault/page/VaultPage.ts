import { Locator, Page } from '@playwright/test'

export class VaultPage {
  private readonly page: Page

  public readonly driveOption: Locator
  public readonly vaultOption: Locator
  public readonly authenticatorHeading: Locator
  public readonly qrImage: Locator
  public readonly oneTimeCodeTextbox: Locator
  public readonly otpSubmitButton: Locator
  public readonly breadcrumb: Locator
  public readonly driveBreadcrumb: Locator
  public readonly vaultBreadcrumb: Locator
  public readonly accessDeniedLoginButton: Locator
  public readonly accessDeniedCardTitle: Locator
  public readonly accessDeniedCardHint: Locator

  public constructor({ page }: { page: Page }) {
    this.page = page

    this.driveOption = page.getByRole('button', { name: 'DRIVE' })
    this.vaultOption = page.getByRole('button', { name: 'VAULT' })
    this.authenticatorHeading = page.getByRole('heading', {
      name: 'Mobile Authenticator Setup'
    })
    this.qrImage = page.locator('#kc-totp-secret-qr-code')
    this.oneTimeCodeTextbox = page.locator('#totp')
    this.otpSubmitButton = page.getByRole('button', { name: 'Submit' })
    this.breadcrumb = page.locator('#files-breadcrumb')
    this.driveBreadcrumb = this.breadcrumb
      .locator('li')
      .first()
      .getByRole('link', { name: 'Drive' })
    this.vaultBreadcrumb = this.breadcrumb
      .locator('li')
      .first()
      .getByRole('link', { name: 'Vault' })
    this.accessDeniedLoginButton = page.locator('#exitAnchor')
    this.accessDeniedCardTitle = page.locator('.oc-login-card-title')
    this.accessDeniedCardHint = page.locator('.oc-login-card-body p')
  }

  public resourceCheckbox(resource: string): Locator {
    return this.page.locator(`//*[@data-test-resource-name="${resource}"]//ancestor::tr//input`)
  }

  public notification(title: string): Locator {
    return this.page.locator('.oc-notification-message-title', { hasText: title })
  }
}
