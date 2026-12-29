import type { Preset, PresetCopy, CleanupItem } from './core-types'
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
  EventPresetsChanged,
  EventSettingsChanged,
  EventOTPChanged,
  EventEndpointsChanged,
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
  MethodSettingsGet,
  MethodSettingsReveal,
  SecretMASQUE,
  SecretProxyPassword,
  SecretWireGuard,
  MethodSettingsSet,
  ReasonInvalidValue,
  ReasonKillSwitchReleaseFailed,
  KillSwitchConnected,
  KillSwitchOff,
  ReasonNotFound,
  ReasonPresetNameTaken,
  ReasonAdvancedOnly,
  ReasonUnknownPreset,
} from './core-types'
import { createStubBackup, type StubBackup } from './stubBackup'
import { createStubCatalog } from './stubCatalog'
import { checkDnsObject, checkDnsSettings } from './stubDns'
import { createStubConnection } from './stubConnection'
import { createStubEndpoints } from './stubEndpoints'
import { builtins, foundation, standardPreset } from './stubExamples'
import { createStubOtp } from './stubOtp'
import { checkRules, readLists, stubRunningPrograms, writeLists } from './stubPresets'
import { createStubProcess, type StubCore, type StubEngine, type StubHost } from './stubProcess'
import { decodeLink, encodeLink, presetJSON } from './stubProfiles'
import { stubQrEncode, stubQrRead, stubQrScan } from './stubQr'
import { failed, type StubMethods } from './stubRpc'
import { debugSettings, defaultSettings, noWarpDevice, patchSettings, settingsView } from './stubSettings'
import { createStubStats } from './stubStats'
import { createStubUpdates } from './stubUpdates'

/**
 * A core in memory for the interface alone: Vite in a browser, Vitest and Playwright.
 * It follows the rules of the Go engine closely enough for screens and tests, not for real traffic.
 */
export function createStubCore(): StubCore {
  return createStubProcess(createEngine)
}

function createEngine(host: StubHost): StubEngine {
  const { emit } = host
  let settings = { ...defaultSettings }
  let copies: PresetCopy[] = []
  // What a Poros leaves outside its folder: a shortcut of the archive and the network of a TUN that ran.
  let traces: CleanupItem[] = [
    { kind: CleanupShortcuts, count: 1 },
    { kind: CleanupNetworks, count: 1, rights: true },
  ]
  let serial = 1
  const restored = new Set<string>()
  function nextId(): string {
    while (restored.delete(String(serial))) serial++
    return String(serial++)
  }
  const otp = createStubOtp((codes) => emit(EventOTPChanged, codes), nextId)
  const endpoints = createStubEndpoints((list) => emit(EventEndpointsChanged, list), nextId)
  const catalog = createStubCatalog({
    nextId,
    get selected() { return settings.server },
    select(server, announce) {
      if (settings.server === server) return announce()
      const previous = settings
      settings = { ...settings, server }
      announce()
      emit(EventSettingsChanged, settingsView(settings))
      session.settingsChanged(previous)
    },
    edited(ids) {
      session.refresh(ids.some((id) => session.active.servers.includes(id)))
    },
  }, emit)
  const presetList = (): Preset[] => [
    ...builtins.map(({ inherited: _, ...preset }) => preset),
    ...copies.map((c) => ({ id: c.id, name: c.name, builtin: false, basedOn: c.basedOn, advanced: c.advanced, rules: c.rules.length })),
  ]
  const session = createStubConnection({
    get settings() { return settings },
    get elevated() { return host.elevated },
    get servers() { return catalog.servers },
    profiles: catalog.profiles,
    get group() { return catalog.selectedGroup },
    get endpointIds() { return endpoints.on().map((entry) => entry.id) },
  }, emit)
  const stats = createStubStats(() => session.connection, () => settings.stats, () => catalog.servers)
  const updates = createStubUpdates(emit)
  let killSwitchMigrated = false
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
      id: draft.id || nextId(),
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

  function restore(file: StubBackup, chosen: string[]): void {
    if (session.connection.state !== ConnectionIdle) session.stop()
    if (session.guardUnknown) throw failed(ReasonKillSwitchReleaseFailed, 'stop to confirm the previous guard state')

    if (chosen.includes('profiles')) {
      catalog.restore(file)
      for (const group of file.groups ?? []) restored.add(group.id)
      for (const { server } of file.servers ?? []) restored.add(server.id)
    }
    if (chosen.includes('routing')) {
      copies = file.presets ?? []
      endpoints.replace(file.endpoints ?? [])
      for (const preset of copies) restored.add(preset.id)
      for (const endpoint of file.endpoints ?? []) restored.add(endpoint.id)
    }
    if (chosen.includes('otp')) {
      otp.replace(file.otp ?? [])
      for (const code of file.otp ?? []) restored.add(code.id)
    }
    const next = chosen.includes('settings') && file.settings ? { ...defaultSettings, ...file.settings } : { ...settings }
    next.onboardingDone ||= settings.onboardingDone
    if (next.killSwitch === 'always') {
      killSwitchMigrated = true
      next.killSwitch = KillSwitchConnected
    }
    if (!presetList().some((p) => p.id === next.preset)) next.preset = 'all'
    if (next.server && !catalog.servers.some((s) => s.id === next.server)) next.server = ''
    const previous = settings
    settings = next
    emit(EventSettingsChanged, settingsView(settings))
    session.settingsChanged(previous)
    catalog.announce()
    emit(EventPresetsChanged, presetList())
    endpoints.announce()
    otp.announce()
  }

  const methods: StubMethods = {
    ...session.methods,
    ...updates.methods,
    ...catalog.methods,
    ...stats,
    ...createStubBackup(() => ({ ...catalog.snapshot(), presets: copies, settings, endpoints: endpoints.all, otp: otp.all }), restore),
    [MethodAppInfo]: () => ({
      killSwitchMigrated, profileProtection: host.profileProtection,
      singBox: 'stub', xray: 'stub', dataDir: 'browser', elevated: host.elevated,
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
      if (next.server && !catalog.servers.some((s) => s.id === next.server)) throw failed(ReasonNotFound, `there is no server "${next.server}"`)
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
      traces = traces.filter((trace) => trace.rights && !host.elevated)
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
    methods,
    get needsStop() { return session.needsStop },
    restart(stop) {
      catalog.stop()
      updates.restart()
      if (stop) session.disarm()
      session.restart()
    },
    syncBlock: session.syncBlock,
    loseGuard: session.loseGuard,
    browserLogin: session.browserLogin,
  }
}
