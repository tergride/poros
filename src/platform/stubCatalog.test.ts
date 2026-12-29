import { expect, it } from 'vitest'

import {
  EventGroupsChanged, EventServersChanged, EventSettingsChanged,
  MethodGroupsAdd, MethodGroupsConfigure, MethodGroupsList, MethodGroupsRemove,
  MethodServersAdd, MethodServersClean, MethodServersClone, MethodServersGet, MethodServersList, MethodServersMove,
  MethodServersRemove, MethodServersSave, MethodSettingsGet, MethodSettingsSet, MethodSubscriptionsAdd,
  ReasonInvalidValue, ReasonNotFound,
} from './core-types'
import { createStubCore } from './stubCore'

const link = 'trojan://demo@server.invalid:443#First'
const add = (core: ReturnType<typeof createStubCore>, name: string, text = link) =>
  core.call(MethodServersAdd, { groupId: '', newGroup: name, text })

it('lists explicit IDs in catalog order even when another group is supplied', async () => {
  const core = createStubCore()
  const first = await add(core, 'First', link + '\n' + link.replace('#First', '#Next'))
  const second = await add(core, 'Second')
  const ids = [second.ids[0]!, 'absent', first.ids[1]!, second.ids[0]!]
  const rows = await core.call(MethodServersList, { groupId: first.group.id, ids })
  expect(rows.map((s) => s.id)).toEqual([first.ids[1], second.ids[0]])
  expect(await core.call(MethodServersList, { groupId: '', ids: ['absent'] })).toEqual([])
})

it('keeps the first duplicate per group and selects a survivor before publishing the change', async () => {
  const core = createStubCore()
  const first = await add(core, 'First', link + '\n' + link.replace('#First', '#Renamed'))
  const second = await add(core, 'Second')
  await core.call(MethodSettingsSet, { server: first.ids[1]! })
  const events: string[] = []
  const selections: Promise<string>[] = []
  core.on(EventGroupsChanged, () => {
    events.push('groups')
    selections.push(core.call(MethodSettingsGet).then((settings) => settings.server))
  })
  core.on(EventServersChanged, ({ groupId }) => events.push(groupId))
  core.on(EventSettingsChanged, () => events.push('settings'))
  const clean = () => core.call(MethodServersClean, { groupId: '', duplicates: true, unavailable: false, insecure: false })
  expect(await clean()).toEqual({ ids: [first.ids[1]] })
  expect((await core.call(MethodServersList, { groupId: '' })).map((s) => s.id)).toEqual([first.ids[0], second.ids[0]])
  expect(await Promise.all(selections)).toEqual([first.ids[0]])
  expect(events).toEqual(['groups', first.group.id, 'settings'])
  events.length = 0
  expect(await clean()).toEqual({ ids: [] })
  expect(events).toEqual([])
})

it('moves the choice to the first nonempty group on removal and clears it with the last server', async () => {
  const core = createStubCore()
  const group = await add(core, 'Removed')
  const other = await add(core, 'Other')
  const sub = await core.call(MethodSubscriptionsAdd, { name: '', url: 'https://provider.invalid/sub' })
  const [first] = await core.call(MethodServersList, { groupId: sub.group.id })
  await core.call(MethodSettingsSet, { server: group.ids[0]! })
  const selections: Promise<string>[] = []
  core.on(EventGroupsChanged, () => {
    selections.push(core.call(MethodSettingsGet).then((settings) => settings.server))
  })
  await core.call(MethodGroupsRemove, { id: group.group.id })
  await core.call(MethodGroupsRemove, { id: sub.group.id })
  await core.call(MethodServersRemove, { ids: other.ids })
  expect(await Promise.all(selections)).toEqual([first!.id, other.ids[0], ''])
})

it.each(['clone', 'move'] as const)('rejects a partial %s without changing servers', async (action) => {
  const core = createStubCore()
  const source = await add(core, 'Source')
  const target = await core.call(MethodGroupsAdd, { name: 'Target' })
  const list = () => core.call(MethodServersList, { groupId: '' })
  const before = await list()
  const ids = [...source.ids, 'missing']
  const change = action === 'clone'
    ? core.call(MethodServersClone, { ids })
    : core.call(MethodServersMove, { ids, groupId: target.id })
  await expect(change).rejects.toMatchObject({ data: { reason: ReasonNotFound } })
  expect(await list()).toEqual(before)
})

it('creates a destination with all its servers and never announces an empty intermediate group', async () => {
  const core = createStubCore()
  const source = await add(core, 'Source')
  const id = source.ids[0]!
  const { profile } = await core.call(MethodServersGet, { id })
  const updates: number[][] = []
  core.on(EventGroupsChanged, (list) => updates.push(list.map((g) => g.servers)))
  await expect(core.call(MethodServersMove, { groupId: '', newGroup: 'Partial', ids: [id, 'missing'] }))
    .rejects.toMatchObject({ data: { reason: ReasonNotFound } })
  await expect(core.call(MethodServersSave, { id, groupId: '', newGroup: 'Renamed', profile }))
    .rejects.toMatchObject({ data: { reason: ReasonInvalidValue } })
  await expect(core.call(MethodServersMove, { groupId: source.group.id, newGroup: 'Other', ids: [id] }))
    .rejects.toMatchObject({ data: { reason: ReasonInvalidValue } })
  expect(await core.call(MethodGroupsList)).toHaveLength(1)
  expect(updates).toEqual([])

  const saved = await core.call(MethodServersSave, { id: '', groupId: '', newGroup: ' Saved ', profile })
  const ids = [saved.id, id]
  expect(await core.call(MethodServersMove, { groupId: '', newGroup: ' Source ', ids })).toEqual({ ids })
  const groups = await core.call(MethodGroupsList)
  expect(groups.map((group) => group.name)).toEqual(['Source', 'Saved', 'Source'])
  expect(updates).toEqual([[1, 1], [0, 0, 2]])
  expect((await core.call(MethodServersList, { groupId: groups[2]!.id })).map((s) => s.id)).toEqual(ids)
})

it('never moves a group proxy into the group using it', async () => {
  const core = createStubCore()
  const source = await add(core, 'Source')
  const target = await core.call(MethodGroupsAdd, { name: 'Target' })
  await core.call(MethodGroupsConfigure, {
    id: target.id, url: '', settings: { ...target.settings, frontProxy: source.ids[0]! },
  })
  await expect(core.call(MethodServersMove, { ids: source.ids, groupId: target.id }))
    .rejects.toMatchObject({ data: { reason: ReasonInvalidValue } })
  expect(await core.call(MethodServersList, { groupId: target.id })).toEqual([])
})
