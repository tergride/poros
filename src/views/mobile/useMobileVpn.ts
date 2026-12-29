import { onScopeDispose, ref, watch } from 'vue'

import { mobile, native, type VpnEvent } from './client'
import type { MobilePanel } from './useMobilePanel'
import { useVpnStatus } from './useVpnStatus'

export function useMobileVpn({ panel, request }: MobilePanel, onStateError: () => void) {
  const status = useVpnStatus(onStateError)
  const events = ref<VpnEvent[]>([])
  const diagnosis = ref<{ ip: string, ms: number }>()
  let session = 0

  watch(status.phase, phase => {
    if (phase !== 'ON') {
      session++
      diagnosis.value = undefined
    }
  }, { flush: 'sync' })

  async function diagnose() {
    if (status.phase.value !== 'ON') return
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
  onScopeDispose(() => {
    ++session
    events.value = []
  })

  return { ...status, events, diagnosis, diagnose, readJournal }
}
