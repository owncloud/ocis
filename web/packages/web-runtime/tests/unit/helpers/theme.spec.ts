import { loadTheme } from '../../../src/helpers/theme'
import defaultTheme from '../../../themes/owncloud/theme.json'
import merge from 'lodash-es/merge'
import { ThemingConfig, WebThemeConfig } from '@ownclouders/web-pkg'
import { mock } from 'vitest-mock-extended'
import { existsSync } from 'fs'
import { resolve } from 'path'

vi.mock('@ownclouders/web-pkg', async (importOriginal) => {
  const actual = await importOriginal<any>()
  return {
    ...actual,
    ThemingConfig: {
      parse: vi.fn((arg) => arg),
      safeParse: (arg: unknown) => actual.ThemingConfig.safeParse(arg)
    }
  }
})

vi.spyOn(console, 'error').mockImplementation(() => undefined)

const shareRoles = defaultTheme.common.shareRoles as Record<string, { iconName: string }>

const defaultOwnCloudTheme = {
  defaults: {
    ...defaultTheme.clients.web.defaults,
    common: defaultTheme.common
  },
  themes: defaultTheme.clients.web.themes
}

describe('theme loading and error reporting', () => {
  it('the locally included theme should be valid', () => {
    const { success } = ThemingConfig.safeParse(defaultTheme)
    expect(success).toBeTruthy()
  })

  it('the default web theme should be valid', () => {
    const { success } = WebThemeConfig.safeParse(defaultOwnCloudTheme)
    expect(success).toBeTruthy()
  })

  it('maps the "can edit with versions" roles to the pencil-plus icon and "can edit" to the plain pencil', () => {
    const editWithVersionsRoleIds = [
      '8f4701d9-c68f-4109-a482-88e22ee32805',
      '0911d62b-1e3f-4778-8b1b-903b7e4e8476',
      'b173329d-cf2e-42f0-a595-ee410645d840'
    ]

    editWithVersionsRoleIds.forEach((roleId) => {
      expect(shareRoles[roleId].iconName).toBe('pencil-plus')
    })

    expect(shareRoles['a5f73816-4d4b-452d-8973-3b61c3d0bed4'].iconName).toBe('pencil')
  })

  it('has a matching fill icon asset for every share role icon in the default theme', () => {
    const iconsDir = resolve(__dirname, '../../../../design-system/src/assets/icons')

    Object.values(shareRoles).forEach(({ iconName }) => {
      expect(existsSync(resolve(iconsDir, `${iconName}-fill.svg`))).toBe(true)
    })
  })

  it('every theme carries a tag colour list of the same length', () => {
    const lengths = defaultTheme.clients.web.themes.map(
      (theme) => theme.designTokens.tagColorsList.length
    )

    expect(lengths.length).toBeGreaterThan(0)
    expect(new Set(lengths).size).toBe(1)
    expect(lengths[0]).toBeGreaterThan(0)
  })

  it('should load the default theme if location is empty', async () => {
    const theme = await loadTheme()
    expect(theme).toMatchObject(defaultOwnCloudTheme)
  })

  it('should load the default theme if location is not a json file extension', async () => {
    const theme = await loadTheme('some_location_without_json_file_ending.xml')
    expect(theme).toMatchObject(defaultOwnCloudTheme)
  })

  it('should load the default theme if location is not found', async () => {
    vi.spyOn(global, 'fetch').mockResolvedValue(mock<Response>({ status: 404 }))
    const theme = await loadTheme('http://www.owncloud.com/unknown.json')
    expect(theme).toMatchObject(defaultOwnCloudTheme)
  })

  it('should load the default theme if location is not a valid json file', async () => {
    const customTheme = merge({}, defaultTheme, { default: { logo: { login: 'custom.svg' } } })
    vi.spyOn(global, 'fetch').mockResolvedValue(
      mock<Response>({ status: 404, json: () => Promise.resolve(customTheme) })
    )
    const theme = await loadTheme('http://www.owncloud.com/invalid.json')
    expect(theme).toMatchObject(defaultOwnCloudTheme)
  })

  it('should load the default theme if server errors', async () => {
    vi.spyOn(global, 'fetch').mockRejectedValue(new Error())
    const theme = await loadTheme('http://www.owncloud.com')
    expect(theme).toMatchObject(defaultOwnCloudTheme)
  })

  it('should load the custom theme if a custom location is given', async () => {
    const customTheme = merge({}, defaultOwnCloudTheme, {
      defaults: { logo: { login: 'custom.svg' } }
    })

    vi.spyOn(global, 'fetch').mockResolvedValue(
      mock<Response>({
        status: 404,
        json: () =>
          Promise.resolve({
            common: defaultTheme.common,
            clients: {
              web: {
                defaults: customTheme.defaults,
                themes: customTheme.themes
              }
            }
          })
      })
    )

    const theme1 = await loadTheme('http://www.owncloud.com/custom.json')
    const theme2 = await loadTheme('/custom.json')

    expect(theme1).toMatchObject(customTheme)
    expect(theme2).toMatchObject(customTheme)
  })
})
