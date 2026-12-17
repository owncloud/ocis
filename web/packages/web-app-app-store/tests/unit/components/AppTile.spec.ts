import { mount, RouterLinkStub } from '@ownclouders/web-test-helpers'
import AppTile from '../../../src/components/AppTile.vue'
import { App } from '../../../src/types'

const selectors = {
  imageLink: '.app-tile > a',
  titleLink: '.app-tile-title a'
}

describe('AppTile.vue', () => {
  it('hides the image link from keyboard and assistive technology', () => {
    const { wrapper } = getWrapper()
    const imageLink = wrapper.find(selectors.imageLink)
    expect(imageLink.attributes('tabindex')).toBe('-1')
    expect(imageLink.attributes('aria-hidden')).toBe('true')
  })
  it('keeps the title link reachable', () => {
    const { wrapper } = getWrapper()
    const titleLink = wrapper.find(selectors.titleLink)
    expect(titleLink.text()).toBe('Some App')
    expect(titleLink.attributes('tabindex')).toBeUndefined()
    expect(titleLink.attributes('aria-hidden')).toBeUndefined()
  })
})

const getWrapper = () => {
  const app = {
    id: 'some-app',
    name: 'Some App',
    subtitle: 'Some subtitle',
    tags: [],
    coverImage: { url: '', caption: '' },
    screenshots: [],
    mostRecentVersion: { version: '1.0.0' }
  } as unknown as App

  return {
    wrapper: mount(AppTile, {
      props: { app },
      global: {
        stubs: {
          RouterLink: RouterLinkStub,
          AppTags: true,
          AppActions: true,
          AppImageGallery: true
        }
      }
    })
  }
}
