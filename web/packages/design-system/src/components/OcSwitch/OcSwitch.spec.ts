import Switch from './OcSwitch.vue'
import { shallowMount } from '../../testing'

const defaultProps = {
  label: 'Test label'
}

describe('OcSwitch', () => {
  it('can be toggled', async () => {
    const wrapper = shallowMount(Switch, {
      props: defaultProps
    })

    await wrapper.find('[data-testid="oc-switch-btn"]').trigger('click')

    expect(wrapper.emitted('update:checked')[0][0]).toEqual(true)

    await wrapper.find('[data-testid="oc-switch-btn"]').trigger('click')

    expect(wrapper.emitted('update:checked')[0][0]).toEqual(true)
  })

  it('keeps the same button element when the checked state changes', async () => {
    const wrapper = shallowMount(Switch, {
      props: { ...defaultProps, checked: false }
    })
    const button = wrapper.find('[data-testid="oc-switch-btn"]').element

    await wrapper.setProps({ checked: true })

    expect(wrapper.find('[data-testid="oc-switch-btn"]').element).toBe(button)
  })
})
