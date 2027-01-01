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
  public readonly breadcrumbModeItem: Locator
  public readonly driveBreadcrumb: Locator
  public readonly vaultBreadcrumb: Locator
  public readonly accessDeniedLoginButton: Locator
  public readonly accessDeniedCardTitle: Locator
  public readonly accessDeniedCardHint: Locator

  public constructor({ page }: { page: Page }) {
    this.page = page

    this.driveOption = page.getByRole('button', { name: 'Drive', exact: true })
    this.vaultOption = page.getByRole('button', { name: 'Vault', exact: true })
    this.authenticatorHeading = page.getByRole('heading', {
      name: 'Mobile Authenticator Setup'
    })
    this.qrImage = page.locator('#kc-totp-secret-qr-code')
    this.oneTimeCodeTextbox = page.locator('#totp')
    this.otpSubmitButton = page.getByRole('button', { name: 'Submit' })
    this.breadcrumb = page.locator('#files-breadcrumb')
    this.breadcrumbModeItem = this.breadcrumb.locator('li').first()
    this.driveBreadcrumb = this.breadcrumbModeItem.getByRole('link', { name: 'Drive', exact: true })
    this.vaultBreadcrumb = this.breadcrumbModeItem.getByRole('link', { name: 'Vault', exact: true })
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
