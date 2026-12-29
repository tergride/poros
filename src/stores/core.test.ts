import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import * as platform from '@/platform'
import {
  ConnectionIdle,
  ConnectionRunning,
  EventConnectionChanged,
  EventConnectionTraffic,
  EventKillSwitchChanged,
  EventNetworkChanged,
  EventServersTested,
  MethodConnectionState,
  MethodKillSwitchState,
  MethodNetworkState,
  MethodOTPList,
  MethodServersList,
  MethodServersTest,
  MethodSettingsGet,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  MethodUpdatesState,
  ReasonTestNetworkChanged,
  type ConnectionState,
  type KillSwitchState,
  type NetworkState,
  type ServersTested,
  type Traffic,
} from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'

import { CoreSnapshotError, useCoreStore } from './core'

const settle = () => new Promise((resolve) => setTimeout(resolve, 10))

describe('the core store over a new core', () => {
  it('distinguishes confirmed helper protection from proxy mode and helper loss', () => {
    const core = useCoreStore()
    core.info = { singBox: '', xray: '', dataDir: '', elevated: false, canElevate: false, tunSupported: true,
      tunRequiresElevation: false, tunStrictRouteSupported: false, windowsFirewallPrompt: false,
      nativeGuard: false, helperGuard: true, networkHelper: 'ready', systemProxySupported: true, systemProxyWinInet: false,
      screenScanSupported: false, globalHotkeysSupported: false, urlSchemeSupported: false }
    core.killSwitch.on = true
    expect(core.helperBlocking).toBe(false)
    core.connection.tun = true
    expect(core.protectionActive).toBe(false)
    expect(core.helperBlocking).toBe(false)
    core.killSwitch.tunnel = true
    expect(core.protectionActive).toBe(true)
    expect(core.helperBlocking).toBe(true)
    core.connection.tun = false
    core.killSwitch.tunnel = false
    core.killSwitch.full = true
    expect(core.helperBlocking).toBe(true)
    core.killSwitch.on = false
    expect(core.helperBlocking).toBe(false)
    core.killSwitch.on = true
    core.info.helperGuard = false
    expect(core.helperBlocking).toBe(false)
  })

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  })
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it.each([
    { action: 'testServers', flag: 'testing' },
    { action: 'speedTestServers', flag: 'speedTesting' },
    { action: 'ipTestServers', flag: 'ipTesting' },
    { action: 'stopTests', flag: 'testing' },
  ] as const)('keeps a new test active after a late $action reply from the old core', async ({ action, flag }) => {
    const client = await platform.useCore()
    const statuses = vi.spyOn(client, 'onStatus')
    const core = useCoreStore()
    await core.start()
    const status = statuses.mock.calls[0]![0]
    const call = vi.spyOn(client, 'call')
    const run = () => core[action === 'stopTests' ? 'testServers' : action]('', ['a'])
    if (action === 'stopTests') {
      call.mockResolvedValueOnce(null)
      await run()
    }
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    call.mockImplementationOnce(async () => {
      await gate
      if (action !== 'stopTests') throw new Error('old core')
      return null
    })
    const old = core[action]()
    expect(core[flag]).toBe(true)
    status({ state: 'down', elevated: false })
    expect(core[flag]).toBe(false)
    status({ state: 'ready', elevated: false })
    await core.start()
    call.mockResolvedValueOnce(null)
    await run()
    expect(core[flag]).toBe(true)
    release()
    if (action === 'stopTests') await old
    else await expect(old).rejects.toThrow('old core')
    expect(core[flag]).toBe(true)
  })

  it('starts once for concurrent callers and ignores events and status after disposal', async () => {
    const core = useCoreStore()
    await Promise.all([core.start(), core.start()])
    expect(platform.useCore).toHaveBeenCalledOnce()
    const client = core.core()
    const debugLog = core.settings!.debugLog
    core.$dispose()
    const status = { ...core.status }
    expect(await client.call(MethodSettingsSet, { debugLog: !debugLog })).toMatchObject({ debugLog: !debugLog })
    expect(core.settings?.debugLog).toBe(debugLog)
    vi.useFakeTimers()
    try {
      await client.elevate()
      await vi.advanceTimersByTimeAsync(0)
      expect(await client.status()).toMatchObject({ state: 'ready', elevated: true })
      expect(core.status).toEqual(status)
    } finally {
      vi.useRealTimers()
    }
  })

  it('ends a test the old core ran and keeps what was measured until the new one measures again', async () => {
    const core = useCoreStore()
    await core.start()
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()
    expect(core.servers.length).toBeGreaterThan(0)
    // What the old core measured, and a test it never finished.
    core.servers = core.servers.map((server, i) => ({ ...server, latency: i === 0 ? -1 : 40 + i }))
    core.network = { ...core.network, checkedAt: 1, direct: { ip: '192.0.2.1', ipv6: '', countryCode: 'DE', city: '', isp: '', asn: 0 } }
    core.testing = true

    await core.core().restart()
    await settle()
    expect(core.status.state).toBe('ready')
    expect(core.testing).toBe(false)
    expect(core.servers.every((server, i) => server.latency === (i === 0 ? 0 : 40 + i))).toBe(true)
    expect(core.network.direct.ip).toBe('192.0.2.1')
  })

  it('resynchronizes an already ready replacement and drops the previous protection claim', async () => {
    const client = await platform.useCore()
    const first = { state: 'ready', elevated: false, generation: 1, revision: 2 } as const
    vi.spyOn(client, 'status').mockResolvedValueOnce(first)
    const statuses = vi.spyOn(client, 'onStatus')
    const core = useCoreStore()
    await core.start()
    const epoch = core.generation
    const reads = vi.spyOn(client, 'call')
    core.connection = { ...core.connection, state: ConnectionRunning, tun: true }
    core.killSwitch = { ...core.killSwitch, on: true, full: true }
    statuses.mock.calls[0]![0]({ ...first, generation: 2, revision: 4 })
    expect(core.generation).toBeGreaterThan(epoch)
    expect(core.running).toBe(false)
    expect(core.killSwitch).toMatchObject({ on: false, full: false })
    expect(reads).toHaveBeenCalledWith(MethodConnectionState)
    expect(reads).toHaveBeenCalledWith(MethodKillSwitchState)
    await settle()
    expect(core.ready).toBe(true)
  })

  function delaySessionSnapshot(core: ReturnType<typeof useCoreStore>) {
    const client = core.core()
    const call = client.call.bind(client)
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    const reads = vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      const value = await call(method, ...params)
      if (method === MethodConnectionState || method === MethodKillSwitchState) await gate
      return value
    })
    const loading = core.load()
    expect(reads).toHaveBeenCalledWith(MethodConnectionState)
    expect(reads).toHaveBeenCalledWith(MethodKillSwitchState)
    return { loading, release, reads, call }
  }

  it('keeps connection and kill switch events that arrived during a snapshot', async () => {
    const client = await platform.useCore()
    const events = vi.spyOn(client, 'on')
    const core = useCoreStore()
    await core.start()
    const change = events.mock.calls.find(([event]) => event === EventConnectionChanged)![1] as (value: ConnectionState) => void
    const guard = events.mock.calls.find(([event]) => event === EventKillSwitchChanged)![1] as (value: KillSwitchState) => void
    const { loading, release } = delaySessionSnapshot(core)
    const running = { ...core.connection, state: ConnectionRunning, requestId: 2, since: 10, tun: true }
    const protectedState = { ...core.killSwitch, on: true, tunnel: true }
    change({ ...running })
    guard({ ...protectedState })
    release()
    await loading
    expect(core.connection).toEqual(running)
    expect(core.killSwitch).toEqual(protectedState)
  })

  it('keeps the replacement core snapshot after late connection and kill switch replies', async () => {
    const core = useCoreStore()
    await core.start()
    const { loading, release, reads, call } = delaySessionSnapshot(core)
    const running = { ...core.connection, state: ConnectionRunning, requestId: 1, since: 20, tun: true }
    const protectedState = { ...core.killSwitch, on: true, tunnel: true, compatible: true }
    reads.mockImplementation(async (method, ...params) => {
      if (method === MethodConnectionState) return { ...running }
      if (method === MethodKillSwitchState) return { ...protectedState }
      return call(method, ...params)
    })
    await core.restartCore(false)
    expect(core.connection).toEqual(running)
    expect(core.killSwitch).toEqual(protectedState)
    release()
    await loading
    expect(core.connection).toEqual(running)
    expect(core.killSwitch).toEqual(protectedState)
  })

  it('keeps a pending network snapshot when the same session requests a restart', async () => {
    const client = await platform.useCore()
    const events = vi.spyOn(client, 'on')
    const call = client.call.bind(client)
    const core = useCoreStore()
    const running = { ...core.connection, state: ConnectionRunning, since: 2 }
    let release!: (network: NetworkState) => void
    const pending = new Promise<NetworkState>((resolve) => (release = resolve))
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodConnectionState) return running
      if (method === MethodNetworkState) return pending
      return call(method, ...params)
    })
    const starting = core.start()
    await vi.waitFor(() => expect(core.homeReady).toBe(true))
    const change = events.mock.calls.find(([event]) => event === EventConnectionChanged)![1] as (value: ConnectionState) => void
    change({ ...running, restartRequired: true })
    release({ ...core.network, checkedAt: 3, proxy: { ...core.network.proxy, ip: '198.51.100.1' } })
    await starting
    expect(core.connection.restartRequired).toBe(true)
    expect(core.network.proxy.ip).toBe('198.51.100.1')

    change({ ...running, since: 4 })
    expect(core.network.proxy.ip).toBe('')
  })

  it('discards stale exit measurements and ends unfinished work when the core goes down', async () => {
    const client = await platform.useCore()
    const events = vi.spyOn(client, 'on')
    const statuses = vi.spyOn(client, 'onStatus')
    const core = useCoreStore()
    await core.start()
    const change = events.mock.calls.find(([event]) => event === EventConnectionChanged)![1] as (value: ConnectionState) => void
    const network = events.mock.calls.find(([event]) => event === EventNetworkChanged)![1] as (value: NetworkState) => void
    const traffic = events.mock.calls.find(([event]) => event === EventConnectionTraffic)![1] as (value: Traffic) => void
    const previous = {
      ...core.network, checkedAt: 1, checking: true,
      direct: { ...core.network.direct, ip: '192.0.2.1' },
      proxy: { ...core.network.proxy, ip: '198.51.100.1' },
    }
    change({ ...core.connection, state: ConnectionRunning, since: 2 })
    network(previous)
    expect(core.network.proxy.ip).toBe('')
    network({ ...previous, checkedAt: 3 })
    expect(core.network.proxy.ip).toBe('198.51.100.1')
    const sample = { upload: 1, download: 2, totalUpload: 3, totalDownload: 4 }
    traffic(sample)
    expect(core.speedHistory).toHaveLength(1)
    statuses.mock.calls[0]![0]({ state: 'down', elevated: false })
    traffic(sample)
    expect(core.connection.state).toBe(ConnectionIdle)
    expect(core.traffic).toBeNull()
    expect(core.speedHistory).toEqual([])
    expect(core.network).toMatchObject({ checking: false, proxy: { ip: '' }, direct: { ip: '192.0.2.1' } })
  })

  it('clears failures when offline and ends the warning after a reliable test', async () => {
    const core = useCoreStore()
    await core.start()
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()
    const network = { onLine: true }
    vi.stubGlobal('navigator', network)
    await core.testServers()
    await settle()
    expect(core.servers.some((s) => s.latency === -1)).toBe(true)
    network.onLine = false
    await core.testServers()
    await settle()
    expect(core.testing).toBe(false)
    expect(core.testIssue?.reason).toBe(ReasonTestNetworkChanged)
    expect(core.servers.every((s) => s.latency === 0)).toBe(true)
    network.onLine = true
    await core.testServers()
    await settle()
    expect(core.testIssue).toBeNull()
    expect(core.servers.some((s) => s.latency > 0)).toBe(true)
  })

  it.each([false, true])('retries an initial read without duplicating listeners, ready event = %s', async (event) => {
    const client = await platform.useCore()
    const listen = vi.spyOn(client, 'onStatus')
    if (event) {
      vi.spyOn(client, 'status').mockImplementationOnce(async () => {
        listen.mock.calls[0]![0]({ state: 'ready', elevated: false })
        return { state: 'starting', elevated: false }
      })
    }
    const call = client.call.bind(client)
    let attempts = 0
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodOTPList && ++attempts < 3) throw new Error('transient failure')
      return call(method, ...params)
    })
    const core = useCoreStore()
    await core.start().catch(() => undefined)
    expect(core.ready).toBe(true)
    expect(core.loadFailed).toBe(true)
    expect(core.loaded).toBe(false)
    await expect(core.start()).rejects.toThrow('transient failure')
    await Promise.all([core.start(), core.start()])
    expect(core.loaded).toBe(true)
    expect(core.loadFailed).toBe(false)
    expect(attempts).toBe(3)
    expect(listen).toHaveBeenCalledOnce()
  })

  it('waits for a full snapshot after unlocking a profile at startup', async () => {
    const client = await platform.useCore()
    const statuses = vi.spyOn(client, 'onStatus')
    vi.spyOn(client, 'status').mockResolvedValueOnce({ state: 'down', elevated: false, reason: 'profile_locked' })
    const call = client.call.bind(client)
    const reads = vi.spyOn(client, 'call')
    const core = useCoreStore()
    await core.start()
    const status = statuses.mock.calls[0]![0]
    expect(core.profileBlocked).toBe(true)
    status({ state: 'starting', elevated: false })
    expect(core.profileBlocked).toBe(true)
    expect(reads).not.toHaveBeenCalled()

    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    reads.mockImplementation(async (method, ...params) => {
      if (method === MethodUpdatesState) await gate
      return call(method, ...params)
    })
    status({ state: 'ready', elevated: false })
    await vi.waitFor(() => expect(core.homeReady).toBe(true))
    expect(core.profileBlocked).toBe(true)
    expect(core.loaded).toBe(false)
    release()
    await vi.waitFor(() => expect(core.loaded).toBe(true))
    expect(core.profileBlocked).toBe(false)
  })

  it('hides the previous profile when a replacement core reports a changed file', async () => {
    const client = await platform.useCore()
    const statuses = vi.spyOn(client, 'onStatus')
    const core = useCoreStore()
    await core.start()
    expect(core.homeReady).toBe(true)
    const status = statuses.mock.calls[0]![0]
    vi.spyOn(client, 'profileAccess').mockImplementation(async () => {
      status({ state: 'starting', elevated: false })
      status({ state: 'down', elevated: false, reason: 'profile_changed', error: 'profile changed' })
    })
    await expect(core.changeProtection({ mode: 'password', password: 'new test password' }, false)).rejects.toThrow('profile changed')
    expect(core).toMatchObject({ profileBlocked: true, loaded: false, homeReady: false, info: null, settings: null })
    status({ state: 'starting', elevated: false })
    expect(core.profileBlocked).toBe(true)
    status({ state: 'ready', elevated: false })
    await vi.waitFor(() => expect(core.profileBlocked).toBe(false))
    expect(core.homeReady).toBe(true)
    expect(core.info).not.toBeNull()
    expect(core.settings).not.toBeNull()
  })

  it('drops the previous catalog, OTP and measurements at a profile prompt even if server IDs match', async () => {
    const client = await platform.useCore()
    const statuses = vi.spyOn(client, 'onStatus')
    const core = useCoreStore()
    await core.start()
    await client.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: 'Previous group' })
    await core.load()
    const id = core.servers[0]!.id
    const status = statuses.mock.calls[0]![0]
    core.servers[0]!.latency = 321
    core.otp = [{ id: 'old', name: 'Old code', account: '', kind: 'totp', digits: 6, period: 30, code: '123456', until: 1 }]
    core.endpoints = [{ id: 'old', name: 'Old endpoint', type: 'wireguard', on: false, rules: 0, need: [] }]
    core.network = { ...core.network, checkedAt: 1, direct: { ...core.network.direct, ip: '192.0.2.1' } }
    core.testIssue = { reason: ReasonTestNetworkChanged }
    core.testTotal = 1
    core.testCompleted = 1
    expect(core.groups.length).toBeGreaterThan(0)
    expect(core.presets.length).toBeGreaterThan(0)

    const call = client.call.bind(client)
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      const result = await call(method, ...params)
      if (method === MethodServersList) await gate
      return result
    })
    const reading = core.load()
    status({ state: 'starting', elevated: false })
    status({ state: 'down', elevated: false, reason: 'profile_locked' })
    release()
    await reading
    expect(core.profileBlocked).toBe(true)
    expect(core.groups).toEqual([])
    expect(core.servers).toEqual([])
    expect(core.byId.size).toBe(0)
    expect(core.byGroup.size).toBe(0)
    expect(core.presets).toEqual([])
    expect(core.otp).toEqual([])
    expect(core.endpoints).toEqual([])
    expect(core.network.direct.ip).toBe('')
    expect(core.testIssue).toBeNull()
    expect([core.testTotal, core.testCompleted]).toEqual([0, 0])

    status({ state: 'ready', elevated: false })
    await vi.waitFor(() => expect(core.loaded).toBe(true))
    expect(core.byId.get(id)?.latency).toBe(0)
    expect(core.network.direct.ip).toBe('')
  })

  it('makes the home screen available while background status is pending', async () => {
    const client = await platform.useCore()
    const call = client.call.bind(client)
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodUpdatesState) await gate
      return call(method, ...params)
    })
    const core = useCoreStore()
    const starting = core.start()
    await vi.waitFor(() => expect(core.homeReady).toBe(true))
    expect(core.loaded).toBe(false)
    release()
    await starting
    expect(core.loaded).toBe(true)
  })

  it('ignores late settings from a failed snapshot while retrying it', async () => {
    const client = await platform.useCore()
    const call = client.call.bind(client)
    const settings = await client.call(MethodSettingsGet)
    let releaseFirst!: () => void
    let releaseRetry!: () => void
    const first = new Promise<void>((resolve) => (releaseFirst = resolve))
    const retry = new Promise<void>((resolve) => (releaseRetry = resolve))
    let reads = 0
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodSettingsGet) {
        const old = ++reads === 1
        await (old ? first : retry)
        return { ...settings, debugLog: old }
      }
      if (method === MethodOTPList && reads === 1) throw new Error('incomplete snapshot')
      return call(method, ...params)
    })
    const core = useCoreStore()
    await expect(core.start()).rejects.toThrow('incomplete snapshot')
    const loading = core.start()
    await vi.waitFor(() => expect(reads).toBe(2))
    releaseFirst()
    await settle()
    releaseRetry()
    await loading
    expect(core.settings?.debugLog).toBe(false)
  })

  it('batches latency results by id, keeps the list stable and preserves measurements across a pending read', async () => {
    const client = await platform.useCore()
    const events = vi.spyOn(client, 'on')
    const core = useCoreStore()
    await core.start()
    await client.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()
    const report = events.mock.calls.find(([event]) => event === EventServersTested)![1] as (value: ServersTested) => void
    const rows = core.servers
    const [a, b] = rows
    if (!a || !b) throw new Error('need two servers')
    const call = client.call.bind(client)
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodServersTest) return null
      const value = await call(method, ...params)
      if (method === MethodServersList) await gate
      return value
    })
    await core.testServers('', [a.id, b.id])
    const loading = core.load()
    report({ results: [{ serverId: a.id, latency: 23 }], done: false })
    report({ results: [{ serverId: a.id, latency: 27 }], done: false })
    expect(core.testCompleted).toBe(0)
    await vi.waitFor(() => expect(core.testCompleted).toBe(1))
    expect(core.testTotal).toBe(2)
    expect(core.servers).toBe(rows)
    expect(a.latency).toBe(27)
    report({ results: [{ serverId: b.id, latency: 38 }], done: true })
    expect(b.latency).toBe(38)
    expect(core.testing).toBe(false)
    release()
    await loading
    expect(core.servers.slice(0, 2).map((s) => s.latency)).toEqual([27, 38])
  })

  it('keeps both settings after overlapping writes', async () => {
    const core = useCoreStore()
    await core.start()
    const debugLog = !core.settings!.debugLog
    const showChanges = !core.settings!.showChanges
    await Promise.all([core.updateSettings({ debugLog }), core.updateSettings({ showChanges })])
    expect(await core.core().call(MethodSettingsGet)).toMatchObject({ debugLog, showChanges })
    expect(core.settings).toMatchObject({ debugLog, showChanges })
  })

  it('keeps a settings event that arrives during other initial reads', async () => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    const call = client.call.bind(client)
    let finishOTP!: () => void
    const gate = new Promise<void>((resolve) => (finishOTP = resolve))
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodOTPList) await gate
      return call(method, ...params)
    })
    const loading = core.load()
    const closeToTray = !core.settings!.closeToTray
    await core.updateSettings({ closeToTray })
    finishOTP()
    await loading
    expect(core.settings?.closeToTray).toBe(closeToTray)
  })

  it.each([false, true])('accepts a fully loaded replacement before the restart command returns (%s)', async (elevated) => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    const method = elevated ? 'elevate' : 'restart'
    const original = client[method].bind(client)
    vi.spyOn(client, method).mockImplementation(async () => {
      await original()
      await vi.waitFor(() => expect(core.status).toMatchObject({ state: 'ready', elevated }))
    })
    await core.restartCore(elevated)
  })

  it.each([false, true])('rejects a failed replacement snapshot even after a retry, delayed reply = %s', async (delayed) => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    const restart = client.restart.bind(client)
    let reply!: () => void
    const gate = new Promise<void>((resolve) => (reply = resolve))
    if (delayed) vi.spyOn(client, 'restart').mockImplementation(async () => {
      await restart()
      await gate
    })
    vi.spyOn(client, 'call').mockRejectedValueOnce(new Error('interrupted snapshot'))
    const result = core.restartCore(false).catch((error: unknown) => error)
    await vi.waitFor(() => expect(core.loadFailed).toBe(true))
    await core.start()
    expect(core.loadFailed).toBe(false)
    reply()
    expect(await result).toBeInstanceOf(CoreSnapshotError)
    await core.restartCore(false)
    expect(core.ready).toBe(true)
  })

  it('stops waiting for a replacement when the store is disposed', async () => {
    const core = useCoreStore()
    await core.start()
    vi.spyOn(core.core(), 'restart').mockResolvedValue()
    vi.useFakeTimers()
    try {
      const result = core.restartCore(false).then(() => 'continued', () => 'cancelled')
      await vi.advanceTimersByTimeAsync(0)
      core.$dispose()
      await vi.advanceTimersByTimeAsync(0)
      expect(vi.getTimerCount()).toBe(0)
      expect(await result).toBe('cancelled')
    } finally {
      vi.useRealTimers()
    }
  })

  it('accepts a restarted child that inherited administrator rights from the window', async () => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    vi.spyOn(client, 'restart').mockImplementation(() => client.elevate())
    await core.restartCore(false)
    expect(core.status.elevated).toBe(true)
    expect(core.info?.elevated).toBe(true)
  })

  it('ends a restart that requires user intervention without waiting for a later retry', async () => {
    const client = await platform.useCore()
    const statuses = vi.spyOn(client, 'onStatus')
    const core = useCoreStore()
    await core.start()
    vi.spyOn(client, 'restart').mockImplementation(async () => {
      statuses.mock.calls[0]![0]({ state: 'down', elevated: false, reason: platform.StatusKeyUnavailable, error: 'key unavailable' })
    })
    await expect(core.restartCore(false)).rejects.toThrow('key unavailable')
  })

  it.each(['profile_locked', platform.StatusKeyUnavailable, platform.StatusDataDamaged] as const)(
    'does not resume a restart when %s and a successful retry precede its reply',
    async (reason) => {
      const client = await platform.useCore()
      const statuses = vi.spyOn(client, 'onStatus')
      const core = useCoreStore()
      await core.start()
      const status = statuses.mock.calls[0]![0]
      vi.spyOn(client, 'restart').mockImplementation(async () => {
        status({ state: 'down', elevated: false, reason })
        expect(core).toMatchObject({ profileBlocked: true, settings: null, loaded: false, homeReady: false })
        status({ state: 'starting', elevated: false })
        status({ state: 'ready', elevated: false })
        await core.load()
      })
      await expect(core.restartCore(false)).rejects.toThrow('the profile changed during the restart')
      expect(core.ready).toBe(true)
      expect(core.profileBlocked).toBe(false)
    },
  )

  it('rejects a fallback core that lost the requested rights', async () => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    vi.spyOn(client, 'elevate').mockImplementation(() => client.restart())
    await expect(core.restartCore(true)).rejects.toThrow('administrator rights')
  })

  it('stops waiting when a replacement never becomes ready', async () => {
    const core = useCoreStore()
    await core.start()
    vi.spyOn(core.core(), 'restart').mockResolvedValue()
    vi.useFakeTimers()
    try {
      const result = expect(core.restartCore(false)).rejects.toThrow('the core did not become ready')
      await vi.advanceTimersByTimeAsync(120_000)
      await result
    } finally {
      vi.useRealTimers()
    }
  })
})
