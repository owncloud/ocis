import { createGettext, Translations } from 'vue3-gettext'
import { ApplicationInformation } from '@ownclouders/web-pkg'
import { loadAppTranslations, mergeTranslations } from '../../../src/helpers/language'

const translate = (translations: Translations, msgid: string, context?: string) => {
  const gettext = createGettext({ silent: true, translations, defaultLanguage: 'de' })
  return context ? gettext.$pgettext(context, msgid) : gettext.$gettext(msgid)
}

describe('mergeTranslations', () => {
  it('lets later sources override plain translations', () => {
    const merged = mergeTranslations({ de: { Close: 'Zu' } }, { de: { Close: 'Schließen' } })
    expect(merged).toEqual({ de: { Close: 'Schließen' } })
  })

  it('keeps languages and msgids from all sources', () => {
    const merged = mergeTranslations(
      { de: { Close: 'Schließen' } },
      { de: { Open: 'Öffnen' }, fr: { Close: 'Fermer' } }
    )
    expect(merged).toEqual({ de: { Close: 'Schließen', Open: 'Öffnen' }, fr: { Close: 'Fermer' } })
  })

  it('ignores undefined sources', () => {
    expect(mergeTranslations({ de: { Close: 'Schließen' } }, undefined)).toEqual({
      de: { Close: 'Schließen' }
    })
  })

  it('does not mutate its sources', () => {
    const first = { de: { Close: { ctx: 'Schließen' } } }
    mergeTranslations(first, { de: { Close: 'Zu' } })
    expect(first).toEqual({ de: { Close: { ctx: 'Schließen' } } })
  })

  describe('when a msgid is translated with and without a context', () => {
    const withContext: Translations = {
      de: { 'Space is enabled': { ctx: 'Der Space ist aktiviert' } }
    }
    const withoutContext: Translations = { de: { 'Space is enabled': 'Space ist aktiviert' } }

    it.each([
      ['context first', [withContext, withoutContext]],
      ['plain first', [withoutContext, withContext]]
    ])('keeps both variants (%s)', (_, sources) => {
      const merged = mergeTranslations(...sources)
      expect(merged.de['Space is enabled']).toEqual({
        '': 'Space ist aktiviert',
        ctx: 'Der Space ist aktiviert'
      })
      expect(translate(merged, 'Space is enabled', 'ctx')).toBe('Der Space ist aktiviert')
      expect(translate(merged, 'Space is enabled')).toBe('Space ist aktiviert')
    })

    it('keeps plural forms as the context-less variant', () => {
      const merged = mergeTranslations(
        { de: { '%{n} file': ['%{n} Datei', '%{n} Dateien'] } },
        { de: { '%{n} file': { ctx: 'eine Datei' } } }
      )
      expect(merged.de['%{n} file']).toEqual({
        '': ['%{n} Datei', '%{n} Dateien'],
        ctx: 'eine Datei'
      })
    })

    it('merges contexts of the same msgid', () => {
      const merged = mergeTranslations(
        { de: { Close: { a: 'A', b: 'B' } } },
        { de: { Close: { b: 'B2', c: 'C' } } }
      )
      expect(merged.de.Close).toEqual({ a: 'A', b: 'B2', c: 'C' })
    })
  })
})

describe('loadAppTranslations', () => {
  const app = (translations: Translations) => ({ translations }) as ApplicationInformation

  it('adds app translations without dropping contexted core translations', () => {
    const gettext = createGettext({
      silent: true,
      defaultLanguage: 'de',
      translations: { de: { 'Space is enabled': { ctx: 'Der Space ist aktiviert' } } }
    })
    loadAppTranslations({
      apps: {
        admin: app({ de: { 'Space is enabled': 'Space ist aktiviert' } }),
        files: app({ de: { Files: 'Dateien' } }),
        none: app(undefined)
      },
      gettext,
      lang: 'de'
    })

    expect(gettext.$pgettext('ctx', 'Space is enabled')).toBe('Der Space ist aktiviert')
    expect(gettext.$gettext('Space is enabled')).toBe('Space ist aktiviert')
    expect(gettext.$gettext('Files')).toBe('Dateien')
  })

  it('does nothing when the language has no core translations', () => {
    const gettext = createGettext({ silent: true, defaultLanguage: 'de', translations: {} })
    loadAppTranslations({
      apps: { files: app({ fr: { Files: 'Fichiers' } }) },
      gettext,
      lang: 'fr'
    })
    expect(gettext.translations).toEqual({})
  })
})
