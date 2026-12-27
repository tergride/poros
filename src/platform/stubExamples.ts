import { ActionDirect, type GroupSettings, type InheritedRule, type Preset, type Server } from './core-types'

/** The settings of a new group: nothing changed, as in core/engine. */
export const noGroupSettings: GroupSettings = {
  serverAddress: '',
  frontProxy: '',
  landingProxy: '',
  userAgent: '',
  tls: '',
  http: '',
  deviceInfo: '',
  deviceId: '',
  os: '',
  osVersion: '',
  deviceModel: '',
  update: '',
  updateHours: 0,
  keepWorking: false,
  removeDuplicates: false,
  removeInsecure: false,
  test: false,
  removeUnavailable: false,
  sortByLatency: false,
}

/** The servers every subscription of the stub core holds, with the delay a test gives them. */
export const stubServers: (Omit<Server, 'id' | 'groupId' | 'latency'> & { measured: number })[] = [
  { name: '🇩🇪 Germany', protocol: 'vless', host: 'de.example.com', port: 443, country: 'DE', security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '', measured: 42 },
  { name: '🇳🇱 Netherlands', protocol: 'vless', host: 'nl.example.com', port: 443, country: 'NL', security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '', measured: 48 },
  { name: '🇫🇮 Finland', protocol: 'trojan', host: 'fi.example.com', port: 443, country: 'FI', security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '', measured: -1 },
]

const builtinRules: InheritedRule[] = [
  { name: 'Route DNS', action: 'dns', first: true },
  { name: 'Local networks', action: ActionDirect, first: false },
]
export const builtins: (Preset & { inherited: InheritedRule[] })[] = [
  { id: 'all', name: 'All traffic', builtin: true, basedOn: '', advanced: false, rules: 2, inherited: builtinRules },
  { id: 'hardened', name: 'Hardened bypass', builtin: true, basedOn: '', advanced: false, rules: 2, inherited: builtinRules },
]

/** The standard rules of a preset made from scratch, as in core/engine/presets.go. */
export const standardPreset = 'all'
export const foundation = (basedOn: string) => builtins.find((b) => b.id === (basedOn || standardPreset))

export const stubLog = [
  '2026/11/07 14:02:11 sing-box 1.15.0, Xray 26.10.21',
  '2026/11/07 14:02:13 connection: running',
  '2026/11/07 14:05:47 WARN outbound/vless[proxy]: stream reset, reconnecting',
]

const stubConnection = {
  network: 'tcp',
  protocol: 'tls',
  processPath: '',
  source: '127.0.0.1:52144',
  inbound: 'tun-in',
  outbound: 'proxy',
  rule: '',
}
export const stubConnections = [
  { ...stubConnection, id: 'c1', start: 0, process: 'chrome.exe', destination: 'www.example.com:443', upload: 120_000, download: 2_100_000 },
  { ...stubConnection, id: 'c2', start: 400, process: 'chrome.exe', destination: 'cdn.example.net:443', network: 'udp', protocol: 'quic', source: '127.0.0.1:52160', upload: 9_000, download: 310_000 },
  { ...stubConnection, id: 'c3', start: 800, process: 'telegram.exe', destination: '149.154.167.51:443', protocol: '', source: '127.0.0.1:52190', upload: 6_000, download: 48_000 },
  { ...stubConnection, id: 'c4', start: 1200, process: 'steam.exe', destination: 'cache1.example.com:443', outbound: 'direct', source: '127.0.0.1:53012', upload: 30_000, download: 9_600_000 },
  { ...stubConnection, id: 'c5', start: 1600, process: '', destination: '1.1.1.1:53', network: 'udp', protocol: 'dns', outbound: 'direct', source: '172.19.0.1:61000', upload: 200, download: 1_000 },
].map((c) => ({ ...c, processPath: c.process ? `C:\\Program Files\\${c.process}` : '' }))
