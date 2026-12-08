import OcApplicationIcon from './OcApplicationIcon.vue'
import { shallowMount } from '../../testing'

const getIconFill = (props: Record<string, string>) => {
  const wrapper = shallowMount(OcApplicationIcon, { props: { icon: 'settings-4', ...props } })
  return (wrapper.element as HTMLElement).style.getPropertyValue('--oc-application-icon-fill')
}

describe('OcApplicationIcon', () => {
  it('uses a white icon on a dark tile', () => {
    expect(getIconFill({ colorPrimary: '#2b2b2b' })).toBe('#ffffff')
  })
  it('uses a black icon on a light tile', () => {
    expect(getIconFill({ colorPrimary: '#ffd54f' })).toBe('#000000')
  })
  it('picks the icon color that reads best across both gradient stops', () => {
    // white is fine on the dark stop but not on the light one, black works on both
    expect(getIconFill({ colorPrimary: '#3a7bd5', colorSecondary: '#d9ecff' })).toBe('#000000')
  })
  it('sets an icon color on a generated tile color', () => {
    expect(getIconFill({})).toMatch(/^#(000000|ffffff)$/)
  })
})
