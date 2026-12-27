import { defineStore } from 'pinia'
import { type Ref, computed, onScopeDispose, ref, shallowRef, watch } from 'vue'

import { speedSeconds } from '@/lib/speedChart'
import { type CoreClient, type CoreStatus, StatusDataDamaged, StatusKeyUnavailable, useCore } from '@/platform'
import { type SettingsPatch, localProxyPort } from '@/platform/core'
import type {
  AppInfo,
  ConnectionState,
  Endpoint,
  Group,
  KillSwitchState,
  NetworkState,
  OTPCode,
  Preset,
  Server,
  SettingsView,
  Traffic,
  UpdateState,
} from '@/platform/core-types'
import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  EventConnectionChanged,
  EventConnectionTraffic,
  EventEndpointsChanged,
  EventGroupsChanged,
  EventKillSwitchChanged,
  EventNetworkChanged,
  EventOTPChanged,
  EventPresetsChanged,
  EventServersChanged,
  EventServersIPTested,
  EventServersSpeedTested,
  EventServersTested,
  EventSettingsChanged,
  EventUpdatesChanged,
  KillSwitchConnected,
  MethodAppInfo,
  MethodConnectionState,
  MethodEndpointsList,
  MethodGroupsList,
  MethodKillSwitchState,
  MethodNetworkState,
  MethodOTPList,
  MethodPresetsList,
  MethodServersList,
  MethodServersIPTest,
  MethodServersSpeedTest,
  MethodServersStopTests,
  MethodServersTest,
  MethodSettingsGet,
  MethodSettingsSet,
  MethodUpdatesState,
  UpdateIdle,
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

const noBlock: KillSwitchState = { on: false, full: false, compatible: false, error: '', errorText: '' }

const noUpdates: UpdateState = {
  available: false,
  current: '',
  state: UpdateIdle,
  version: '',
  checkedAt: 0,
  error: '',
  errorText: '',
  installError: '',
  installVersion: '',
}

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

/**
 * What the core holds, kept current by its events: the interface reads from here and changes things through the
 * core, never in its own copy.
 */
