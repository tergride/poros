import { computed, ref, type Ref } from 'vue'

import { speedSeconds } from '@/lib/speedChart'
import type { AppInfo, ConnectionState, KillSwitchState, NetworkState, SettingsView, Traffic } from '@/platform/core-types'
import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  KillSwitchConnected,
  ReasonKillSwitchReleaseFailed,
  ReasonSystemProxyReleaseFailed,
} from '@/platform/core-types'

const idle: ConnectionState = {
  state: ConnectionIdle,
  serverId: '',
  tun: false,
  systemProxy: false,
  since: 0,
  error: '',
  errorText: '',
}

const noAddress = { ip: '', ipv6: '', countryCode: '', city: '', isp: '', asn: 0 }

const noBlock: KillSwitchState = { on: false, full: false, error: '', errorText: '' }

const noCheck: NetworkState = {
  checking: false,
  direct: noAddress,
  proxy: noAddress,
  dns: [],
  leak: '',
  checkedAt: 0,
  error: '',
  errorText: '',
}

export function createCoreSession(info: Ref<AppInfo | null>, settings: Ref<SettingsView | null>) {
  const connection = ref<ConnectionState>({ ...idle })
  const network = ref<NetworkState>({ ...noCheck })
  const killSwitch = ref<KillSwitchState>({ ...noBlock })
  const traffic = ref<Traffic | null>(null)
  // The speed of the last minute of the connection, for the charts of «Connections» and «Statistics».
  const speedHistory = ref<Traffic[]>([])
  const running = computed(() => connection.value.state === ConnectionRunning)
  const proxyRecoveryPending = computed(() => !!connection.value.proxyReleaseFailed || connection.value.error === ReasonSystemProxyReleaseFailed)
  const systemGuardNeedsStop = computed(() => !!killSwitch.value.tunnel || killSwitch.value.full ||
    !!killSwitch.value.activating || !!killSwitch.value.guardUnknown || killSwitch.value.error === ReasonKillSwitchReleaseFailed)
  const guardNeedsStop = computed(() => killSwitch.value.on || systemGuardNeedsStop.value)
  const needsStop = computed(() => connection.value.state !== ConnectionIdle || proxyRecoveryPending.value || guardNeedsStop.value)
  const pendingProtection = computed(() => {
    const active = connection.value
    const guard = killSwitch.value
    const wanted = settings.value
    if (guard.activating) return 'tun'
    if (!wanted || guard.full) return undefined
    if (active.state === ConnectionStarting && wanted.tun && wanted.killSwitch === KillSwitchConnected) {
      return guard.on && guard.tunnel ? undefined : 'tun'
    }
    if (active.tun || active.systemProxy) return undefined
    if (active.state === ConnectionStarting) {
      if (guard.on) return undefined
    } else if (!running.value) return undefined
    return wanted.systemProxy ? 'system' : undefined
  })
  // Connection and guard snapshots can arrive separately. A proxy-only
  // confirmation from the previous runtime cannot protect a new tunnel.
  const protectionActive = computed(() => {
    const guard = killSwitch.value
    if (!guard.on || pendingProtection.value) return false
    return !connection.value.tun || !!guard.tunnel || guard.full
  })
  const helperBlocking = computed(() => !!info.value?.helperGuard && protectionActive.value && (!!killSwitch.value.tunnel || killSwitch.value.full))

  // Keep the direct address across restarts. The exit and DNS results belong to a particular connection.
  function currentNetwork(next: NetworkState): NetworkState {
    if (running.value && next.checkedAt >= connection.value.since) return next
    return { ...next, proxy: noAddress, dns: [], leak: '' }
  }

  function setConnection(next: ConnectionState): void {
    const sameSession = running.value && next.state === ConnectionRunning && connection.value.since === next.since
    connection.value = next
    // Replacing the network snapshot on a status change would discard a pending network.state reply.
    if (sameSession) return
    if (next.state !== ConnectionRunning) {
      traffic.value = null
      speedHistory.value = []
    }
    network.value = currentNetwork(network.value)
  }

  function recordTraffic(next: Traffic): void {
    if (!running.value) return
    traffic.value = next
    speedHistory.value = [...speedHistory.value.slice(-speedSeconds), next]
  }

  function disconnected(): void {
    setConnection({ ...idle })
    // A surviving system block must be confirmed again by the replacement core.
    killSwitch.value = { ...noBlock }
    network.value.checking = false
  }

  function clearNetwork(): void {
    network.value = { ...noCheck }
  }

  return {
    state: {
      connection, network, killSwitch, traffic, speedHistory, running, needsStop,
      guardNeedsStop, systemGuardNeedsStop, proxyRecoveryPending, pendingProtection, protectionActive, helperBlocking,
    },
    currentNetwork,
    setConnection,
    recordTraffic,
    disconnected,
    clearNetwork,
  }
}
