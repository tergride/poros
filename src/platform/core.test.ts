import { describe, expect, it, vi } from 'vitest'

import { isCoreError } from './core'
import { createStubCore } from './stubCore'
import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  CoreSingBox,
  CoreXray,
  EventConnectionChanged,
  EventKillSwitchChanged,
  EventSettingsChanged,
  MethodAppDebugInfo,
  EventNetworkChanged,
  EventServersChanged,
  EventServersSpeedTested,
  EventGroupsChanged,
  EventServersTested,
  EventUpdatesChanged,
  GroupManual,
  KillSwitchConnected,
  LinkPreset,
  LinkServer,
  LinkSubscription,
  MethodBackupCreate,
  MethodBackupInspect,
  MethodConnectionsClose,
  ReasonInvalidBackup,
  MethodBackupSensitiveParts,
  MethodConnectionStart,
  MethodConnectionState,
  MethodConnectionStop,
  MethodDNSCheck,
  MethodEndpointsExport,
  MethodEndpointsGet,
  MethodEndpointsImport,
  MethodEndpointsList,
  MethodEndpointsSave,
  MethodGroupsAdd,
  MethodGroupsConfigure,
  MethodGroupsList,
  MethodGroupsRemove,
  MethodKillSwitchState,
  MethodLinksParse,
  MethodNetworkCheck,
  MethodPresetsCheck,
  MethodPresetsExport,
  MethodPresetsGet,
  MethodPresetsImport,
  MethodPresetsRead,
  MethodPresetsReplace,
  MethodPresetsList,
  MethodPresetsReadLists,
  MethodPresetsRemove,
  MethodPresetsSave,
  MethodPresetsWriteLists,
  MethodServersAdd,
  MethodServersClone,
  MethodServersDeepLinks,
  MethodServersExport,
  MethodServersLinks,
  MethodServersCheck,
  MethodServersGet,
  MethodServersList,
  MethodServersMove,
  MethodServersRemove,
  MethodServersSave,
  MethodServersClean,
  MethodServersSpeedTest,
  MethodServersTest,
  MethodSettingsGet,
  MethodSettingsReveal,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  MethodSubscriptionsReveal,
  MethodUpdatesCheck,
  MethodUpdatesState,
  MethodWARPRegister,
  ReasonAdvancedOnly,
  ReasonBackupChanged,
  ReasonCheckOff,
  ReasonDuplicate,
  ReasonEndpointNameTaken,
  ReasonInvalidEntry,
  ReasonInvalidLink,
  ReasonInvalidValue,
  ReasonNeedsElevation,
  ReasonNoPrefix,
  ReasonInvalidURL,
  ReasonNoServer,
  ReasonNoServers,
  ReasonNotFound,
  ReasonNotManual,
  ReasonPresetNameTaken,
  ReasonSignInMissing,
  ReasonSingleServer,
  ReasonSubscriptionURL,
  UpdateChecking,
  UpdateReady,
} from './core-types'
import type { PresetCopy, PresetRule } from './core-types'
import type { Profile } from './profile-types'

const rule = (kind: string, value: string, action: string): PresetRule => ({ name: '', conditions: [{ kind, values: [value] }], invert: false, off: false, action })
const emptyCopy: PresetCopy = { id: '', builtin: false, basedOn: '', name: '', advanced: false, rules: [], dns: '', directDns: '', default: '', inherited: [] }

async function reasonOf(promise: Promise<unknown>): Promise<string | undefined> {
  try {
    await promise
  } catch (error) {
    return isCoreError(error) ? error.data?.reason : undefined
  }
  return undefined
}

