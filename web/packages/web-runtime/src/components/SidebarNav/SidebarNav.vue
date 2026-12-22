<template>
  <aside
    id="web-nav-sidebar"
    :aria-label="$gettext('Application navigation')"
    :class="{
      'oc-app-navigation-collapsed': closed,
      'oc-app-navigation-expanded': !closed
    }"
  >
    <oc-button
      appearance="raw"
      :class="toggleSidebarButtonClass"
      class="toggle-sidebar-button oc-pb-s oc-pt-m"
      :aria-label="$gettext('Toggle sidebar')"
      :aria-expanded="!closed"
      @click="$emit('update:nav-bar-closed', !closed)"
    >
      <oc-icon size="large" fill-type="line" :name="toggleSidebarButtonIcon" />
    </oc-button>
    <nav
      class="oc-sidebar-nav oc-mb-m oc-mt-s oc-px-xs"
      :aria-label="$gettext('Sidebar navigation menu')"
    >
      <div
        v-show="isAnyNavItemActive"
        id="nav-highlighter"
        class="oc-ml-s oc-background-primary-gradient"
        v-bind="highlighterAttrs"
        :aria-hidden="true"
      />
      <oc-list>
        <sidebar-nav-item
          v-for="(link, index) in navItems"
          :ref="(el) => (navItemRefs[index] = el as NavItemRef)"
          :key="index"
          :index="getUuid()"
          :target="link.route"
          :active="link.active"
          :icon="link.icon"
          :fill-type="link.fillType"
          :name="link.name"
          :collapsed="closed"
          :handler="link.handler"
          :class="{
            'space-drag-active': link.acceptsSpaceFileDrops && spaceTargetAnchor,
            'trash-drag-active': link.acceptsTrashDrops && trashHovered
          }"
          @dragenter="openSpaceTargets(link, $event)"
          @dragover="onNavDragOver(link, $event)"
          @dragleave="onDragLeave"
          @drop="onDrop(link, $event)"
        />
      </oc-list>
      <space-drop-targets
        v-if="spaceTargetAnchor"
        :anchor="spaceTargetAnchor"
        :session="spaceDropSession"
        @close="spaceTargetAnchor = null"
        @move="moveToSpace"
      />
      <span
        class="oc-invisible-sr"
        role="status"
        aria-live="polite"
        aria-atomic="true"
        v-text="trashAnnouncement"
      />
    </nav>
    <!-- @slot bottom content of the sidebar -->
    <slot name="bottom">
      <div v-if="!closed" class="versions oc-pb-m oc-pl-m oc-text-xsmall oc-text-muted">
        <span v-text="backendVersion" />
      </div>
    </slot>
  </aside>
</template>

<script lang="ts">
import {
  computed,
  defineComponent,
  nextTick,
  onBeforeUnmount,
  onMounted,
  PropType,
  ref,
  unref,
  watch
} from 'vue'
import type { SpaceResource } from '@ownclouders/web-client'
import { v4 as uuidV4 } from 'uuid'
import SidebarNavItem from './SidebarNavItem.vue'
import SpaceDropTargets from './SpaceDropTargets.vue'
import { NavItem } from '../../helpers/navItems'
import {
  useCapabilityStore,
  getBackendVersion,
  useMoveFilesToSpace,
  useFileActionsDelete,
  getDragPermissions,
  useResourceDragStore,
  useResourcesStore,
  type ResourceDrag
} from '@ownclouders/web-pkg'

type NavItemRef = InstanceType<typeof SidebarNavItem>

