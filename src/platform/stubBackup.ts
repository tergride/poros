import type { BackupInfo, EndpointEntry, Group, OTPEntry, PresetCopy, Server, Settings } from './core-types'
import {
  GroupManual,
  GroupSubscription,
  MethodBackupCreate,
  MethodBackupInspect,
  MethodBackupRestore,
  MethodBackupSensitiveParts,
  ReasonBackupChanged,
  ReasonBackupPassword,
  ReasonBackupPasswordWrong,
  ReasonInvalidBackup,
} from './core-types'
import type { Profile } from './profile-types'
import { restoredEndpoints } from './stubEndpoints'
import { validStoredOtp } from './stubOtp'
import { restoredCopies } from './stubRouting'
import { failed, type StubMethods } from './stubRpc'

const backupParts = ['profiles', 'routing', 'settings', 'otp']

export type StoredGroup = Omit<Group, 'host'> & { url: string }

/** A backup as the stub writes it: as the core's, but servers with their profiles side by side. */
export interface StubBackup {
  kind: string
  v: number
  version: string
  created: number
  parts: string[]
  groups?: StoredGroup[]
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

function invalid(): never {
  throw failed(ReasonInvalidBackup, 'the backup data is invalid')
}

function checkRows<T>(entries: T[] | undefined, idOf: (entry: T) => string): Set<string> {
  const ids = new Set<string>()
  if (entries === undefined) return ids
  if (!Array.isArray(entries)) invalid()
  for (const entry of entries) {
    if (!entry || typeof entry !== 'object') invalid()
    const id = idOf(entry)
    if (typeof id !== 'string' || !id || ids.has(id)) invalid()
    ids.add(id)
  }
  return ids
}

// Check the browser representation before replacing even the first selected part.
function checkContents(file: StubBackup) {
  if (!file.parts.length || file.parts.some((part) => !backupParts.includes(part))) invalid()
  if (file.parts.includes('profiles')) {
    const groups = checkRows(file.groups, (group) => {
      if (![GroupManual, GroupSubscription].includes(group.kind) || !group.settings || typeof group.settings !== 'object') invalid()
      if (typeof group.url !== 'string' || (group.kind === GroupSubscription && !group.url && !group.need?.length)) invalid()
      if (group.url) {
        let url: URL
        try { url = new URL(group.url) } catch { invalid() }
        if (url.protocol !== 'http:' && url.protocol !== 'https:') invalid()
      }
      return group.id
    })
    checkRows(file.servers, ({ server, profile }) => {
      if (!server || !groups.has(server.groupId) || !profile?.type) invalid()
      return server.id
    })
  } else {
    delete file.groups
    delete file.servers
  }
  if (file.parts.includes('routing')) {
    checkRows(file.presets, (preset) => preset.id)
    checkRows(file.endpoints, (entry) => {
      if (!Array.isArray(entry.need) || !entry.need.every((name) => typeof name === 'string') || typeof entry.on !== 'boolean') invalid()
      return entry.id
    })
    try {
      file.presets = restoredCopies(file.presets ?? [])
      file.endpoints = restoredEndpoints(file.endpoints ?? [])
    } catch {
      invalid()
    }
  } else {
    delete file.presets
    delete file.endpoints
  }
  if (file.parts.includes('settings')) {
    const settings = file.settings
    if (!settings || typeof settings !== 'object' || Array.isArray(settings)) invalid()
    for (const device of [settings.warpWireGuard, settings.warpMasque]) {
      if (device !== undefined && (!device || typeof device !== 'object' || Array.isArray(device))) invalid()
    }
  } else {
    delete file.settings
  }
  if (file.parts.includes('otp')) {
    checkRows(file.otp, (entry) => {
      if (!validStoredOtp(entry)) invalid()
      return entry.id
    })
  } else {
    delete file.otp
  }
}

function readBackup(text: string, password?: string): StubBackup {
  let file: StubBackup
  try {
    file = JSON.parse(text) as StubBackup
    const sealed = (file as Partial<StubSealed>)?.sealed
    if (sealed) {
      if (typeof sealed.password !== 'string' || typeof sealed.data !== 'string') invalid()
      if (!password) throw failed(ReasonBackupPassword, 'the backup is sealed with a password')
      if (password !== sealed.password) throw failed(ReasonBackupPasswordWrong, 'the password does not open the backup')
      file = JSON.parse(sealed.data) as StubBackup
    }
  } catch (error) {
    if (error instanceof SyntaxError) throw failed(ReasonInvalidBackup, 'the file is no JSON of a backup')
    throw error
  }
  if (file?.kind !== 'poros-backup' || file.v !== 1 || !Array.isArray(file.parts)) {
    throw failed(ReasonInvalidBackup, 'the file is no backup of Poros')
  }
  checkContents(file)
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

interface BackupSource {
  groups: StoredGroup[]
  servers: Server[]
  profiles: ReadonlyMap<string, Profile>
  presets: PresetCopy[]
  settings: Settings
  endpoints: () => EndpointEntry[]
  otp: () => OTPEntry[]
}

function sensitiveParts({ groups, servers, settings, endpoints, otp }: BackupSource): string[] {
  const parts: string[] = []
  if (servers.length || groups.some((group) => group.url)) parts.push('profiles')
  if (endpoints().length) parts.push('routing')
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
  if (otp().length) parts.push('otp')
  return parts
}

type BackupMethods =
  | typeof MethodBackupSensitiveParts
  | typeof MethodBackupCreate
  | typeof MethodBackupInspect
  | typeof MethodBackupRestore

export function createStubBackup(
  source: () => BackupSource,
  restore: (file: StubBackup, chosen: string[]) => void,
): StubMethods<BackupMethods> {
  return {
    [MethodBackupSensitiveParts]: () => sensitiveParts(source()),
    [MethodBackupCreate]: ({ parts, password, requireNoSecrets }) => {
      if (parts.length === 0) throw failed(ReasonInvalidBackup, 'a backup needs a part')
      if (parts.some((part) => !backupParts.includes(part))) invalid()
      const data = source()
      const { groups, servers, profiles, presets, settings, endpoints, otp } = data
      const has = (part: string) => parts.includes(part)
      if (requireNoSecrets && !password && sensitiveParts(data).some(has)) throw failed(ReasonBackupChanged, 'the backup now contains secrets')
      const file: StubBackup = {
        kind: 'poros-backup',
        v: 1,
        version: '0.1.0',
        created: Date.now(),
        parts: backupParts.filter(has),
        ...(has('profiles') ? { groups, servers: servers.map((server) => ({ server, profile: profiles.get(server.id)! })) } : {}),
        ...(has('routing') ? { presets, endpoints: endpoints() } : {}),
        ...(has('settings') ? { settings } : {}),
        ...(has('otp') ? { otp: otp() } : {}),
      }
      const sealed: StubSealed | null = password ? { kind: 'poros-backup', v: 1, sealed: { password, data: JSON.stringify(file) } } : null
      return { name: `poros-backup-${new Date().toISOString().slice(0, 10)}.json`, text: JSON.stringify(sealed ?? file, null, 2) }
    },
    [MethodBackupInspect]: ({ text, password }) => backupInfo(readBackup(text, password)),
    [MethodBackupRestore]: ({ text, parts, password }) => {
      const file = readBackup(text, password)
      const chosen = parts.length ? parts : file.parts
      if (chosen.some((part) => !file.parts.includes(part))) throw failed(ReasonInvalidBackup, 'the backup has no such part')
      restore(file, chosen)
      return backupInfo(file)
    },
  }
}
