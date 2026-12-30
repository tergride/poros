import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'

import { createCoreEvents, type ShellEvent, type ShellStatus } from './coreEvents'
import type {
  AddGroup,
  AddServers,
  AddSubscription,
  AppInfo,
  BackupFile,
  BackupInfo,
  BackupParts,
  BackupRestore,
  BackupText,
  ByID,
  CleanServers,
  CleanupReport,
  ConfigureGroup,
  ConnectionList,
  StatsNow,
  TrafficHistory,
  TrafficQuery,
  ConnectionStart,
  ConnectionState,
  DNSObject,
  NetworkAction,
  Endpoint,
  EndpointEntry,
  EndpointExport,
  EndpointFile,
  EndpointMove,
  EndpointText,
  FakeIPProblem,
  Group,
  KillSwitchState,
  LinkInfo,
  LogsChunk,
  LogsQuery,
  NetworkState,
  OTPCode,
  OTPEntry,
  OTPImported,
  OTPLink,
  OTPMove,
  OTPParsed,
  OTPProblem,
  OTPText,
  OutsideLink,
  QRCode,
  QRImage,
  QRScan,
  QRText,
  Preset,
  PresetCopy,
  PresetFile,
  PresetLink,
  PresetLists,
  PresetListsInput,
  PresetListsRead,
  PresetPreview,
  PresetReplace,
  PresetRules,
  RuleProblem,
  RunningProgram,
  MoveServers,
  RenameGroup,
  SaveServer,
  Server,
  ServerCheck,
  ServerConfig,
  ServerForms,
  ServerIDs,
  ServerLinks,
  ServerProfile,
  ServersAdded,
  ServersChanged,
  ServersQuery,
  ServersIPTested,
  ServersResolved,
  ServersSpeedTested,
  ServersTested,
  SettingSecret,
  SettingsFields,
  SettingsReveal,
  SettingsView,
  WARPDevice,
  SubscriptionLink,
  SubscriptionUpdate,
  Traffic,
  UpdateState,
  WARPRegister,
} from './core-types'
import {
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
  MethodAppDebugInfo,
  MethodAppInfo,
  MethodAppAcknowledgeConnectionMode,
  MethodAppAcknowledgeKillSwitch,
  MethodNetworkHelper,
  MethodBackupCreate,
  MethodBackupSensitiveParts,
  MethodBackupInspect,
  MethodBackupRestore,
  MethodCleanupRun,
  MethodCleanupScan,
  MethodConnectionNeedsTLSConsent,
  MethodConnectionStart,
  MethodConnectionState,
  MethodConnectionStop,
  MethodConnectionsClose,
  MethodConnectionsList,
  MethodEndpointsExport,
  MethodEndpointsGet,
  MethodEndpointsImport,
  MethodEndpointsList,
  MethodEndpointsMove,
  MethodEndpointsRemove,
  MethodEndpointsSave,
  MethodStatsNow,
  MethodStatsTraffic,
  MethodGroupsAdd,
  MethodGroupsConfigure,
  MethodGroupsList,
  MethodGroupsRemove,
  MethodGroupsRename,
  MethodKillSwitchState,
  MethodLinksParse,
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
  MethodServersClone,
  MethodServersDeepLinks,
  MethodServersCheck,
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
  MethodSettingsReveal,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  MethodSubscriptionsReveal,
  MethodSubscriptionsUpdate,
  MethodUpdatesCheck,
  MethodUpdatesState,
} from './core-types'

export type SettingsPatch = Partial<SettingsFields> & {
  proxyPassword?: string
  warpWireGuard?: Partial<WARPDevice>
  warpMasque?: Partial<WARPDevice>
}

