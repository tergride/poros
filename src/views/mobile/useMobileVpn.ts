import { computed, onMounted, onScopeDispose, ref, watch } from 'vue'

import { mobile, native, type VpnEvent, type VpnState } from './client'
import type { MobilePanel } from './useMobilePanel'

export function useMobileVpn({ panel, request }: MobilePanel, onStateError: () => void) {
  const vpn = ref<VpnState>()
  const phase = computed(() => vpn.value?.phase ?? 'OFF')
  const active = computed(() => ['STARTING', 'ON', 'RETRYING', 'OFFLINE'].includes(phase.value))
  const waiting = computed(() => ['PERMISSION', 'STOPPING'].includes(phase.value))
  const events = ref<VpnEvent[]>([])
  const diagnosis = ref<{ ip: string, ms: number }>()
  let timer: number | undefined
  let revision = 0
  let session = 0
  let stopped = false

  async function sync() {
    if (stopped) return
    const current = ++revision
    window.clearTimeout(timer)
    try {
      const next = await native<VpnState>('vpn.state')
      if (current !== revision) return
      if (next.phase !== 'ON') {
        session++
        diagnosis.value = undefined
      }
      vpn.value = next
    } catch {
      if (current === revision) onStateError()
    } finally {
      if (current === revision && !document.hidden) timer = window.setTimeout(sync, 1000)
    }
  }

  function resume() {
    if (!document.hidden) void sync()
  }

  async function diagnose() {
    if (phase.value !== 'ON') return
    const current = session
    try {
      const result = await native<{ ip: string, ms: number }>('vpn.diagnose')
      if (current === session) diagnosis.value = result
    } catch (error) {
      if (current === session) throw error
    }
  }

  async function readJournal(clear: boolean) {
    const result = await request(mobile<{ entries: VpnEvent[] }>({ action: clear ? 'clearJournal' : 'journal' }))
    if (!result) return false
    events.value = result.value.entries
    return true
  }

  watch(panel, next => { if (next !== 'journal') events.value = [] })
  onMounted(() => document.addEventListener('visibilitychange', resume))
  onScopeDispose(() => {
    document.removeEventListener('visibilitychange', resume)
    stopped = true
    ++revision
    ++session
    events.value = []
    window.clearTimeout(timer)
  })

  return { vpn, phase, active, waiting, events, diagnosis, sync, diagnose, readJournal }
}