export default defineComponent({
  components: {
    SidebarNavItem,
    SpaceDropTargets
  },
  props: {
    navItems: {
      type: Array as PropType<NavItem[]>,
      required: true
    },
    closed: { type: Boolean, default: false }
  },
  emits: ['update:nav-bar-closed'],
  setup(props) {
    let resizeObserver: ResizeObserver
    const navItemRefs = ref<Record<string, NavItemRef>>({})
    const highlighterAttrs = ref<Record<string, unknown>>({})
    const capabilityStore = useCapabilityStore()
    const resourceDrag = useResourceDragStore()
    const { move, moving } = useMoveFilesToSpace()
    const spaceTargetAnchor = ref<HTMLElement>(null)

    const resourcesStore = useResourcesStore()

    // Use the listed items, so a reload during the drag provides current data.
    // Items that aren't listed, e.g. while the folder reloads, reject the drop.
    const getDropSelection = () => {
      const { space, resources } = resourceDrag.active
      const loaded = new Map(resourcesStore.resources.map((r) => [r.id, r]))
      const current = resources.map(({ id }) => loaded.get(id))
      if (current.some((r) => !r)) {
        return
      }
      return { space, resources: current }
    }

    // The drag with its current items and what they allow, unless one of them is gone or being deleted.
    const spaceDropSession = computed<ResourceDrag>(() => {
      const selection = resourceDrag.active && getDropSelection()
      if (
        !selection ||
        selection.resources.some(({ id }) => resourcesStore.deleteQueue.includes(id))
      ) {
        return undefined
      }
      const { resources } = selection
      const current = getDragPermissions(resources, resourceDrag.active.folder)
      // The browser keeps the drop effects allowed at the start, so permissions can only narrow.
      return {
        ...resourceDrag.active,
        resources,
        canCopy: resourceDrag.active.canCopy && current.canCopy,
        canMove: resourceDrag.active.canMove && current.canMove
      }
    })

    // While the folder reloads the items are briefly missing, the list stays open and rejects drops.
    const isDeletingDraggedItem = computed(() =>
      resourceDrag.active?.resources.some(({ id }) => resourcesStore.deleteQueue.includes(id))
    )
    watch(isDeletingDraggedItem, (deleting) => {
      if (deleting) {
        spaceTargetAnchor.value = null
      }
    })

    const openSpaceTargets = (link: NavItem, event: DragEvent) => {
      if (
        moving.value ||
        !link.acceptsSpaceFileDrops ||
        !resourceDrag.accepts(event) ||
        !spaceDropSession.value?.canCopy
      ) {
        return
      }
      event.preventDefault()
      spaceTargetAnchor.value = event.currentTarget as HTMLElement
    }

    const moveToSpace = (target: SpaceResource) => {
      const session = spaceDropSession.value
      resourceDrag.clear()
      if (session) {
        void move(session, target)
      }
    }

    const { actions } = useFileActionsDelete()
    const trashHovered = ref(false)

    const getDeleteAction = (link: NavItem, event: DragEvent) => {
      if (!link.acceptsTrashDrops || !resourceDrag.accepts(event)) {
        return
      }
      const selection = getDropSelection()
      if (
        !selection ||
        selection.resources.some(
          (r) =>
            r.locked ||
            resourcesStore.deleteQueue.includes(r.id) ||
            (r.type !== 'file' && r.type !== 'folder')
        )
      ) {
        return
      }
      const action = actions.value.find((a) => a.name === 'delete' && a.isVisible(selection))
      return action && { action, selection }
    }

    const onDragOver = (link: NavItem, event: DragEvent) => {
      trashHovered.value = !!getDeleteAction(link, event)
      if (trashHovered.value) {
        event.preventDefault()
        event.dataTransfer.dropEffect = 'move'
      }
    }

    const onNavDragOver = (link: NavItem, event: DragEvent) => {
      onDragOver(link, event)
      openSpaceTargets(link, event)
    }

    const onDragLeave = (event: DragEvent) => {
      if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node)) {
        trashHovered.value = false
      }
    }

    const onDrop = (link: NavItem, event: DragEvent) => {
      trashHovered.value = false
      if (link.acceptsSpaceFileDrops && resourceDrag.accepts(event)) {
        // The link accepts the drag to open the space list, the drop itself goes to a space in it.
        event.preventDefault()
      }
      if (!link.acceptsTrashDrops || !resourceDrag.accepts(event)) {
        return
      }
      // Keep the browser from opening the dragged data.
      event.preventDefault()
      if (!resourceDrag.owns(event)) {
        // A drag from another window, so the stored one is stale.
        resourceDrag.clear()
        return
      }
      const drop = getDeleteAction(link, event)
      if (!drop) {
        return
      }
      event.stopPropagation()
      resourceDrag.clear()
      void drop.action.handler(drop.selection)
    }

    watch(
      () => resourceDrag.active,
      () => {
        trashHovered.value = false
      }
    )

    const backendVersion = computed(() => getBackendVersion({ capabilityStore }))

    onMounted(() => {
      const navBar = document.getElementById('web-nav-sidebar')
      const highlighter = document.getElementById('nav-highlighter')

      if (!highlighter || !navBar) {
        return
      }

      resizeObserver = new ResizeObserver(() => {
        const navItem = document.getElementsByClassName('oc-sidebar-nav-item-link')[0]
        if (!navItem) {
          return
        }
        highlighter.style.setProperty('transition-duration', `0.05s`)
        highlighter.style.setProperty('width', `${navItem.clientWidth}px`)
        highlighter.style.setProperty('height', `${navItem.clientHeight}px`)
      })
      resizeObserver.observe(navBar)
    })

    onBeforeUnmount(() => {
      resizeObserver?.disconnect()
    })

    const updateHighlighterPosition = () => {
      const activeItemIndex = props.navItems.findIndex((n) => n.active)
      const activeEl = unref(navItemRefs)[activeItemIndex]
      if (activeEl) {
        highlighterAttrs.value = {
          style: {
            transform: `translateY(${activeEl.$el.offsetTop}px)`,
            'transition-duration': '0.2s'
          }
        }
      }
    }

    watch(
      () => props.navItems,
      async () => {
        await nextTick()
        updateHighlighterPosition()
      },
      { deep: true, immediate: true }
    )

    return {
      trashHovered,
      resourceDrag,
      onDragOver,
      onNavDragOver,
      onDragLeave,
      onDrop,
      highlighterAttrs,
      navItemRefs,
      backendVersion,
      spaceTargetAnchor,
      spaceDropSession,
      openSpaceTargets,
      moveToSpace
    }
  },
  computed: {
    trashAnnouncement() {
      const count = this.resourceDrag.active?.resources.length
      if (!this.trashHovered || !count) {
        return ''
      }
      return this.$ngettext(
        'Release to move %{count} item to Deleted files.',
        'Release to move %{count} items to Deleted files.',
        count,
        { count: count.toString() }
      )
    },
    toggleSidebarButtonClass() {
      return this.closed
        ? 'toggle-sidebar-button-collapsed'
        : 'toggle-sidebar-button-expanded oc-pr-s'
    },

    toggleSidebarButtonIcon() {
      return this.closed ? 'arrow-drop-right' : 'arrow-drop-left'
    },

    isAnyNavItemActive() {
      return this.navItems.some((i) => i.active === true)
    }
  },
  methods: {
    getUuid() {
      return uuidV4().replaceAll('-', '')
    }
  }
})
</script>

