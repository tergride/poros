import type {
  ConnectionState,
  Group,
  KillSwitchState,
  NetworkState,
  Preset,
  PresetCopy,
  Server,
  SkipReason,
  SubscriptionUpdate,
  UpdateState,
  CleanupItem,
} from './core-types'
import {
  ActionBlock,
  CleanupNetworks,
  CleanupShortcuts,
  CleanupSystemProxy,
  ActionDirect,
  ActionProxy,
  ConnectionIdle,
  ConnectionRunning,
  WARPModeMASQUE,
  WARPModeWireGuard,
  ConnectionStarting,
  ConnectionStopping,
  CoreSingBox,
  EventConnectionChanged,
  EventConnectionTraffic,
  EventKillSwitchChanged,
  EventNetworkChanged,
  EventPresetsChanged,
  EventServersChanged,
  EventGroupsChanged,
  EventSettingsChanged,
  EventUpdatesChanged,
  EventOTPChanged,
  EventEndpointsChanged,
  GroupManual,
  GroupSubscription,
  LeakNone,
  MethodAppDebugInfo,
  MethodAppInfo,
  MethodAppAcknowledgeKillSwitch,
  MethodNetworkHelper,
  MethodCleanupRun,
  MethodCleanupScan,
  MethodEndpointsExport,
  MethodEndpointsGet,
  MethodEndpointsImport,
  MethodEndpointsList,
  MethodEndpointsMove,
  MethodEndpointsRemove,
  MethodEndpointsSave,
  MethodConnectionStart,
  MethodConnectionState,
  MethodConnectionStop,
  MethodGroupsAdd,
  MethodGroupsConfigure,
  MethodGroupsList,
  MethodGroupsRemove,
  MethodGroupsRename,
  MethodKillSwitchState,
  MethodNetworkCheck,
  MethodNetworkState,
  MethodOTPCode,
  MethodOTPGet,
  MethodOTPImport,
  MethodOTPLink,
  MethodOTPList,
  MethodOTPMove,
  MethodOTPParse,
  MethodOTPRemove,
  MethodOTPSave,
  MethodQREncode,
  MethodQRScan,
  MethodQRRead,
  MethodDNSCheck,
  MethodPresetsCheck,
  MethodWARPRegister,
  MethodPresetsExport,
  MethodPresetsGet,
  MethodLinksParse,
  MethodPresetsFile,
  MethodPresetsImport,
  MethodPresetsList,
  MethodPresetsRead,
  MethodPresetsReadLists,
  MethodPresetsRemove,
  MethodPresetsReplace,
  MethodPresetsSave,
  MethodPresetsWriteLists,
  MethodProgramsRunning,
  MethodServersAdd,
  MethodServersCheck,
  MethodServersClone,
  MethodServersDeepLinks,
  MethodServersExport,
  MethodServersForms,
  MethodServersGet,
  MethodServersLinks,
  MethodServersList,
  MethodServersMove,
  MethodServersRemove,
  MethodServersSave,
  MethodServersClean,
  MethodServersResetTraffic,
  MethodSettingsGet,
  MethodSettingsReveal,
  SecretMASQUE,
  SecretProxyPassword,
  SecretWireGuard,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  MethodSubscriptionsReveal,
  MethodSubscriptionsUpdate,
  MethodUpdatesCheck,
  MethodUpdatesState,
  ReasonCheckOff,
  ReasonDuplicate,
  LinkSubscription,
  ReasonInvalidURL,
  ReasonInvalidValue,
  KillSwitchConnected,
  KillSwitchOff,
  ReasonKillSwitchNeedsElevation,
  ReasonLoginBlocked,
  ReasonLoginCancelled,
  ReasonNeedsElevation,
  ReasonSpoofNeedsElevation,
  ReasonNoServer,
  ReasonNoServers,
  ReasonNotFound,
  ReasonNotManual,
  ReasonSecretsLost,
  ReasonServerUnsupported,
  ReasonSingleServer,
  ReasonSubscriptionURL,
  SignInCA,
  SignInCert,
  SignInKey,
  ReasonProfileBusy,
  ReasonPresetNameTaken,
  ReasonAdvancedOnly,
  ReasonUnknownPreset,
  ReasonUpdateUnavailable,
  UpdateChecking,
  UpdateDownloading,
  UpdateIdle,
  UpdateReady,
} from './core-types'
import type { CoreClient, CoreMethods, CoreStatus } from './core'
import type { Profile } from './profile-types'
import { createStubBackup, type StoredGroup, type StubBackup } from './stubBackup'
import { checkDnsObject, checkDnsSettings } from './stubDns'
import { createStubEndpoints, partKey, readOpenVPN } from './stubEndpoints'
import { builtins, foundation, noGroupSettings, standardPreset, stubServers } from './stubExamples'
import { createStubMeasurements } from './stubMeasurements'
import { createStubOtp } from './stubOtp'
import { checkRules, readLists, stubRunningPrograms, writeLists } from './stubPresets'
import {
  checkProfile, decodeLink, encodeBase64, encodeLink, forms, lostSecrets, parseOutsideLink,
  presetJSON, readShareLink, serverOf, stillLost, writeShareLink,
} from './stubProfiles'
import { stubQrEncode, stubQrRead, stubQrScan } from './stubQr'
import { failed, type StubEmit, type StubMethods } from './stubRpc'
import { debugSettings, defaultSettings, noWarpDevice, patchSettings, settingsView } from './stubSettings'
import { createStubStats } from './stubStats'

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

/** A release build of 0.1.0, with 0.1.1 out: a check finds it and downloads it. */
const stubUpdates: UpdateState = {
  available: true,
  current: '0.1.0',
  state: UpdateIdle,
  version: '',
  checkedAt: 0,
  error: '',
  errorText: '',
  installError: '',
  installVersion: '',
}
const stubRelease = '0.1.1'
const stubNotes = '- **sing-box** `1.14.0` → `1.14.1`'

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
 * A core in memory for the interface alone: Vite in a browser, Vitest and Playwright.
 * It follows the rules of the Go engine closely enough for screens and tests, not for real traffic.
 */
