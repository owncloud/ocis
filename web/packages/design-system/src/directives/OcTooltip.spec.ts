import { Instance } from 'tippy.js'
import { hideOnEsc } from './OcTooltip'

const pressKey = (target: EventTarget, code: string) =>
  target.dispatchEvent(new KeyboardEvent('keydown', { code, key: code, bubbles: true }))

const setup = ({ isVisible = true } = {}) => {
  const popper = document.createElement('div')
  document.body.appendChild(popper)
  const instance = {
    hide: vi.fn(),
    state: { isVisible },
    popper
  } as unknown as Instance
  const hooks = hideOnEsc.fn(instance)
  const target = document.createElement('div')
  document.body.appendChild(target)
  const otherHandler = vi.fn()
  target.addEventListener('keydown', otherHandler)
  document.addEventListener('keydown', otherHandler)
  return {
    instance,
    hooks,
    target,
    popper,
    otherHandler,
    cleanup: () => {
      hooks.onHide()
      document.removeEventListener('keydown', otherHandler)
      target.remove()
      popper.remove()
    }
  }
}

describe('hideOnEsc', () => {
  it('hides a visible instance on Escape and stops the event', () => {
    const { instance, hooks, target, otherHandler, cleanup } = setup()
    hooks.onShow()
    pressKey(target, 'Escape')
    expect(instance.hide).toHaveBeenCalledTimes(1)
    expect(otherHandler).not.toHaveBeenCalled()
    cleanup()
  })
  it('lets Escape through if the instance is not visible', () => {
    const { instance, hooks, target, otherHandler, cleanup } = setup({ isVisible: false })
    hooks.onShow()
    pressKey(target, 'Escape')
    expect(instance.hide).not.toHaveBeenCalled()
    expect(otherHandler).toHaveBeenCalled()
    cleanup()
  })
  it('leaves Escape inside the popper to the component', () => {
    const { instance, hooks, popper, otherHandler, cleanup } = setup()
    const item = document.createElement('button')
    popper.appendChild(item)
    hooks.onShow()
    pressKey(item, 'Escape')
    expect(instance.hide).not.toHaveBeenCalled()
    expect(otherHandler).toHaveBeenCalled()
    cleanup()
  })
  it('ignores other keys', () => {
    const { instance, hooks, target, otherHandler, cleanup } = setup()
    hooks.onShow()
    pressKey(target, 'Enter')
    expect(instance.hide).not.toHaveBeenCalled()
    expect(otherHandler).toHaveBeenCalled()
    cleanup()
  })
  it('stops listening once hidden', () => {
    const { instance, hooks, target, otherHandler, cleanup } = setup()
    hooks.onShow()
    hooks.onHide()
    pressKey(target, 'Escape')
    expect(instance.hide).not.toHaveBeenCalled()
    expect(otherHandler).toHaveBeenCalled()
    cleanup()
  })
})
