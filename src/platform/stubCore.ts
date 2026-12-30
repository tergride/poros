import type { CleanupItem } from './core-types'
import {
  CleanupLogonTask,
  CleanupNetworks,
  CleanupShortcuts,
  CleanupSystemProxy,
  ConnectionIdle,
  ConnectionRunning,
  WARPModeMASQUE,
  WARPModeWireGuard,
  EventSettingsChanged,
  EventOTPChanged,
  EventEndpointsChanged,
  MethodAppDebugInfo,
  MethodAppInfo,
  MethodAppAcknowledgeConnectionMode,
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
  MethodWARPRegister,
  MethodProgramsRunning,
  MethodSettingsGet,
  MethodSettingsReveal,
  SecretMASQUE,
  SecretProxyPassword,
  SecretWireGuard,
  MethodSettingsSet,
  ReasonInvalidValue,
  ReasonKillSwitchReleaseFailed,
  ReasonTunTaken,
  KillSwitchConnected,
  KillSwitchOff,
  ReasonNotFound,
  ReasonUnknownPreset,
} from './core-types'
import { createStubBackup, type StubBackup } from './stubBackup'
import { createStubCatalog } from './stubCatalog'
import { checkDnsObject, checkDnsSettings } from './stubDns'
import { createStubConnection } from './stubConnection'
import { createStubEndpoints } from './stubEndpoints'
import { standardPreset } from './stubExamples'
import { createStubOtp } from './stubOtp'
import { stubRunningPrograms } from './stubPresets'
import { createStubProcess, type StubCore, type StubEngine, type StubHost } from './stubProcess'
import { stubQrEncode, stubQrRead, stubQrScan } from './stubQr'
import { createStubRouting } from './stubRouting'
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
  // What a Poros leaves outside its folder: a shortcut of the archive and the network of a TUN that ran.
  let traces: CleanupItem[] = [
    { kind: CleanupShortcuts, count: 1 },
    { kind: CleanupLogonTask, count: 1, rights: true },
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
  function select(key: 'server' | 'preset', id: string, announce: () => void): void {
    if (settings[key] === id) return announce()
    const previous = settings
    settings = { ...settings, [key]: id }
    announce()
    emit(EventSettingsChanged, settingsView(settings))
    session.settingsChanged(previous)
  }
  const catalog = createStubCatalog({
    nextId,
    get selected() { return settings.server },
    select: (server, announce) => select('server', server, announce),
    edited(ids) {
      session.refresh(ids.some((id) => session.active.servers.includes(id)))
    },
  }, emit)
  const routing = createStubRouting({
    nextId,
    get selected() { return settings.preset },
    select: (preset, announce) => select('preset', preset, announce),
    edited(id) {
      session.refresh(id === session.active.preset)
    },
  }, emit)
  const session = createStubConnection({
    get settings() { return settings },
    get elevated() { return host.elevated },
    get worker() { return !!host.service?.worker },
    get servers() { return catalog.servers },
    profiles: catalog.profiles,
    get group() { return catalog.selectedGroup },
    get endpointIds() { return endpoints.on().map((entry) => entry.id) },
  }, emit)
  const stats = createStubStats(() => session.connection, () => settings.stats, () => catalog.servers)
  const updates = createStubUpdates(emit)
  let killSwitchMigrated = false
  let connectionModeMigrated = false

  function restore(file: StubBackup, chosen: string[]): void {
    if (session.connection.state !== ConnectionIdle) session.stop()
    if (session.guardUnknown) throw failed(ReasonKillSwitchReleaseFailed, 'stop to confirm the previous guard state')

    if (chosen.includes('profiles')) {
      catalog.restore(file)
      for (const group of file.groups ?? []) restored.add(group.id)
      for (const { server } of file.servers ?? []) restored.add(server.id)
    }
    if (chosen.includes('routing')) {
      routing.replace(file.presets ?? [])
      endpoints.replace(file.endpoints ?? [])
      for (const preset of routing.copies) restored.add(preset.id)
      for (const endpoint of file.endpoints ?? []) restored.add(endpoint.id)
    }
    if (chosen.includes('otp')) {
      otp.replace(file.otp ?? [])
      for (const code of file.otp ?? []) restored.add(code.id)
    }
    const next = chosen.includes('settings') && file.settings ? { ...defaultSettings, ...file.settings } : { ...settings }
    next.onboardingDone ||= settings.onboardingDone
    if (next.tun && next.systemProxy) {
      next.systemProxy = false
      connectionModeMigrated = true
    }
    if (next.killSwitch === 'always') {
      killSwitchMigrated = true
      next.killSwitch = KillSwitchConnected
    }
    if (!routing.has(next.preset)) next.preset = standardPreset
    if (next.server && !catalog.servers.some((s) => s.id === next.server)) next.server = ''
    const previous = settings
    settings = next
    if (previous.updateBeta !== settings.updateBeta) updates.changeChannel()
    emit(EventSettingsChanged, settingsView(settings))
    session.settingsChanged(previous)
    catalog.announce()
    routing.announce()
    endpoints.announce()
    otp.announce()
  }

  const methods: StubMethods = {
    ...session.methods,
    ...updates.methods,
    ...catalog.methods,
    ...routing.methods,
    ...stats,
    ...createStubBackup(() => ({ ...catalog.snapshot(), presets: routing.copies, settings, endpoints: endpoints.all, otp: otp.all }), restore),
    [MethodAppInfo]: () => ({
      killSwitchMigrated, connectionModeMigrated, profileProtection: host.profileProtection,
      singBox: 'stub', xray: 'stub', dataDir: 'browser', elevated: host.elevated,
      canElevate: !host.service, tunSupported: true, tunRequiresElevation: !host.service, tunStrictRouteSupported: true,
      nativeGuard: !host.service, helperGuard: !!host.service, systemProxySupported: true,
      windowsTunCore: host.service ? (host.service.worker ? 'installed' : 'portable') : undefined,
      networkHelper: host.service ? (host.service.ready ? 'ready' : 'missing') : '',
      systemProxyWinInet: true, windowsFirewallPrompt: true,
      screenScanSupported: true, globalHotkeysSupported: true, urlSchemeSupported: true,
    }),
    [MethodAppAcknowledgeConnectionMode]: () => {
      connectionModeMigrated = false
      return null
    },
    [MethodAppAcknowledgeKillSwitch]: () => {
      killSwitchMigrated = false
      return null
    },
    [MethodNetworkHelper]: ({ action }) => {
      if (host.service && (action === 'install' || action === 'remove')) {
        if (host.service.worker) throw failed(ReasonTunTaken, 'network component in use')
        host.service.ready = action === 'install'
      }
      return methods[MethodAppInfo](undefined)
    },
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
      if (next.tun && next.systemProxy) throw failed(ReasonInvalidValue, 'choose either TUN or the system proxy')
      next.onboardingDone ||= settings.onboardingDone
      if (!routing.has(next.preset)) throw failed(ReasonUnknownPreset, `there is no preset "${next.preset}"`)
      if (next.server && !catalog.servers.some((s) => s.id === next.server)) throw failed(ReasonNotFound, `there is no server "${next.server}"`)
      if (![KillSwitchOff, KillSwitchConnected].includes(next.killSwitch)) {
        throw failed(ReasonInvalidValue, `killSwitch must be off or connected, not "${next.killSwitch}"`)
      }
      checkDnsSettings(next)
      const previous = settings
      settings = { ...next }
      if (previous.updateBeta !== settings.updateBeta) updates.changeChannel()
      emit(EventSettingsChanged, settingsView(settings))
      session.settingsChanged(previous)
      return settingsView(settings)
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
    [MethodCleanupRun]: () => {
      session.stop()
      if (settings.autostart) {
        settings = { ...settings, autostart: false }
        emit(EventSettingsChanged, settingsView(settings))
      }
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
