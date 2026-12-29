import { expect, it } from 'vitest'

import {
  EventPresetsChanged, EventSettingsChanged, MethodBackupCreate, MethodBackupInspect, MethodBackupRestore,
  MethodPresetsGet, MethodPresetsList, MethodPresetsRemove, MethodPresetsSave, MethodSettingsGet, MethodSettingsSet,
  ReasonInvalidBackup,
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
