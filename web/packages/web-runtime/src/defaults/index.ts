import App from '../App.vue'
import TokenRenewal from '../pages/tokenRenewal.vue'
import missingOrInvalidConfigPage from '../pages/missingOrInvalidConfig.vue'
import { mergeTranslations } from '../helpers/language'

export * from './languages'

export const pages = {
  success: App,
  failure: missingOrInvalidConfigPage,
  tokenRenewal: TokenRenewal
}

export const loadTranslations = async () => {
  const { coreTranslations, clientTranslations, pkgTranslations, odsTranslations } =
    await import('./json')

  return mergeTranslations(coreTranslations, clientTranslations, pkgTranslations, odsTranslations)
}

export const loadDesignSystem = async () => {
  return (await import('@ownclouders/design-system')).default
}
