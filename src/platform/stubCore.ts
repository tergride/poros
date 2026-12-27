import type {
  LinkInfo,
  ConnectionState,
  Group,
  GroupSettings,
  InheritedRule,
  KillSwitchState,
  NetworkState,
  Preset,
  PresetCopy,
  PresetRule,
  Server,
  ServerCheck,
  ServerForms,
  Settings,
  SkipReason,
  SubscriptionUpdate,
  UpdateState,
  WARPDevice,
  BackupInfo,
  CleanupItem,
  EndpointEntry,
  OTPEntry,
} from './core-types'
import {
  ActionBlock,
  CleanupNetworks,
  CleanupShortcuts,
  CleanupSystemProxy,
  ReasonBackupPassword,
  ReasonBackupChanged,
  ReasonBackupPasswordWrong,
  ReasonInvalidBackup,
  ActionDirect,
  ActionProxy,
  ConnectionIdle,
  ConnectionRunning,
  DNSRoutingAuto,
  TunBypassDefault,
  TunIPv4Default,
  TunIPv6Default,
  WARPModeMASQUE,
  WARPModeWireGuard,
  ConnectionStarting,
  ConnectionStopping,
  CoreSingBox,
  CoreXray,
  EventConnectionChanged,
  EventConnectionTraffic,
  EventKillSwitchChanged,
  EventNetworkChanged,
  EventPresetsChanged,
  EventServersChanged,
  EventServersIPTested,
  EventServersSpeedTested,
  EventServersTested,
  EventGroupsChanged,
  EventSettingsChanged,
  EventUpdatesChanged,
  EventOTPChanged,
  EventEndpointsChanged,
  GroupManual,
  GroupSubscription,
  LeakNone,
  LinkServer,
  MethodAppDebugInfo,
  MethodAppInfo,
  MethodAppAcknowledgeKillSwitch,
  MethodNetworkHelper,
  MethodBackupCreate,
  MethodBackupSensitiveParts,
  MethodBackupInspect,
  MethodBackupRestore,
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
  MethodConnectionsClose,
  MethodConnectionsList,
  MethodStatsNow,
  MethodStatsTraffic,
  MethodGroupsAdd,
  MethodGroupsConfigure,
  MethodGroupsList,
  MethodGroupsRemove,
  MethodGroupsRename,
  MethodKillSwitchState,
  MethodLogsGet,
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
  MethodServersClearResults,
  MethodServersIPTest,
  MethodServersResetTraffic,
  MethodServersResolve,
  MethodServersSpeedTest,
  MethodServersStopTests,
  MethodServersTest,
  MethodSettingsGet,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  MethodSubscriptionsUpdate,
  MethodUpdatesCheck,
  MethodUpdatesState,
  ReasonCheckOff,
  SpeedTestFull,
  ReasonDuplicate,
  LinkPreset,
  LinkSubscription,
  ReasonInvalidLink,
  ReasonInvalidURL,
  ReasonInvalidValue,
  KillSwitchConnected,
  KillSwitchOff,
  ReasonKillSwitchNeedsElevation,
  ReasonLoginBlocked,
  ReasonLoginCancelled,
  ReasonNeedsElevation,
  ReasonSpoofNeedsElevation,
  ReasonTestNetworkChanged,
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
  ReasonPresetNameTaken,
  ReasonAdvancedOnly,
  ReasonUnknownPreset,
  ReasonUpdateUnavailable,
  UpdateChecking,
  UpdateDownloading,
  UpdateIdle,
  UpdateReady,
} from './core-types'
import type { CoreClient, CoreError, CoreEvent, CoreEvents, CoreMethod, CoreMethods, CoreStatus } from './core'
import type { Profile } from './profile-types'
import { ProblemChainShort, ProblemF5SAML, ProblemMissing, ProblemUnknownType, ProblemXrayMuxEmpty } from './profile-types'
import stubForms from './stubForms.json'
import { checkDnsObject, checkDnsSettings } from './stubDns'
import { createStubEndpoints, partKey, readOpenVPN } from './stubEndpoints'
import { createStubOtp } from './stubOtp'
import { stubQrEncode, stubQrRead, stubQrScan } from './stubQr'
import { checkRules, readLists, stubRunningPrograms, writeLists } from './stubPresets'

const noWarpDevice: WARPDevice = { endpoint: '', privateKey: '', peerKey: '', addresses: '', reserved: '', serverName: '', http: '', registeredAt: 0 }

