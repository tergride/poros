import { invoke } from '@tauri-apps/api/core'

import type { AppInfo, BackupInfo, Preset } from '@/platform/core-types'

export interface MobileGroup {
  id: string
  kind: 'manual' | 'subscription'
  name: string
  used: number
  total: number
  expire: number
}
export interface MobileServer {
  id: string
  group: string
  name: string
  protocol: string
  country: string
  supported: boolean
  tcpLatency: boolean
  tcpOnly: boolean
  unencrypted: boolean
}
export interface Library {
  groups: MobileGroup[]
  servers: MobileServer[]
  presets: Preset[]
  udpDns?: string[]
  server: string
  preset: string
}
export type RouteAction = 'proxy' | 'direct' | 'block'
export interface PresetEdit {
  id: string
  name: string
  dns: string
  default: RouteAction
  lists: Record<RouteAction, string>
}
export interface PresetView extends PresetEdit {
  builtin: boolean
  advanced: boolean
  hidden: number
}
export type PresetResult =
  | { saved: Preset }
  | { problem: { action: RouteAction, line: number, reason: string } }
export interface Preview {
  token: string
  kind: 'text' | 'subscription' | 'update' | 'backup' | 'link' | 'subscriptionLink'
  count: number
  name: string
  names: string[]
  unsupported: number
  skipped: number
  duplicates: number
  routing: boolean
  backup?: BackupInfo
}
const vpnPhases = ['OFF', 'PERMISSION', 'STARTING', 'ON', 'OFFLINE', 'RETRYING', 'STOPPING', 'DENIED', 'FAILED'] as const
export type VpnPhase = typeof vpnPhases[number]
export interface VpnEvent {
  time: number
  phase: VpnPhase
}
export type AppMode = 'all' | 'only' | 'except'
export interface AppList {
  apps: { id: string, name: string }[]
  mode: AppMode
  packages: string[]
  invalid: boolean
}
export interface VpnState {
  phase: VpnPhase
  available: boolean
  remote: boolean
  pendingImport?: string
  pendingTile?: string
  seconds: number
  rx: number
  tx: number
  alwaysOn: boolean | null
  lockdown: boolean | null
  mode: AppMode | 'unknown'
  count: number
  policyError: boolean
}

export type PreviewRequest =
  | { action: 'open', kind: 'text' | 'backup' | 'qr', password?: string, name?: string }
  | { action: 'camera', title: string }
  | { action: 'preview', kind: 'server' | 'subscription', text: string, name: string }
  | { action: 'preview', kind: 'update', id: string }
  | { action: 'resolveLink', kind: 'server' | 'subscription', token: string }
  | { action: 'reviewShare', token: string }

export type Selection = { id: string, preset?: never } | { preset: string, id?: never }

type Request =
  | PreviewRequest
  | { action: 'library' | 'paste' | 'applications' | 'vpnSettings' | 'journal' | 'clearJournal' }
  | { action: 'applyApps', mode: AppMode, packages: string[], reconnect: boolean, blockConfirmed: boolean }
  | { action: 'backup', password: string }
  | { action: 'confirm', token: string, routing: boolean }
  | { action: 'discard' | 'discardShare' | 'claimTile', token: string }
  | { action: 'preset' | 'removePreset', id: string }
  | { action: 'savePreset', edit: PresetEdit }
  | ({ action: 'select' } & Selection)
  | { action: 'remove' | 'latency', id: string }

export function mobile<T = void>(params: Request): Promise<T> {
  return invoke<T>('core_call', { method: 'mobile.call', params })
}

export function startVpn(approvedServer?: string) {
  return invoke<void>('core_call', { method: 'vpn.start', params: approvedServer ? { approvedServer } : null })
}

export function native<T = void>(method: 'vpn.stop' | 'vpn.state' | 'app.info' | 'vpn.diagnose') {
  return invoke<T>('core_call', { method, params: null })
}

export type EngineVersions = Pick<AppInfo, 'singBox' | 'xray'>

export async function readEngineVersions(): Promise<EngineVersions | undefined> {
  const info = await native<Partial<EngineVersions> | null>('app.info')
  if (typeof info?.singBox !== 'string' || typeof info.xray !== 'string') return
  const singBox = info.singBox.trim()
  const xray = info.xray.trim()
  return singBox && xray ? { singBox, xray } : undefined
}

export async function readVpnState() {
  const state = await native<VpnState>('vpn.state')
  if (!state || !vpnPhases.includes(state.phase) || typeof state.available !== 'boolean' || typeof state.remote !== 'boolean'
    || !Number.isSafeInteger(state.seconds) || state.seconds < 0) throw new Error('Invalid VPN state')
  return state
}

export function elapsed(seconds: number) {
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(value => String(value).padStart(2, '0')).join(':')
}

export function favorites() {
  try {
    const ids: unknown = JSON.parse(localStorage.getItem('poros-favorites') ?? '[]')
    if (Array.isArray(ids)) return new Set(ids.filter((id): id is string => typeof id === 'string'))
  } catch { /* Storage may be disabled in WebView. */ }
  return new Set<string>()
}

export function filterGroups(lib: Library, search: string, starred: Set<string>, onlyStarred: boolean) {
  const match = search.trim().toLocaleLowerCase()
  const lookup = new Map(lib.groups.map(group => [group.id, { ...group, items: [] as MobileServer[] }]))
  for (const server of lib.servers) {
    const group = lookup.get(server.group)
    if (!group || (onlyStarred && !starred.has(server.id))) continue
    if ([server.name, server.protocol, group.name].some(value => value.toLocaleLowerCase().includes(match))) {
      group.items.push(server)
    }
  }
  return Array.from(lookup.values()).filter(group => group.items.length > 0 || (!match && !onlyStarred))
}
