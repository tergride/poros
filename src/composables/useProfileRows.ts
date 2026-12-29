import { computed, nextTick, ref, type Ref, watch } from 'vue'

import type { Group, Server } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import { useSelection } from './useSelection'
import { useVirtualRows } from './useVirtualRows'

const moves: Record<string, number> = { ArrowDown: 1, ArrowUp: -1, Home: -Infinity, End: Infinity }

export function useProfileRows(root: Ref<HTMLElement | null>, startServer: (id: string) => void) {
  const core = useCoreStore()
  const ui = useUiStore()
  const groupId = ref('')
  const group = computed<Group | null>(() => core.groups.find((g) => g.id === groupId.value) ?? core.groups[0] ?? null)
  watch(
    () => core.groups.map((g) => g.id),
    (ids) => {
      if (!ids.includes(groupId.value)) groupId.value = ids[0] ?? ''
    },
    { immediate: true },
  )

  const query = ref('')
  const rows = computed(() => {
    const needle = query.value.trim().toLowerCase()
    const list = core.byGroup.get(group.value?.id ?? '') ?? []
    return needle ? list.filter((s) => s.name.toLowerCase().includes(needle) || s.host.toLowerCase().includes(needle)) : list
  })
  const { visible, before, after, start, reveal } = useVirtualRows(root, rows, 36)
  watch([groupId, query], () => reveal(0), { flush: 'post' })
  const selection = useSelection(computed(() => rows.value.map((s) => s.id)))
  watch(groupId, selection.clear, { flush: 'sync' })
  const picked = selection.selected
  const one = computed(() => picked.value.length === 1 ? core.byId.get(picked.value[0]!) ?? null : null)

  // Only scrolling needs the new DOM. A later selection must win before the next render.
  function scrollToSelection(id: string): void {
    void nextTick(() => {
      if (selection.isSelected(id)) reveal(rows.value.findIndex((s) => s.id === id))
    })
  }

  watch(
    () => ui.focusGroup,
    (id) => {
      if (!id || !core.groups.some((g) => g.id === id)) return
      ui.focusGroup = ''
      groupId.value = id
      query.value = ''
    },
    { immediate: true },
  )
  watch(
    () => ui.focusServer,
    (id) => {
      const server = core.byId.get(id)
      if (!server) return
      ui.focusServer = ''
      groupId.value = server.groupId
      query.value = ''
      selection.click(id)
      scrollToSelection(id)
    },
    { immediate: true },
  )

  function onRowClick(event: MouseEvent, s: Server): void {
    selection.click(s.id, { ctrl: event.ctrlKey || event.metaKey, shift: event.shiftKey })
  }

  function onKey(event: KeyboardEvent): void {
    const ctrl = event.ctrlKey || event.metaKey
    if (ctrl && event.key.toLowerCase() === 'a') {
      event.preventDefault()
      selection.selectAll()
      return
    }
    if (ctrl || event.altKey) return
    const delta = moves[event.key]
    if (delta !== undefined) {
      event.preventDefault()
      scrollToSelection(selection.step(delta, { shift: event.shiftKey }))
    } else if (event.key === 'Enter' && one.value) {
      event.preventDefault()
      startServer(one.value.id)
    }
  }

  return { groupId, group, query, rows, visible, before, after, start, selection, picked, one, onRowClick, onKey }
}