const defaultSettings: Settings = {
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

/** The settings of a new group: nothing changed, as in core/engine. */
const noGroupSettings: GroupSettings = {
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
const stubServers: (Omit<Server, 'id' | 'groupId' | 'latency'> & { measured: number })[] = [
  { name: '🇩🇪 Germany', protocol: 'vless', host: 'de.example.com', port: 443, country: 'DE', security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '', measured: 42 },
  { name: '🇳🇱 Netherlands', protocol: 'vless', host: 'nl.example.com', port: 443, country: 'NL', security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '', measured: 48 },
  { name: '🇫🇮 Finland', protocol: 'trojan', host: 'fi.example.com', port: 443, country: 'FI', security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '', measured: -1 },
]

const builtinRules: InheritedRule[] = [
  { name: 'Route DNS', action: 'dns', first: true },
  { name: 'Local networks', action: ActionDirect, first: false },
]
const builtins: (Preset & { inherited: InheritedRule[] })[] = [
  { id: 'all', name: 'All traffic', builtin: true, basedOn: '', advanced: false, rules: 2, inherited: builtinRules },
  { id: 'hardened', name: 'Hardened bypass', builtin: true, basedOn: '', advanced: false, rules: 2, inherited: builtinRules },
]

/** The standard rules of a preset made from scratch, as in core/engine/presets.go. */
const standardPreset = 'all'
const foundation = (basedOn: string) => builtins.find((b) => b.id === (basedOn || standardPreset))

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

const stubLog = [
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
const stubConnections = [
  { ...stubConnection, id: 'c1', start: 0, process: 'chrome.exe', destination: 'www.example.com:443', upload: 120_000, download: 2_100_000 },
  { ...stubConnection, id: 'c2', start: 400, process: 'chrome.exe', destination: 'cdn.example.net:443', network: 'udp', protocol: 'quic', source: '127.0.0.1:52160', upload: 9_000, download: 310_000 },
  { ...stubConnection, id: 'c3', start: 800, process: 'telegram.exe', destination: '149.154.167.51:443', protocol: '', source: '127.0.0.1:52190', upload: 6_000, download: 48_000 },
  { ...stubConnection, id: 'c4', start: 1200, process: 'steam.exe', destination: 'cache1.example.com:443', outbound: 'direct', source: '127.0.0.1:53012', upload: 30_000, download: 9_600_000 },
  { ...stubConnection, id: 'c5', start: 1600, process: '', destination: '1.1.1.1:53', network: 'udp', protocol: 'dns', outbound: 'direct', source: '172.19.0.1:61000', upload: 200, download: 1_000 },
].map((c) => ({ ...c, processPath: c.process ? `C:\\Program Files\\${c.process}` : '' }))
const closedConnections = new Set<string>()
const startedAt = Date.now()

const presetLinkPrefix = 'poros://route/'

const backupParts = ['profiles', 'routing', 'settings', 'otp']

/** A backup as the stub writes it: as the core's, but servers with their profiles side by side. */
interface StubBackup {
  kind: string
  v: number
  version: string
  created: number
  parts: string[]
  groups?: Group[]
  servers?: { server: Server; profile: Profile }[]
  presets?: PresetCopy[]
  endpoints?: EndpointEntry[]
  settings?: Settings
  otp?: OTPEntry[]
}

/** A backup sealed with a password, as the stub writes it: the file and its password side by side, unlike the core. */
interface StubSealed {
  kind: string
  v: number
  sealed: { password: string; data: string }
}

function readBackup(text: string, password?: string): StubBackup {
  let file: StubBackup
  try {
    file = JSON.parse(text) as StubBackup
    const sealed = (file as Partial<StubSealed>).sealed
    if (sealed) {
      if (!password) throw failed(ReasonBackupPassword, 'the backup is sealed with a password')
      if (password !== sealed.password) throw failed(ReasonBackupPasswordWrong, 'the password does not open the backup')
      file = JSON.parse(sealed.data) as StubBackup
    }
  } catch (error) {
    if (error instanceof SyntaxError) throw failed(ReasonInvalidBackup, 'the file is no JSON of a backup')
    throw error
  }
  if (file?.kind !== 'poros-backup' || file.v !== 1) throw failed(ReasonInvalidBackup, 'the file is no backup of Poros')
  return file
}

function backupInfo(file: StubBackup): BackupInfo {
  return {
    created: file.created,
    version: file.version,
    parts: file.parts,
    groups: file.groups?.length ?? 0,
    servers: file.servers?.length ?? 0,
    presets: file.presets?.length ?? 0,
    endpoints: file.endpoints?.length ?? 0,
    codes: file.otp?.length ?? 0,
  }
}

function failed(reason: string, message: string): CoreError {
  return { code: 1, message, data: { reason } }
}

/** What a link or a file of a preset holds, as the engine writes it: what is unset left out, as undefined. */
function presetJSON(copy: PresetCopy) {
  return {
    kind: 'poros-preset',
    v: 1,
    based_on: copy.basedOn || undefined,
    name: copy.name,
    advanced: copy.advanced || undefined,
    rules: copy.rules.map((rule) => ({ name: rule.name || undefined, conditions: rule.conditions, invert: rule.invert || undefined, off: rule.off || undefined, action: rule.action })),
    dns: copy.dns || undefined,
    direct_dns: copy.directDns || undefined,
    default: copy.default || undefined,
  }
}

/**
 * The link not compressed, unlike the engine's: the compression streams of a browser are asynchronous, and a link of
 * plain JSON reads in the engine too.
 */
function encodeLink(copy: PresetCopy): string {
  return presetLinkPrefix + encodeBase64(JSON.stringify(presetJSON(copy)))
}

function encodeBase64(data: string): string {
  const base64 = btoa(String.fromCharCode(...new TextEncoder().encode(data)))
  return base64.replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
}

/** A link, or the text of a preset file, which is its JSON. */
function decodeLink(link: string): PresetCopy {
  const text = link.trim()
  const file = text.startsWith('{')
  if (!file && !text.toLowerCase().startsWith(presetLinkPrefix)) {
    throw failed(ReasonInvalidLink, `a preset link starts with ${presetLinkPrefix}`)
  }
  try {
    const base64 = text.slice(presetLinkPrefix.length).replaceAll('-', '+').replaceAll('_', '/')
    const json = file ? text : new TextDecoder().decode(Uint8Array.from(atob(base64), (c) => c.charCodeAt(0)))
    const data = JSON.parse(json) as Record<string, unknown>
    const known = ['kind', 'v', 'based_on', 'name', 'advanced', 'rules', 'dns', 'direct_dns', 'default']
    if (data.kind !== 'poros-preset' || data.v !== 1 || Object.keys(data).some((key) => !known.includes(key))) throw new Error()
    return {
      id: '',
      builtin: false,
      basedOn: String(data.based_on ?? ''),
      name: String(data.name ?? ''),
      advanced: data.advanced === true,
      rules: ((data.rules as Partial<PresetRule>[] | undefined) ?? []).map((rule) => ({ name: '', invert: false, off: false, ...rule }) as PresetRule),
      dns: String(data.dns ?? ''),
      directDns: String(data.direct_dns ?? ''),
      default: String(data.default ?? ''),
      inherited: [],
    }
  } catch {
    throw failed(ReasonInvalidLink, 'the link holds no Poros preset')
  }
}

function decodeBase64(data: string): string {
  const bytes = Uint8Array.from(atob(data.replaceAll('-', '+').replaceAll('_', '/')), (c) => c.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

/** A poros://add/ link holds the profile as JSON in base64url; null for anything else. */
function readPorosLink(data: string): Profile | null {
  try {
    const profile = JSON.parse(decodeBase64(data.trim())) as Profile
    return validProfile(profile) ? profile : null
  } catch {
    return null
  }
}

// The profiles Poros makes up have no address of their own.
const compoundTypes = ['chain', 'custom', 'direct']

/** Enough of profile.Validate for the screens: a type with its part, an address and a port. */
function validProfile(p: Profile): boolean {
  const part = (p as unknown as Record<string, unknown>)[partKey(p.type)]
  if (typeof part !== 'object' || part === null) return false
  return compoundTypes.includes(p.type) || (!!p.server?.trim() && p.server_port >= 1 && p.server_port <= 65535)
}

/** The forms of core/profile/fields.go, which TestStubForms in core/engine keeps the same. */
const forms = stubForms as ServerForms

/** The rules of servers.check as far as screens need them. */
function checkProfile(p: Profile): ServerCheck {
  const vless = p.vless
  const verification = vless?.tls?.use_system_ca || vless?.tls?.reality?.mldsa65_verify || vless?.tls?.verify_peer_cert_by_name?.length
  const mux = vless?.xray_multiplex
  const xray = mux?.enabled || vless?.flow === 'xtls-rprx-vision-udp443' || verification || vless?.encryption || vless?.transport?.type === 'xhttp'
  const core = xray ? CoreXray : CoreSingBox
  if (!forms.forms.some((f) => f.type === p.type)) {
    return { core, problem: { reason: ProblemUnknownType, value: p.type, text: `unknown server type "${p.type}"` }, link: '' }
  }
  if (!validProfile(p)) return { core, problem: { reason: ProblemMissing, field: 'server', text: 'the server address is missing' }, link: '' }
  if (mux?.enabled && !mux.max_inner_conns && !mux.xudp_max_inner_conns) {
    return { core, problem: { reason: ProblemXrayMuxEmpty, field: 'xrayMux.enabled', text: 'enable at least one TCP or XUDP pool' }, link: '' }
  }
  if (p.openconnect?.saml && (p.openconnect.flavor !== 'f5' || p.openconnect.insecure)) {
    return { core, problem: { reason: ProblemF5SAML, field: 'openconnect.saml', text: 'SAML needs F5 with certificate verification' }, link: '' }
  }
  if (p.type === 'chain' && (p.chain?.servers?.length ?? 0) < 2) {
    return { core, problem: { reason: ProblemChainShort, field: 'chain.servers', text: 'a chain needs at least two servers' }, link: '' }
  }
  const shared = Object.values(shareSchemes).includes(p.type)
  return { core, link: p.type === 'chain' ? '' : shared ? writeShareLink(p) : 'poros://add/' + encodeBase64(JSON.stringify(p)) }
}

const shareSchemes: Record<string, string> = {
  vless: 'vless',
  vmess: 'vmess',
  trojan: 'trojan',
  ss: 'shadowsocks',
  hysteria2: 'hysteria2',
  hy2: 'hysteria2',
  tuic: 'tuic',
  socks: 'socks',
  anytls: 'anytls',
  wireguard: 'wireguard',
  wg: 'wireguard',
  hysteria: 'hysteria',
  'naive+https': 'naive',
  'naive+quic': 'naive',
  ssh: 'ssh',
  snell: 'snell',
}

/** A throne://add/ link holds a sing-box outbound with the name as its tag. */
function readThroneLink(data: string): Profile | null {
  try {
    const { tag, type, server, server_port: port, ...rest } = JSON.parse(decodeBase64(data.trim())) as Record<string, unknown>
    if (!Object.values(shareSchemes).includes(type as string)) return null
    const profile = { type, name: tag ?? '', server, server_port: port, [type as string]: rest } as unknown as Profile
    return validProfile(profile) ? profile : null
  } catch {
    return null
  }
}

/** A share link the stub reads back: the scheme, the address and the name, as readShareLink needs. */
function writeShareLink(p: Profile): string {
  const scheme = Object.keys(shareSchemes).find((key) => shareSchemes[key] === p.type)!
  const host = p.server.includes(':') ? `[${p.server}]` : p.server
  const tls = p.vless?.tls
  if (tls?.use_system_ca || p.vless?.xray_multiplex) return 'poros://add/' + encodeBase64(JSON.stringify(p))
  if (p.vless && tls && (p.vless.flow || tls.verify_peer_cert_by_name?.length || tls.reality?.mldsa65_verify)) {
    const url = new URL(`vless://${host}:${p.server_port}`)
    url.username = p.vless.uuid
    url.hash = p.name ?? ''
    url.searchParams.set('security', tls.reality?.enabled ? 'reality' : 'tls')
    if (p.vless.flow) url.searchParams.set('flow', p.vless.flow)
    if (tls.server_name) url.searchParams.set('sni', tls.server_name)
    if (tls.reality?.public_key) url.searchParams.set('pbk', tls.reality.public_key)
    if (tls.reality?.mldsa65_verify) url.searchParams.set('pqv', tls.reality.mldsa65_verify)
    if (tls.verify_peer_cert_by_name?.length) url.searchParams.set('vcn', tls.verify_peer_cert_by_name.join(','))
    return url.href
  }
  return `${scheme}://${host}:${p.server_port}` + (p.name ? '#' + encodeURIComponent(p.name) : '')
}

/** A share link read as far as the stub needs: the scheme gives the protocol, the fragment the name. */
function readShareLink(line: string): Profile | null {
  if (line.toLowerCase().startsWith('poros://add/')) return readPorosLink(line.slice('poros://add/'.length))
  if (line.toLowerCase().startsWith('throne://add/')) return readThroneLink(line.slice('throne://add/'.length))
  try {
    const url = new URL(line)
    const type = shareSchemes[url.protocol.slice(0, -1).toLowerCase()]
    if (!type || !url.hostname || !url.port) return null
    const name = decodeURIComponent(url.hash.slice(1))
    const q = url.searchParams
    if (type === 'vless' && (q.get('pqv') || q.get('vcn') || q.get('flow'))) {
      const reality = q.get('security') === 'reality'
      return {
        type, name, server: url.hostname, server_port: Number(url.port),
        vless: {
          uuid: url.username,
          flow: q.get('flow') || undefined,
          tls: {
            enabled: true,
            server_name: q.get('sni') || undefined,
            verify_peer_cert_by_name: q.get('vcn')?.split(',').map((s) => s.trim()).filter(Boolean),
            reality: reality ? { enabled: true, public_key: q.get('pbk') || '', mldsa65_verify: q.get('pqv') || '' } : undefined,
          },
        },
      }
    }
    return { type, name, server: url.hostname, server_port: Number(url.port), [type]: {} }
  } catch {
    return null
  }
}

const regional = (c: string | undefined) => c !== undefined && c.codePointAt(0)! >= 0x1f1e6 && c.codePointAt(0)! <= 0x1f1ff

const noMeasures = { security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '' }

/** The view of a server, as serverRecord.view in core/engine/servers.go; the stub knows only SOCKS as insecure. */
function serverOf(p: Profile, id: string, groupId: string): Server {
  const name = p.name?.trim() || (compoundTypes.includes(p.type) ? p.type : p.server + ':' + p.server_port)
  const flag = [...name].slice(0, 2)
  const country = regional(flag[0]) && regional(flag[1]) ? flag.map((c) => String.fromCharCode(c.codePointAt(0)! - 0x1f1e6 + 65)).join('') : ''
  const security = p.type === 'socks' ? 'none' : ''
  return { id, groupId, name, protocol: p.type, host: p.server, port: p.server_port, country, latency: 0, ...noMeasures, security }
}

// As core/engine/secrets.go: a secret saved on another computer stays lost while its field is empty.
function stillLost(need: string[] | undefined, p: Profile): string[] | undefined {
  const kept = (need ?? []).filter((name) => {
    let value: unknown = p
    for (const key of name.split('.')) value = (value as Record<string, unknown> | null | undefined)?.[key]
    return value === undefined || value === null || value === ''
  })
  return kept.length > 0 ? kept : undefined
}

function lostSecrets(server: Server): CoreError {
  return failed(ReasonSecretsLost, `${server.name} was saved on another computer, and its secrets cannot be read here`)
}

/** The rules of core/engine/links.go: nothing is added, the link is only read. */
function parseOutsideLink(link: string): LinkInfo {
  const match = /^(poros|throne):\/\/([^/]*)\/?(.*)$/i.exec(link.trim())
  if (!match) throw failed(ReasonInvalidLink, 'not a poros:// link')
  const [, scheme = '', command = '', data = ''] = match
  switch (command.toLowerCase()) {
    case 'addsub': {
      let text = data.trim()
      if (!/^https?:\/\//i.test(text)) {
        try {
          text = decodeBase64(text).trim()
        } catch {
          throw failed(ReasonInvalidLink, 'the subscription link is damaged')
        }
      }
      const cut = text.indexOf('#')
      const url = cut < 0 ? text : text.slice(0, cut)
      let name = cut < 0 ? '' : text.slice(cut + 1)
      try {
        name = decodeURIComponent(name)
      } catch {
        // A name that is not escaped stays as it is.
      }
      if (!/^https?:\/\/[^/\s]/i.test(url)) {
        if (/^[a-z][a-z0-9+.-]*:\/\/\S/i.test(url)) {
          throw failed(ReasonSingleServer, 'this is a link to one server, not a subscription')
        }
        throw failed(ReasonInvalidURL, 'a subscription link starts with http:// or https://')
      }
      return { kind: LinkSubscription, url, name: name.trim() }
    }
    case 'add': {
      const profile = scheme.toLowerCase() === 'poros' ? readPorosLink(data) : readThroneLink(data)
      if (!profile) throw failed(ReasonInvalidLink, `the ${scheme.toLowerCase()}://add/ link is damaged`)
      return { kind: LinkServer, url: '', name: '', server: serverOf(profile, '', ''), profile }
    }
    case 'route':
      if (scheme.toLowerCase() !== 'poros') throw failed(ReasonInvalidLink, 'Throne routing profiles are not Poros presets')
      return { kind: LinkPreset, url: '', name: '', preset: decodeLink(presetLinkPrefix + data) }
  }
  throw failed(ReasonInvalidLink, 'unknown poros:// link')
}

/**
 * A core in memory for the interface alone: Vite in a browser, Vitest and Playwright.
 * It follows the rules of the Go engine closely enough for screens and tests, not for real traffic.
 */
export function createStubCore(): CoreClient {
  let settings = { ...defaultSettings }
  let groups: Group[] = []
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
  let latencyRun = 0
  let nextId = 1
  const handlers = new Map<string, Set<(params: never) => void>>()
  const statusHandlers = new Set<(status: CoreStatus) => void>()
  const emit = <E extends CoreEvent>(event: E, params: CoreEvents[E]) =>
    handlers.get(event)?.forEach((handler) => handler(params as never))
  const otp = createStubOtp((codes) => emit(EventOTPChanged, codes), () => String(nextId++))
  const endpoints = createStubEndpoints((list) => emit(EventEndpointsChanged, list), () => String(nextId++))
  const sensitiveParts = () => {
    const parts: string[] = []
    if (servers.length || groups.some((group) => group.url)) parts.push('profiles')
    if (endpoints.all().length) parts.push('routing')
    const credentials = [settings.latencyUrl, settings.speedTestUrl].some((link) => {
      try {
        const url = new URL(link)
        return !!(url.username || url.password)
      } catch {
        return false
      }
    })
    if (credentials || settings.dnsObject || settings.proxyPassword || settings.warpWireGuard.privateKey || settings.warpMasque.privateKey) {
      parts.push('settings')
    }
    if (otp.all().length) parts.push('otp')
    return parts
  }
  // As core/engine/groups.go: subscriptions first, each kind in the order it was added; each counts its servers.
  const groupList = (): Group[] =>
    [...groups]
      .sort((a, b) => Number(a.kind === GroupManual) - Number(b.kind === GroupManual) || a.addedAt - b.addedAt)
      .map((g) => ({ ...g, servers: servers.filter((s) => s.groupId === g.id).length }))
  const changed = (...ids: string[]) => {
    emit(EventGroupsChanged, groupList())
    for (const groupId of ids) emit(EventServersChanged, { groupId })
  }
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
  const newGroup = (name: string): Group => ({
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
  const arm = (): boolean => {
    if (settings.tun && !status.elevated) {
      setBlock({ on: true, full: false, compatible: false, error: ReasonKillSwitchNeedsElevation, errorText: 'the kill switch needs administrator rights' })
      return false
    }
    // The block of Windows is there with TUN alone; a test stands in for the driver of WinDivert with window.porosWinDivert.
    const compatible = settings.tun && !!(globalThis as { porosWinDivert?: boolean }).porosWinDivert
    setBlock({ on: true, full: false, compatible, error: '', errorText: '' })
    return true
  }
  const disarm = () => setBlock({ ...noBlock })
  const syncBlock = () => {
    if (settings.killSwitch === KillSwitchOff) disarm()
    else if (connection.state === ConnectionRunning || block.on) arm()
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
  const noChanges = (group: Group): SubscriptionUpdate => ({
    group: groupList().find((g) => g.id === group.id) ?? { ...group },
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
    emit(EventSettingsChanged, { ...settings })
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
      return parsed.hostname
    } catch {
      if (/^[a-z][a-z0-9+.-]*:\/\/\S/i.test(link)) {
        throw failed(ReasonSingleServer, 'this is a link to one server, not a subscription')
      }
      throw failed(ReasonInvalidURL, 'a subscription link starts with http:// or https://')
    }
  }

  const methods: { [M in CoreMethod]: (params: CoreMethods[M]['params']) => CoreMethods[M]['result'] } = {
    [MethodAppInfo]: () => ({
      killSwitchMigrated,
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
    [MethodAppDebugInfo]: () => {
      const shown = { ...settings, proxyPassword: '', fakeIpExceptions: '', fakeIpDnsServers: '' }
      return `Poros stub\nsing-box stub, Xray stub\nSettings: ${JSON.stringify(shown, null, 2)}\n`
    },
    [MethodSettingsGet]: () => ({ ...settings }),
    [MethodSettingsSet]: (patch) => {
      const next = { ...settings, ...patch }
      next.onboardingDone ||= settings.onboardingDone
      if (!presetList().some((p) => p.id === next.preset)) throw failed(ReasonUnknownPreset, `there is no preset "${next.preset}"`)
      if (next.server && !servers.some((s) => s.id === next.server)) throw failed(ReasonNotFound, `there is no server "${next.server}"`)
      if (![KillSwitchOff, KillSwitchConnected].includes(next.killSwitch)) {
        throw failed(ReasonInvalidValue, `killSwitch must be off or connected, not "${next.killSwitch}"`)
      }
      checkDnsSettings(next)
      const previous = settings.killSwitch
      settings = { ...next }
      emit(EventSettingsChanged, { ...settings })
      refreshConnection()
      if (settings.killSwitch !== previous) setTimeout(syncBlock, 0)
      return { ...settings }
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
      const sub: Group = {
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
    [MethodSubscriptionsUpdate]: ({ id }) => {
      const group = find(id)
      if (group.kind === GroupManual) throw failed(ReasonInvalidValue, `the group "${id}" is no subscription`)
      if (group.need?.length) throw failed(ReasonSecretsLost, 'the link of the subscription was saved on another computer, and it cannot be read here')
      const sub = { ...group, updatedAt: Date.now() }
      groups = groups.map((g) => (g.id === id ? sub : g))
      // The provider brings its servers whole, their secrets with them.
      servers = servers.map(({ need, ...s }) => (s.groupId === id ? s : { ...s, ...(need && { need }) }))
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
      let group: Group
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
    [MethodServersTest]: ({ groupId, ids }) => {
      const tested = servers.filter((s) => (ids?.length ? ids.includes(s.id) : groupId === '' || s.groupId === groupId))
      const run = ++latencyRun
      setTimeout(() => {
        if (run !== latencyRun) return
        const offline = globalThis.navigator?.onLine === false
        const measurements = new Map(tested.map((s) => [s.id, offline ? 0 : (stubServers.find((item) => item.host === s.host)?.measured ?? -1)]))
        servers = servers.map((s) => ({ ...s, latency: measurements.get(s.id) ?? s.latency }))
        const results = [...measurements].map(([serverId, latency]) => ({ serverId, latency }))
        emit(EventServersTested, { results, done: true, ...(offline && { reason: ReasonTestNetworkChanged }) })
      }, 0)
      return null
    },
    [MethodServersSpeedTest]: ({ groupId, ids }) => {
      const tested = servers.filter((s) => (ids?.length ? ids.includes(s.id) : groupId === '' || s.groupId === groupId))
      setTimeout(() => {
        const results = tested.map((s) => ({ serverId: s.id, download: '84.2 Mbps', upload: '21.7 Mbps', country: s.country, error: '' }))
        servers = servers.map((s) => (tested.includes(s) ? { ...s, speedDown: '84.2 Mbps', speedUp: '21.7 Mbps' } : s))
        emit(EventServersSpeedTested, { results, done: true })
      }, 0)
      return null
    },
    [MethodServersIPTest]: ({ groupId, ids }) => {
      const tested = servers.filter((s) => (ids?.length ? ids.includes(s.id) : groupId === '' || s.groupId === groupId))
      setTimeout(() => {
        const results = tested.map((s) => ({ serverId: s.id, ip: '203.0.113.' + (Number(s.id) % 250), country: s.country, error: '' }))
        servers = servers.map((s) => {
          const result = results.find((r) => r.serverId === s.id)
          return result ? { ...s, exitIp: result.ip, exitCountry: result.country } : s
        })
        emit(EventServersIPTested, { results, done: true })
      }, 0)
      return null
    },
    [MethodServersResolve]: () => ({ resolved: 0 }),
    [MethodServersClearResults]: ({ groupId, ids }) => {
      const picked = (s: Server) => (ids?.length ? ids.includes(s.id) : groupId === '' || s.groupId === groupId)
      servers = servers.map((s) => (picked(s) ? { ...s, latency: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '' } : s))
      changed(...new Set(servers.filter(picked).map((s) => s.groupId)))
      return null
    },
    [MethodServersStopTests]: () => null,
    [MethodServersResetTraffic]: ({ groupId, ids }) => {
      const picked = (s: Server) => (ids?.length ? ids.includes(s.id) : groupId === '' || s.groupId === groupId)
      servers = servers.map((s) => (picked(s) ? { ...s, upload: 0, download: 0 } : s))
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
        emit(EventSettingsChanged, { ...settings })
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
      emit(EventSettingsChanged, { ...settings })
      return { ...settings }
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
    [MethodLinksParse]: ({ link }) => parseOutsideLink(link),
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
    [MethodBackupSensitiveParts]: sensitiveParts,
    [MethodBackupCreate]: ({ parts, password, requireNoSecrets }) => {
      if (parts.length === 0) throw failed(ReasonInvalidBackup, 'a backup needs a part')
      const has = (part: string) => parts.includes(part)
      if (requireNoSecrets && !password && sensitiveParts().some(has)) throw failed(ReasonBackupChanged, 'the backup now contains secrets')
      const file: StubBackup = {
        kind: 'poros-backup',
        v: 1,
        version: '0.1.0',
        created: Date.now(),
        parts: backupParts.filter(has),
        ...(has('profiles') ? { groups, servers: servers.map((server) => ({ server, profile: profiles.get(server.id)! })) } : {}),
        ...(has('routing') ? { presets: copies, endpoints: endpoints.all() } : {}),
        ...(has('settings') ? { settings } : {}),
        ...(has('otp') ? { otp: otp.all() } : {}),
      }
      const sealed: StubSealed | null = password ? { kind: 'poros-backup', v: 1, sealed: { password, data: JSON.stringify(file) } } : null
      return { name: `poros-backup-${new Date().toISOString().slice(0, 10)}.json`, text: JSON.stringify(sealed ?? file, null, 2) }
    },
    [MethodBackupInspect]: ({ text, password }) => backupInfo(readBackup(text, password)),
    [MethodCleanupScan]: () => ({
      items: [...(connection.state === ConnectionRunning && connection.systemProxy ? [{ kind: CleanupSystemProxy, count: 1 }] : []), ...traces],
    }),
    // As core/engine/cleanup.go: the start with Windows goes off, everything stops, what takes rights waits for them.
    [MethodCleanupRun]: () => {
      if (settings.autostart) {
        settings = { ...settings, autostart: false }
        emit(EventSettingsChanged, { ...settings })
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
    [MethodBackupRestore]: ({ text, parts, password }) => {
      const file = readBackup(text, password)
      const chosen = parts.length ? parts : file.parts
      if (chosen.some((part) => !file.parts.includes(part))) throw failed(ReasonInvalidBackup, 'the backup has no such part')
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
      emit(EventSettingsChanged, { ...settings })
      emit(EventGroupsChanged, groupList())
      emit(EventServersChanged, { groupId: '' })
      return backupInfo(file)
    },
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
        if (settings.killSwitch !== KillSwitchOff) arm()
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
    // Sample connections, their bytes growing with the time since the start.
    [MethodConnectionsList]: () => {
      if (connection.state !== ConnectionRunning || !settings.stats) return { connections: [], tracked: false }
      const seconds = (Date.now() - connection.since) / 1000
      return {
        tracked: true,
        connections: stubConnections
          .filter((c) => !closedConnections.has(c.id))
          .map((c) => ({ ...c, start: connection.since + c.start, upload: Math.round(c.upload * (1 + seconds)), download: Math.round(c.download * (1 + seconds)) })),
      }
    },
    [MethodStatsNow]: () => {
      const running = connection.state === ConnectionRunning
      const open = running && settings.stats ? stubConnections.filter((c) => !closedConnections.has(c.id)) : []
      return {
        core: running ? 'sing-box stub' : '',
        memory: 88 << 20,
        uptime: Date.now() - startedAt,
        databases: 2_200_000,
        online: true,
        network: 'Ethernet',
        throughServer: open.filter((c) => c.outbound === 'proxy').length,
        direct: open.filter((c) => c.outbound === 'direct').length,
        other: 0,
        nextSubscriptionUpdate: startedAt + (3 * 60 + 40) * 60_000,
      }
    },
    // A sample history, its days for the hours asked.
    [MethodStatsTraffic]: ({ hours }) => {
      if (!Number.isInteger(hours) || hours < 1 || hours > 2160) throw failed(ReasonInvalidValue, `hours must be from 1 to 2160, not ${hours}`)
      const days = Math.max(1, hours / 24)
      const of = (key: string, download: number, upload: number) => ({ key, download: download * days, upload: upload * days })
      return {
        profiles: servers.slice(0, 3).map((s, i) => of(s.id, [11_200, 5_100, 1_900][i]! * 2 ** 20, [1_200, 480, 210][i]! * 2 ** 20)),
        apps: [of('chrome.exe', 9_400 * 2 ** 20, 820 * 2 ** 20), of('steam.exe', 6_700 * 2 ** 20, 90 * 2 ** 20), of('telegram.exe', 1_100 * 2 ** 20, 300 * 2 ** 20)],
      }
    },
    [MethodConnectionsClose]: ({ id }) => {
      if (id && (!stubConnections.some((c) => c.id === id) || closedConnections.has(id))) throw failed(ReasonNotFound, `there is no connection "${id}"`)
      for (const c of stubConnections) if (!id || c.id === id) closedConnections.add(c.id)
      return null
    },
    [MethodNetworkCheck]: () => {
      if (!settings.checkIp) throw failed(ReasonCheckOff, 'the IP and DNS check is turned off')
      return checkNetwork()
    },
    [MethodNetworkState]: () => ({ ...network }),
    // The stub's byte of the log is the number of its lines.
    [MethodLogsGet]: ({ after }) => {
      const reset = after > stubLog.length
      return { lines: stubLog.slice(reset || after === 0 ? 0 : after), next: stubLog.length, reset }
    },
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
      latencyRun++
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
    async resetData() {
      await this.restart()
    },
    async browserLogin(id, allow) {
      if (!afterLogin || connection.login?.id !== id) return
      if (allow && settings.killSwitch !== KillSwitchOff) arm()
      setConnection(allow ? { ...afterLogin, since: Date.now() } : { ...idle, error: ReasonLoginCancelled })
    },
  }
}
