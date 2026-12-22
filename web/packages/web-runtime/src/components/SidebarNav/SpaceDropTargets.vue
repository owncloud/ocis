<template>
  <Teleport to="body">
    <!-- The panel is a native drag target, see the list items below. -->
    <!-- eslint-disable-next-line vuejs-accessibility/no-static-element-interactions -->
    <section
      v-if="visible"
      ref="panel"
      class="oc-space-drop-targets"
      :style="position"
      :aria-label="$gettext('Copy or move to a space')"
      @dragover.prevent="panelDragOver"
      @drop.prevent
    >
      <header class="oc-text-small" v-text="heading" />
      <!-- one live region that stays in the page, so changes of its text are announced -->
      <p :class="{ 'oc-invisible-sr': !status }" role="status" v-text="status" />
      <ul v-if="!spacesStore.spacesLoading && spaces.length" ref="list" class="oc-list">
        <!-- List items are native drag targets. Keyboard file actions use the existing clipboard flow. -->
        <!-- eslint-disable-next-line vuejs-accessibility/no-static-element-interactions -->
        <li
          v-for="space in spaces"
          :key="space.id"
          :data-space-id="space.id"
          :aria-disabled="!canDrop(space)"
          :class="{ 'oc-space-drop-target-active': hoveredId === space.id && canDrop(space) }"
          @dragover="hover(space, $event)"
          @drop.stop.prevent="drop(space, $event)"
        >
          <img v-if="space.thumbnail" :src="space.thumbnail" width="32" height="32" alt="" />
          <div v-else class="space-icon">
            <resource-icon :resource="space" size="medium" />
          </div>
          <span v-text="space.name" />
          <oc-icon
            v-if="session?.canCopy && !canDrop(space) && !isCurrentRoot(space)"
            name="lock"
            size="small"
            variation="inherit"
          />
          <small
            v-if="session?.canCopy && !canDrop(space)"
            v-text="
              isCurrentRoot(space)
                ? $gettext('Current location')
                : isMoveBlocked(space)
                  ? $gettext('Cannot be moved')
                  : $gettext('Read only')
            "
          />
          <oc-icon v-else-if="hoveredId === space.id" name="arrow-right" variation="inherit" />
        </li>
      </ul>
    </section>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useGettext } from 'vue3-gettext'
import { useEventListener } from '@vueuse/core'
import { isProjectSpaceResource, type SpaceResource } from '@ownclouders/web-client'
import {
  ResourceIcon,
  type ResourceDrag,
  useResourceDragStore,
  useSpacesStore,
  useUserStore
} from '@ownclouders/web-pkg'

// the drag with its current items, see SidebarNav, unset while they aren't listed
const { anchor, session = undefined } = defineProps<{
  anchor: HTMLElement
  session?: ResourceDrag
}>()
const emit = defineEmits<{
  close: []
  move: [target: SpaceResource]
}>()

const spacesStore = useSpacesStore()
const userStore = useUserStore()
const resourceDrag = useResourceDragStore()
const { $gettext, $ngettext } = useGettext()
const heading = computed(() => {
  // the drag itself, the items may be briefly unlisted
  const count = resourceDrag.active?.resources.length ?? 0
  return $ngettext('Copy or move %{count} item to', 'Copy or move %{count} items to', count, {
    count: String(count)
  })
})
const visible = ref(false)
const list = ref<HTMLElement>()
let openTimer: number
let closeTimer: number
let scrollFrame: number
let speed = 0

const scroll = () => {
  const element = list.value
  if (!element || !speed) {
    return
  }
  element.scrollTop += speed
  scrollFrame = requestAnimationFrame(scroll)
}

const setScrollSpeed = (next: number) => {
  if (next === speed) {
    return
  }
  cancelAnimationFrame(scrollFrame)
  speed = next
  if (speed) {
    scrollFrame = requestAnimationFrame(scroll)
  }
}

onBeforeUnmount(() => {
  clearTimeout(openTimer)
  clearTimeout(closeTimer)
  cancelAnimationFrame(scrollFrame)
})

const panel = ref<HTMLElement>()
const hoveredId = ref<string>()
const position = ref<{ top: string; left: string }>()
const spaces = computed(() =>
  spacesStore.spaces
    .filter(isProjectSpaceResource)
    .filter((space) => !space.disabled)
    .sort((a, b) => a.name.localeCompare(b.name))
)

const status = computed(() => {
  if (spacesStore.spacesLoading) {
    return $gettext('Loading spaces…')
  }
  if (!spaces.value.length) {
    return $gettext('No spaces found')
  }
  return session?.canCopy ? '' : $gettext('The dragged items are not available right now')
})

const updatePosition = () => {
  const { top, right } = anchor.getBoundingClientRect()
  position.value = {
    top: `${Math.min(top - 8, Math.max(0, window.innerHeight - 360))}px`,
    left: `${right}px`
  }
}
onMounted(() => {
  openTimer = window.setTimeout(() => {
    updatePosition()
    visible.value = true
  }, 250)
})
useEventListener(window, 'resize', updatePosition)

