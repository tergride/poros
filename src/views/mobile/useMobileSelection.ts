import { computed, type Ref, ref, watch } from 'vue'

import { type Library, mobile, native, type Selection, startVpn } from './client'
import type { MobilePanel } from './useMobilePanel'
import type { useVpnStatus } from './useVpnStatus'

export function useMobileSelection(library: Ref<Library | undefined>, { panel, request }: MobilePanel, status: ReturnType<typeof useVpnStatus>) {
  const change = ref<Selection>()
  const selected = computed(() => library.value?.servers.find(s => s.id === library.value?.server))
  const pendingServer = computed(() => panel.value === 'change' && change.value?.id
    ? library.value?.servers.find(s => s.id === change.value?.id) : selected.value)
  const pendingPreset = computed(() => (panel.value === 'change' && change.value?.preset) || library.value?.preset)
  const acceptedRisk = ref(false)
  const incompatibleDns = computed(() => pendingServer.value?.tcpOnly && !!pendingPreset.value
    && library.value?.udpDns?.includes(pendingPreset.value))
  const canStart = computed(() => pendingServer.value?.supported && !incompatibleDns.value &&
    (!pendingServer.value.unencrypted || acceptedRisk.value))
  const approval = computed(() => pendingServer.value?.unencrypted && acceptedRisk.value ? pendingServer.value.id : undefined)

  watch([panel, pendingServer, pendingPreset], () => { acceptedRisk.value = false })

  async function stop() {
    if (!await request(native('vpn.stop'))) return
    for (let n = 0; n < 40; ++n) {
      if (!await request(status.sync())) return
      if (document.hidden || status.unavailable.value || status.vpn.value?.alwaysOn) return false
      if (status.phase.value === 'OFF') return true
      if (!await request(new Promise(resolve => window.setTimeout(resolve, 200)))) return
    }
    return false
  }

  async function apply() {
    const next = change.value
    const before = library.value
    const restart = status.active.value
    if (!next || !before || (restart && (panel.value !== 'change' || !canStart.value))) return
    if (status.vpn.value?.alwaysOn) return 'always_on'
    if (status.waiting.value) return 'disconnect_first'
    const approvedServer = approval.value
    if (restart) {
      const stopped = await stop()
      if (stopped === undefined) return
      if (!stopped) {
        if (status.unavailable.value) return
        return status.vpn.value?.alwaysOn ? 'always_on' : 'disconnect_first'
      }
    }
    if (!await request(mobile({ action: 'select', ...next }))) return
    const current = await request(mobile<Library>({ action: 'library' }))
    if (!current) return
    library.value = current.value
    if (restart) {
      // The service starts the saved selection, which can change while the switch is in flight.
      const server = selected.value
      if (current.value.server !== (next.id ?? before.server) || current.value.preset !== (next.preset ?? before.preset)
        || !server?.supported || (server.unencrypted && server.id !== approvedServer) || incompatibleDns.value
        || document.hidden || status.phase.value !== 'OFF' || status.unavailable.value || status.vpn.value?.alwaysOn) {
        return 'selection_changed'
      }
      await startVpn(approvedServer)
      await status.sync()
    }
    return 'selected'
  }

  return { selected, pendingServer, change, acceptedRisk, incompatibleDns, canStart, approval, apply }
}
