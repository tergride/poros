import { afterEach, expect, it, vi } from 'vitest'

import {
  EventServersIPTested,
  EventServersSpeedTested,
  EventServersTested,
  MethodServersClearResults,
  MethodServersIPTest,
  MethodServersList,
  MethodServersRemove,
  MethodServersSpeedTest,
  MethodServersStopTests,
  MethodServersTest,
  MethodSubscriptionsAdd,
  MethodSubscriptionsUpdate,
  ReasonTestIncomplete,
} from './core-types'
import { createStubCore } from './stubCore'

afterEach(() => {
  vi.useRealTimers()
})

async function measuring() {
  vi.useFakeTimers()
  const core = createStubCore()
  const { group } = await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/list', name: '' })
  const query = { groupId: group.id }
  const list = () => core.call(MethodServersList, query)
  const ids = (await list()).map((s) => s.id)
  const latency = vi.fn()
  const speed = vi.fn()
  const ip = vi.fn()
  core.on(EventServersTested, latency)
  core.on(EventServersSpeedTested, speed)
  core.on(EventServersIPTested, ip)
  await core.call(MethodServersTest, query)
  await core.call(MethodServersSpeedTest, query)
  await core.call(MethodServersIPTest, query)
  return { core, query, list, ids, latency, speed, ip }
}

it('starts a measurement in request order and ignores missing or repeated IDs', async () => {
  const { core, ids, latency } = await measuring()
  await core.call(MethodServersTest, { groupId: 'absent', ids: [ids[1]!, 'absent', ids[0]!, ids[1]!] })
  await vi.runAllTimersAsync()
  expect(latency).toHaveBeenCalledWith({
    done: true,
    results: [expect.objectContaining({ serverId: ids[1] }), expect.objectContaining({ serverId: ids[0] })],
  })
})

it('replaces only the same test and keeps concurrent results on the current rows', async () => {
  const { core, query, list, ids, latency, speed, ip } = await measuring()
  await core.call(MethodServersSpeedTest, { ...query, ids: ids.slice(0, 1) })
  await vi.runAllTimersAsync()
  for (const report of [latency, speed, ip]) expect(report).toHaveBeenCalledTimes(1)
  const rows = await list()
  expect(rows[0]).toMatchObject({ latency: 42, speedDown: '84.2 Mbps' })
  expect(rows[1]).toMatchObject({ latency: 48, speedDown: '' })
  expect(rows[0]?.exitIp).toMatch(/^203\./)
  expect(rows[1]?.exitIp).toMatch(/^203\./)
})

it('ignores cleared and deleted rows while still finishing the remaining measurements', async () => {
  const { core, query, list, ids, latency, speed, ip } = await measuring()
  await core.call(MethodServersClearResults, { ...query, ids: ids.slice(0, 1) })
  await core.call(MethodServersRemove, { ids: ids.slice(1, 2) })
  await vi.runAllTimersAsync()
  for (const report of [latency, speed, ip]) {
    expect(report).toHaveBeenCalledWith(expect.objectContaining({ done: true, results: [expect.objectContaining({ serverId: ids[2] })] }))
  }
  expect((await list())[0]).toMatchObject({ latency: 0, speedDown: '', exitIp: '' })
})

it('finishes with empty results when the provider replaced all profiles', async () => {
  const { core, query, latency, speed, ip } = await measuring()
  await core.call(MethodSubscriptionsUpdate, { id: query.groupId })
  await vi.runAllTimersAsync()
  expect(latency).toHaveBeenCalledWith({ done: true, results: [], reason: ReasonTestIncomplete })
  for (const report of [speed, ip]) expect(report).toHaveBeenCalledWith({ done: true, results: [] })
})

it.each(['stop', 'restart', 'elevate'] as const)('drops all old reports on %s', async (action) => {
  const { core, query, latency, speed, ip } = await measuring()
  if (action === 'stop') await core.call(MethodServersStopTests)
  else await core[action]()
  await vi.runAllTimersAsync()
  for (const report of [latency, speed, ip]) expect(report).not.toHaveBeenCalled()
  await core.call(MethodServersTest, query)
  await vi.runAllTimersAsync()
  expect(latency).toHaveBeenCalledTimes(1)
})
