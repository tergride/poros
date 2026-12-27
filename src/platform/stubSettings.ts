import type { SettingsPatch } from './core'
import type { Settings, SettingsView, WARPDevice, WARPDeviceView } from './core-types'
import {
  DNSRoutingAuto,
  KillSwitchConnected,
  SpeedTestFull,
  TunBypassDefault,
  TunIPv4Default,
  TunIPv6Default,
  WARPModeWireGuard,
} from './core-types'

export const noWarpDevice: WARPDevice = { endpoint: '', privateKey: '', peerKey: '', addresses: '', reserved: '', serverName: '', http: '', registeredAt: 0 }

export const defaultSettings: Settings = {
  uiMode: 'simple',
  language: '',
  onboardingDone: false,
  tun: false,
  systemProxy: false,
  tunMtu: 1500,
  tunStrictRoute: true,
  tunRouting: false,
  tunIpv4: TunIPv4Default,
  tunIpv6: TunIPv6Default,
  tunBypass: TunBypassDefault,
  server: '',
  preset: 'all',
  checkIp: true,
  allowLan: false,
  proxyPort: 0,
  proxyAuth: false,
  proxyUsername: '',
  proxyPassword: '',
  latencyUrl: '',
  latencyTimeout: 3000,
  latencyConcurrency: 10,
  muxDefault: false,
  muxProtocol: 'smux',
  muxConcurrency: 8,
  fragmentDefault: false,
  fingerprintDefault: '',
  spoofDefault: false,
  spoofSni: '',
  spoofMethod: '',
  quicIdleTimeout: '',
  quicKeepAlive: '',
  quicStreamWindow: '',
  quicConnectionWindow: '',
  quicMaxStreams: 0,
  quicInitialPacketSize: 0,
  quicDisablePmtud: false,
  ntp: false,
  ntpServer: 'time.cloudflare.com',
  ntpPort: 123,
  ntpInterval: 30,
  ntpOutbound: 'direct',
  ignoreTlsErrors: false,
  xraySystemCerts: false,
  insecureDefault: false,
  stats: true,
  trafficHistory: true,
  deviceData: '',
  logLines: 500,
  updateBeta: false,
  hotkeys: { show: '', presets: '', system: '', tun: '', start: '' },
  menuKeys: { search: 'Ctrl+K', paste: 'Ctrl+V', newProfile: '', scanQr: '', updateAll: '', testGroup: '', startStop: '', reset: '', settings: '', logs: '' },
  ipv6: false,
  realityOnXray: true,
  dnsRemote: '',
  dnsDirect: '',
  dnsRouting: DNSRoutingAuto,
  fakeIp: false,
  fakeIpExceptions: '',
  fakeIpCustomDns: false,
  fakeIpDnsServers: '',
  dnsHosts: true,
  dnsAnswers: '',
  dnsCache: true,
  dnsCacheSize: 4096,
  dnsIgnoreTtl: false,
  dnsOptimistic: false,
  dnsTimeout: 10,
  dnsClientSubnet: '',
  dnsObject: '',
  addressFirst: '',
  warp: false,
  warpMode: WARPModeWireGuard,
  warpWireGuard: noWarpDevice,
  warpMasque: noWarpDevice,
  warpHosts: '',
  subscriptionAutoUpdate: true,
  subscriptionUpdateHours: 0,
  subscriptionViaProxy: false,
  subscriptionUserAgent: '',
  subscriptionTls: '',
  subscriptionHttp: '',
  speedTestMode: SpeedTestFull,
  speedTestUrl: 'https://speed.cloudflare.com/__down?bytes=25000000',
  sendDeviceInfo: false,
  showChanges: true,
  autoConnect: true,
  autostart: false,
  startMinimized: false,
  closeToTray: true,
  runAsAdmin: false,
  killSwitch: KillSwitchConnected,
  textSize: 'normal',
  updateCheck: true,
  debugLog: false,
}

function deviceView({ privateKey, ...fields }: WARPDevice): WARPDeviceView {
  return { ...fields, hasPrivateKey: !!privateKey }
}

export function settingsView({ proxyPassword, warpWireGuard, warpMasque, ...fields }: Settings): SettingsView {
  return {
    ...fields,
    hasProxyPassword: !!proxyPassword,
    warpWireGuard: deviceView(warpWireGuard),
    warpMasque: deviceView(warpMasque),
  }
}

export function patchSettings(settings: Settings, patch: SettingsPatch): Settings {
  return {
    ...settings,
    ...patch,
    warpWireGuard: { ...settings.warpWireGuard, ...patch.warpWireGuard },
    warpMasque: { ...settings.warpMasque, ...patch.warpMasque },
  }
}

export function debugSettings(settings: Settings): string {
  const hidden = new Set([
    'proxyUsername', 'dnsRemote', 'dnsDirect', 'dnsAnswers', 'dnsClientSubnet', 'dnsObject', 'fakeIpExceptions',
    'fakeIpDnsServers', 'warpWireGuard', 'warpMasque', 'warpHosts', 'deviceData', 'subscriptionUserAgent',
    'latencyUrl', 'speedTestUrl', 'spoofSni', 'ntpServer',
  ])
  return JSON.stringify(settingsView(settings), (key, value: unknown) => hidden.has(key) && value ? '(set)' : value, 2)
}