/** What each method of core/engine/api.go takes and returns. */
export interface CoreMethods {
  [MethodAppInfo]: { params: undefined; result: AppInfo }
  [MethodAppAcknowledgeConnectionMode]: { params: undefined; result: null }
  [MethodAppAcknowledgeKillSwitch]: { params: undefined; result: null }
  [MethodNetworkHelper]: { params: NetworkAction; result: AppInfo }
  [MethodAppDebugInfo]: { params: undefined; result: string }
  [MethodSettingsGet]: { params: undefined; result: SettingsView }
  [MethodSettingsReveal]: { params: SettingsReveal; result: SettingSecret }
  [MethodSettingsSet]: { params: SettingsPatch; result: SettingsView }
  [MethodGroupsList]: { params: undefined; result: Group[] }
  [MethodGroupsAdd]: { params: AddGroup; result: Group }
  [MethodGroupsConfigure]: { params: ConfigureGroup; result: Group }
  [MethodGroupsRename]: { params: RenameGroup; result: Group }
  [MethodGroupsRemove]: { params: ByID; result: null }
  [MethodSubscriptionsAdd]: { params: AddSubscription; result: SubscriptionUpdate }
  [MethodSubscriptionsReveal]: { params: ByID; result: SubscriptionLink }
  [MethodSubscriptionsUpdate]: { params: ByID; result: SubscriptionUpdate }
  [MethodServersList]: { params: ServersQuery; result: Server[] }
  [MethodServersAdd]: { params: AddServers; result: ServersAdded }
  [MethodServersGet]: { params: ByID; result: ServerProfile }
  [MethodServersSave]: { params: SaveServer; result: Server }
  [MethodServersRemove]: { params: ServerIDs; result: null }
  [MethodServersClone]: { params: ServerIDs; result: ServerIDs }
  [MethodServersMove]: { params: MoveServers; result: ServerIDs }
  [MethodServersLinks]: { params: ServerIDs; result: ServerLinks }
  [MethodServersDeepLinks]: { params: ServerIDs; result: ServerLinks }
  [MethodServersExport]: { params: ByID; result: ServerConfig }
  [MethodServersForms]: { params: undefined; result: ServerForms }
  [MethodServersCheck]: { params: SaveServer; result: ServerCheck }
  [MethodServersTest]: { params: ServersQuery; result: null }
  [MethodServersSpeedTest]: { params: ServersQuery; result: null }
  [MethodServersIPTest]: { params: ServersQuery; result: null }
  [MethodServersResolve]: { params: ServersQuery; result: ServersResolved }
  [MethodServersClearResults]: { params: ServersQuery; result: null }
  [MethodServersStopTests]: { params: undefined; result: null }
  [MethodServersResetTraffic]: { params: ServersQuery; result: null }
  [MethodServersClean]: { params: CleanServers; result: ServerIDs }
  [MethodPresetsList]: { params: undefined; result: Preset[] }
  [MethodPresetsGet]: { params: ByID; result: PresetCopy }
  [MethodPresetsSave]: { params: PresetCopy; result: Preset }
  [MethodPresetsRemove]: { params: ByID; result: null }
  [MethodPresetsExport]: { params: ByID; result: PresetLink }
  [MethodPresetsFile]: { params: ByID; result: PresetFile }
  [MethodPresetsImport]: { params: PresetLink; result: Preset }
  [MethodPresetsRead]: { params: PresetLink; result: PresetPreview }
  [MethodPresetsReplace]: { params: PresetReplace; result: Preset }
  [MethodPresetsCheck]: { params: PresetRules; result: PresetRules }
  [MethodDNSCheck]: { params: DNSObject; result: null }
  [MethodWARPRegister]: { params: WARPRegister; result: SettingsView }
  [MethodPresetsWriteLists]: { params: PresetRules; result: PresetLists }
  [MethodPresetsReadLists]: { params: PresetListsInput; result: PresetListsRead }
  [MethodProgramsRunning]: { params: undefined; result: RunningProgram[] }
  [MethodLinksParse]: { params: OutsideLink; result: LinkInfo }
  [MethodConnectionNeedsTLSConsent]: { params: undefined; result: boolean }
  [MethodConnectionStart]: { params: ConnectionStart | undefined; result: ConnectionState }
  [MethodConnectionStop]: { params: undefined; result: ConnectionState }
  [MethodConnectionsList]: { params: undefined; result: ConnectionList }
  [MethodConnectionsClose]: { params: ByID; result: null }
  [MethodStatsNow]: { params: undefined; result: StatsNow }
  [MethodStatsTraffic]: { params: TrafficQuery; result: TrafficHistory }
  [MethodConnectionState]: { params: undefined; result: ConnectionState }
  [MethodNetworkCheck]: { params: undefined; result: NetworkState }
  [MethodNetworkState]: { params: undefined; result: NetworkState }
  [MethodLogsGet]: { params: LogsQuery; result: LogsChunk }
  [MethodKillSwitchState]: { params: undefined; result: KillSwitchState }
  [MethodUpdatesState]: { params: undefined; result: UpdateState }
  [MethodUpdatesCheck]: { params: undefined; result: UpdateState }
  [MethodOTPList]: { params: undefined; result: OTPCode[] }
  [MethodOTPGet]: { params: ByID; result: OTPEntry }
  [MethodOTPParse]: { params: OTPText; result: OTPParsed }
  [MethodOTPImport]: { params: OTPText; result: OTPImported }
  [MethodOTPSave]: { params: OTPEntry; result: OTPEntry }
  [MethodOTPRemove]: { params: ByID; result: null }
  [MethodOTPMove]: { params: OTPMove; result: null }
  [MethodOTPCode]: { params: ByID; result: OTPCode }
  [MethodOTPLink]: { params: ByID; result: OTPLink }
  [MethodQREncode]: { params: QRText; result: QRCode }
  [MethodQRScan]: { params: undefined; result: QRScan }
  [MethodQRRead]: { params: QRImage; result: QRScan }
  [MethodBackupCreate]: { params: BackupParts; result: BackupFile }
  [MethodBackupSensitiveParts]: { params: undefined; result: string[] }
  [MethodBackupInspect]: { params: BackupText; result: BackupInfo }
  [MethodBackupRestore]: { params: BackupRestore; result: BackupInfo }
  [MethodEndpointsList]: { params: undefined; result: Endpoint[] }
  [MethodEndpointsGet]: { params: ByID; result: EndpointEntry }
  [MethodEndpointsSave]: { params: EndpointEntry; result: Endpoint }
  [MethodEndpointsRemove]: { params: ByID; result: null }
  [MethodEndpointsMove]: { params: EndpointMove; result: null }
  [MethodEndpointsExport]: { params: EndpointExport; result: EndpointFile }
  [MethodEndpointsImport]: { params: EndpointText; result: Endpoint }
  [MethodCleanupScan]: { params: undefined; result: CleanupReport }
  [MethodCleanupRun]: { params: undefined; result: CleanupReport }
}