const isCurrentRoot = (space: SpaceResource) =>
  space.id === session?.space.id && ['', '/'].includes(session.folder.path)

// a drop on the source space is a move, other spaces get a copy
const isMoveBlocked = (space: SpaceResource) => space.id === session?.space.id && !session.canMove

const canDrop = (space: SpaceResource) =>
  !!session?.canCopy &&
  !isCurrentRoot(space) &&
  !isMoveBlocked(space) &&
  space.canUpload({ user: userStore.user })

const hover = (space: SpaceResource, event: DragEvent) => {
  const allowed = resourceDrag.accepts(event) && canDrop(space)
  hoveredId.value = allowed ? space.id : undefined
  if (!event.dataTransfer) {
    return
  }
  event.dataTransfer.dropEffect = !allowed
    ? 'none'
    : space.id === session.space.id
      ? 'move'
      : 'copy'
}

const drop = (space: SpaceResource, event: DragEvent) => {
  if (!resourceDrag.owns(event)) {
    // A drag from another window, so the stored one is stale.
    resourceDrag.clear()
  } else if (canDrop(space)) {
    emit('move', space)
  }
  emit('close')
}

watch(
  () => resourceDrag.active,
  (active) => {
    if (!active) {
      emit('close')
    }
  }
)

const trackPointer = (event: DragEvent) => {
  const target = event.target as Node
  const overPanel = panel.value?.contains(target)
  if (overPanel || anchor.contains(target)) {
    clearTimeout(closeTimer)
    closeTimer = undefined
  } else if (!visible.value) {
    emit('close')
  } else if (!closeTimer) {
    // Allow a diagonal path across adjacent navigation items.
    closeTimer = window.setTimeout(() => emit('close'), 350)
  }

  if (!list.value?.contains(target)) {
    hoveredId.value = undefined
    setScrollSpeed(0)
    return
  }

  const { top, bottom } = list.value.getBoundingClientRect()
  const distance = Math.min(event.clientY - top, bottom - event.clientY)
  const direction = event.clientY < (top + bottom) / 2 ? -1 : 1
  setScrollSpeed(direction * Math.max(0, Math.ceil((32 - distance) / 6)))
}

useEventListener(document, 'dragenter', trackPointer, true)
useEventListener(document, 'dragover', trackPointer, true)
useEventListener(document, 'drop', () => emit('close'))
useEventListener(document, 'dragend', () => emit('close'))
// No dragend arrives when the row the drag started on was removed, e.g. by a reload.
// Mouse events don't fire during a drag, so one means it has ended.
useEventListener(window, 'mousemove', (event: MouseEvent) => {
  if (event.buttons) {
    return
  }
  resourceDrag.clear()
  emit('close')
})

// Spaces set their own drop effect, nothing else in the panel takes a drop.
const panelDragOver = (event: DragEvent) => {
  const target = event.target as Element
  if (event.dataTransfer && !target.closest?.('[data-space-id]')) {
    event.dataTransfer.dropEffect = 'none'
  }
}
</script>

<style lang="scss" scoped>
.oc-space-drop-targets {
  position: fixed;
  z-index: 20;
  display: flex;
  flex-direction: column;
  box-sizing: border-box;
  width: min(21rem, calc(100vw - 245px));
  max-height: min(360px, 100vh);
  padding: 6px;
  color: var(--oc-color-text-default);
  background: var(--oc-color-background-default);
  border: 1px solid var(--oc-color-border);
  border-radius: 12px;
  box-shadow: 0 8px 28px rgb(0 0 0 / 16%);

  header,
  p {
    margin: 0;
    padding: 10px 12px;
    color: var(--oc-color-text-muted);
  }

  header {
    font-weight: 600;
    border-bottom: 1px solid var(--oc-color-border);
  }

  ul {
    overflow-y: auto;
    margin: 4px 0 0;
    padding: 0;
  }

  li {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 9px 12px;
    border-radius: 8px;

    span {
      flex: 1;
      overflow-wrap: anywhere;
    }

    small {
      text-align: end;
    }
  }

  img,
  .space-icon {
    width: 32px;
    height: 32px;
    border-radius: 8px;
    object-fit: cover;
  }

  .space-icon {
    display: grid;
    place-items: center;
    background: var(--oc-color-background-hover);
  }

  [aria-disabled='true'] {
    color: var(--oc-color-text-muted);
  }

  .oc-space-drop-target-active {
    background: color-mix(
      in srgb,
      var(--oc-color-swatch-primary-default) 12%,
      var(--oc-color-background-default)
    );
    box-shadow: inset 0 0 0 2px var(--oc-color-swatch-primary-default);
    font-weight: 600;
  }
}
</style>