export function createStubCore(): CoreClient {
  let settings = { ...defaultSettings }
  let profileProtection: 'plain' | 'password' = 'plain'
  let groups: StoredGroup[] = []
  let servers: Server[] = []
  // The whole profile of each server, for servers.get; subscriptions bring theirs from stubServers.
  const profiles = new Map<string, Profile>()
  let copies: PresetCopy[] = []
  let connection = { ...idle }
  let afterLogin: ConnectionState | undefined
  let network = { ...noCheck }
  // The block outlives a core, as the guard process does: a new core of the stub keeps it.
  let block = { ...noBlock }
  let updates = { ...stubUpdates }
  // What a Poros leaves outside its folder: a shortcut of the archive and the network of a TUN that ran.
  let traces: CleanupItem[] = [
    { kind: CleanupShortcuts, count: 1 },
    { kind: CleanupNetworks, count: 1, rights: true },
  ]
  let status: CoreStatus = { state: 'ready', elevated: false }
  let traffic: ReturnType<typeof setInterval> | undefined
  let nextId = 1
  const handlers = new Map<string, Set<(params: never) => void>>()
  const statusHandlers = new Set<(status: CoreStatus) => void>()
  const emit: StubEmit = (event, params) =>
    handlers.get(event)?.forEach((handler) => handler(params as never))
  const otp = createStubOtp((codes) => emit(EventOTPChanged, codes), () => String(nextId++))
  const endpoints = createStubEndpoints((list) => emit(EventEndpointsChanged, list), () => String(nextId++))
  // As core/engine/groups.go: subscriptions first, each kind in the order it was added; each counts its servers.
  const groupView = ({ url, ...group }: StoredGroup): Group => ({
    ...group,
    host: url ? subscriptionHost(url) : '',
    servers: servers.filter((s) => s.groupId === group.id).length,
  })
  const groupList = (): Group[] =>
    [...groups]
      .sort((a, b) => Number(a.kind === GroupManual) - Number(b.kind === GroupManual) || a.addedAt - b.addedAt)
      .map(groupView)
  const changed = (...ids: string[]) => {
    emit(EventGroupsChanged, groupList())
    for (const groupId of ids) emit(EventServersChanged, { groupId })
  }
  const measurements = createStubMeasurements(() => servers, changed, emit)
  const stats = createStubStats(() => connection, () => settings.stats, () => servers)
  const find = (id: string) => {
    const group = groups.find((g) => g.id === id)
    if (!group) throw failed(ReasonNotFound, `there is no group "${id}"`)
    return group
  }
  const manual = (id: string) => {
    const group = find(id)
    if (group.kind !== GroupManual) throw failed(ReasonNotManual, `servers go only to a group of the user's, and "${id}" is a subscription`)
    return group
  }
  const newGroup = (name: string): StoredGroup => ({
    id: String(nextId++),
    kind: GroupManual,
    name,
    url: '',
    addedAt: Date.now(),
    updatedAt: 0,
    servers: 0,
    skipped: 0,
    upload: 0,
    download: 0,
    total: 0,
    expire: 0,
    webPageUrl: '',
    supportUrl: '',
    announce: '',
    error: '',
    errorText: '',
    settings: { ...noGroupSettings },
  })
  const addServer = (p: Profile, groupId: string, after = -1): Server => {
    const server = serverOf(p, String(nextId++), groupId)
    profiles.set(server.id, p)
    servers = after < 0 ? [...servers, server] : [...servers.slice(0, after + 1), server, ...servers.slice(after + 1)]
    return server
  }
  const findServer = (id: string) => {
    const server = servers.find((s) => s.id === id)
    if (!server) throw failed(ReasonNotFound, `there is no server "${id}"`)
    return server
  }
  // As the core: a server that waits for its secrets gives no link and no config.
  const withSecrets = (id: string) => {
    const server = findServer(id)
    if (server.need?.length) throw lostSecrets(server)
    return server
  }
  // The group of the chosen server before a change, so that a choice that went away stays in that group.
  const chosenGroup = () => servers.find((s) => s.id === settings.server)?.groupId ?? ''
  const presetList = (): Preset[] => [
    ...builtins.map(({ inherited: _, ...preset }) => preset),
    ...copies.map((c) => ({ id: c.id, name: c.name, builtin: false, basedOn: c.basedOn, advanced: c.advanced, rules: c.rules.length })),
  ]
  const setStatus = (next: CoreStatus) => {
    status = next
    statusHandlers.forEach((handler) => handler({ ...status }))
  }
  // Only the settings exercised by the UI tests. The engine owns the full comparison.
  const startInputs = () => {
    const { server, preset, tun, systemProxy, killSwitch, tunMtu, allowLan, debugLog } = settings
    const groupId = chosenGroup()
    const group = groups.find((g) => g.id === groupId)?.settings
    return {
      active: {
        serverId: server,
        preset,
        tun,
        servers: [server, ...(profiles.get(server)?.chain?.servers ?? []), group?.frontProxy ?? '', group?.landingProxy ?? ''].filter(Boolean),
        endpoints: endpoints.on().map((e) => e.id),
      },
      systemProxy,
      killSwitch,
      tunMtu,
      allowLan,
      debugLog,
      edited: false,
    }
  }
  let applied = startInputs()
  const sameSelection = () => {
    const { serverId, preset, tun } = applied.active
    return serverId === settings.server && preset === settings.preset && tun === settings.tun
  }
  const runningState = (state: ConnectionState): ConnectionState => {
    const { active, tunMtu, allowLan, debugLog, edited } = applied
    const required =
      edited || active.preset !== settings.preset || active.tun !== settings.tun ||
      tunMtu !== settings.tunMtu || allowLan !== settings.allowLan || debugLog !== settings.debugLog
    return { ...state, restartRequired: required || undefined, systemProxy: settings.systemProxy }
  }
  // Canceling a login invalidates pending callbacks without consuming a Start or Stop request ID.
  let requestId = 0
  let lastStart: number | undefined
  let serial = 0
  const setConnection = (next: ConnectionState, announce = true) => {
    const mine = ++serial
    if (!next.login) afterLogin = undefined
    connection = { ...(next.state === ConnectionRunning ? runningState(next) : next), requestId: requestId || undefined }
    clearInterval(traffic)
    traffic = undefined
    if (next.state === ConnectionRunning) {
      let total = 0
      let tick = 0
      traffic = setInterval(() => {
        const download = Math.round(1_300_000 * (1 + 0.4 * Math.sin(tick++ / 2)))
        total += download
        emit(EventConnectionTraffic, { upload: Math.round(download / 11), download, totalUpload: total / 10, totalDownload: total })
      }, 1000)
    }
    if (announce) emit(EventConnectionChanged, { ...connection })
    return mine
  }
  const refreshConnection = (edited = false) => {
    if (connection.state !== ConnectionStarting && connection.state !== ConnectionRunning) return
    applied.edited ||= edited
    if (connection.state === ConnectionStarting) {
      const login = connection.login || profiles.get(applied.active.serverId)?.openconnect?.saml
      if (login && (!sameSelection() || applied.systemProxy !== settings.systemProxy || applied.killSwitch !== settings.killSwitch)) {
        setConnection({ ...idle, error: ReasonLoginCancelled })
      }
      return
    }
    const next = runningState(connection)
    if (connection.restartRequired === next.restartRequired && connection.systemProxy === next.systemProxy) return
    connection = next
    emit(EventConnectionChanged, { ...connection })
  }
  // Like the engine: a check after each start and stop while the user keeps it on.
  const checkNetwork = (): NetworkState => {
    network = { ...network, checking: true }
    emit(EventNetworkChanged, { ...network })
    setTimeout(() => {
      const connected = connection.state === ConnectionRunning
      // Documentation addresses: the stub asks no outside service.
      network = {
        ...noCheck,
        direct: { ip: '203.0.113.5', ipv6: '', countryCode: 'RU', city: 'Moscow', isp: 'Home Telecom', asn: 64500 },
        proxy: connected
          ? {
              ip: '198.51.100.24',
              ipv6: settings.ipv6 ? '2001:db8:4000:5f:580:44c1:19ff:fe43' : '',
              countryCode: 'DE',
              city: 'Frankfurt am Main',
              isp: 'Example Hosting',
              asn: 64501,
            }
          : noAddress,
        dns: connected ? [{ ip: '192.0.2.53', countryCode: 'DE', city: '', isp: 'Example DNS', asn: 64510, home: false }] : [],
        leak: connected ? LeakNone : '',
        checkedAt: Date.now(),
      }
      emit(EventNetworkChanged, { ...network })
    }, 0)
    return { ...network }
  }
  const setBlock = (next: KillSwitchState) => {
    if (
      next.on === block.on &&
      next.full === block.full &&
      next.tunnel === block.tunnel &&
      next.compatible === block.compatible &&
      next.error === block.error &&
      next.errorText === block.errorText
    ) {
      return
    }
    block = { ...next }
    emit(EventKillSwitchChanged, { ...block })
  }
  // The rules of core/engine/killswitch.go: the kill switch holds VPN traffic without rights; a core without them
  // misses only the TUN of the refusal and asks for them.
  const arm = (tun: boolean): boolean => {
    if (tun && !status.elevated) {
      setBlock({ on: true, full: false, compatible: false, error: ReasonKillSwitchNeedsElevation, errorText: 'the kill switch needs administrator rights' })
      return false
    }
    // The block of Windows is there with TUN alone; a test stands in for the driver of WinDivert with window.porosWinDivert.
    const compatible = tun && !!(globalThis as { porosWinDivert?: boolean }).porosWinDivert
    setBlock({ on: true, full: false, tunnel: tun || undefined, compatible, error: '', errorText: '' })
    return true
  }
  const disarm = () => setBlock({ ...noBlock })
  const syncBlock = () => {
    if (settings.killSwitch === KillSwitchOff) disarm()
    else if (connection.state === ConnectionRunning || block.on) arm(connection.tun)
  }
  let killSwitchMigrated = false
  const setUpdates = (next: UpdateState) => {
    updates = next
    emit(EventUpdatesChanged, { ...updates })
  }
  // Like the engine, a start or stop answers at once and settles a moment later; the latest request wins.
  const requestConnection = (initial: ConnectionState, next: () => ConnectionState) => {
    requestId++
    if (initial.state === ConnectionStarting) lastStart = requestId
    const mine = setConnection(initial, initial.state !== ConnectionIdle)
    setTimeout(() => {
      if (mine !== serial) return
      const state = next()
      if (mine !== serial) return
      setConnection(state)
      if (settings.checkIp) checkNetwork()
    }, 0)
    return { ...connection }
  }
  const noChanges = (group: StoredGroup): SubscriptionUpdate => ({
    group: groupView(group),
    added: 0,
    removed: 0,
    changed: 0,
    addedNames: [],
    removedNames: [],
    skips: [],
  })
  // As in the core: a name of another preset, built-in or not, is taken, whatever its case.
  const nameTaken = (name: string, id: string): boolean =>
    builtins.some((b) => b.name.toLowerCase() === name.toLowerCase()) ||
    copies.some((c) => c.id !== id && c.name.trim().toLowerCase() === name.toLowerCase())
  const sameName = (a: string, b: string): boolean => a.trim().toLowerCase() === b.trim().toLowerCase()
  const freeName = (name: string): string => {
    let free = name.trim()
    for (let n = 2; free && nameTaken(free, ''); n++) free = `${name.trim()} ${n}`
    return free
  }
  // As in the core: the chosen server moves on when it goes away, to its group first, else to the first left.
  const keepServerChosen = (groupId: string): void => {
    if (!settings.server || servers.some((s) => s.id === settings.server)) return
    const order = groupList().map((g) => g.id)
    const next = servers.find((s) => s.groupId === groupId) ?? [...servers].sort((a, b) => order.indexOf(a.groupId) - order.indexOf(b.groupId))[0]
    settings = { ...settings, server: next?.id ?? '' }
    emit(EventSettingsChanged, settingsView(settings))
    refreshConnection()
  }
  const checkCopy = (draft: PresetCopy) => {
    if (draft.builtin) throw failed(ReasonInvalidValue, 'a built-in preset does not change')
    const name = draft.name.trim()
    if (!name) throw failed(ReasonInvalidValue, 'the preset needs a name')
    if (!['', ActionProxy, ActionDirect, ActionBlock].includes(draft.default)) {
      throw failed(ReasonInvalidValue, `the default must be proxy, direct or block, not "${draft.default}"`)
    }
    if (!draft.advanced && draft.directDns.trim()) throw failed(ReasonAdvancedOnly, 'a simple preset has no direct DNS')
    const base = foundation(draft.basedOn)
    if (!base) throw failed(ReasonUnknownPreset, `there is no built-in preset "${draft.basedOn}"`)
    const rules = checkRules({ advanced: draft.advanced, rules: draft.rules })
    return { name, base, rules }
  }
  const saveCopy = (draft: PresetCopy): Preset => {
    const { name, base, rules } = checkCopy(draft)
    if (nameTaken(name, draft.id)) throw failed(ReasonPresetNameTaken, `there is a preset named "${name}" already`)
    const old = copies.find((c) => c.id === draft.id)
    if (draft.id && !old) throw failed(ReasonNotFound, `there is no preset "${draft.id}"`)
    if (old?.advanced && !draft.advanced) throw failed(ReasonInvalidValue, 'an advanced preset does not become simple')
    const copy: PresetCopy = {
      ...draft,
      name,
      rules,
      dns: draft.dns.trim(),
      directDns: draft.directDns.trim(),
      id: draft.id || String(nextId++),
      inherited: base.inherited,
    }
    copies = draft.id ? copies.map((c) => (c.id === draft.id ? copy : c)) : [...copies, copy]
    emit(EventPresetsChanged, presetList())
    refreshConnection(copy.id === applied.active.preset)
    return presetList().find((p) => p.id === copy.id)!
  }
  const copyOf = (id: string): PresetCopy => {
    const base = builtins.find((b) => b.id === id)
    if (base) {
      return {
        id,
        builtin: true,
        basedOn: '',
        name: base.name,
        advanced: false,
        rules: [],
        dns: '',
        directDns: '',
        default: ActionProxy,
        inherited: base.inherited,
      }
    }
    const copy = copies.find((c) => c.id === id)
    if (!copy) throw failed(ReasonNotFound, `there is no preset "${id}"`)
    return structuredClone({ ...copy, default: copy.default || ActionProxy })
  }

  function subscriptionHost(link: string): string {
    try {
      const parsed = new URL(link)
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') throw new Error()
      return parsed.hostname.replace(/^\[|\]$/g, '')
    } catch {
      if (/^[a-z][a-z0-9+.-]*:\/\/\S/i.test(link)) {
        throw failed(ReasonSingleServer, 'this is a link to one server, not a subscription')
      }
      throw failed(ReasonInvalidURL, 'a subscription link starts with http:// or https://')
    }
  }

  function subscription(id: string): StoredGroup {
    const group = find(id)
    if (group.kind === GroupManual) throw failed(ReasonInvalidValue, 'the group is not a subscription')
    if (group.need?.length || !group.url) throw failed(ReasonSecretsLost, 'the subscription link is unavailable')
    return group
  }

  function restore(file: StubBackup, chosen: string[]): void {
    if (connection.state !== ConnectionIdle) {
      requestId++
      setConnection(idle)
    }
    if (chosen.includes('profiles')) {
      groups = file.groups ?? []
      servers = (file.servers ?? []).map((x) => x.server)
      profiles.clear()
      for (const x of file.servers ?? []) profiles.set(x.server.id, x.profile)
    }
    if (chosen.includes('routing')) {
      copies = file.presets ?? []
      emit(EventPresetsChanged, presetList())
      endpoints.replace(file.endpoints ?? [])
    }
    if (chosen.includes('otp')) otp.replace(file.otp ?? [])
    const next = chosen.includes('settings') && file.settings ? { ...defaultSettings, ...file.settings } : { ...settings }
    next.onboardingDone ||= settings.onboardingDone
    if (next.killSwitch === 'always') {
      killSwitchMigrated = true
      next.killSwitch = KillSwitchConnected
    }
    if (!presetList().some((p) => p.id === next.preset)) next.preset = 'all'
    if (next.server && !servers.some((s) => s.id === next.server)) next.server = ''
    settings = next
    emit(EventSettingsChanged, settingsView(settings))
    emit(EventGroupsChanged, groupList())
    emit(EventServersChanged, { groupId: '' })
  }

  const methods: StubMethods = {
    ...measurements.methods,
    ...stats,
    ...createStubBackup(() => ({ groups, servers, profiles, presets: copies, settings, endpoints: endpoints.all, otp: otp.all }), restore),
    [MethodAppInfo]: () => ({
      killSwitchMigrated, profileProtection,
      singBox: 'stub', xray: 'stub', dataDir: 'browser', elevated: status.elevated,
      canElevate: true, tunSupported: true, tunRequiresElevation: true, tunStrictRouteSupported: true,
      nativeGuard: true, helperGuard: false, networkHelper: '', systemProxySupported: true,
      systemProxyWinInet: true, windowsFirewallPrompt: true,
      screenScanSupported: true, globalHotkeysSupported: true, urlSchemeSupported: true,
    }),
    [MethodAppAcknowledgeKillSwitch]: () => {
      killSwitchMigrated = false
      return null
    },
    [MethodNetworkHelper]: () => methods[MethodAppInfo](undefined),
    [MethodAppDebugInfo]: () => `Poros stub\nsing-box stub, Xray stub\nSettings: ${debugSettings(settings)}\n`,
    [MethodSettingsGet]: () => settingsView(settings),
    [MethodSettingsReveal]: ({ field }) => {
      if (field === SecretProxyPassword) return { value: settings.proxyPassword }
      if (field === SecretWireGuard || field === SecretMASQUE) return { value: settings[field].privateKey }
      throw failed(ReasonInvalidValue, 'unknown credential')
    },
    [MethodSettingsSet]: (patch) => {
      if ('hasProxyPassword' in patch || 'hasPrivateKey' in (patch.warpWireGuard ?? {}) || 'hasPrivateKey' in (patch.warpMasque ?? {})) {
        throw failed(ReasonInvalidValue, 'read-only settings')
      }
      const next = patchSettings(settings, patch)
      next.onboardingDone ||= settings.onboardingDone
      if (!presetList().some((p) => p.id === next.preset)) throw failed(ReasonUnknownPreset, `there is no preset "${next.preset}"`)
      if (next.server && !servers.some((s) => s.id === next.server)) throw failed(ReasonNotFound, `there is no server "${next.server}"`)
      if (![KillSwitchOff, KillSwitchConnected].includes(next.killSwitch)) {
        throw failed(ReasonInvalidValue, `killSwitch must be off or connected, not "${next.killSwitch}"`)
      }
      checkDnsSettings(next)
      const previous = settings.killSwitch
      settings = { ...next }
      emit(EventSettingsChanged, settingsView(settings))
      refreshConnection()
      if (settings.killSwitch !== previous) setTimeout(syncBlock, 0)
      return settingsView(settings)
    },
    [MethodGroupsList]: () => groupList(),
    [MethodGroupsAdd]: ({ name }) => {
      if (!name.trim()) throw failed(ReasonInvalidValue, 'a group needs a name')
      const group = newGroup(name.trim())
      groups = [...groups, group]
      changed()
      return groupList().find((g) => g.id === group.id)!
    },
    [MethodGroupsRename]: ({ id, name }) => {
      const group = find(id)
      if (!name.trim() && group.kind === GroupManual) throw failed(ReasonInvalidValue, 'a group needs a name')
      const renamed = { ...group, name: name.trim() || new URL(group.url).hostname }
      groups = groups.map((g) => (g.id === id ? renamed : g))
      changed()
      return groupList().find((g) => g.id === id)!
    },
    [MethodGroupsConfigure]: ({ id, name, url, settings }) => {
      const group = find(id)
      if (name !== undefined && !name.trim() && group.kind === GroupManual) throw failed(ReasonInvalidValue, 'a group needs a name')
      if (group.kind === GroupManual && url) throw failed(ReasonInvalidValue, "a group of the user's has no URL")
      if (settings.frontProxy && settings.frontProxy === settings.landingProxy) {
        throw failed(ReasonInvalidValue, 'the front and the landing proxy are two servers')
      }
      if ((settings.removeUnavailable || settings.sortByLatency) && !settings.test) {
        throw failed(ReasonInvalidValue, 'removing unavailable servers and sorting by delay go by the test after the update')
      }
      const link = url.trim()
      if (link && link !== group.url) {
        subscriptionHost(link)
        if (groups.some((g) => g.url === link)) throw failed(ReasonDuplicate, 'this subscription is already added')
      }
      // A link typed in again is no longer lost.
      const { need, ...kept } = group
      const configured = { ...kept, ...(link ? { url: link } : { need }), settings: { ...settings } }
      if (name !== undefined) configured.name = name.trim() || (configured.url ? subscriptionHost(configured.url) : group.name)
      groups = groups.map((g) => (g.id === id ? configured : g))
      changed(id)
      const before = group.settings
      if (settings.serverAddress !== before.serverAddress || settings.frontProxy !== before.frontProxy || settings.landingProxy !== before.landingProxy) {
        refreshConnection(servers.some((s) => s.groupId === id && applied.active.servers.includes(s.id)))
      }
      return groupList().find((g) => g.id === id)!
    },
    [MethodGroupsRemove]: ({ id }) => {
      find(id)
      groups = groups.filter((g) => g.id !== id)
      servers = servers.filter((s) => s.groupId !== id)
      changed(id)
      keepServerChosen('')
      return null
    },
    [MethodSubscriptionsAdd]: ({ url, name }) => {
      const link = url.trim()
      const host = subscriptionHost(link)
      if (groups.some((g) => g.url === link)) throw failed(ReasonDuplicate, 'this subscription is already added')
      const now = Date.now()
      const sub: StoredGroup = {
        ...newGroup(name.trim() || host),
        kind: GroupSubscription,
        url: link,
        addedAt: now,
        updatedAt: now,
        upload: 20_000_000_000,
        download: 18_200_000_000,
        total: 100_000_000_000,
        expire: now + 35 * 24 * 3600 * 1000,
      }
      groups = [...groups, sub]
      const added = stubServers.map(({ measured: _, ...s }) =>
        addServer({ type: s.protocol, name: s.name, server: s.host, server_port: s.port, [s.protocol]: {} }, sub.id),
      )
      changed(sub.id)
      return { ...noChanges(sub), added: added.length, addedNames: added.map((s) => s.name) }
    },
    [MethodSubscriptionsReveal]: ({ id }) => ({ url: subscription(id).url }),
    [MethodSubscriptionsUpdate]: ({ id }) => {
      const group = subscription(id)
      const sub = { ...group, updatedAt: Date.now() }
      groups = groups.map((g) => (g.id === id ? sub : g))
      // The provider brings its servers whole, their secrets with them.
      servers = servers.map((server) => {
        if (server.groupId !== id) return server
        const { need: _, ...updated } = server
        return updated
      })
      changed(id)
      return noChanges(sub)
    },
    [MethodServersList]: ({ groupId }) => {
      const order = groupList().map((g) => g.id)
      return servers
        .filter((s) => groupId === '' || s.groupId === groupId)
        .sort((a, b) => order.indexOf(a.groupId) - order.indexOf(b.groupId))
        .map((s) => ({ ...s }))
    },
    [MethodServersAdd]: ({ groupId, newGroup: newName, text }) => {
      const body = text.trim()
      if (/^https?:\/\/[^\s:@/]+(\/\S*)?$/i.test(body)) throw failed(ReasonSubscriptionURL, "this is a subscription's link: add it as a subscription")
      const ovpn = readOpenVPN(body)
      if (ovpn?.need.some((name) => [SignInCA, SignInCert, SignInKey].includes(name))) return { group: groupList()[0]!, ids: [], skips: [], draft: ovpn.profile }
      const lines = body.split('\n').map((line) => line.trim()).filter((line) => line && !line.startsWith('#'))
      const read = lines.map(readShareLink)
      const found = read.filter((p): p is Profile => p !== null)
      if (found.length === 0) throw failed(ReasonNoServers, 'the text holds no servers')
      if (!groupId && !newName.trim()) throw failed(ReasonInvalidValue, 'a group needs a name')
      let group: StoredGroup
      if (groupId) group = manual(groupId)
      else {
        group = newGroup(newName.trim())
        groups = [...groups, group]
      }
      const ids = found.map((p) => addServer(p, group.id).id)
      const broken = read.length - found.length
      const skips: SkipReason[] = broken ? [{ reason: 'the link could not be read', unsupported: false, count: broken, names: [] }] : []
      changed(group.id)
      return { group: groupList().find((g) => g.id === group.id)!, ids, skips }
    },
    [MethodServersGet]: ({ id }) => {
      const server = findServer(id)
      return { server: { ...server }, profile: structuredClone(profiles.get(id)!) }
    },
    [MethodServersSave]: ({ id, groupId, profile }) => {
      if (!forms.forms.some((f) => f.type === profile.type)) throw failed(ReasonServerUnsupported, `unknown server type "${profile.type}"`)
      const problem = checkProfile(profile).problem
      if (problem) throw failed(ReasonInvalidValue, problem.text)
      const before = chosenGroup()
      let saved: Server
      if (id) {
        const old = findServer(id)
        const need = stillLost(old.need, profile)
        saved = { ...serverOf(profile, id, old.groupId), latency: old.latency, ...(need && { need }) }
        profiles.set(id, profile)
        servers = servers.map((s) => (s.id === id ? saved : s))
      } else saved = addServer(profile, manual(groupId).id)
      changed(saved.groupId)
      refreshConnection(applied.active.servers.includes(saved.id))
      keepServerChosen(before)
      return { ...saved }
    },
    [MethodServersRemove]: ({ ids }) => {
      const before = chosenGroup()
      const touched = [...new Set(servers.filter((s) => ids.includes(s.id)).map((s) => s.groupId))]
      servers = servers.filter((s) => !ids.includes(s.id))
      if (touched.length) {
        changed(...touched)
        keepServerChosen(before)
      }
      return null
    },
    [MethodServersClone]: ({ ids }) => {
      const copies = ids.map((id) => {
        const server = findServer(id)
        return addServer(structuredClone(profiles.get(id)!), server.groupId, servers.indexOf(server)).id
      })
      changed(...new Set(copies.map((id) => findServer(id).groupId)))
      return { ids: copies }
    },
    [MethodServersMove]: ({ ids, groupId }) => {
      const target = manual(groupId)
      const touched = new Set([target.id])
      const moved = ids.map((id) => {
        const server = findServer(id)
        if (server.groupId === target.id) return id
        if (find(server.groupId).kind === GroupManual) {
          touched.add(server.groupId)
          servers = [...servers.filter((s) => s.id !== id), { ...server, groupId: target.id }]
          return id
        }
        return addServer(structuredClone(profiles.get(id)!), target.id).id
      })
      changed(...touched)
      return { ids: moved }
    },
    [MethodServersLinks]: ({ ids }) => ({ links: ids.map((id) => (withSecrets(id), writeShareLink(profiles.get(id)!))) }),
    [MethodServersDeepLinks]: ({ ids }) => ({
      links: ids.map((id) => (withSecrets(id), 'poros://add/' + encodeBase64(JSON.stringify(profiles.get(id)!)))),
    }),
    [MethodServersForms]: () => structuredClone(forms),
    [MethodServersCheck]: ({ profile }) => checkProfile(profile),
    [MethodServersExport]: ({ id }) => {
      withSecrets(id)
      const { type, server, server_port, [partKey(type)]: part } = profiles.get(id)! as unknown as Record<string, unknown> & { type: string }
      const outbound = { type, tag: 'proxy', server, server_port, ...(part as object) }
      return { core: CoreSingBox, json: JSON.stringify(outbound, null, 2) }
    },
    [MethodServersResetTraffic]: ({ groupId, ids }) => {
      const picked = (s: Server) => (ids?.length ? ids.includes(s.id) : groupId === '' || s.groupId === groupId)
      for (const server of servers.filter(picked)) {
        server.upload = 0
        server.download = 0
      }
      changed(...new Set(servers.filter(picked).map((s) => s.groupId)))
      return null
    },
    [MethodServersClean]: ({ groupId, unavailable, insecure }) => {
      const gone = servers.filter(
        (s) => (groupId === '' || s.groupId === groupId) && ((unavailable && s.latency < 0) || (insecure && s.security !== '')),
      )
      servers = servers.filter((s) => !gone.includes(s))
      changed(...new Set(gone.map((s) => s.groupId)))
      return { ids: gone.map((s) => s.id) }
    },
    [MethodPresetsList]: () => presetList(),
    [MethodPresetsGet]: ({ id }) => copyOf(id),
    [MethodPresetsSave]: (draft) => saveCopy(draft),
    [MethodPresetsRemove]: ({ id }) => {
      const copy = copies.find((c) => c.id === id)
      if (!copy) throw failed(ReasonNotFound, `there is no preset "${id}"`)
      copies = copies.filter((c) => c.id !== id)
      emit(EventPresetsChanged, presetList())
      if (settings.preset === id) {
        settings = { ...settings, preset: copy.basedOn || standardPreset }
        emit(EventSettingsChanged, settingsView(settings))
        refreshConnection()
      }
      return null
    },
    [MethodPresetsExport]: ({ id }) => {
      const copy = copyOf(id)
      if (copy.builtin) throw failed(ReasonInvalidValue, 'a built-in preset is in every Poros already')
      return { link: encodeLink(copy) }
    },
    [MethodPresetsFile]: ({ id }) => {
      const copy = copyOf(id)
      if (copy.builtin) throw failed(ReasonInvalidValue, 'a built-in preset is in every Poros already')
      return { name: `${copy.name.replace(/[<>:"/\\|?*]/g, '_')}.json`, text: `${JSON.stringify(presetJSON(copy), null, 2)}\n` }
    },
    [MethodPresetsImport]: ({ link }) => {
      const copy = decodeLink(link)
      return saveCopy({ ...copy, name: freeName(copy.name) })
    },
    [MethodPresetsRead]: ({ link }) => {
      const copy = decodeLink(link)
      const name = copy.name.trim()
      const same = copies.find((c) => sameName(c.name, name))
      return { preset: { ...copy, name }, newName: freeName(name), ...(same && { same: copyOf(same.id) }) }
    },
    [MethodPresetsReplace]: ({ id, link }) => {
      const copy = decodeLink(link)
      checkCopy(copy)
      const old = copies.find((c) => c.id === id)
      if (!old || !sameName(old.name, copy.name)) throw failed(ReasonNotFound, `there is no preset "${id}" named "${copy.name}"`)
      return saveCopy({ ...copy, id, name: copy.name.trim(), advanced: copy.advanced || old.advanced })
    },
    // A device made up as Cloudflare would give it: the stub asks no one.
    [MethodWARPRegister]: ({ mode }) => {
      if (![WARPModeWireGuard, WARPModeMASQUE].includes(mode)) throw failed(ReasonInvalidValue, `mode must be wireguard or masque, not "${mode}"`)
      const key = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32))))
      const common = { privateKey: key, addresses: '172.16.0.2/32, 2606:4700:110:8a2c::2/128', registeredAt: Date.now() }
      settings =
        mode === WARPModeWireGuard
          ? {
              ...settings,
              warpWireGuard: { ...noWarpDevice, ...common, endpoint: '162.159.192.1:2408', peerKey: 'bmQzcGxhY2Vob2xkZXJwbGFjZWhvbGRlcnBsYWNlaG8=', reserved: '12, 85, 201' },
            }
          : { ...settings, warpMasque: { ...settings.warpMasque, ...common, endpoint: '162.159.198.2:443', peerKey: 'MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE' } }
      emit(EventSettingsChanged, settingsView(settings))
      return settingsView(settings)
    },
    [MethodDNSCheck]: ({ object }) => {
      if (!object.trim()) throw failed(ReasonInvalidValue, 'the dns object is empty')
      checkDnsObject(object)
      return null
    },
    [MethodPresetsCheck]: (rules) => ({ advanced: rules.advanced, endpoint: rules.endpoint, rules: checkRules(rules) }),
    [MethodPresetsWriteLists]: (rules) => writeLists(rules),
    [MethodPresetsReadLists]: (input) => readLists(input),
    [MethodProgramsRunning]: () => stubRunningPrograms(),
    [MethodLinksParse]: ({ link }) => {
      const info = parseOutsideLink(link)
      if (info.kind !== LinkSubscription) return info
      const known = groups.find((group) => group.kind === GroupSubscription && group.url === info.url)
      return known ? { ...info, url: '', groupId: known.id } : info
    },
    [MethodOTPList]: () => otp.list(),
    [MethodOTPGet]: ({ id }) => otp.get(id),
    [MethodOTPParse]: ({ text }) => otp.parse(text),
    [MethodOTPImport]: ({ text }) => otp.import(text),
    [MethodOTPSave]: (entry) => otp.save(entry),
    [MethodOTPRemove]: ({ id }) => otp.remove(id),
    [MethodOTPMove]: (move) => otp.move(move),
    [MethodOTPCode]: ({ id }) => otp.code(id),
    [MethodOTPLink]: ({ id }) => ({ link: otp.link(id) }),
    [MethodQREncode]: ({ text }) => stubQrEncode(text),
    [MethodQRScan]: () => stubQrScan(),
    [MethodQRRead]: ({ image }) => stubQrRead(image),
    [MethodCleanupScan]: () => ({
      items: [...(connection.state === ConnectionRunning && connection.systemProxy ? [{ kind: CleanupSystemProxy, count: 1 }] : []), ...traces],
    }),
    // As core/engine/cleanup.go: the start with Windows goes off, everything stops, what takes rights waits for them.
    [MethodCleanupRun]: () => {
      if (settings.autostart) {
        settings = { ...settings, autostart: false }
        emit(EventSettingsChanged, settingsView(settings))
      }
      requestId++
      setConnection(idle)
      disarm()
      traces = traces.filter((trace) => trace.rights && !status.elevated)
      return { items: traces.map((trace) => ({ ...trace })) }
    },
    [MethodEndpointsList]: () => endpoints.list(),
    [MethodEndpointsGet]: ({ id }) => endpoints.get(id),
    [MethodEndpointsSave]: (entry) => {
      const saved = endpoints.save(entry)
      refreshConnection(saved.on || applied.active.endpoints.includes(saved.id))
      return saved
    },
    [MethodEndpointsRemove]: ({ id }) => {
      endpoints.remove(id)
      refreshConnection(applied.active.endpoints.includes(id))
      return null
    },
    [MethodEndpointsMove]: (move) => {
      endpoints.move(move)
      refreshConnection(applied.active.endpoints.includes(move.id))
      return null
    },
    [MethodEndpointsExport]: (p) => endpoints.exportFile(p),
    [MethodEndpointsImport]: (p) => endpoints.importFile(p),
    [MethodConnectionStart]: (params) => {
      const target = params?.target
      if (target) {
        if (target.requestId !== requestId || lastStart !== requestId) return { ...connection }
        if (target.server !== settings.server || target.preset !== settings.preset || target.tun !== settings.tun) return { ...connection }
        if ((connection.state === ConnectionStarting || connection.state === ConnectionRunning) && sameSelection()) return { ...connection }
      }
      if (connection.state === ConnectionRunning && !connection.tun && settings.tun && !status.elevated) {
        throw failed(ReasonNeedsElevation, 'TUN needs administrator rights')
      }
      applied = startInputs()
      const { active } = applied
      const { serverId, preset, tun } = active
      return requestConnection({ ...idle, state: ConnectionStarting, preset }, () => {
        const chosen = servers.find((s) => s.id === serverId)
        if (!chosen) return { ...idle, error: ReasonNoServer, errorText: 'no server is chosen' }
        if (chosen.need?.length) return { ...idle, error: ReasonSecretsLost, errorText: lostSecrets(chosen).message }
        if (tun && !status.elevated) {
          return { ...idle, error: ReasonNeedsElevation, errorText: 'TUN needs administrator rights' }
        }
        // The core asks only where a server takes the forged handshake; every stub server does.
        if (settings.spoofDefault && !status.elevated) {
          return { ...idle, error: ReasonSpoofNeedsElevation, errorText: 'a forged TLS handshake needs administrator rights' }
        }
        const running: ConnectionState = {
          ...idle,
          ...active,
          state: ConnectionRunning,
          since: Date.now(),
        }
        const profile = profiles.get(serverId)
        if (profile?.openconnect?.saml) {
          if (tun && block.on) {
            return { ...idle, error: ReasonLoginBlocked }
          }
          afterLogin = running
          const host = profile.server.includes(':') ? `[${profile.server}]` : profile.server
          const beforeBlock = tun && settings.killSwitch === KillSwitchConnected
          const login = { id: String(serial), gateway: `${host}:${profile.server_port}`, opened: false, beforeBlock }
          return { ...idle, state: ConnectionStarting, preset, login }
        }
        if (settings.killSwitch !== KillSwitchOff) arm(tun)
        return running
      })
    },
    [MethodConnectionStop]: () => {
      const initial = connection.state === ConnectionIdle
        ? connection
        : { ...connection, state: ConnectionStopping, login: undefined, restartRequired: undefined }
      return requestConnection(initial, () => {
        disarm()
        return idle
      })
    },
    [MethodConnectionState]: () => ({ ...connection }),
    [MethodNetworkCheck]: () => {
      if (!settings.checkIp) throw failed(ReasonCheckOff, 'the IP and DNS check is turned off')
      return checkNetwork()
    },
    [MethodNetworkState]: () => ({ ...network }),
    [MethodKillSwitchState]: () => ({ ...block }),
    [MethodUpdatesState]: () => ({ ...updates }),
    [MethodUpdatesCheck]: () => {
      if (!updates.available) throw failed(ReasonUpdateUnavailable, 'this build does not update itself')
      if (updates.state === UpdateIdle) {
        setUpdates({ ...updates, state: UpdateChecking, error: '', errorText: '' })
        setTimeout(() => setUpdates({ ...updates, state: UpdateDownloading, version: stubRelease }), 0)
        const notes = { ru: stubNotes, en: stubNotes }
        setTimeout(() => setUpdates({ ...updates, state: UpdateReady, version: stubRelease, notes, checkedAt: Date.now() }), 50)
      }
      return { ...updates }
    },
  }

  return {
    async call(method, ...params) {
      const run = methods[method] as (params: unknown) => CoreMethods[typeof method]['result']
      return run(params[0])
    },
    on(event, handler) {
      const set = handlers.get(event) ?? new Set()
      set.add(handler)
      handlers.set(event, set)
      return () => set.delete(handler)
    },
    status: async () => ({ ...status }),
    onStatus(handler) {
      statusHandlers.add(handler)
      return () => statusHandlers.delete(handler)
    },
    // A new core comes up without a connection, as the real one does.
    async elevate() {
      measurements.stop()
      setStatus({ state: 'starting', elevated: true })
      requestId = 0
      lastStart = 0
      setConnection(idle)
      // As in the core, the block is settled before the new core answers.
      setTimeout(() => {
        syncBlock()
        setStatus({ state: 'ready', elevated: true })
      }, 0)
    },
    async restart() {
      measurements.stop()
      setStatus({ state: 'starting', elevated: false })
      requestId = 0
      lastStart = 0
      setConnection(idle)
      // As in the core, the block is settled before the new core answers.
      setTimeout(() => {
        syncBlock()
        setStatus({ state: 'ready', elevated: false })
      }, 0)
    },
    async profileAccess(request) {
      if (request.action === 'change') {
        if (!request.stop && (connection.state !== ConnectionIdle || block.on || block.activating)) {
          throw failed(ReasonProfileBusy, 'the connection is active')
        }
        if (request.stop) disarm()
      }
      profileProtection = request.action === 'unlock' ? 'password' : request.mode
      await this.restart()
    },
    async resetData() {
      await this.restart()
    },
    async browserLogin(id, allow) {
      if (!afterLogin || connection.login?.id !== id) return
      if (allow && settings.killSwitch !== KillSwitchOff) arm(afterLogin.tun)
      setConnection(allow ? { ...afterLogin, since: Date.now() } : { ...idle, error: ReasonLoginCancelled })
    },
  }
}
