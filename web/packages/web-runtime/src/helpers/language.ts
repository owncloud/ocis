import { ApplicationInformation } from '@ownclouders/web-pkg'
import { Language, Translations } from 'vue3-gettext'

type MessageTranslation = Translations[string][string]
type ContextTranslations = Record<string, string | string[]>

const isContextMap = (message: MessageTranslation): message is ContextTranslations =>
  typeof message === 'object' && message !== null && !Array.isArray(message)

// vue3-gettext stores the context-less variant of a msgid under the '' context key
const toContextMap = (message: MessageTranslation): ContextTranslations =>
  isContextMap(message) ? message : { '': message }

const mergeMessage = (
  target: MessageTranslation | undefined,
  source: MessageTranslation
): MessageTranslation => {
  if (target === undefined || (!isContextMap(target) && !isContextMap(source))) {
    return source
  }
  return { ...toContextMap(target), ...toContextMap(source) }
}

/**
 * Merges translation catalogues, later sources taking precedence.
 *
 * The same msgid can be translated with a context in one catalogue and without one in
 * another. A plain merge lets one variant overwrite the other, so the lost variant falls
 * back to the untranslated msgid. Both variants are therefore kept side by side.
 */
export const mergeTranslations = (...sources: (Translations | undefined)[]): Translations => {
  const result: Translations = {}
  for (const source of sources) {
    for (const [lang, messages] of Object.entries(source || {})) {
      const target = (result[lang] ??= {})
      for (const [msgid, message] of Object.entries(messages)) {
        target[msgid] = mergeMessage(target[msgid], message)
      }
    }
  }
  return result
}

export const setCurrentLanguage = ({
  language,
  languageSetting = null
}: {
  language: Language
  languageSetting?: string
}): void => {
  let currentLanguage = languageSetting
  if (currentLanguage) {
    if (currentLanguage.indexOf('-')) {
      currentLanguage = currentLanguage.split('-')[0]
    }
    language.current = currentLanguage
    document.documentElement.lang = currentLanguage
  }
}

/**
 * Loads all app translations for one given language.
 * This should be called each time the language is being changed.
 */
export const loadAppTranslations = ({
  apps,
  gettext,
  lang
}: {
  apps: Record<string, ApplicationInformation>
  gettext: Language
  lang: string
}) => {
  if (!gettext.translations[lang]) {
    return
  }

  const appTranslations = Object.values(apps)
    .filter(({ translations }) => translations?.[lang])
    .map(({ translations }) => ({ [lang]: translations[lang] }))

  gettext.translations = mergeTranslations(gettext.translations, ...appTranslations)
}
