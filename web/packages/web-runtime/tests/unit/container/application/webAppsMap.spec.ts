import { getWebAppsMap } from '../../../../src/container/application'

describe('getWebAppsMap', () => {
  afterEach(() => {
    document.getElementById('web-apps-map')?.remove()
  })

  it('reads the map from the JSON data block', () => {
    const element = document.createElement('script')
    element.type = 'application/json'
    element.id = 'web-apps-map'
    element.textContent = JSON.stringify({ 'web-app-files': './web-app-files-abc.mjs' })
    document.head.appendChild(element)

    expect(getWebAppsMap()).toEqual({ 'web-app-files': './web-app-files-abc.mjs' })
  })

  it('returns an empty map if the data block is missing', () => {
    expect(getWebAppsMap()).toEqual({})
  })
})