export interface CoreEvents {
  [EventSettingsChanged]: SettingsView
  [EventGroupsChanged]: Group[]
  [EventServersChanged]: ServersChanged
  [EventServersTested]: ServersTested
  [EventServersSpeedTested]: ServersSpeedTested
  [EventServersIPTested]: ServersIPTested
  [EventPresetsChanged]: Preset[]
  [EventConnectionChanged]: ConnectionState
  [EventConnectionTraffic]: Traffic
  [EventNetworkChanged]: NetworkState
  [EventKillSwitchChanged]: KillSwitchState
  [EventUpdatesChanged]: UpdateState
  [EventOTPChanged]: OTPCode[]
  [EventEndpointsChanged]: Endpoint[]
}

export type CoreMethod = keyof CoreMethods
export type CoreEvent = keyof CoreEvents

export type ProfileIssue =
  | 'profile_choice' | 'profile_locked' | 'profile_password'
  | 'profile_unavailable' | 'profile_changed' | 'profile_write'

export function isProfileIssue(reason?: CoreStatus['reason']): reason is ProfileIssue {
  return reason?.startsWith('profile_') === true
}

export type ProtectionMode = { mode: 'plain' } | { mode: 'password'; password: string }
export type ProfileAccess =
  | { action: 'unlock'; password: string }
  | ({ action: 'migrate' } & ProtectionMode)
  | ({ action: 'change'; stop: boolean } & ProtectionMode)

