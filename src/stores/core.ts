import { defineStore } from 'pinia'
import { type Ref, computed, onScopeDispose, ref, shallowRef, watch } from 'vue'

import { type CoreClient, type CoreStatus, type ProtectionMode, isProfileIssue, StatusDataDamaged, StatusKeyUnavailable, useCore } from '@/platform'
import { CodeStartFailed, type SettingsPatch, localProxyPort } from '@/platform/core'
import type { AppInfo, SettingsView, UpdateState } from '@/platform/core-types'
import {
  ConnectionIdle,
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
  MethodAppInfo,
  MethodConnectionState,
  MethodEndpointsList,
  MethodGroupsList,
  MethodKillSwitchState,
  MethodNetworkState,
  MethodOTPList,
  MethodPresetsList,
  MethodSettingsGet,
  MethodSettingsSet,
  MethodUpdatesState,
  ReasonTunUnavailable,
  UpdateIdle,
} from '@/platform/core-types'

import { createCoreCatalog } from './coreCatalog'
import { createCoreOtp } from './coreOtp'
import { createCoreSession } from './coreSession'
import { createCoreTests } from './coreTests'

export class CoreSnapshotError extends Error {
  constructor() {
    super('the replacement snapshot failed')
  }
}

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

/**
 * What the core holds, kept current by its events: the interface reads from here and changes things through the
 * core, never in its own copy.
 */
