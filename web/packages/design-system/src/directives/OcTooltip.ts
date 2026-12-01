import tippy, { Instance } from 'tippy.js'
import merge from 'deepmerge'
import __logger from '../utils/logger'

export const hideOnEsc = {
  name: 'hideOnEsc',
  defaultValue: true,
  fn({ hide, state, popper }: Instance) {
    const onKeyDown = (e: KeyboardEvent) => {
      // Escape inside the popper (e.g. a focused dropdown item) is handled by the
      // component itself, which also restores focus to its trigger.
      if (popper.contains(e.target as Node)) {
        return
      }
      if (e.code === 'Escape' && state.isVisible) {
        // Only dismiss the tooltip: Escape must not also clear the selection,
        // close an open editor or trigger any other Escape handler.
        e.stopPropagation()
        hide()
      }
    }

    return {
      onShow: () => {
        // capture phase, so the tooltip handles Escape before anything else
        document.addEventListener('keydown', onKeyDown, true)
      },
      onHide: () => {
        document.removeEventListener('keydown', onKeyDown, true)
      }
    }
  }
}

export const ariaHidden = {
  name: 'ariaHidden',
  defaultValue: true,
  fn(instance: Instance) {
    return {
      onCreate() {
        instance.popper.setAttribute('aria-hidden', 'true')
      }
    }
  }
}

export const destroy = (_tippy: Instance) => {
  if (!_tippy) {
    return
  }

  try {
    _tippy.destroy()
  } catch (e) {
    __logger(e)
  }
}

const initOrUpdate = (el: HTMLElement & { tooltip: any }, { value = {} }: any) => {
  if (Object.prototype.toString.call(value) !== '[object Object]') {
    value = { content: value }
  }

  if ((value.content !== 0 && !value.content) || value.content === '') {
    destroy(el.tooltip)
    el.tooltip = null
    return
  }

  const prefersReducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches

  const props = merge.all([
    {
      ignoreAttributes: true,
      interactive: true,
      aria: {
        content: null,
        expanded: false
      },
      // tippy's fade transition doesn't respect prefers-reduced-motion on its own,
      // so a11y scans can catch the tooltip mid-fade with a transient low-contrast color
      ...(prefersReducedMotion && { duration: 0 })
    },
    value
  ])

  if (!el.tooltip) {
    el.tooltip = tippy(el, {
      ...props,
      plugins: [hideOnEsc, ariaHidden]
    })
    return
  }

  el.tooltip.setProps(props)
}

export default {
  name: 'OcTooltip',
  beforeMount: initOrUpdate,
  updated: initOrUpdate,
  unmounted: (el: HTMLElement & { tooltip: any }) => destroy(el.tooltip)
}
