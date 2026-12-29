import { expect, it } from 'vitest'

import {
  EventPresetsChanged, EventSettingsChanged, MethodBackupCreate, MethodBackupInspect, MethodBackupRestore,
  MethodEndpointsExport, MethodEndpointsGet, MethodEndpointsImport, MethodEndpointsSave,
  MethodPresetsExport, MethodPresetsFile, MethodPresetsGet, MethodPresetsList, MethodPresetsRead, MethodPresetsRemove,
  MethodPresetsSave, MethodSettingsGet, MethodSettingsSet, ReasonInvalidBackup, ReasonInvalidLink, ReasonInvalidValue,
} from './core-types'
import type { StubBackup } from './stubBackup'
import { createStubCore } from './stubCore'

async function selectedCopy() {
  const core = createStubCore()
  const base = await core.call(MethodPresetsGet, { id: 'hardened' })
  const { id } = await core.call(MethodPresetsSave, { ...base, id: '', builtin: false, basedOn: base.id, name: 'Work' })
  await core.call(MethodSettingsSet, { preset: id })
  return { core, id }
}

it('round-trips large preset links and refuses oversized UTF-8 routing files', async () => {
  const { core, id } = await selectedCopy()
  const draft = await core.call(MethodPresetsGet, { id })
  await core.call(MethodPresetsSave, { ...draft, dns: 'a'.repeat(160_000) })
  const { link } = await core.call(MethodPresetsExport, { id })
  expect((await core.call(MethodPresetsRead, { link })).preset.dns.length).toBe(160_000)

  const dns = 'я'.repeat(1 << 19)
  const text = JSON.stringify({ kind: 'poros-preset', v: 1, name: 'Work', dns })
  await expect(core.call(MethodPresetsRead, { link: text })).rejects.toMatchObject({ data: { reason: ReasonInvalidLink } })
  await core.call(MethodPresetsSave, { ...draft, dns })
  const error = { data: { reason: ReasonInvalidValue } }
  await expect(core.call(MethodPresetsFile, { id })).rejects.toMatchObject(error)
  await expect(core.call(MethodPresetsExport, { id })).rejects.toMatchObject(error)
})

it('removes optional whitespace to keep an exact-limit preset readable', async () => {
  const { core, id } = await selectedCopy()
  const draft = await core.call(MethodPresetsGet, { id })
  await core.call(MethodPresetsSave, { ...draft, dns: 'a' })
  const sample = await core.call(MethodPresetsFile, { id })
  const overhead = new TextEncoder().encode(JSON.stringify(JSON.parse(sample.text))).length - 1
  const dns = 'a'.repeat((1 << 20) - overhead)
  await core.call(MethodPresetsSave, { ...draft, dns })
  const file = await core.call(MethodPresetsFile, { id })
  expect(new TextEncoder().encode(file.text).length).toBe(1 << 20)
  expect((await core.call(MethodPresetsRead, { link: file.text })).preset.dns.length).toBe(dns.length)
})

it('checks the endpoint size after removing omitted sign-in fields', async () => {
  const core = createStubCore()
  const { id } = await core.call(MethodEndpointsImport, { text: 'client\nremote vpn.example.com 1194\n<ca>CA</ca>' })
  const entry = await core.call(MethodEndpointsGet, { id })
  const profile = entry.profile
  if (!profile.openvpn) throw new Error('Expected an OpenVPN endpoint')
  profile.openvpn.username = 'u'.repeat(1 << 20)
  await core.call(MethodEndpointsSave, entry)
  await expect(core.call(MethodEndpointsExport, { id, signIn: true })).rejects.toMatchObject({ data: { reason: ReasonInvalidValue } })
  const file = await core.call(MethodEndpointsExport, { id, signIn: false })
  expect(file.text.length).toBeLessThan(1024)
  const text = JSON.stringify({ kind: 'poros-endpoint', v: 1, profile })
  await expect(core.call(MethodEndpointsImport, { text })).rejects.toMatchObject({ data: { reason: ReasonInvalidLink } })
})

it('selects the base before announcing the removal of its selected copy', async () => {
  const { core, id } = await selectedCopy()
  const events: string[] = []
  const snapshots: Promise<string>[] = []
  core.on(EventPresetsChanged, () => {
    events.push('presets')
    snapshots.push(core.call(MethodSettingsGet).then((s) => s.preset))
  })
  core.on(EventSettingsChanged, () => events.push('settings'))
  await core.call(MethodPresetsRemove, { id })
  expect(await Promise.all(snapshots)).toEqual(['hardened'])
  expect(events).toEqual(['presets', 'settings'])
})

it('isolates inherited rules from changes to the draft of a built-in preset', async () => {
  const core = createStubCore()
  const draft = await core.call(MethodPresetsGet, { id: 'all' })
  const first = draft.inherited[0]!
  const original = first.action
  try {
    first.action = 'block'
    const fresh = await core.call(MethodPresetsGet, { id: draft.id })
    expect(fresh.inherited[0]!.action).toBe(original)
  } finally {
    first.action = original
  }
})

it('uses the installed base rules and normalized names when restoring copies', async () => {
  const { core, id } = await selectedCopy()
  const file = JSON.parse((await core.call(MethodBackupCreate, { parts: ['routing', 'settings'] })).text) as StubBackup
  const copy = file.presets![0]!
  copy.name = '  Restored  '
  copy.inherited = []
  const restored = createStubCore()
  await restored.call(MethodBackupRestore, { text: JSON.stringify(file), parts: [] })
  expect((await restored.call(MethodSettingsGet)).preset).toBe(id)
  const base = await restored.call(MethodPresetsGet, { id: copy.basedOn })
  expect(await restored.call(MethodPresetsGet, { id })).toMatchObject({ name: 'Restored', inherited: base.inherited })
})

it.each(['built-in ID', 'duplicate name', 'missing base', 'bad action', 'malformed rule'] as const)(
  'checks a routing backup before preview or restore (%s)', async (problem) => {
    const { core, id } = await selectedCopy()
    const file = JSON.parse((await core.call(MethodBackupCreate, { parts: ['routing'] })).text) as StubBackup
    const copy = file.presets![0]!
    if (problem === 'built-in ID') copy.id = 'all'
    if (problem === 'duplicate name') file.presets!.push({ ...copy, id: 'second', name: ' WORK ' })
    if (problem === 'missing base') copy.basedOn = 'gone'
    if (problem === 'bad action') copy.default = 'invalid'
    if (problem === 'malformed rule') Object.assign(copy, { rules: [null] })
    const text = JSON.stringify(file)
    const error = { data: { reason: ReasonInvalidBackup } }
    await expect(core.call(MethodBackupInspect, { text })).rejects.toMatchObject(error)
    await expect(core.call(MethodBackupRestore, { text, parts: [] })).rejects.toMatchObject(error)
    expect((await core.call(MethodSettingsGet)).preset).toBe(id)
    expect((await core.call(MethodPresetsList)).filter((p) => !p.builtin).map((p) => p.id)).toEqual([id])
  },
)
