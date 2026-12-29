import { afterEach, expect, it, vi } from 'vitest'

import { CodeNotRunning, CodeStartFailed, StatusDataDamaged, type CoreStatus } from './core'
import {
  EventConnectionChanged,
  MethodAppInfo,
  MethodConnectionStart,
  MethodGroupsList,
  MethodSettingsGet,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
} from './core-types'
import { createStubCore } from './stubCore'

afterEach(() => {
  vi.useRealTimers()
})

it('does not replace settings or restart in response to a stale profile request', async () => {
  const core = createStubCore()
  const before = await core.status()
  const changed = vi.fn()
  core.onStatus(changed)
  await expect(core.profileAccess({ action: 'migrate', mode: 'plain' })).rejects.toMatchObject({ code: CodeStartFailed })
  await expect(core.profileAccess({ action: 'unlock', password: 'attempt' })).rejects.toMatchObject({ code: CodeStartFailed })
  await expect(core.profileAccess({ action: 'change', mode: 'password', password: '', stop: false }))
    .rejects.toMatchObject({ code: CodeStartFailed })
  await expect(core.resetData()).rejects.toMatchObject({ code: CodeStartFailed })
  expect(changed).not.toHaveBeenCalled()
  expect(await core.status()).toEqual(before)
  expect((await core.call(MethodAppInfo)).profileProtection).toBe('plain')
})

it('only delivers events and serves requests from a ready generation', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  const connection = vi.fn()
  core.on(EventConnectionChanged, connection)
  const status = vi.fn<(value: CoreStatus) => void>()
  core.onStatus(status)
  await core.restart()
  await expect(core.call(MethodSettingsGet)).rejects.toMatchObject({ code: CodeNotRunning })
  await vi.runAllTimersAsync()
  expect(connection).not.toHaveBeenCalled()
  expect(status.mock.calls.map(([state]) => state)).toEqual([
    { state: 'starting', elevated: false, generation: 2, revision: 2 },
    { state: 'ready', elevated: false, generation: 2, revision: 3 },
  ])
  await core.call(MethodConnectionStart)
  expect(connection).toHaveBeenCalledOnce()
  await vi.runAllTimersAsync()
})

it('keeps a locked folder closed through restart, a failed unlock and a retry', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  async function finish(reason?: string) {
    await vi.runAllTimersAsync()
    const status = await core.status()
    expect(status.state).toBe(reason ? 'down' : 'ready')
    expect(status.reason).toBe(reason)
  }
  core.failNextOpen('profile_locked')
  await core.restart()
  await finish('profile_locked')
  await expect(core.elevate()).rejects.toMatchObject({ code: CodeNotRunning })
  await expect(core.profileAccess({ action: 'unlock', password: '' })).rejects.toMatchObject({ code: CodeStartFailed })
  await core.restart()
  await finish('profile_locked')
  core.failNextOpen('profile_password')
  await core.profileAccess({ action: 'unlock', password: 'attempt' })
  await finish('profile_password')
  await expect(core.call(MethodSettingsGet)).rejects.toMatchObject({ code: CodeNotRunning })
  await core.profileAccess({ action: 'unlock', password: 'retry' })
  await finish()
  await core.restart()
  await finish()
  expect((await core.call(MethodAppInfo)).profileProtection).toBe('password')
})

it('keeps the existing mode when the next process cannot change protection', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  core.failNextOpen('profile_write')
  await core.profileAccess({ action: 'change', stop: false, mode: 'password', password: 'test' })
  await vi.runAllTimersAsync()
  expect(await core.status()).toMatchObject({ state: 'down', reason: 'profile_write' })
  await core.restart()
  await vi.runAllTimersAsync()
  expect((await core.call(MethodAppInfo)).profileProtection).toBe('plain')
})

it('requires a new migration choice after a failed write', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  core.failNextOpen('profile_choice')
  await core.restart()
  await vi.runAllTimersAsync()
  core.failNextOpen('profile_write')
  await core.profileAccess({ action: 'migrate', mode: 'plain' })
  await vi.runAllTimersAsync()
  expect(await core.status()).toMatchObject({ state: 'down', reason: 'profile_write' })
  await core.restart()
  await vi.runAllTimersAsync()
  expect(await core.status()).toMatchObject({ state: 'down', reason: 'profile_choice' })
  await core.profileAccess({ action: 'migrate', mode: 'password', password: 'new' })
  await vi.runAllTimersAsync()
  expect((await core.call(MethodAppInfo)).profileProtection).toBe('password')
})

it('only resets data for the current damage prompt', async () => {
  vi.useFakeTimers()
  const core = createStubCore()
  await core.call(MethodSettingsSet, { onboardingDone: true })
  await core.call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
  core.failNextOpen(StatusDataDamaged)
  await core.restart()
  await vi.runAllTimersAsync()
  await core.resetData()
  await expect(core.resetData()).rejects.toMatchObject({ code: CodeStartFailed })
  await vi.runAllTimersAsync()
  expect((await core.call(MethodSettingsGet)).onboardingDone).toBe(false)
  expect(await core.call(MethodGroupsList)).toEqual([])
})