describe('the stub core', () => {
  it('keeps closed connections local to each client', async () => {
    const first = createStubCore()
    const second = createStubCore()
    await first.call(MethodConnectionsClose, { id: 'c1' })
    await expect(second.call(MethodConnectionsClose, { id: 'c1' })).resolves.toBeNull()
  })

  it('rejects a missing backup manifest without exposing a script error', async () => {
    await expect(createStubCore().call(MethodBackupInspect, { text: 'null' })).rejects.toMatchObject({ data: { reason: ReasonInvalidBackup } })
  })

  it('starts with TUN and System off, as the engine does', async () => {
    const settings = await createStubCore().call(MethodSettingsGet)
    expect(settings.tun).toBe(false)
    expect(settings.systemProxy).toBe(false)
  })

  it('keeps subscriptions and their servers by the rules of the engine and announces each change', async () => {
    const core = createStubCore()
    const changes = vi.fn()
    const serverChanges = vi.fn()
    core.on(EventGroupsChanged, changes)
    core.on(EventServersChanged, serverChanges)

    expect(await reasonOf(core.call(MethodSubscriptionsAdd, { url: 'sub.example.com/u/1', name: '' }))).toBe(ReasonInvalidURL)
    expect(await reasonOf(core.call(MethodSubscriptionsAdd, { url: 'vless://id@example.com:443', name: '' }))).toBe(ReasonSingleServer)
    const { group: sub, added } = await core.call(MethodSubscriptionsAdd, { url: ' https://sub.example.com/u/1 ', name: '' })
    expect(sub.name).toBe('sub.example.com')
    expect(sub.host).toBe('sub.example.com')
    expect(sub).not.toHaveProperty('url')
    expect(JSON.stringify(changes.mock.calls)).not.toContain('/u/1')
    expect(await core.call(MethodSubscriptionsReveal, { id: sub.id })).toEqual({ url: 'https://sub.example.com/u/1' })
    expect(await reasonOf(core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' }))).toBe(ReasonDuplicate)
    expect(await core.call(MethodGroupsList)).toEqual([sub])
    const servers = await core.call(MethodServersList, { groupId: sub.id })
    expect(servers).toHaveLength(added)
    expect(sub.servers).toBe(added)

    expect(await reasonOf(core.call(MethodGroupsRemove, { id: 'nope' }))).toBe(ReasonNotFound)
    // The chosen server goes with its subscription, and a server that is not there cannot be chosen.
    expect(await reasonOf(core.call(MethodSettingsSet, { server: 'nope' }))).toBe(ReasonNotFound)
    await core.call(MethodSettingsSet, { server: servers[0]!.id })
    await core.call(MethodGroupsRemove, { id: sub.id })
    expect((await core.call(MethodSettingsGet)).server).toBe('')
    expect(changes).toHaveBeenCalledTimes(2)
    expect(changes).toHaveBeenLastCalledWith([])
    expect(serverChanges).toHaveBeenLastCalledWith({ groupId: sub.id })
    expect(await core.call(MethodServersList, { groupId: '' })).toEqual([])
  })

  it('keeps groups of the user and their servers by the rules of the engine', async () => {
    const core = createStubCore()
    const vless = (host: string, name: string) => `vless://b831381d-6324-4d53-ad4f-8cda48b30811@${host}:443?security=tls#${encodeURIComponent(name)}`
    const mine = await core.call(MethodGroupsAdd, { name: ' Mine ' })
    expect(mine).toEqual(expect.objectContaining({ kind: GroupManual, name: 'Mine', servers: 0 }))
    const { group: sub } = await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    expect((await core.call(MethodGroupsList)).map((g) => g.id)).toEqual([sub.id, mine.id])

    expect(await reasonOf(core.call(MethodServersAdd, { groupId: mine.id, newGroup: '', text: 'https://sub.example.com/u/2' }))).toBe(ReasonSubscriptionURL)
    expect(await reasonOf(core.call(MethodServersAdd, { groupId: mine.id, newGroup: '', text: 'a note' }))).toBe(ReasonNoServers)
    expect(await reasonOf(core.call(MethodServersAdd, { groupId: sub.id, newGroup: '', text: vless('de.example.com', 'DE') }))).toBe(ReasonNotManual)
    const added = await core.call(MethodServersAdd, { groupId: mine.id, newGroup: '', text: `${vless('fi.example.com', '🇫🇮 Finland')}
vless://broken
${vless('se.example.com', 'Sweden')}` })
    expect(added.ids).toHaveLength(2)
    expect(added.group.servers).toBe(2)
    expect(added.skips).toEqual([expect.objectContaining({ count: 1 })])
    const listed = await core.call(MethodServersList, { groupId: mine.id })
    expect(listed.map((s) => [s.name, s.country])).toEqual([['🇫🇮 Finland', 'FI'], ['Sweden', '']])

    const { profile } = await core.call(MethodServersGet, { id: added.ids[0]! })
    expect(profile.server).toBe('fi.example.com')
    expect((await core.call(MethodServersSave, { id: added.ids[0]!, groupId: '', profile: { ...profile, name: 'Finland 2' } })).name).toBe('Finland 2')
    expect(await reasonOf(core.call(MethodServersSave, { id: '', groupId: mine.id, profile: { ...profile, server: '' } }))).toBe(ReasonInvalidValue)

    const { ids: [copy] } = await core.call(MethodServersClone, { ids: [added.ids[0]!] })
    expect((await core.call(MethodServersList, { groupId: mine.id })).map((s) => s.id)).toEqual([added.ids[0], copy, added.ids[1]])
    const other = await core.call(MethodGroupsAdd, { name: 'Other' })
    const [fromSub] = await core.call(MethodServersList, { groupId: sub.id })
    const moved = await core.call(MethodServersMove, { ids: [added.ids[1]!, fromSub!.id], groupId: other.id })
    expect(moved.ids[0]).toBe(added.ids[1])
    expect(moved.ids[1]).not.toBe(fromSub!.id)
    expect(await core.call(MethodServersList, { groupId: sub.id })).toHaveLength(3)

    // A removed choice stays in its group.
    await core.call(MethodSettingsSet, { server: added.ids[0]! })
    await core.call(MethodServersRemove, { ids: [added.ids[0]!] })
    expect((await core.call(MethodSettingsGet)).server).toBe(copy)
  })

  it('tests and cleans servers by the rules of the engine', async () => {
    const core = createStubCore()
    const { group } = await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    const [first] = await core.call(MethodServersList, { groupId: group.id })
    const speed = new Promise((resolve) => core.on(EventServersSpeedTested, resolve))
    await core.call(MethodServersSpeedTest, { groupId: '', ids: [first!.id] })
    expect(await speed).toMatchObject({ results: [{ serverId: first!.id }], done: true })
    const tested = new Promise((resolve) => core.on(EventServersTested, (e) => e.done && resolve(e)))
    await core.call(MethodServersTest, { groupId: group.id })
    await tested
    const { ids } = await core.call(MethodServersClean, { groupId: group.id, unavailable: true, duplicates: false, insecure: false })
    expect(ids).toHaveLength(1)
    expect(await core.call(MethodServersList, { groupId: group.id })).toHaveLength(2)
  })

  it('configures a group by the rules of the engine', async () => {
    const core = createStubCore()
    const { group } = await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    const settings = { ...group.settings, serverAddress: '104.16.1.1', test: true, sortByLatency: true }
    const configured = await core.call(MethodGroupsConfigure, { id: group.id, url: '', settings })
    expect(configured.settings).toEqual(settings)
    expect(configured.host).toBe(group.host)
    expect(configured).not.toHaveProperty('url')
    expect(await core.call(MethodSubscriptionsReveal, { id: group.id })).toEqual({ url: 'https://sub.example.com/u/1' })
    const unsorted = { ...settings, test: false }
    expect(await reasonOf(core.call(MethodGroupsConfigure, { id: group.id, url: '', settings: unsorted }))).toBe(ReasonInvalidValue)
  })

  it('reads a poros://add/ link without adding the server', async () => {
    const core = createStubCore()
    const json = JSON.stringify({ type: 'trojan', name: '🇩🇪 Home', server: 'de.example.com', server_port: 443, trojan: { password: 'p' } })
    const link = 'poros://add/' + btoa(String.fromCharCode(...new TextEncoder().encode(json))).replaceAll('+', '-').replaceAll('/', '_')
    const info = await core.call(MethodLinksParse, { link })
    expect(info.kind).toBe(LinkServer)
    expect(info.server).toEqual(expect.objectContaining({ name: '🇩🇪 Home', protocol: 'trojan', host: 'de.example.com', country: 'DE' }))
    expect(await core.call(MethodGroupsList)).toEqual([])
    expect(await reasonOf(core.call(MethodLinksParse, { link: 'poros://add/%%%' }))).toBe(ReasonInvalidLink)

    const outbound = JSON.stringify({ type: 'trojan', tag: 'Throne', server: 'th.example.com', server_port: 8443, password: 'p' })
    const throne = 'throne://add/' + btoa(outbound).replaceAll('+', '-').replaceAll('/', '_')
    expect((await core.call(MethodLinksParse, { link: throne })).server).toEqual(
      expect.objectContaining({ name: 'Throne', protocol: 'trojan', host: 'th.example.com', port: 8443 }),
    )
  })

  it('keeps certificate names separate from SNI when sharing a VLESS profile', async () => {
    const core = createStubCore()
    const text = 'vless://id@edge.example:443?security=tls&sni=front.example&vcn=a.example%2Cb.example'
    const added = await core.call(MethodServersAdd, { groupId: '', newGroup: 'Mine', text })
    const id = added.ids[0]!
    const { profile } = await core.call(MethodServersGet, { id })
    expect(profile.vless?.tls?.verify_peer_cert_by_name).toEqual(['a.example', 'b.example'])
    expect((await core.call(MethodServersCheck, { id, groupId: added.group.id, profile })).core).toBe(CoreXray)
    expect((await core.call(MethodServersLinks, { ids: [id] })).links).toEqual([text])
  })

  it('gives servers back as links and as an outbound', async () => {
    const core = createStubCore()
    const added = await core.call(MethodServersAdd, { groupId: '', newGroup: 'Mine', text: 'trojan://p@tr.example.com:443#Home' })
    const id = added.ids[0]!
    const { links } = await core.call(MethodServersLinks, { ids: [id] })
    const { links: deep } = await core.call(MethodServersDeepLinks, { ids: [id] })
    expect(deep[0]).toMatch(/^poros:\/\/add\//)
    for (const link of [links[0]!, deep[0]!]) {
      const again = await core.call(MethodServersAdd, { groupId: added.group.id, newGroup: '', text: link })
      const { server } = await core.call(MethodServersGet, { id: again.ids[0]! })
      expect(server).toEqual(expect.objectContaining({ name: 'Home', host: 'tr.example.com', port: 443 }))
    }
    const exported = await core.call(MethodServersExport, { id })
    expect(exported.core).toBe(CoreSingBox)
    expect(JSON.parse(exported.json)).toEqual(expect.objectContaining({ type: 'trojan', server: 'tr.example.com' }))
    expect(await reasonOf(core.call(MethodServersLinks, { ids: ['missing'] }))).toBe(ReasonNotFound)
  })

  it('stops delivering events to a handler once it unsubscribes', async () => {
    const core = createStubCore()
    const handler = vi.fn()
    const off = core.on('settings.changed', handler)
    await core.call(MethodSettingsSet, { tun: true })
    off()
    await core.call(MethodSettingsSet, { tun: false })
    expect(handler).toHaveBeenCalledOnce()
  })

  it('only reveals a requested credential and keeps the others across partial updates', async () => {
    const core = createStubCore()
    const changed = vi.fn()
    core.on(EventSettingsChanged, changed)
    const registered = await core.call(MethodWARPRegister, { mode: 'wireguard' })
    expect(registered.warpWireGuard.hasPrivateKey).toBe(true)
    const { value: key } = await core.call(MethodSettingsReveal, { field: 'warpWireGuard' })
    expect(key).not.toBe('')
    const saved = await core.call(MethodSettingsSet, { proxyPassword: 'local-example', warpWireGuard: { reserved: '4, 5, 6' } })
    expect(saved.hasProxyPassword).toBe(true)
    expect(await core.call(MethodSettingsReveal, { field: 'warpWireGuard' })).toEqual({ value: key })
    expect(await core.call(MethodSettingsReveal, { field: 'warpMasque' })).toEqual({ value: '' })
    expect(await core.call(MethodSettingsReveal, { field: 'proxyPassword' })).toEqual({ value: 'local-example' })
    const actual = await core.call(MethodSettingsGet)
    expect(changed).toHaveBeenCalledTimes(2)
    expect(changed).toHaveBeenLastCalledWith(actual)
    const messages = JSON.stringify([registered, saved, actual, changed.mock.calls, await core.call(MethodAppDebugInfo)])
    for (const secret of [key, 'local-example', 'privateKey', 'proxyPassword']) expect(messages).not.toContain(secret)
    const cleared = await core.call(MethodSettingsSet, { proxyPassword: '', warpWireGuard: { privateKey: '' } })
    expect(cleared.hasProxyPassword).toBe(false)
    expect(cleared.warpWireGuard.hasPrivateKey).toBe(false)
  })

  it('checks for an update and downloads it in the background, as the engine does', async () => {
    const core = createStubCore()
    const states = vi.fn()
    core.on(EventUpdatesChanged, states)
    expect(await core.call(MethodUpdatesState)).toEqual(expect.objectContaining({ available: true, current: '0.1.0' }))
    expect((await core.call(MethodUpdatesCheck)).state).toBe(UpdateChecking)
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ state: UpdateReady, version: '0.1.1' }))
  })

  it('rejects a stale plaintext backup preview only for parts that now contain secrets', async () => {
    const core = createStubCore()
    expect(await core.call(MethodBackupSensitiveParts)).toEqual([])
    await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    expect(await core.call(MethodBackupSensitiveParts)).toEqual(['profiles'])
    const create = (parts: string[], password?: string) =>
      core.call(MethodBackupCreate, { parts, requireNoSecrets: true, ...(password ? { password } : {}) })
    expect(await reasonOf(create(['profiles']))).toBe(ReasonBackupChanged)
    await expect(create(['settings'])).resolves.toHaveProperty('text')
    await expect(create(['profiles'], 'test')).resolves.toHaveProperty('text')
    await core.call(MethodSettingsSet, { latencyUrl: 'https://test:pw@example.org/' })
    expect(await core.call(MethodBackupSensitiveParts)).toEqual(['profiles', 'settings'])
    expect(await reasonOf(create(['settings']))).toBe(ReasonBackupChanged)
  })

  it('keeps the kill switch block as the engine does', async () => {
    const core = createStubCore()
    const blocks = vi.fn()
    core.on(EventKillSwitchChanged, blocks)
    const settle = () => new Promise((resolve) => setTimeout(resolve, 0))
    await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    const [server] = await core.call(MethodServersList, { groupId: '' })
    const settings = await core.call(MethodSettingsGet)
    expect(settings.killSwitch).toBe(KillSwitchConnected)
    expect(await reasonOf(core.call(MethodSettingsSet, { killSwitch: 'on' }))).toBe(ReasonInvalidValue)

    // Connected with System: no rights needed, the kill switch guards the connection, and Stop lets it go.
    await core.call(MethodSettingsSet, { server: server!.id, systemProxy: true, killSwitch: KillSwitchConnected })
    await core.call(MethodConnectionStart)
    await settle()
    expect((await core.call(MethodConnectionState)).error).toBe('')
    expect((await core.call(MethodKillSwitchState)).on).toBe(true)
    await core.call(MethodConnectionStop)
    await settle()
    expect(await core.call(MethodKillSwitchState)).toEqual({ on: false, full: false, compatible: false, error: '', errorText: '' })

    expect(blocks).toHaveBeenLastCalledWith({ on: false, full: false, compatible: false, error: '', errorText: '' })
    expect(await reasonOf(core.call(MethodSettingsSet, { killSwitch: 'always' }))).toBe(ReasonInvalidValue)
  })

  it('answers a start at once and settles it the way the engine does', async () => {
    const core = createStubCore()
    const states = vi.fn()
    core.on(EventConnectionChanged, states)
    const settle = () => new Promise((resolve) => setTimeout(resolve, 0))

    expect((await core.call(MethodConnectionStart)).state).toBe(ConnectionStarting)
    await settle()
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ state: ConnectionIdle, error: ReasonNoServer }))

    await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    const [server] = await core.call(MethodServersList, { groupId: '' })
    await core.call(MethodSettingsSet, { server: server!.id, tun: true })
    await core.call(MethodConnectionStart)
    await settle()
    // TUN needs a core with administrator rights.
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ state: ConnectionIdle, error: ReasonNeedsElevation }))
    await core.elevate()
    await settle()
    expect(await core.status()).toEqual({ state: 'ready', elevated: true, generation: 2, revision: 3 })
    await core.call(MethodConnectionStart)
    await settle()
    expect(states).toHaveBeenLastCalledWith(
      expect.objectContaining({ state: ConnectionRunning, serverId: server!.id, tun: true, error: '' }),
    )

    await core.call(MethodConnectionStop)
    await settle()
    expect(states).toHaveBeenLastCalledWith(expect.objectContaining({ state: ConnectionIdle, error: '' }))
  })

  it('refuses TUN without replacing the running proxy or consuming a start', async () => {
    const core = createStubCore()
    await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    const [server] = await core.call(MethodServersList, { groupId: '' })
    await core.call(MethodSettingsSet, { server: server!.id, systemProxy: true })
    const start = await core.call(MethodConnectionStart)
    await new Promise((resolve) => setTimeout(resolve, 0))
    try {
      const { preset, tun, systemProxy } = await core.call(MethodSettingsSet, { tun: true, systemProxy: false })
      const proxy = await core.call(MethodConnectionState)
      expect(proxy).toMatchObject({ state: ConnectionRunning, requestId: start.requestId, tun: false, restartRequired: true })
      const states = vi.fn()
      core.on(EventConnectionChanged, states)
      const target = { requestId: start.requestId!, server: server!.id, preset, tun, systemProxy }
      expect(await core.call(MethodConnectionStart, { target: { ...target, tun: false } })).toEqual(proxy)
      expect(await core.call(MethodConnectionStart, { target: { ...target, systemProxy: true } })).toEqual(proxy)
      expect(await reasonOf(core.call(MethodConnectionStart, { target }))).toBe(ReasonNeedsElevation)
      expect(await core.call(MethodConnectionState)).toEqual(proxy)
      expect(states).not.toHaveBeenCalled()
      await core.call(MethodSettingsSet, { tun: false })
      expect((await core.call(MethodConnectionState)).restartRequired).toBeFalsy()
    } finally {
      await core.call(MethodConnectionStop)
    }
  })

  it('only continues the last active start when a selection changes', async () => {
    const core = createStubCore()
    const { server, preset, tun, systemProxy } = await core.call(MethodSettingsGet)
    const resume = (requestId: number) => core.call(MethodConnectionStart, { target: { requestId, server, preset, tun, systemProxy } })
    expect((await resume(0)).state).toBe(ConnectionIdle)
    const start = await core.call(MethodConnectionStart)
    expect(await resume(start.requestId!)).toEqual(start)
    const stop = await core.call(MethodConnectionStop)
    expect(stop.requestId).not.toBe(start.requestId)
    expect(await resume(start.requestId!)).toEqual(stop)
    expect(await resume(stop.requestId!)).toEqual(stop)
  })

  it('checks the addresses only while the user keeps the check on', async () => {
    const core = createStubCore()
    const checks = vi.fn()
    core.on(EventNetworkChanged, checks)
    await core.call(MethodSettingsSet, { checkIp: false })
    expect(await reasonOf(core.call(MethodNetworkCheck))).toBe(ReasonCheckOff)

    await core.call(MethodSettingsSet, { checkIp: true })
    expect((await core.call(MethodNetworkCheck)).checking).toBe(true)
    await new Promise((resolve) => setTimeout(resolve, 0))
    // Without a connection there is neither an address through the VPN nor a leak test.
    expect(checks).toHaveBeenLastCalledWith(
      expect.objectContaining({ checking: false, proxy: expect.objectContaining({ ip: '' }) as unknown, leak: '' }),
    )
  })

  it('measures the servers and remembers the delay', async () => {
    const core = createStubCore()
    const tested = vi.fn()
    core.on(EventServersTested, tested)
    await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.call(MethodServersTest, { groupId: '' })
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(tested).toHaveBeenLastCalledWith(expect.objectContaining({ done: true }))
    const latencies = (await core.call(MethodServersList, { groupId: '' })).map((s) => s.latency)
    expect(latencies).toEqual([42, 48, -1])
  })

  it('keeps preset copies by the rules of the engine', async () => {
    const core = createStubCore()
    const shown = await core.call(MethodPresetsGet, { id: 'all' })
    expect(shown).toMatchObject({ id: 'all', builtin: true, rules: [], inherited: [{ action: 'dns', first: true }, { action: 'direct' }] })
    expect(await reasonOf(core.call(MethodPresetsSave, { ...shown, name: 'Mine' }))).toBe(ReasonInvalidValue)
    const draft = { ...shown, id: '', builtin: false, basedOn: 'all', name: 'Home' }
    const bad = await core.call(MethodPresetsSave, { ...draft, rules: [rule('ip', '10.8.0.0/33', 'direct')] }).catch((error: unknown) => error)
    expect(isCoreError(bad) && bad.data).toMatchObject({ reason: ReasonInvalidEntry, rule: 0, kind: 'ip', line: 1, value: '10.8.0.0/33' })
    expect(await reasonOf(core.call(MethodPresetsSave, { ...draft, rules: [rule('port', '443', 'direct')] }))).toBe(ReasonAdvancedOnly)
    const saved = await core.call(MethodPresetsSave, {
      ...draft,
      rules: [rule('suffix', 'example.org', 'block'), rule('suffix', 'https://Ads.Example.org/x', 'block'), rule('processName', 'steam', 'direct')],
    })
    expect(saved).toMatchObject({ builtin: false, basedOn: 'all', advanced: false, rules: 3 })
    // As in the engine: values as the core reads them, and a narrower rule over a wider one.
    const stored = await core.call(MethodPresetsGet, { id: saved.id })
    expect(stored.rules.map((r) => r.conditions[0]!.values[0])).toEqual(['ads.example.org', 'example.org', 'steam.exe'])

    await core.call(MethodSettingsSet, { preset: saved.id })
    const { link } = await core.call(MethodPresetsExport, { id: saved.id })
    const imported = await core.call(MethodPresetsImport, { link })
    // As in the engine, a name is taken once: the imported copy gets a number, a second save is refused.
    expect(imported).toMatchObject({ name: 'Home 2', rules: 3 })
    expect(await reasonOf(core.call(MethodPresetsSave, { ...draft, name: ' home ' }))).toBe(ReasonPresetNameTaken)
    expect(await reasonOf(core.call(MethodPresetsSave, { ...draft, name: 'All traffic' }))).toBe(ReasonPresetNameTaken)

    // As in the engine: an import reads whose name it has, and replaces that preset in place.
    const read = await core.call(MethodPresetsRead, { link })
    expect(read).toMatchObject({ newName: 'Home 3', same: { id: saved.id } })
    expect(await core.call(MethodPresetsReplace, { id: saved.id, link })).toMatchObject({ id: saved.id, name: 'Home', rules: 3 })
    expect(await reasonOf(core.call(MethodPresetsReplace, { id: imported.id, link }))).toBe(ReasonNotFound)

    // An advanced preset never becomes simple again.
    const advanced = await core.call(MethodPresetsSave, { ...stored, advanced: true })
    expect(advanced.advanced).toBe(true)
    expect(await reasonOf(core.call(MethodPresetsSave, { ...stored, advanced: false }))).toBe(ReasonInvalidValue)
    // As in the engine: what an import refuses does not come in over an advanced preset either.
    const refused = `poros://route/${btoa(JSON.stringify({ kind: 'poros-preset', v: 1, name: 'Home', direct_dns: 'local' })).replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_')}`
    expect(await reasonOf(core.call(MethodPresetsReplace, { id: saved.id, link: refused }))).toBe(ReasonAdvancedOnly)

    await core.call(MethodPresetsRemove, { id: saved.id })
    expect((await core.call(MethodSettingsGet)).preset).toBe('all')
    expect((await core.call(MethodPresetsList)).map((p) => p.id)).toEqual(['all', 'hardened', imported.id])
  })

  it('makes a preset from scratch that has no base and falls back to the standard one', async () => {
    const core = createStubCore()
    const saved = await core.call(MethodPresetsSave, { ...emptyCopy, name: 'Work' })
    expect(saved).toMatchObject({ builtin: false, basedOn: '' })
    await core.call(MethodSettingsSet, { preset: saved.id })
    await core.call(MethodPresetsRemove, { id: saved.id })
    expect((await core.call(MethodSettingsGet)).preset).toBe('all')
  })

  it('checks rules and reads the lists window as the engine does', async () => {
    const core = createStubCore()
    const checked = await core.call(MethodPresetsCheck, {
      advanced: true,
      rules: [rule('suffix', 'example.com', 'proxy'), rule('ip', '10.0.0.0/8', 'direct'), rule('ip', '10.1.2.3', 'block'), rule('port', '8000:9000', 'direct')],
    })
    expect(checked.rules.map((r) => r.conditions[0]!.values[0])).toEqual(['example.com', '10.1.2.3', '10.0.0.0/8', '8000-9000'])
    const repeated = await core.call(MethodPresetsCheck, { advanced: false, rules: [rule('suffix', 'example.com', 'proxy'), rule('suffix', 'Example.com', 'block')] }).catch((error: unknown) => error)
    expect(isCoreError(repeated) && repeated.data).toMatchObject({ reason: ReasonDuplicate, rule: 1, other: 0 })

    const read = await core.call(MethodPresetsReadLists, {
      advanced: false,
      rules: [],
      lists: {
        proxy: 'suffix:video.example.com\r\n# work\n\nsuffix:https://Mail.example.org/inbox\nmedia.example.net\ndomain:exact.example',
        direct: 'ip:192.168.50.0/24\nprocessName:steam\nprocessPath:C:\\Games\\game.exe\nsuffix:*.video.example.com',
        block: 'suffix:*.ads.example\ngeosite:category-ads\nsuffix:*.\nprocessName:STEAM.EXE',
      },
    })
    expect(read.rules.map((r) => `${r.action} ${r.conditions[0]!.kind}:${r.conditions[0]!.values[0]!}`)).toEqual([
      'proxy suffix:video.example.com',
      'proxy suffix:mail.example.org',
      'direct ip:192.168.50.0/24',
      'direct processName:steam.exe',
      'direct processPath:C:\\Games\\game.exe',
      'block suffix:ads.example',
    ])
    expect(read.problems).toEqual([
      { action: 'proxy', line: 5, text: 'media.example.net', reason: ReasonNoPrefix, other: '' },
      { action: 'proxy', line: 6, text: 'domain:exact.example', reason: ReasonAdvancedOnly, other: '' },
      { action: 'direct', line: 4, text: 'suffix:*.video.example.com', reason: ReasonDuplicate, other: 'proxy' },
      { action: 'block', line: 2, text: 'geosite:category-ads', reason: ReasonNoPrefix, other: '' },
      { action: 'block', line: 3, text: 'suffix:*.', reason: ReasonInvalidEntry, other: '' },
      { action: 'block', line: 4, text: 'processName:STEAM.EXE', reason: ReasonDuplicate, other: 'direct' },
    ])
    expect(await reasonOf(core.call(MethodPresetsReadLists, { advanced: false, rules: [], lists: { warp: '' } }))).toBe(ReasonInvalidValue)

    // A rule with a line keeps its place; one of several conditions stays out of the window and in place.
    const games = { ...rule('processName', 'game.exe', 'direct'), name: 'Games' }
    games.conditions.push({ kind: 'network', values: ['udp'] })
    const rules = [rule('suffix', 'example.org', 'block'), games, rule('ip', '10.0.0.0/8', 'direct')]
    const lists = await core.call(MethodPresetsWriteLists, { advanced: true, rules })
    expect(lists.lists).toEqual({ proxy: '', direct: 'ip:10.0.0.0/8', block: 'suffix:example.org', warp: '' })
    const back = await core.call(MethodPresetsReadLists, { advanced: true, rules, lists: { ...lists.lists, proxy: 'suffix:x.example.org' } })
    expect(back.rules.map((r) => r.conditions[0]!.values[0])).toEqual(['x.example.org', 'example.org', 'game.exe', '10.0.0.0/8'])
  })
  it('keeps the endpoints apart from the presets, with their files, as the engine does', async () => {
    const core = createStubCore()
    const profile = { type: 'openvpn', name: 'Office', server: 'vpn.example.com', server_port: 1194, openvpn: { username: 'u', password: 'pw', ca: 'CA' } } as unknown as Profile
    const wiki = rule('suffix', 'wiki.example', 'endpoint')
    const saved = await core.call(MethodEndpointsSave, { id: '', on: true, profile, rules: [wiki], need: [] })
    expect(saved).toMatchObject({ name: 'Office', type: 'openvpn', on: true, rules: 1, need: [] })
    expect(await reasonOf(core.call(MethodEndpointsSave, { id: '', on: false, profile, rules: [], need: [] }))).toBe(ReasonEndpointNameTaken)
    expect(await reasonOf(core.call(MethodEndpointsSave, { id: '', on: false, profile: { ...profile, name: 'Lab' }, rules: [rule('suffix', 'example.org', 'direct')], need: [] }))).toBe(
      ReasonInvalidValue,
    )
    const stray = await core.call(MethodPresetsCheck, { advanced: true, rules: [wiki] }).catch((error: unknown) => error)
    expect(isCoreError(stray) && stray.data).toMatchObject({ reason: ReasonInvalidValue, rule: 0 })

    // A file without the data for signing in names what it left out; the import needs it and stays off.
    const file = await core.call(MethodEndpointsExport, { id: saved.id, signIn: false })
    expect(file.name).toBe('Office.json')
    expect(file.text).not.toContain('"pw"')
    const imported = await core.call(MethodEndpointsImport, { text: file.text })
    expect(imported).toMatchObject({ name: 'Office 2', on: false, need: ['username', 'password'] })
    expect(await reasonOf(core.call(MethodEndpointsSave, { ...(await core.call(MethodEndpointsGet, { id: imported.id })), on: true }))).toBe(ReasonSignInMissing)
    expect((await core.call(MethodEndpointsList)).map((e) => e.name)).toEqual(['Office', 'Office 2'])

    // An endpoint has one list of its own.
    const lists = await core.call(MethodPresetsWriteLists, { advanced: true, endpoint: true, rules: [wiki] })
    expect(lists.lists).toEqual({ endpoint: 'suffix:wiki.example' })
  })

  it('reads an .ovpn of OpenVPN|BY with its keys in files as the engine does', async () => {
    const core = createStubCore()
    const text = 'client\ndev tun\nproto tcp\nremote by.example.com 443\nca CA_crt.pem\ncert client_crt.pem\nkey client_pr.pem\n' +
      'tls-cipher DHE-BIGN-WITH-BELT-DWP-HBELT\ndata-ciphers belt-cfb256\nauth bash512\n'
    const endpoint = await core.call(MethodEndpointsImport, { text })
    expect(endpoint).toMatchObject({ type: 'openvpn-by', on: false, need: ['ca', 'cert', 'key', 'keyPassword'] })
    const entry = await core.call(MethodEndpointsGet, { id: endpoint.id })
    Object.assign(entry.profile.openvpn!, { ca: 'CA', cert: 'CERT', key: '-----BEGIN PRIVATE KEY-----' })
    expect((await core.call(MethodEndpointsSave, entry)).need).toEqual([])

    // As a server it adds nothing yet: the editor takes the files.
    const added = await core.call(MethodServersAdd, { groupId: '', newGroup: 'Mine', text })
    expect(added.ids).toEqual([])
    expect(added.draft).toMatchObject({ type: 'openvpn-by', server: 'by.example.com', openvpn: { tls_cipher: ['DHE-BIGN-WITH-BELT-DWP-HBELT'] } })
  })

  it('keeps WARP in the settings and its rules in an advanced preset, as the engine does', async () => {
    const core = createStubCore()
    const settings = await core.call(MethodSettingsGet)
    expect(settings).toMatchObject({ warp: false, warpMode: 'wireguard', warpHosts: '' })
    expect(await reasonOf(core.call(MethodSettingsSet, { warp: true }))).toBe(ReasonInvalidValue)
    const registered = await core.call(MethodWARPRegister, { mode: 'wireguard' })
    expect(registered.warpWireGuard).toMatchObject({ endpoint: '162.159.192.1:2408', reserved: '12, 85, 201' })
    expect(await core.call(MethodSettingsSet, { warp: true })).toMatchObject({ warp: true })

    const ai = rule('suffix', 'chatgpt.com', 'warp')
    expect(await reasonOf(core.call(MethodPresetsCheck, { advanced: false, rules: [ai] }))).toBe(ReasonAdvancedOnly)
    expect((await core.call(MethodPresetsWriteLists, { advanced: true, rules: [ai] })).lists.warp).toBe('suffix:chatgpt.com')
    expect(await reasonOf(core.call(MethodPresetsReadLists, { advanced: false, rules: [], lists: { warp: '' } }))).toBe(ReasonInvalidValue)
  })

  it('checks the DNS settings and an own dns object as the engine does', async () => {
    const core = createStubCore()
    const settings = await core.call(MethodSettingsGet)
    expect(settings).toMatchObject({ dnsRouting: 'auto', dnsHosts: true, dnsCache: true, dnsCacheSize: 4096, dnsTimeout: 10, fakeIp: false })
    expect(await reasonOf(core.call(MethodSettingsSet, { dnsRemote: 'dns.example' }))).toBe(ReasonInvalidValue)
    expect(await reasonOf(core.call(MethodSettingsSet, { dnsAnswers: 'nas.home' }))).toBe(ReasonInvalidValue)
    expect(await reasonOf(core.call(MethodSettingsSet, { dnsIgnoreTtl: true, dnsOptimistic: true }))).toBe(ReasonInvalidValue)
    const saved = await core.call(MethodSettingsSet, { dnsRemote: 'tls://1.1.1.1', dnsAnswers: 'nas.home 192.168.1.20', dnsRouting: 'proxy' })
    expect(saved).toMatchObject({ dnsRemote: 'tls://1.1.1.1', dnsRouting: 'proxy' })

    const object = (detour: string) => JSON.stringify({ servers: [{ type: 'https', tag: 'remote', server: '1.1.1.1', detour }], final: 'remote' })
    expect(await core.call(MethodDNSCheck, { object: object('proxy') })).toBeNull()
    const wrong = await core.call(MethodDNSCheck, { object: object('proxi') }).catch((error: unknown) => error)
    expect(isCoreError(wrong) && wrong.message).toContain('unknown outbound "proxi"')
    expect(await reasonOf(core.call(MethodDNSCheck, { object: '{"final":"remote"}' }))).toBe(ReasonInvalidValue)
  })

  it('validates FakeIP exceptions and requires IP addresses only for custom DNS', async () => {
    const core = createStubCore()
    const save = (fakeIpExceptions: string, fakeIpCustomDns = false, fakeIpDnsServers = '') =>
      core.call(MethodSettingsSet, { fakeIpExceptions, fakeIpCustomDns, fakeIpDnsServers })
    const list = 'only.example\n*.пример.рф'
    for (const bad of ['a.*.example', 'only.example\nONLY.EXAMPLE.', '192.0.2.1', '*.bad..example']) {
      expect(await reasonOf(save(bad))).toBe(ReasonInvalidValue)
    }
    for (const bad of ['', 'dns.example', '192.0.2.300', '192.0.2.3\n192.0.2.3']) {
      expect(await reasonOf(save(list, true, bad))).toBe(ReasonInvalidValue)
    }
    const servers = '192.0.2.53\n2001:db8::53'
    expect(await save(list, true, servers)).toMatchObject({ fakeIpExceptions: list, fakeIpCustomDns: true, fakeIpDnsServers: servers })
    expect(await save(list, false, servers)).toMatchObject({ fakeIpCustomDns: false, fakeIpDnsServers: servers })
  })

  it('reads poros:// links as the engine does and adds nothing', async () => {
    const core = createStubCore()
    const encode = (text: string) => btoa(text).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
    expect(await core.call(MethodLinksParse, { link: `poros://AddSub/${encode('https://sub.example.com/u/8f3a#My%20VPN')}` })).toEqual({
      kind: LinkSubscription,
      url: 'https://sub.example.com/u/8f3a',
      name: 'My VPN',
    })

    const saved = await core.call(MethodPresetsSave, { ...emptyCopy, basedOn: 'all', name: 'Home', dns: 'tls://1.1.1.1' })
    const { link } = await core.call(MethodPresetsExport, { id: saved.id })
    const info = await core.call(MethodLinksParse, { link })
    expect(info).toMatchObject({ kind: LinkPreset, preset: { name: 'Home', basedOn: 'all', dns: 'tls://1.1.1.1' } })
    expect(await core.call(MethodPresetsList)).toHaveLength(3)

    expect(await reasonOf(core.call(MethodLinksParse, { link: `poros://add/${encode('{}')}` }))).toBe(ReasonInvalidLink)
    expect(await reasonOf(core.call(MethodLinksParse, { link: `throne://add/${encode('{}')}` }))).toBe(ReasonInvalidLink)
    expect(await reasonOf(core.call(MethodLinksParse, { link: `throne://route/${encode('{}')}` }))).toBe(ReasonInvalidLink)
    expect(await reasonOf(core.call(MethodLinksParse, { link: 'https://sub.example.com/u/8f3a' }))).toBe(ReasonInvalidLink)
  })
})