export interface CoreStatus {
  state: 'starting' | 'ready' | 'down'
  /** Present when the native shell identifies each supervised process. */
  generation?: number
  revision?: number
  /** The core runs with administrator rights, which TUN needs. */
  elevated: boolean
  error?: string
  /**
   * data_damaged: the core cannot read its data file and waits for the user; not_answering: a ready core stopped
   * answering, and the shell starts it again if it stays so.
   */
  reason?: typeof StatusDataDamaged | typeof StatusKeyUnavailable | typeof StatusNotAnswering | ProfileIssue
}

export const StatusDataDamaged = 'data_damaged'
export const StatusKeyUnavailable = 'key_unavailable'
export const StatusNotAnswering = 'not_answering'

/** A JSON-RPC error from the core; `data.reason` is one of the Reason constants. */
export interface CoreError {
  code: number
  message: string
  /** Rules, FakeIP exceptions and OTP entries carry details for the editor. */
  data?: { reason?: string; problem?: OTPProblem } & Partial<RuleProblem & FakeIPProblem>
}

/** The local proxy of the core, HTTP and SOCKS5 on one port: DefaultMixedPort of core/engine/connection_ports.go. */
export const localProxyHost = '127.0.0.1'
export const localProxyPort = 2090

/** Local errors returned by the desktop shell. */
export const CodeNotRunning = -33000
export const CodeTimeout = -33001
export const CodeElevationCancelled = -33002
export const CodeStartFailed = -33003
export const CodeUpdateFailed = -33004

type ParamsArg<M extends CoreMethod> = CoreMethods[M]['params'] extends undefined
  ? []
  : [M] extends [typeof MethodConnectionStart]
    ? [params?: CoreMethods[M]['params']]
    : [CoreMethods[M]['params']]

export interface CoreClient {
  call<M extends CoreMethod>(method: M, ...params: ParamsArg<M>): Promise<CoreMethods[M]['result']>
  on<E extends CoreEvent>(event: E, handler: (params: CoreEvents[E]) => void): () => void
  status(): Promise<CoreStatus>
  onStatus(handler: (status: CoreStatus) => void): () => void
  /** Replaces the core with one that has administrator rights, after the UAC prompt. */
  elevate(): Promise<void>
  /** Starts a regular core or explicitly selects the verified Windows TUN worker. */
  restart(options?: { tunnel: true }): Promise<void>
  /** Puts a damaged data file aside and starts a core on clean data; the user asked for it. */
  resetData(): Promise<void>
  /** The native shell handles the profile session. The window never receives its key. */
  profileAccess(request: ProfileAccess): Promise<void>
  /** Approves or declines a pending login. Only the native shell receives the session. */
  browserLogin(id: string, allow: boolean): Promise<void>
}

export function isCoreError(value: unknown): value is CoreError {
  return typeof value === 'object' && value !== null && 'code' in value && 'message' in value
}

/** The client of the real core: calls and events go through the Tauri shell. */
export async function createTauriCore(): Promise<CoreClient> {
  const events = createCoreEvents()
  await listen<ShellEvent>('core-event', ({ payload }) => {
    events.emit(payload.generation, payload.method, payload.params)
  })
  await listen<ShellStatus>('core-status', ({ payload }) => {
    events.observe(payload, true)
  })

  function observed(requireReady = false): ShellStatus {
    const current = events.status
    if (!current || (requireReady && current.state !== 'ready')) {
      throw Object.assign(new Error('the core is not running'), { code: CodeNotRunning })
    }
    return current
  }

  return {
    ...events.subscriptions,
    call: async (method, ...params) => invoke('core_call', { generation: observed(true).generation, method, params: params[0] ?? null }),
    async status() {
      return { ...events.observe(await invoke<ShellStatus>('core_status'), false) }
    },
    elevate: async () => invoke('core_elevate', { revision: observed().revision }),
    restart: async (options) => invoke('core_restart', { revision: observed().revision, tunnel: options?.tunnel }),
    resetData: async () => invoke('core_reset_data', { revision: observed().revision }),
    profileAccess: async (request) => invoke('core_profile_access', { revision: observed().revision, request }),
    browserLogin: async (id, allow) => invoke('app_browser_login', { generation: observed(true).generation, id, allow }),
  }
}