export const useCoreStore = defineStore('core', () => {
  const client = shallowRef<CoreClient | null>(null)
  const status = ref<CoreStatus>({ state: 'starting', elevated: false })
  const info = ref<AppInfo | null>(null)
  const settings = ref<SettingsView | null>(null)
  const updates = ref<UpdateState>({ ...noUpdates })
  const homeReady = ref(false)
  const profileBlocked = ref(false)
  const profileGeneration = ref(0)
  const loaded = ref(false)
  const synchronized = ref(false)
  const disposed = ref(false)
  const failedSnapshot = ref(-1)
  const generation = ref(0)
  let loadRequest = 0
  const session = createCoreSession(info, settings)
  const { connection, network, killSwitch } = session.state
  const catalog = createCoreCatalog(settings)
  const { groups, presets, endpoints } = catalog.state
  const codes = createCoreOtp(core, generation)
  const { otp } = codes
  const tests = createCoreTests(core, catalog)

  /** The core answers: a call now gets a reply. */
  const ready = computed(() => status.value.state === 'ready' && status.value.reason === undefined)
  // The port of the local proxy: the settings' own, else the default one.
  const proxyPort = computed(() => settings.value?.proxyPort || localProxyPort)

  function core(): CoreClient {
    if (!client.value) throw new Error('the core store is not started')
    return client.value
  }

  // Only operations that deliberately replace the core may span processes.
  function requestGuard(scope: 'process' | 'profile' = 'process'): () => boolean {
    if (!ready.value || profileBlocked.value) return () => false
    const source = scope === 'profile' ? profileGeneration : generation
    const epoch = source.value
    return () => !disposed.value && epoch === source.value && ready.value && !profileBlocked.value
  }

  function loadServers(keepLatency = false): Promise<void> {
    tests.flush()
    return catalog.loadServers(core(), keepLatency)
  }

  // A retry can start while some replies from the failed snapshot are still on the way.
  async function load(): Promise<void> {
    const c = core()
    const epoch = generation.value
    const request = ++loadRequest
    const current = () => !disposed.value && epoch === generation.value && request === loadRequest
    async function read<T>(target: Ref<T>, result: Promise<T>, accept?: (next: T) => boolean): Promise<void> {
      const previous = target.value
      const next = await result
      if (current() && target.value === previous && (!accept || accept(next))) target.value = next
    }
    const conn = read(connection, c.call(MethodConnectionState))
    // The address and update status can arrive after the server list. Auto-start and
    // core replacement still wait for the full snapshot.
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
      read(network, Promise.all([c.call(MethodNetworkState), conn]).then(([net]) => session.currentNetwork(net)),
        (net) => net.checkedAt !== 0 || net.checking || network.value.checkedAt === 0 || connection.value.state !== ConnectionIdle),
      read(updates, c.call(MethodUpdatesState)),
    ])
    if (!current()) return
    profileBlocked.value = false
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
        if (!disposed.value && generation.value === epoch) {
          failedSnapshot.value = epoch
          loadFailed.value = true
        }
        throw error
      })
      .finally(() => {
        if (pending?.read === read) pending = undefined
      })
    pending = { epoch, read }
    return read
  }

  function setStatus(next: CoreStatus): void {
    if (isProfileIssue(next.reason) || next.reason === StatusDataDamaged || next.reason === StatusKeyUnavailable) {
      profileBlocked.value = true
      profileGeneration.value++
      loaded.value = homeReady.value = false
      settings.value = null
      info.value = null
      // Another profile may reuse the same IDs. Never carry cached measurements across the prompt.
      catalog.clear()
      otp.value = []
      session.clearNetwork()
      tests.clearProgress()
    }
    status.value = next
  }

  function onStatus(next: CoreStatus): void {
    statusVersion++
    // A replacement may reach Ready before its Starting event reaches the window.
    const replaced = next.generation !== undefined && status.value.generation !== undefined && next.generation !== status.value.generation
    const wasReady = ready.value && !replaced
    if (next.state !== 'ready' || replaced) {
      if (replaced || next.state !== status.value.state) generation.value++
      // A dead core sends no final connection or network event.
      catalog.cancelRead()
      session.disconnected()
      tests.disconnected()
      loadFailed.value = false
      synchronized.value = false
    }
    setStatus(next)
    if (ready.value && !wasReady && !synchronized.value) void synchronize().catch(() => undefined)
  }

  const unsubscribe: (() => void)[] = []
  onScopeDispose(() => {
    disposed.value = true
    catalog.cancelRead()
    for (const stop of unsubscribe) stop()
  })

  function subscribe(c: CoreClient): void {
    unsubscribe.push(
      c.on(EventSettingsChanged, (next) => (settings.value = next)),
      c.on(EventGroupsChanged, (next) => (groups.value = next)),
      c.on(EventServersChanged, () => void loadServers().catch(() => undefined)),
      c.on(EventPresetsChanged, (next) => (presets.value = next)),
      c.on(EventOTPChanged, (next) => (otp.value = next)),
      c.on(EventEndpointsChanged, (next) => (endpoints.value = next)),
      c.on(EventConnectionChanged, session.setConnection),
      c.on(EventConnectionTraffic, session.recordTraffic),
      c.on(EventNetworkChanged, (next) => (network.value = session.currentNetwork(next))),
      c.on(EventKillSwitchChanged, (next) => (killSwitch.value = next)),
      c.on(EventUpdatesChanged, (next) => (updates.value = next)),
      c.on(EventServersTested, tests.onLatency),
      c.on(EventServersSpeedTested, tests.onSpeed),
      c.on(EventServersIPTested, tests.onIP),
      c.onStatus(onStatus),
    )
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
          const connected = await useCore()
          if (disposed.value) return
          client.value = connected
          subscribe(client.value)
        }
        const initial = await client.value.status()
        if (disposed.value) return
        if (initial.revision !== undefined && initial.revision > (status.value.revision ?? -1)) onStatus(initial)
        else if (version === statusVersion) setStatus(initial)
      } catch (error) {
        if (disposed.value) return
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
    if (!disposed.value && epoch === generation.value && settings.value === previous) settings.value = next
    return next
  }

  async function replaceCore(command: (client: CoreClient) => Promise<void>): Promise<void> {
    const epoch = generation.value
    const profile = profileGeneration.value
    if (disposed.value) throw new Error('the core store was disposed')
    await command(core())
    // A retry can finish before the command replies. It must not revive the original action.
    const settled = () => disposed.value || failedSnapshot.value > epoch || profile !== profileGeneration.value ||
      (generation.value !== epoch && ready.value && synchronized.value)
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
    if (disposed.value) throw new Error('the core store was disposed')
    if (!ready.value) throw new Error(status.value.error || 'the core failed to start')
    if (profile !== profileGeneration.value) throw new Error('the profile changed during the restart')
    if (failedSnapshot.value > epoch) throw new CoreSnapshotError()
  }

  async function changeProtection(mode: ProtectionMode, stop: boolean): Promise<void> {
    await replaceCore((client) => client.profileAccess({ action: 'change', ...mode, stop }))
    if (info.value?.profileProtection !== mode.mode) throw new Error('the profile protection did not change')
  }

  async function replaceWindowsCore(role: NonNullable<AppInfo['windowsTunCore']>): Promise<void> {
    const source = status.value.generation
    const unavailable = () => Object.assign(new Error('the network worker is unavailable'), {
      code: CodeStartFailed, data: { reason: ReasonTunUnavailable },
    })
    if (!ready.value || !info.value?.windowsTunCore || status.value.elevated) throw unavailable()
    await replaceCore((client) => role === 'installed' ? client.restart({ tunnel: true }) : client.restart())
    if (info.value?.windowsTunCore !== role || status.value.elevated ||
      (source !== undefined && status.value.generation !== source + 1)) throw unavailable()
  }

  async function switchWindowsCore(role: NonNullable<AppInfo['windowsTunCore']>): Promise<void> {
    if (info.value?.windowsTunCore !== role || !ready.value || status.value.elevated) await replaceWindowsCore(role)
  }

  function restartCore(): Promise<void> {
    if (info.value?.windowsTunCore === 'installed' && settings.value?.tun &&
      (connection.value.tun || killSwitch.value.on || killSwitch.value.guardUnknown)) {
      return replaceWindowsCore('installed')
    }
    return replaceCore((client) => client.restart())
  }

  return {
    client,
    generation,
    profileGeneration,
    status,
    info,
    settings,
    proxyPort,
    ...catalog.state,
    ...codes,
    ...session.state,
    ...tests.state,
    updates,
    homeReady,
    profileBlocked,
    loaded,
    synchronized,
    loadFailed,
    ready,
    core,
    requestGuard,
    start,
    load,
    updateSettings,
    restartCore,
    switchWindowsCore,
    changeProtection,
  }
})