export const useCoreStore = defineStore('core', () => {
  const client = shallowRef<CoreClient | null>(null)
  const status = ref<CoreStatus>({ state: 'starting', elevated: false })
  const info = ref<AppInfo | null>(null)
  const settings = ref<SettingsView | null>(null)
  const groups = ref<Group[]>([])
  const servers = ref<Server[]>([])
  const byId = computed(() => new Map(servers.value.map((s) => [s.id, s])))
  const byGroup = computed(() => {
    const groups = new Map<string, Server[]>()
    for (const server of servers.value) {
      const group = groups.get(server.groupId)
      if (group) group.push(server)
      else groups.set(server.groupId, [server])
    }
    return groups
  })
  const presets = ref<Preset[]>([])
  // The codes of «Tools → OTP», without their secrets.
  const otp = ref<OTPCode[]>([])
  const endpoints = ref<Endpoint[]>([])
  const connection = ref<ConnectionState>({ ...idle })
  const network = ref<NetworkState>({ ...noCheck })
  const killSwitch = ref<KillSwitchState>({ ...noBlock })
  const updates = ref<UpdateState>({ ...noUpdates })
  const traffic = ref<Traffic | null>(null)
  // The speed of the last minute of the connection, for the charts of «Connections» and «Statistics».
  const speedHistory = ref<Traffic[]>([])
  const testing = ref(false)
  const testTotal = ref(0)
  const testCompleted = ref(0)
  const remaining = new Set<string>()
  const testIssue = ref<{ reason: string } | null>(null)
  // Speed and IP tests run on their own, beside the delay test.
  const speedTesting = ref(false)
  const ipTesting = ref(false)
  const homeReady = ref(false)
  const loaded = ref(false)
  const synchronized = ref(false)
  const generation = ref(0)
  let serverRequest = 0
  let loadRequest = 0

  const running = computed(() => connection.value.state === ConnectionRunning)
  const pendingProtection = computed(() => {
    const active = connection.value
    const guard = killSwitch.value
    const wanted = settings.value
    if (guard.activating) return 'tun'
    if (!wanted || guard.full || active.tun || active.systemProxy) return undefined
    if (active.state === ConnectionStarting) {
      if (guard.on) return undefined
      if (wanted.tun && wanted.killSwitch === KillSwitchConnected) return 'tun'
    } else if (!running.value) return undefined
    return wanted.systemProxy ? 'system' : undefined
  })
  // The helper may be missing or denied. A saved mode alone is not evidence of system protection.
  const helperBlocking = computed(() => !!info.value?.helperGuard && killSwitch.value.on && (connection.value.tun || killSwitch.value.full))
  /** The core answers: a call now gets a reply. */
  const ready = computed(() => status.value.state === 'ready' && status.value.reason === undefined)
  const server = computed(() => byId.value.get(settings.value?.server ?? '') ?? null)
  // The port of the local proxy: the settings' own, else the default one.
  const proxyPort = computed(() => settings.value?.proxyPort || localProxyPort)
  const preset = computed(() => presets.value.find((p) => p.id === settings.value?.preset) ?? null)

  function core(): CoreClient {
    if (!client.value) throw new Error('the core store is not started')
    return client.value
  }

  type Measurements = Partial<Pick<Server, 'latency' | 'speedDown' | 'speedUp' | 'exitIp' | 'exitCountry'>>
  // Results may arrive while a subscription refresh is reading an older snapshot.
  let duringRead: Map<string, Measurements> | undefined
  function measure(id: string, patch: Measurements): void {
    const row = byId.value.get(id)
    if (row) Object.assign(row, patch)
    if (duringRead) duringRead.set(id, { ...duringRead.get(id), ...patch })
  }

  const latencies = new Map<string, number>()
  let flushTimer: ReturnType<typeof setTimeout> | undefined
  function flush(): void {
    clearTimeout(flushTimer)
    flushTimer = undefined
    for (const [id, latency] of latencies) {
      measure(id, { latency })
      if (remaining.delete(id)) testCompleted.value++
    }
    latencies.clear()
  }
  onScopeDispose(() => clearTimeout(flushTimer))

  async function loadServers(keepLatency = false): Promise<void> {
    flush()
    const request = ++serverRequest
    const epoch = generation.value
    const changes = new Map<string, Measurements>()
    duringRead = changes
    try {
      const list = await core().call(MethodServersList, { groupId: '' })
      if (epoch !== generation.value || request !== serverRequest) return
      for (const row of list) {
        if (keepLatency && row.latency === 0) {
          const previous = byId.value.get(row.id)
          if (previous && previous.latency > 0) row.latency = previous.latency
        }
        Object.assign(row, changes.get(row.id))
      }
      servers.value = list
    } finally {
      if (request === serverRequest) duringRead = undefined
    }
  }

  // Keep the direct address across restarts. The exit and DNS results belong to a particular connection.
  function currentNetwork(next: NetworkState): NetworkState {
    if (running.value && next.checkedAt >= connection.value.since) return next
    return { ...next, proxy: noAddress, dns: [], leak: '' }
  }

  // A retry can start while some replies from the failed snapshot are still on the way.
  async function load(): Promise<void> {
    const c = core()
    const epoch = generation.value
    const request = ++loadRequest
    const current = () => epoch === generation.value && request === loadRequest
    async function read<T>(target: Ref<T>, result: Promise<T>, accept?: (next: T) => boolean): Promise<void> {
      const previous = target.value
      const next = await result
      if (current() && target.value === previous && (!accept || accept(next))) target.value = next
    }
    const conn = read(connection, c.call(MethodConnectionState))
    // The address and update status can arrive after the server list. Auto-start and
    // core replacement still wait for the full snapshot, including errors and retries.
    const home = Promise.all([
      read(info, c.call(MethodAppInfo)),
      read(settings, c.call(MethodSettingsGet)),
      read(groups, c.call(MethodGroupsList)),
      loadServers(true),
      read(presets, c.call(MethodPresetsList)),
      conn,
      read(killSwitch, c.call(MethodKillSwitchState)),
      read(otp, c.call(MethodOTPList)),
      read(endpoints, c.call(MethodEndpointsList)),
    ]).then(() => {
      if (current()) homeReady.value = true
    })
    await Promise.all([
      home,
      read(network, Promise.all([c.call(MethodNetworkState), conn]).then(([net]) => currentNetwork(net)),
        (net) => net.checkedAt !== 0 || net.checking || network.value.checkedAt === 0 || connection.value.state !== ConnectionIdle),
      read(updates, c.call(MethodUpdatesState)),
    ])
    if (!current()) return
    loaded.value = true
    synchronized.value = true
  }

  const loadFailed = ref(false)
  let started: Promise<void> | undefined
  let pending: { epoch: number; read: Promise<void> } | undefined
  let statusVersion = 0

  function synchronize(): Promise<void> {
    const epoch = generation.value
    if (pending?.epoch === epoch) return pending.read
    loadFailed.value = false
    const read = load()
      .catch((error: unknown) => {
        if (generation.value === epoch) loadFailed.value = true
        throw error
      })
      .finally(() => {
        if (pending?.read === read) pending = undefined
      })
    pending = { epoch, read }
    return read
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

  function subscribe(c: CoreClient): void {
    c.on(EventSettingsChanged, (next) => (settings.value = next))
    c.on(EventGroupsChanged, (next) => (groups.value = next))
    c.on(EventServersChanged, () => void loadServers().catch(() => undefined))
    c.on(EventPresetsChanged, (next) => (presets.value = next))
    c.on(EventOTPChanged, (next) => (otp.value = next))
    c.on(EventEndpointsChanged, (next) => (endpoints.value = next))
    c.on(EventConnectionChanged, setConnection)
    c.on(EventConnectionTraffic, (next) => {
      if (!running.value) return
      traffic.value = next
      speedHistory.value = [...speedHistory.value.slice(-speedSeconds), next]
    })
    c.on(EventNetworkChanged, (next) => (network.value = currentNetwork(next)))
    c.on(EventKillSwitchChanged, (next) => (killSwitch.value = next))
    c.on(EventUpdatesChanged, (next) => (updates.value = next))
    c.on(EventServersTested, (report) => {
      for (const result of report.results) latencies.set(result.serverId, result.latency)
      if (report.done || !testing.value) flush()
      else flushTimer ??= setTimeout(flush, 40)
      if (report.done) {
        remaining.clear()
        testing.value = false
        testIssue.value = report.reason ? { reason: report.reason } : null
      }
    })
    c.on(EventServersSpeedTested, (report) => {
      for (const r of report.results) measure(r.serverId, { speedDown: r.download, speedUp: r.upload })
      if (report.done) speedTesting.value = false
    })
    c.on(EventServersIPTested, (report) => {
      for (const r of report.results) measure(r.serverId, { exitIp: r.ip, exitCountry: r.country })
      if (report.done) ipTesting.value = false
    })
    c.onStatus((next) => {
      statusVersion++
      const wasReady = ready.value
      if (next.state !== 'ready') {
        if (next.state !== status.value.state) generation.value++
        // A dead core sends no final connection or network event.
        setConnection({ ...idle })
        network.value.checking = false
        loadFailed.value = false
        flush()
        remaining.clear()
        synchronized.value = false
        testing.value = speedTesting.value = ipTesting.value = false
      }
      status.value = next
      if (ready.value && !wasReady && !synchronized.value) void synchronize().catch(() => undefined)
    })
  }

  /** Subscribe once, but let a failed status or initial read be retried. */
  function start(): Promise<void> {
    if (synchronized.value) return Promise.resolve()
    if (started) return started
    loadFailed.value = false
    started = (async () => {
      const version = statusVersion
      try {
        if (!client.value) {
          client.value = await useCore()
          subscribe(client.value)
        }
        const initial = await client.value.status()
        if (version === statusVersion) status.value = initial
      } catch (error) {
        if (version === statusVersion) {
          loadFailed.value = true
          throw error
        }
      }
      if (ready.value && !synchronized.value && !loadFailed.value) await synchronize()
    })().finally(() => {
      started = undefined
    })
    return started
  }

  /** Applies a patch and returns the updated desktop view. */
  async function updateSettings(patch: SettingsPatch): Promise<SettingsView> {
    if (!settings.value) throw new Error('the settings are not loaded yet')
    const previous = settings.value
    const epoch = generation.value
    const next = await core().call(MethodSettingsSet, patch)
    if (epoch === generation.value && settings.value === previous) settings.value = next
    return next
  }

  async function restartCore(elevated: boolean): Promise<void> {
    const epoch = generation.value
    const client = core()
    await (elevated ? client.elevate() : client.restart())
    // A locked key store or damaged data needs a separate user action. Do not resume this command on a later retry.
    const settled = () => generation.value !== epoch && (
      (ready.value && synchronized.value) || status.value.reason === StatusDataDamaged || status.value.reason === StatusKeyUnavailable
    )
    if (!settled()) {
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(() => {
          stop()
          reject(new Error(status.value.error || 'the core did not become ready after the restart'))
        }, 120_000)
        const stop = watch(settled, (done) => {
          if (!done) return
          clearTimeout(timer)
          stop()
          resolve()
        })
      })
    }
    if (!ready.value) throw new Error(status.value.error || 'the core failed to start')
    // A regular restart may inherit rights. After a crash, an elevated core can come back without them.
    if (elevated && !status.value.elevated) throw new Error('the restarted core has no administrator rights')
  }

  /** A delay test of a group, of all servers, or of those ids names. */
  async function testServers(groupId = '', ids?: string[]): Promise<void> {
    flush()
    remaining.clear()
    const targets = groupId ? byGroup.value.get(groupId) ?? [] : servers.value
    for (const id of ids?.length ? ids : targets.map((s) => s.id)) remaining.add(id)
    testTotal.value = remaining.size
    testCompleted.value = 0
    testing.value = true
    try {
      await core().call(MethodServersTest, { groupId, ids })
    } catch (error) {
      remaining.clear()
      testing.value = false
      throw error
    }
  }

  async function speedTestServers(groupId = '', ids?: string[]): Promise<void> {
    speedTesting.value = true
    try {
      await core().call(MethodServersSpeedTest, { groupId, ids })
    } catch (error) {
      speedTesting.value = false
      throw error
    }
  }

  async function ipTestServers(groupId = '', ids?: string[]): Promise<void> {
    ipTesting.value = true
    try {
      await core().call(MethodServersIPTest, { groupId, ids })
    } catch (error) {
      ipTesting.value = false
      throw error
    }
  }

  async function stopTests(): Promise<void> {
    await core().call(MethodServersStopTests)
    flush()
    remaining.clear()
    testing.value = speedTesting.value = ipTesting.value = false
  }

  return {
    client,
    generation,
    status,
    info,
    settings,
    proxyPort,
    groups,
    servers,
    byGroup,
    byId,
    presets,
    otp,
    endpoints,
    connection,
    network,
    killSwitch,
    updates,
    traffic,
    speedHistory,
    testing,
    testTotal,
    testCompleted,
    testIssue,
    speedTesting,
    ipTesting,
    homeReady,
    loaded,
    loadFailed,
    running,
    pendingProtection,
    helperBlocking,
    ready,
    server,
    preset,
    core,
    start,
    load,
    updateSettings,
    restartCore,
    testServers,
    speedTestServers,
    ipTestServers,
    stopTests,
  }
})
