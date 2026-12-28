import type {
  Group,
  Preset,
  PresetCopy,
  Server,
  SkipReason,
  SubscriptionUpdate,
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
  CoreSingBox,
  EventPresetsChanged,
  EventServersChanged,
  EventGroupsChanged,
  EventSettingsChanged,
  EventOTPChanged,
  EventEndpointsChanged,
  GroupManual,
  GroupSubscription,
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
  MethodGroupsAdd,
  MethodGroupsConfigure,
  MethodGroupsList,
  MethodGroupsRemove,
  MethodGroupsRename,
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
  ReasonDuplicate,
  LinkSubscription,
  ReasonInvalidURL,
  ReasonInvalidValue,
  KillSwitchConnected,
  KillSwitchOff,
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
} from './core-types'
import type { CoreClient, CoreMethods, CoreStatus } from './core'
import type { Profile } from './profile-types'
import { createStubBackup, type StoredGroup, type StubBackup } from './stubBackup'
import { checkDnsObject, checkDnsSettings } from './stubDns'
import { createStubConnection } from './stubConnection'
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
import { createStubTimer, failed, type StubEmit, type StubMethods } from './stubRpc'
import { debugSettings, defaultSettings, noWarpDevice, patchSettings, settingsView } from './stubSettings'
import { createStubStats } from './stubStats'
import { createStubUpdates } from './stubUpdates'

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
  // What a Poros leaves outside its folder: a shortcut of the archive and the network of a TUN that ran.
  let traces: CleanupItem[] = [
    { kind: CleanupShortcuts, count: 1 },
    { kind: CleanupNetworks, count: 1, rights: true },
  ]
  let status: CoreStatus = { state: 'ready', elevated: false }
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
  const session = createStubConnection({
    get settings() { return settings },
    get elevated() { return status.elevated },
    get servers() { return servers },
    profiles,
    get group() {
      const groupId = chosenGroup()
      return groups.find((group) => group.id === groupId)?.settings
    },
    get endpointIds() { return endpoints.on().map((entry) => entry.id) },
  }, emit)
  const stats = createStubStats(() => session.connection, () => settings.stats, () => servers)
  const updates = createStubUpdates(emit)
  const ready = createStubTimer()
  function replaceCore(elevated: boolean) {
    measurements.stop()
    updates.restart()
    const starting: CoreStatus = { state: 'starting', elevated }
    ready.schedule(() => {
      session.syncBlock()
      if (status === starting) setStatus({ state: 'ready', elevated })
    })
    setStatus(starting)
    if (status === starting) session.restart()
  }
  let killSwitchMigrated = false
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
    session.refresh()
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
    session.refresh(copy.id === session.active.preset)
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
    if (session.connection.state !== ConnectionIdle) session.stop()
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
    ...session.methods,
    ...updates.methods,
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
      const previous = settings
      settings = { ...next }
      emit(EventSettingsChanged, settingsView(settings))
      session.settingsChanged(previous)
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
        session.refresh(servers.some((s) => s.groupId === id && session.active.servers.includes(s.id)))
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
      session.refresh(session.active.servers.includes(saved.id))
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
        session.refresh()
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
      items: [...(session.connection.state === ConnectionRunning && session.connection.systemProxy ? [{ kind: CleanupSystemProxy, count: 1 }] : []), ...traces],
    }),
    // As core/engine/cleanup.go: the start with Windows goes off, everything stops, what takes rights waits for them.
    [MethodCleanupRun]: () => {
      if (settings.autostart) {
        settings = { ...settings, autostart: false }
        emit(EventSettingsChanged, settingsView(settings))
      }
      session.stop()
      traces = traces.filter((trace) => trace.rights && !status.elevated)
      return { items: traces.map((trace) => ({ ...trace })) }
    },
    [MethodEndpointsList]: () => endpoints.list(),
    [MethodEndpointsGet]: ({ id }) => endpoints.get(id),
    [MethodEndpointsSave]: (entry) => {
      const saved = endpoints.save(entry)
      session.refresh(saved.on || session.active.endpoints.includes(saved.id))
      return saved
    },
    [MethodEndpointsRemove]: ({ id }) => {
      endpoints.remove(id)
      session.refresh(session.active.endpoints.includes(id))
      return null
    },
    [MethodEndpointsMove]: (move) => {
      endpoints.move(move)
      session.refresh(session.active.endpoints.includes(move.id))
      return null
    },
    [MethodEndpointsExport]: (p) => endpoints.exportFile(p),
    [MethodEndpointsImport]: (p) => endpoints.importFile(p),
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
    async elevate() {
      replaceCore(true)
    },
    async restart() {
      replaceCore(false)
    },
    async profileAccess(request) {
      if (request.action === 'change') {
        if (!request.stop && session.needsStop) throw failed(ReasonProfileBusy, 'the connection is active')
        if (request.stop) session.disarm()
      }
      profileProtection = request.action === 'unlock' ? 'password' : request.mode
      await this.restart()
    },
    async resetData() {
      await this.restart()
    },
    async browserLogin(id, allow) {
      session.browserLogin(id, allow)
    },
  }
}
