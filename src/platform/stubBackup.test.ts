import { expect, it } from 'vitest'

import {
  EventEndpointsChanged, EventGroupsChanged, EventOTPChanged, EventPresetsChanged, EventServersChanged, EventSettingsChanged,
  MethodBackupCreate, MethodBackupInspect, MethodBackupRestore, MethodEndpointsGet, MethodEndpointsList, MethodGroupsList, MethodOTPImport, MethodOTPList,
  MethodServersAdd, MethodServersGet, MethodServersList, MethodSettingsGet, MethodSettingsSet,
  ReasonInvalidBackup, ReasonKillSwitchReleaseFailed,
} from './core-types'
import type { StubBackup } from './stubBackup'
import { createStubCore } from './stubCore'

const add = (core: ReturnType<typeof createStubCore>, name: string) => core.call(MethodServersAdd, {
  groupId: '', newGroup: name, text: `trojan://demo@${name}.invalid:443#${name}`,
})

async function backup() {
  const core = createStubCore()
  const { ids } = await add(core, 'before')
  await core.call(MethodSettingsSet, { server: ids[0]!, debugLog: true })
  await core.call(MethodOTPImport, { text: 'JBSWY3DPEHPK3PXP' })
  return core.call(MethodBackupCreate, { parts: ['profiles', 'routing', 'settings', 'otp'] })
}

it('allocates fresh IDs when a different browser instance restores groups and profiles', async () => {
  const core = createStubCore()
  const { text } = await backup()
  await core.call(MethodBackupRestore, { text, parts: [] })
  const before = await core.call(MethodSettingsGet)
  const after = await add(core, 'after')
  const groups = await core.call(MethodGroupsList)
  expect(new Set(groups.map((group) => group.id)).size).toBe(2)
  expect(after.ids[0]).not.toBe(before.server)
  expect((await core.call(MethodServersGet, { id: before.server })).profile.server).toBe('before.invalid')
  expect((await core.call(MethodServersGet, { id: after.ids[0]! })).profile.server).toBe('after.invalid')
})

it('preserves imported OTP identities on a partial restore into another instance', async () => {
  const source = createStubCore()
  expect(await source.call(MethodOTPImport, { text: 'JBSWY3DPEHPK3PXP' })).toMatchObject({ added: 1 })
  const { text } = await source.call(MethodBackupCreate, { parts: ['otp'] })
  const core = createStubCore()
  await core.call(MethodBackupRestore, { text, parts: ['otp'] })
  expect(await core.call(MethodOTPImport, { text: 'ABCDEFGHIJKLMNOP' })).toMatchObject({ added: 1 })
  const codes = await core.call(MethodOTPList)
  expect(codes).toHaveLength(2)
  expect(new Set(codes.map((code) => code.id)).size).toBe(2)
})

it('shows only listed sections and ignores unlisted records when restoring', async () => {
  const core = createStubCore()
  const file = JSON.parse((await backup()).text) as StubBackup
  file.parts = ['otp']
  const text = JSON.stringify(file)
  const expected = { parts: ['otp'], groups: 0, servers: 0, codes: 1 }
  expect(await core.call(MethodBackupInspect, { text })).toMatchObject(expected)
  await expect(core.call(MethodBackupRestore, { text, parts: ['profiles'] }))
    .rejects.toMatchObject({ data: { reason: ReasonInvalidBackup } })
  expect(await core.call(MethodBackupRestore, { text, parts: [] })).toMatchObject(expected)
  expect(await core.call(MethodGroupsList)).toHaveLength(0)
  expect(await core.call(MethodOTPList)).toHaveLength(1)
})