<style lang="scss">
#nav-highlighter {
  position: absolute;
  border-radius: 5px;
  transition: transform 0.2s cubic-bezier(0.51, 0.06, 0.56, 1.37);
}

#web-nav-sidebar {
  background-color: var(--oc-color-background-sidebar, var(--oc-color-background-default));
  border-radius: 15px 0 0 15px;
  box-shadow: inset 0 0 6px rgba(0, 0, 0, 0.2);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  transition: all 0.35s cubic-bezier(0.34, 0.11, 0, 1.12);
  z-index: 4;

  .space-drag-active .oc-sidebar-nav-item-link {
    outline: 2px solid var(--oc-color-swatch-primary-default);
    outline-offset: -2px;

    // outside the item, the outline doesn't stand out on the active background
    &.active {
      outline-offset: 2px;
    }
  }

  .trash-drag-active .oc-sidebar-nav-item-link {
    outline: 2px solid var(--oc-color-swatch-danger-default);
    outline-offset: -2px;
  }

  .oc-list {
    position: relative;
  }

  .toggle-sidebar-button {
    min-height: 3rem;
    transition: all 0.2s ease-out;

    &:hover {
      overflow: hidden;
    }
    &:focus-visible {
      outline: none !important;
      box-shadow: inset 0 0 0 2px var(--oc-color-swatch-passive-default) !important;
    }
  }

  .toggle-sidebar-button-expanded {
    justify-content: flex-end !important;
  }

  .versions {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    justify-content: flex-end;
    flex-grow: 1;
  }

  .oc-sidebar-nav li a:not(.active),
  .oc-sidebar-nav li button:not(.active) {
    &:hover,
    &:focus {
      text-decoration: none !important;
      background-color: var(--oc-color-background-hover);
      color: var(--oc-color-swatch-passive-default);
    }
  }

  .oc-sidebar-nav li a.active,
  .oc-sidebar-nav li button.active {
    &:focus,
    &:hover {
      color: var(--oc-color-swatch-primary-contrast);
    }
  }
}

.oc-app-navigation-expanded {
  min-width: 230px !important;
  max-width: 230px !important;
}

.oc-app-navigation-collapsed {
  min-width: 62px !important;
  max-width: 62px !important;
}
</style>
