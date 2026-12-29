import { onMounted, onScopeDispose, type Ref, ref, watch } from 'vue'

export type Panel = 'add' | 'subscription' | 'server' | 'linkType' | 'review' | 'backup' | 'restore' | 'remove' | 'connect' | 'change' | 'diagnose' | 'protection'
  | 'apps' | 'editRoutes' | 'deletePreset' | 'journal' | 'stats' | 'incoming' | ''

export function useMobilePanel(busy: Readonly<Ref<boolean>>) {
  const panel = ref<Panel>('')
  let revision = 0
  let closed = false

  function show(next: Panel) {
    if (closed) return
    if (next && !panel.value) history.pushState({ sheet: true }, '')
    if (!next && panel.value) history.back()
    panel.value = next
  }

  function back() {
    if (!busy.value) panel.value = ''
  }

  // A native picker can reply after the caller has been replaced, even
  // when the same panel has since opened again.
  async function request<T>(work: Promise<T>, discard?: (value: T) => void) {
    const current = revision
    try {
      const value = await work
      if (!closed && current === revision) return { value }
      discard?.(value)
    } catch (error) {
      if (!closed && current === revision) throw error
    }
    return undefined
  }

  watch(panel, () => { revision++ }, { flush: 'sync' })
  onMounted(() => window.addEventListener('popstate', back))
  onScopeDispose(() => {
    window.removeEventListener('popstate', back)
    closed = true
  })

  return { panel, show, request }
}

export type MobilePanel = ReturnType<typeof useMobilePanel>
