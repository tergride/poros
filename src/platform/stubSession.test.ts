import { afterEach, expect, it, vi } from 'vitest'

import { CodeStartFailed } from './core'
import {
  ConnectionIdle,
  EventConnectionChanged,
  EventGroupsChanged,
  EventNetworkChanged,
  EventServersChanged,
  EventSettingsChanged,
  EventUpdatesChanged,
  MethodCleanupRun,
  MethodConnectionStart,
  MethodConnectionState,
  MethodNetworkCheck,
  MethodNetworkState,
  MethodServersList,
  MethodSettingsGet,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  MethodUpdatesCheck,
  MethodUpdatesState,
  UpdateChecking,
  UpdateIdle,
  UpdateReady,
} from './core-types'
import { createStubCore } from './stubCore'

afterEach(() => {
  vi.useRealTimers()
})

it('selects the first imported server only on request and keeps the existing choice', async () => {
  const core = createStubCore()
  await core.call(MethodSubscriptionsAdd, { url: 'https://provider.invalid/one', name: '' })
  expect((await core.call(MethodSettingsGet)).server).toBe('')
  const events: string[] = []
  core.on(EventGroupsChanged, () => events.push('groups'))
  core.on(EventServersChanged, () => events.push('servers'))
  core.on(EventSettingsChanged, () => events.push('settings'))
  const add = (path: string) => core.call(MethodSubscriptionsAdd, {
    url: 'https://provider.invalid/' + path, name: '', selectIfEmpty: true,
  })
  const { group } = await add('two')
  const servers = await core.call(MethodServersList, { groupId: group.id })
  expect((await core.call(MethodSettingsGet)).server).toBe(servers[0]!.id)
  expect(events).toEqual(['groups', 'servers', 'settings'])
  events.length = 0
  await add('three')
  expect((await core.call(MethodSettingsGet)).server).toBe(servers[0]!.id)
  expect(events).toEqual(['groups', 'servers'])
})

it('confirms disconnection before cleanup disables autostart', async () => {
  const core = createStubCore()
  await core.call(MethodSettingsSet, { autostart: true })
  const events: string[] = []
  core.on(EventConnectionChanged, ({ state }) => events.push(state))
  core.on(EventSettingsChanged, ({ autostart }) => events.push(autostart ? 'on' : 'off'))
  await core.call(MethodCleanupRun)
  expect(events).toEqual([ConnectionIdle, 'off'])
})

it('cannot continue a previous selection until the new core has received Start', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  const { group } = await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
  const servers = await core.call(MethodServersList, { groupId: group.id })
  const { server, preset, tun, systemProxy } = await core.call(MethodSettingsSet, { server: servers[0]!.id })
  await core.call(MethodConnectionStart)
  await core.restart()
  await vi.runAllTimersAsync()
  const target = { requestId: 0, server, preset, tun, systemProxy }
  const state = await core.call(MethodConnectionStart, { target })
  expect(state.state).toBe(ConnectionIdle)
  await vi.advanceTimersByTimeAsync(100)
  expect(await core.call(MethodConnectionState)).toEqual(state)
})

it('drops a pending network check when the core restarts', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  await core.call(MethodSettingsSet, { checkIp: true })
  const initial = await core.call(MethodNetworkState)
  const completed = vi.fn()
  core.on(EventNetworkChanged, (state) => {
    if (state.checkedAt !== 0) completed(state)
  })
  expect((await core.call(MethodNetworkCheck)).checking).toBe(true)
  await core.restart()
  await vi.runAllTimersAsync()
  expect(completed).not.toHaveBeenCalled()
  expect(await core.call(MethodNetworkState)).toEqual(initial)
})

it('clears a pending network check when disabled and gets a fresh result when enabled again', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  const initial = await core.call(MethodNetworkState)
  expect((await core.call(MethodNetworkCheck)).checking).toBe(true)
  const changed = vi.fn()
  core.on(EventNetworkChanged, changed)
  await core.call(MethodSettingsSet, { checkIp: false })
  expect(await core.call(MethodNetworkState)).toEqual(initial)
  await vi.runAllTimersAsync()
  expect(changed.mock.calls).toEqual([[initial]])
  expect(await core.call(MethodNetworkState)).toEqual(initial)

  await core.call(MethodSettingsSet, { checkIp: true })
  await vi.runAllTimersAsync()
  const fresh = await core.call(MethodNetworkState)
  expect(fresh.checking).toBe(false)
  expect(fresh.checkedAt).toBeGreaterThan(0)
  expect(changed).toHaveBeenLastCalledWith(fresh)
})

it('discards an unfinished update check on restart but keeps a downloaded release', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  expect((await core.call(MethodUpdatesCheck)).state).toBe(UpdateChecking)
  const changed = vi.fn()
  core.on(EventUpdatesChanged, (update) => {
    if (update.state !== UpdateIdle) changed(update)
  })
  await core.restart()
  await vi.runAllTimersAsync()
  expect(changed).not.toHaveBeenCalled()
  expect((await core.call(MethodUpdatesState)).state).toBe(UpdateIdle)

  expect((await core.call(MethodUpdatesCheck)).state).toBe(UpdateChecking)
  await vi.runAllTimersAsync()
  const ready = await core.call(MethodUpdatesState)
  expect(ready).toMatchObject({ state: UpdateReady, version: '0.1.1' })
  expect(ready.notes?.ru).toBeTruthy()
  expect(ready.notes?.en).toBeTruthy()
  expect(changed).toHaveBeenLastCalledWith(ready)

  changed.mockClear()
  await core.restart()
  await vi.runAllTimersAsync()
  expect(await core.call(MethodUpdatesState)).toEqual(ready)
  expect(await core.call(MethodUpdatesCheck)).toEqual(ready)
  await vi.runAllTimersAsync()
  expect(changed).not.toHaveBeenCalled()
})

it('drops pending and ready offers when switching update channels', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  await core.call(MethodUpdatesCheck)
  await core.call(MethodSettingsSet, { updateBeta: true })
  await vi.runAllTimersAsync()
  const empty = await core.call(MethodUpdatesState)
  expect(empty).toMatchObject({ state: UpdateIdle, version: '', checkedAt: 0 })
  expect(empty.notes).toBeUndefined()
  await core.call(MethodUpdatesCheck)
  await vi.runAllTimersAsync()
  const ready = await core.call(MethodUpdatesState)
  expect(ready.state).toBe(UpdateReady)
  await core.call(MethodSettingsSet, { updateBeta: true, updateCheck: false })
  expect(await core.call(MethodUpdatesState)).toEqual(ready)
  await core.call(MethodSettingsSet, { updateBeta: false })
  await core.restart()
  await vi.runAllTimersAsync()
  expect(await core.call(MethodUpdatesState)).toEqual(empty)
})

it('rejects a second command during worker replacement and accepts it after the handshake', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  const ready: boolean[] = []
  core.onStatus((status) => {
    if (status.state === 'ready') ready.push(status.elevated)
  })
  core.windowsService(true)
  await core.restart({ tunnel: true })
  await expect(core.restart()).rejects.toMatchObject({ code: CodeStartFailed })
  await vi.runAllTimersAsync()
  expect(ready).toEqual([false])
  await core.restart()
  await vi.runAllTimersAsync()
  expect(ready).toEqual([false, false])
  expect(await core.status()).toMatchObject({ state: 'ready', elevated: false })
})
