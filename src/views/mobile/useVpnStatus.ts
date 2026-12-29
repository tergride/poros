import { computed, onMounted, onScopeDispose, ref } from 'vue'

import { readVpnState, type VpnState } from './client'

export function useVpnStatus(onStateError?: () => void) {
  const vpn = ref<VpnState>()
  const phase = computed(() => vpn.value?.phase ?? 'OFF')
  const active = computed(() => ['STARTING', 'ON', 'RETRYING', 'OFFLINE'].includes(phase.value))
  const waiting = computed(() => ['PERMISSION', 'STOPPING'].includes(phase.value))
  const unavailable = ref(false)
  let timer: number | undefined
  let revision = 0
  let enabled = false
  let closed = false

  function pause() {
    ++revision
    window.clearTimeout(timer)
  }

  function reset() {
    pause()
    enabled = false
    vpn.value = undefined
    unavailable.value = false
  }

  async function sync() {
    if (closed) return
    enabled = true
    pause()
    if (document.hidden) return
    const current = revision
    try {
      const state = await readVpnState()
      if (current !== revision) return
      unavailable.value = false
      vpn.value = state
    } catch {
      if (current !== revision) return
      unavailable.value = true
      onStateError?.()
    } finally {
      if (current === revision && !document.hidden) timer = window.setTimeout(sync, 1000)
    }
  }

  function visibility() {
    if (document.hidden) pause()
    else if (enabled) void sync()
  }

  onMounted(() => document.addEventListener('visibilitychange', visibility))
  onScopeDispose(() => {
    document.removeEventListener('visibilitychange', visibility)
    closed = true
    pause()
  })

  return { vpn, phase, active, waiting, unavailable, sync, reset }
}
