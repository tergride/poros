import type { SettingsFields } from '@/platform/core-types'

export const connectionModes = ['proxy', 'system', 'tun'] as const
export type ConnectionMode = (typeof connectionModes)[number]

type SavedMode = Pick<SettingsFields, 'tun' | 'systemProxy'>

export function connectionMode(settings: SavedMode): ConnectionMode {
  return settings.tun ? 'tun' : settings.systemProxy ? 'system' : 'proxy'
}

export function modeIssue(settings: SavedMode, support?: { tunSupported?: boolean; systemProxySupported?: boolean } | null) {
  if (settings.tun && support?.tunSupported === false) return 'modes.tunUnavailable'
  if (settings.systemProxy && support?.systemProxySupported === false) return 'modes.systemUnavailable'
  return undefined
}

// Existing profiles and backups use two flags. Always submit both in one patch.
export function modeSettings(mode: ConnectionMode): SavedMode {
  return { tun: mode === 'tun', systemProxy: mode === 'system' }
}
