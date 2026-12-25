import { Page } from '@playwright/test'

export const getVaultAccessToken = async (page: Page): Promise<string> => {
  const token = await page.evaluate(() => {
    for (const storage of [sessionStorage, localStorage]) {
      for (let i = 0; i < storage.length; i++) {
        try {
          const value = JSON.parse(storage.getItem(storage.key(i)!) ?? '')
          if (!value?.access_token) continue
          const payload = value.access_token.split('.')[1].replace(/-/g, '+').replace(/_/g, '/')
          if (JSON.parse(atob(payload)).acr === 'advanced') return value.access_token
        } catch {
          // not JSON or not a JWT, skip
        }
      }
    }
    return null
  })
  if (!token) {
    throw new Error(
      'No access token with acr "advanced" found in browser storage. Has the user completed the OTP step and entered Vault mode?'
    )
  }
  return token
}
