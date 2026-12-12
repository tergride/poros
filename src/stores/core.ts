import { defineStore } from 'pinia'
import { type Ref, computed, ref, shallowRef, watch } from 'vue'

import { speedSeconds } from '@/lib/speedChart'
import { type CoreClient, type CoreStatus, useCore } from '@/platform'
import { localProxyPort } from '@/platform/core'
import type {
  ConnectionState,
  Endpoint,
  Group,
  KillSwitchState,
  NetworkState,
  OTPCode,
  Preset,
  Server,
  Settings,
  Traffic,
  UpdateState,
} from '@/platform/core-types'
import {
  ConnectionIdle,
  ConnectionRunning,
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
  const settings = ref<Settings | null>(null)
  const groups = ref<Group[]>([])
  const servers = ref<Server[]>([])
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
  const testIssue = ref<{ reason: string } | null>(null)
  // Speed and IP tests run on their own, beside the delay test.
  const speedTesting = ref(false)
  const ipTesting = ref(false)
  const loaded = ref(false)
  const synchronized = ref(false)
  const generation = ref(0)
  let serverRequest = 0

  const running = computed(() => connection.value.state === ConnectionRunning)
  /** The core answers: a call now gets a reply. */
  const ready = computed(() => status.value.state === 'ready' && status.value.reason === undefined)
  const server = computed(() => servers.value.find((s) => s.id === settings.value?.server) ?? null)
  // The port of the local proxy: the settings' own, else the default one.
  const proxyPort = computed(() => settings.value?.proxyPort || localProxyPort)
  const preset = computed(() => presets.value.find((p) => p.id === settings.value?.preset) ?? null)

  function core(): CoreClient {
    if (!client.value) throw new Error('the core store is not started')
    return client.value
  }

  async function loadServers(keepLatency = false): Promise<void> {
    const request = ++serverRequest
    const epoch = generation.value
    const previous = servers.value
    const list = await core().call(MethodServersList, { groupId: '' })
    if (epoch !== generation.value || request !== serverRequest) return
    const before = new Map(previous.map((server) => [server.id, server]))
    const current = new Map(servers.value.map((server) => [server.id, server]))
    servers.value = list.map((server) => {
      const recent = current.get(server.id)
      const old = before.get(server.id)
      if (!recent) return server
      return {
        ...server,
        latency: recent.latency !== old?.latency || (keepLatency && recent.latency > 0 && server.latency === 0) ? recent.latency : server.latency,
        speedDown: recent.speedDown !== old?.speedDown ? recent.speedDown : server.speedDown,
        speedUp: recent.speedUp !== old?.speedUp ? recent.speedUp : server.speedUp,
        exitIp: recent.exitIp !== old?.exitIp ? recent.exitIp : server.exitIp,
        exitCountry: recent.exitCountry !== old?.exitCountry ? recent.exitCountry : server.exitCountry,
      }
    })
  }

  // Reads everything again: at the start and whenever a new core takes over. A new core knows no delays and no
  // addresses yet; the ones measured before stay until it measures again, since the servers and the network are the
  // same. A test the old core ran is over: its results never come.
  async function load(): Promise<void> {
    const c = core()
    const epoch = generation.value
    async function read<T>(target: Ref<T>, result: Promise<T>, accept?: (next: T) => boolean): Promise<void> {
      const previous = target.value
      const next = await result
      if (epoch === generation.value && target.value === previous && (!accept || accept(next))) target.value = next
    }
    const conn = read(connection, c.call(MethodConnectionState))
    await Promise.all([
      read(settings, c.call(MethodSettingsGet)),
      read(groups, c.call(MethodGroupsList)),
      loadServers(true),
      read(presets, c.call(MethodPresetsList)),
      conn,
      read(network, Promise.all([c.call(MethodNetworkState), conn]).then(([net]) => net),
        (net) => net.checkedAt !== 0 || net.checking || network.value.checkedAt === 0 || connection.value.state !== ConnectionIdle),
      read(killSwitch, c.call(MethodKillSwitchState)),
      read(updates, c.call(MethodUpdatesState)),
      read(otp, c.call(MethodOTPList)),
      read(endpoints, c.call(MethodEndpointsList)),
    ])
    if (epoch !== generation.value) return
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

  function subscribe(c: CoreClient): void {
    c.on(EventSettingsChanged, (next) => (settings.value = next))
    c.on(EventGroupsChanged, (next) => (groups.value = next))
    c.on(EventServersChanged, () => void loadServers().catch(() => undefined))
    c.on(EventPresetsChanged, (next) => (presets.value = next))
    c.on(EventOTPChanged, (next) => (otp.value = next))
    c.on(EventEndpointsChanged, (next) => (endpoints.value = next))
    c.on(EventConnectionChanged, (next) => {
      connection.value = next
      if (next.state !== ConnectionRunning) {
        traffic.value = null
        speedHistory.value = []
      }
    })
    c.on(EventConnectionTraffic, (next) => {
      traffic.value = next
      speedHistory.value = [...speedHistory.value.slice(-speedSeconds), next]
    })
    c.on(EventNetworkChanged, (next) => (network.value = next))
    c.on(EventKillSwitchChanged, (next) => (killSwitch.value = next))
    c.on(EventUpdatesChanged, (next) => (updates.value = next))
    c.on(EventServersTested, (report) => {
      const results = new Map(report.results.map((r) => [r.serverId, r.latency]))
      servers.value = servers.value.map((s) => (results.has(s.id) ? { ...s, latency: results.get(s.id)! } : s))
      if (report.done) {
        testing.value = false
        testIssue.value = report.reason ? { reason: report.reason } : null
      }
    })
    c.on(EventServersSpeedTested, (report) => {
      const results = new Map(report.results.map((r) => [r.serverId, r]))
      servers.value = servers.value.map((s) => {
        const result = results.get(s.id)
        return result ? { ...s, speedDown: result.download, speedUp: result.upload } : s
      })
      if (report.done) speedTesting.value = false
    })
    c.on(EventServersIPTested, (report) => {
      const results = new Map(report.results.map((r) => [r.serverId, r]))
      servers.value = servers.value.map((s) => {
        const result = results.get(s.id)
        return result ? { ...s, exitIp: result.ip, exitCountry: result.country } : s
      })
      if (report.done) ipTesting.value = false
    })
    c.onStatus((next) => {
      statusVersion++
      const wasReady = ready.value
      if (next.state !== 'ready') {
        if (next.state !== status.value.state) generation.value++
        loadFailed.value = false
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

  /** Changes some settings; the core answers with all of them. */
  async function updateSettings(patch: Partial<Settings>): Promise<Settings> {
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
    const readyAgain = () => generation.value !== epoch && ready.value && synchronized.value && status.value.elevated === elevated
    if (readyAgain()) return
    await new Promise<void>((resolve, reject) => {
      const timer = setTimeout(() => {
        stop()
        reject(new Error(status.value.error || 'the core did not become ready after the restart'))
      }, 120_000)
      const stop = watch(readyAgain, (ready) => {
        if (!ready) return
        clearTimeout(timer)
        stop()
        resolve()
      })
    })
  }

  /** A delay test of a group, of all servers, or of those ids names. */
  async function testServers(groupId = '', ids?: string[]): Promise<void> {
    testing.value = true
    try {
      await core().call(MethodServersTest, { groupId, ids })
    } catch (error) {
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
    testing.value = speedTesting.value = ipTesting.value = false
  }

  return {
    client,
    status,
    settings,
    proxyPort,
    groups,
    servers,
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
    testIssue,
    speedTesting,
    ipTesting,
    loaded,
    loadFailed,
    running,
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
