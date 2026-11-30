import Drop from './OcDrop.vue'
import { getSizeClass } from '../../helpers'
import { shallowMount, mount } from '../../testing'

const dom = ({ position = 'auto', mode = 'click', paddingSize = 'medium' } = {}) => {
  document.body.innerHTML = ''
  const wrapper = mount(
    {
      template:
        '<div><p id="trigger">trigger</p><oc-drop :position="position" :mode="mode" :padding-size="paddingSize" toggle="#trigger">show</oc-drop></div>',
      components: { 'oc-drop': Drop }
    },
    {
      attachTo: document.body,
      data: () => ({ position, mode, paddingSize })
    }
  )
  const drop = wrapper.findComponent({ name: 'oc-drop' })
  const tippy = drop.vm.tippyInstance

  return { wrapper, drop, tippy }
}

describe('OcDrop', () => {
  it('handles dropId prop', () => {
    for (let i = 0; i < 5; i++) {
      const wrapper = shallowMount(Drop)
      expect(wrapper.attributes().id).toBe(`oc-drop-${i + 1}`)
    }

    for (let i = 0; i < 5; i++) {
      const id = `custom-drop-id-${i}`
      const wrapper = shallowMount(Drop, {
        props: {
          dropId: id
        }
      })
      expect(wrapper.attributes().id).toBe(id)
    }
  })

  it.each(['xsmall', 'small', 'medium', 'large', 'xlarge', 'xxlarge', 'remove'])(
    'handles padding size prop for value %s',
    (size) => {
      const { drop } = dom({ paddingSize: size })
      expect(drop.html().includes(`oc-p-${getSizeClass(size)}`)).toBeTruthy()
    }
  )

  describe('tippy', () => {
    it('inits tippy', () => {
      const { wrapper, drop, tippy } = dom()

      expect(tippy).toBeTruthy()
      expect(tippy.reference).toBe(wrapper.find('#trigger').element)
      expect(tippy.props.content).toBe(drop.vm.$refs.drop)
    })

    it('updates tippy', async () => {
      const { wrapper, tippy } = dom()

      await wrapper.setData({
        position: 'left',
        mode: 'hover'
      })

      expect(tippy.props.placement).toBe('left')
      expect(tippy.props.trigger).toBe('mouseenter focus')
    })

    it('renders tippy', async () => {
      const { wrapper } = dom()
      const trigger = wrapper.find('#trigger')
      const wait = async () => {
        await wrapper.vm.$nextTick()
        return new Promise((resolve) => setTimeout(resolve, 100))
      }

      await trigger.trigger('click') // show
      await wait()
      expect(wrapper.findComponent(Drop).exists()).toBeTruthy()
      expect(trigger.attributes()['aria-expanded']).toBe('true')
      expect(wrapper.element).toMatchSnapshot()

      await trigger.trigger('click') // hide
      await wait()
      expect(trigger.attributes()['aria-expanded']).toBe('false')
      expect(wrapper.element).toMatchSnapshot()

      await wrapper.setData({
        mode: 'hover'
      })

      await trigger.trigger('mouseenter') // show
      await wait()
      expect(trigger.attributes()['aria-expanded']).toBe('true')
      expect(wrapper.element).toMatchSnapshot()
    })
  })

  describe('focus on close via item click', () => {
    const mountCloseOnClick = () => {
      document.body.innerHTML = ''
      const wrapper = mount(
        {
          template: `<div>
            <button id="trigger">trigger</button>
            <input id="elsewhere" />
            <oc-drop toggle="#trigger" close-on-click>
              <button id="item">item</button>
              <button id="moves-focus" @click="moveFocus">moves focus</button>
            </oc-drop>
          </div>`,
          components: { 'oc-drop': Drop },
          methods: {
            moveFocus() {
              document.getElementById('elsewhere').focus()
            }
          }
        },
        { attachTo: document.body }
      )
      const open = async () => {
        await wrapper.find('#trigger').trigger('click')
        await new Promise((resolve) => setTimeout(resolve, 100))
      }
      return { wrapper, open }
    }

    it('returns focus to the trigger so it does not fall back to the page', async () => {
      const { open } = mountCloseOnClick()
      await open()
      const item = document.getElementById('item')
      item.focus()
      item.click()

      expect(document.activeElement).toBe(document.getElementById('trigger'))
    })

    it('keeps focus where the item handler moved it', async () => {
      const { open } = mountCloseOnClick()
      await open()
      const item = document.getElementById('moves-focus')
      item.focus()
      item.click()

      expect(document.activeElement).toBe(document.getElementById('elsewhere'))
    })

    it("hides the trigger's own tooltip instead of leaving it open when refocused", async () => {
      const { open } = mountCloseOnClick()
      await open()
      const trigger = document.getElementById('trigger') as HTMLElement & {
        tooltip?: { hide: () => void }
      }
      const hide = vi.fn()
      trigger.tooltip = { hide }

      const item = document.getElementById('item')
      item.focus()
      item.click()

      expect(hide).toHaveBeenCalled()
    })
  })

  describe('focus leaving the drop', () => {
    const mountWithFocusableItem = () => {
      document.body.innerHTML = ''
      const wrapper = mount(
        {
          template: `<div>
            <button id="trigger">trigger</button>
            <input id="elsewhere" />
            <oc-drop toggle="#trigger">
              <button id="item">item</button>
            </oc-drop>
          </div>`,
          components: { 'oc-drop': Drop }
        },
        { attachTo: document.body }
      )
      const tippy = wrapper.findComponent({ name: 'oc-drop' }).vm.tippyInstance
      const wait = () => new Promise((resolve) => setTimeout(resolve, 100))
      const open = async () => {
        await wrapper.find('#trigger').trigger('click')
        await wait()
      }
      return { wrapper, tippy, open, wait }
    }

    it('hides when focus moves outside of the drop', async () => {
      const { tippy, open } = mountWithFocusableItem()
      await open()
      document.getElementById('item').focus()
      document.getElementById('elsewhere').focus()

      expect(tippy.state.isVisible).toBe(false)
    })

    it('closes instead of reopening when the trigger is clicked while focus is inside', async () => {
      const { wrapper, tippy, open, wait } = mountWithFocusableItem()
      await open()
      document.getElementById('item').focus()

      // clicking the trigger focuses it before the click toggles the drop
      document.getElementById('trigger').focus()
      await wrapper.find('#trigger').trigger('click')
      await wait()

      expect(tippy.state.isVisible).toBe(false)
    })
  })

  describe('keyboard', () => {
    // jsdom does not lay out elements, but panel mode only considers rendered controls
    beforeEach(() => {
      vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([
        {}
      ] as unknown as DOMRectList)
    })
    afterEach(() => {
      vi.restoreAllMocks()
    })

    const mountDrop = ({ isPanel = false } = {}) => {
      document.body.innerHTML = ''
      const wrapper = mount(
        {
          template: `<div>
            <button id="trigger">trigger</button>
            <oc-drop toggle="#trigger" :is-panel="isPanel">
              <button id="first">first</button>
              <input id="select" />
              <input id="slider" type="range" />
            </oc-drop>
          </div>`,
          components: { 'oc-drop': Drop }
        },
        { attachTo: document.body, data: () => ({ isPanel }) }
      )
      const tippy = wrapper.findComponent({ name: 'oc-drop' }).vm.tippyInstance
      const wait = () => new Promise((resolve) => setTimeout(resolve, 100))
      const open = async () => {
        await wrapper.find('#trigger').trigger('click')
        await wait()
      }
      const press = (id: string, key: string, shiftKey = false) => {
        const event = new KeyboardEvent('keydown', {
          key,
          shiftKey,
          bubbles: true,
          cancelable: true
        })
        document.getElementById(id).dispatchEvent(event)
        return event
      }
      return { tippy, open, press }
    }

    describe('as panel', () => {
      it('moves focus into the open panel on Tab from the trigger', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('trigger').focus()
        expect(press('trigger', 'Tab').defaultPrevented).toBe(true)
        expect(document.activeElement.id).toBe('first')
        expect(tippy.state.isVisible).toBe(true)
      })
      it('closes on Shift+Tab from the trigger and lets focus move back', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('trigger').focus()
        expect(press('trigger', 'Tab', true).defaultPrevented).toBe(false)
        expect(tippy.state.isVisible).toBe(false)
      })
      it('lets Tab move through all controls, including inputs', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('select').focus()
        expect(press('select', 'Tab').defaultPrevented).toBe(false)
        expect(tippy.state.isVisible).toBe(true)
      })
      it('leaves arrow keys to the focused control', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('slider').focus()
        expect(press('slider', 'ArrowRight').defaultPrevented).toBe(false)
        expect(press('slider', 'ArrowDown').defaultPrevented).toBe(false)
        expect(tippy.state.isVisible).toBe(true)
      })
      it('closes and returns focus to the trigger on Tab from the last control', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('slider').focus()
        press('slider', 'Tab')
        expect(tippy.state.isVisible).toBe(false)
        expect(document.activeElement.id).toBe('trigger')
      })
      it('returns focus to the trigger on Shift+Tab from the first control and stays open', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('first').focus()
        press('first', 'Tab', true)
        expect(document.activeElement.id).toBe('trigger')
        expect(tippy.state.isVisible).toBe(true)
      })
      it('closes and returns focus to the trigger on Escape', async () => {
        const { tippy, open, press } = mountDrop({ isPanel: true })
        await open()
        document.getElementById('select').focus()
        press('select', 'Escape')
        expect(tippy.state.isVisible).toBe(false)
        expect(document.activeElement.id).toBe('trigger')
      })
    })

    describe('as panel: focus invariant', () => {
      // jsdom does not move focus on Tab, so emulate the browser: if the drop does not
      // handle the key, move focus to the next/previous tabbable element in DOM order
      const tabbables = () =>
        Array.from(document.querySelectorAll<HTMLElement>('button, input')).filter(
          (el) => el.isConnected
        )
      const pressKey = (key: 'Tab' | 'Shift+Tab' | 'Escape') => {
        const active = document.activeElement as HTMLElement
        const shiftKey = key === 'Shift+Tab'
        const event = new KeyboardEvent('keydown', {
          key: key === 'Escape' ? 'Escape' : 'Tab',
          code: key === 'Escape' ? 'Escape' : 'Tab',
          shiftKey,
          bubbles: true,
          cancelable: true
        })
        active.dispatchEvent(event)
        if (key !== 'Escape' && !event.defaultPrevented && document.activeElement === active) {
          const items = tabbables()
          const next = items[items.indexOf(active) + (shiftKey ? -1 : 1)]
          next?.focus()
        }
      }
      // small deterministic PRNG so failures are reproducible
      const random = (seed: number) => () => {
        seed = (seed * 1103515245 + 12345) % 2 ** 31
        return seed / 2 ** 31
      }

      it.each(Array.from({ length: 20 }, (_, i) => i + 1))(
        'never stays open while focus is outside of the panel and trigger (seed %i)',
        async (seed) => {
          document.body.innerHTML = ''
          const wrapper = mount(
            {
              template: `<div>
                <button id="before">before</button>
                <button id="trigger">trigger</button>
                <button id="after">after</button>
                <oc-drop toggle="#trigger" is-panel>
                  <button id="first">first</button>
                  <input id="select" />
                  <input id="slider" type="range" />
                </oc-drop>
              </div>`,
              components: { 'oc-drop': Drop }
            },
            { attachTo: document.body }
          )
          const tippy = wrapper.findComponent({ name: 'oc-drop' }).vm.tippyInstance
          const next = random(seed)
          const keys = ['Tab', 'Shift+Tab', 'Escape'] as const
          const sequence: string[] = []

          await wrapper.find('#trigger').trigger('click')
          await new Promise((resolve) => setTimeout(resolve, 100))
          document.getElementById('trigger').focus()

          for (let step = 0; step < 12; step++) {
            const key = keys[Math.floor(next() * keys.length)]
            sequence.push(key)
            pressKey(key)
            await new Promise((resolve) => setTimeout(resolve, 0))

            const active = document.activeElement
            const focusInDrop = tippy.popper.contains(active)
            const focusOnTrigger = active?.id === 'trigger'
            if (!focusInDrop && !focusOnTrigger) {
              expect(
                tippy.state.isVisible,
                `open with focus on "${active?.id || active?.tagName}" after ${sequence.join(' → ')}`
              ).toBe(false)
            }
            // reopen now and then, so later steps exercise the open state again
            if (!tippy.state.isVisible && next() < 0.5) {
              document.getElementById('trigger').focus()
              await wrapper.find('#trigger').trigger('click')
              await new Promise((resolve) => setTimeout(resolve, 100))
              document.getElementById('trigger').focus()
              sequence.push('(reopen)')
            }
          }
        }
      )
    })

    describe('as menu', () => {
      it('closes on Tab from the trigger', async () => {
        const { tippy, open, press } = mountDrop()
        await open()
        document.getElementById('trigger').focus()
        press('trigger', 'Tab')
        expect(tippy.state.isVisible).toBe(false)
      })
    })
  })
})