it('publishes the whole restored state before notifying any reader', async () => {
  const core = createStubCore()
  const { text } = await backup()
  const events: string[] = []
  const snapshots: Promise<[boolean, number]>[] = []
  core.on(EventPresetsChanged, () => {
    events.push('presets')
    snapshots.push(Promise.all([
      core.call(MethodSettingsGet).then((s) => s.debugLog),
      core.call(MethodOTPList).then((codes) => codes.length),
    ]))
  })
  core.on(EventSettingsChanged, () => events.push('settings'))
  core.on(EventGroupsChanged, () => events.push('groups'))
  core.on(EventServersChanged, () => events.push('servers'))
  core.on(EventEndpointsChanged, () => events.push('endpoints'))
  core.on(EventOTPChanged, () => events.push('otp'))
  await core.call(MethodBackupRestore, { text, parts: [] })
  expect(await Promise.all(snapshots)).toEqual([[true, 1]])
  expect(events).toEqual(['settings', 'groups', 'servers', 'presets', 'endpoints', 'otp'])
})

it('rejects a restore while the previous guard state cannot be confirmed', async () => {
  const core = createStubCore()
  const { text } = await backup()
  core.loseGuard()
  await expect(core.call(MethodBackupRestore, { text, parts: [] }))
    .rejects.toMatchObject({ data: { reason: ReasonKillSwitchReleaseFailed } })
  expect(await core.call(MethodGroupsList)).toEqual([])
})

it('restores checked endpoint rules without clearing pending credentials', async () => {
  const core = createStubCore()
  const suffix = (value: string) => ({
    action: 'endpoint', name: '', invert: false, off: false, conditions: [{ kind: 'suffix', values: [value] }],
  })
  const entry = {
    id: 'office', on: true, need: ['password'],
    profile: { type: 'openvpn', name: ' Office ', server: 'vpn.invalid', server_port: 1194, openvpn: { password: '' } },
    rules: [suffix('example.org'), suffix('wiki.example.org')],
  }
  const file = { kind: 'poros-backup', v: 1, parts: ['routing'], endpoints: [entry] }
  await core.call(MethodBackupRestore, { text: JSON.stringify(file), parts: [] })
  expect(await core.call(MethodEndpointsGet, { id: entry.id })).toMatchObject({
    on: true, need: ['password'], profile: { name: 'Office' }, rules: [suffix('wiki.example.org'), suffix('example.org')],
  })

  file.endpoints.push({ ...entry, id: 'another', profile: { ...entry.profile, name: 'OFFICE' } })
  const text = JSON.stringify(file)
  const error = { data: { reason: ReasonInvalidBackup } }
  await expect(core.call(MethodBackupInspect, { text })).rejects.toMatchObject(error)
  await expect(core.call(MethodBackupRestore, { text, parts: [] })).rejects.toMatchObject(error)
  expect((await core.call(MethodEndpointsList)).map((item) => item.id)).toEqual([entry.id])
})

it.each([
  'duplicate', 'missing group', 'bad list', 'missing settings', 'unknown part', 'empty parts', 'invalid URL', 'broken OTP', 'broken device',
] as const)(
  'rejects malformed backup data before replacing any records (%s)', async (problem) => {
    const file = JSON.parse((await backup()).text) as StubBackup
    if (problem === 'duplicate') file.servers!.push(file.servers![0]!)
    if (problem === 'missing group') file.groups = []
    if (problem === 'bad list') Object.assign(file, { otp: {} })
    if (problem === 'missing settings') delete file.settings
    if (problem === 'unknown part') file.parts.push('unknown')
    if (problem === 'empty parts') file.parts = []
    if (problem === 'invalid URL') file.groups![0]!.url = 'invalid'
    if (problem === 'broken OTP') file.otp![0]!.digits = -1
    if (problem === 'broken device') Object.assign(file.settings!, { warpMasque: null })
    const core = createStubCore()
    const { ids } = await add(core, 'current')
    const text = JSON.stringify(file)
    const error = { data: { reason: ReasonInvalidBackup } }
    await expect(core.call(MethodBackupInspect, { text })).rejects.toMatchObject(error)
    await expect(core.call(MethodBackupRestore, { text, parts: [] })).rejects.toMatchObject(error)
    const [current] = await core.call(MethodServersList, { groupId: '' })
    expect(current).toMatchObject({ id: ids[0], host: 'current.invalid' })
  },
)
