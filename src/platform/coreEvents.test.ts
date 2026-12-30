import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import { afterEach, expect, it, vi } from 'vitest'

import { CodeNotRunning, createTauriCore, type CoreEvents, type CoreStatus } from './core'
import { ConnectionRunning, EventConnectionChanged, EventKillSwitchChanged } from './core-types'
import type { ShellEvent, ShellStatus } from './coreEvents'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn() }))

afterEach(() => {
  vi.resetAllMocks()
})

interface ShellPayload {
  'core-status': ShellStatus
  'core-event': ShellEvent
}

function emit<E extends keyof ShellPayload>(event: E, payload: ShellPayload[E]) {
  const listener = vi.mocked(listen).mock.calls.find(([name]) => name === event)
  if (!listener) throw new Error(`Missing listener for ${event}`)
  listener[1]({ event, id: 1, payload })
}

const connection: CoreEvents[typeof EventConnectionChanged] = {
  state: ConnectionRunning, serverId: 'test', tun: false, systemProxy: false, since: 1, error: '', errorText: '',
}
const guard: CoreEvents[typeof EventKillSwitchChanged] = {
  on: true, full: false, compatible: false, error: '', errorText: '',
}

function emitChanges(generation: number) {
  emit('core-event', { generation, method: EventConnectionChanged, params: connection })
  emit('core-event', { generation, method: EventKillSwitchChanged, params: guard })
}

it('keeps the new generation when the first status reply arrives late', async () => {
  vi.mocked(listen).mockResolvedValue(vi.fn())
  const core = await createTauriCore()
  const changed = vi.fn()
  core.on(EventConnectionChanged, changed)
  const current = { state: 'ready', elevated: false, generation: 2, revision: 5 } as const
  vi.mocked(invoke).mockResolvedValueOnce({ ...current, generation: 1, revision: 2 })
  const first = core.status()
  emit('core-status', current)
  expect(await first).toEqual(current)
  emitChanges(1)
  emitChanges(2)
  expect(changed.mock.calls).toEqual([[connection]])
})

it.each(['core-status', 'core_status'])('accepts events only from the ready core reported by %s', async (source) => {
  vi.mocked(listen).mockResolvedValue(vi.fn())
  const core = await createTauriCore()
  const status = vi.fn<(value: CoreStatus) => void>()
  const changed = vi.fn<(value: typeof connection) => void>()
  const guarded = vi.fn<(value: typeof guard) => void>()
  core.onStatus(status)
  core.on(EventConnectionChanged, changed)
  core.on(EventKillSwitchChanged, guarded)

  const ready: ShellPayload['core-status'] = { state: 'ready', elevated: false, generation: 2, revision: 5 }
  if (source === 'core_status') {
    vi.mocked(invoke).mockResolvedValueOnce(ready)
    expect((await core.status()).state).toBe('ready')
    expect(invoke).toHaveBeenCalledWith('core_status')
  } else {
    emit('core-status', { ...ready, generation: 1, revision: 2 })
    emit('core-status', ready)
    expect(status).toHaveBeenCalledTimes(2)
  }
  status.mockClear()
  emit('core-status', { ...ready, state: 'starting', revision: 4 })
  emitChanges(1)
  expect(status).not.toHaveBeenCalled()
  expect(changed).not.toHaveBeenCalled()
  expect(guarded).not.toHaveBeenCalled()

  emitChanges(2)
  expect(changed.mock.calls).toEqual([[connection]])
  expect(guarded.mock.calls).toEqual([[guard]])
  emit('core-status', { ...ready, state: 'down', revision: 6 })
  emitChanges(2)
  expect(status.mock.calls.map(([value]) => value.state)).toEqual(['down'])
  expect(changed).toHaveBeenCalledOnce()
  expect(guarded).toHaveBeenCalledOnce()
})

it('sends each desktop command to the process or prompt that the window observed', async () => {
  vi.mocked(listen).mockResolvedValue(vi.fn())
  const core = await createTauriCore()
  const status = { state: 'ready', elevated: false, generation: 0, revision: 1 } as const
  emit('core-status', status)
  await core.call('settings.get')
  await core.restart({ tunnel: true })
  emit('core-status', { ...status, generation: 1, revision: 3 })
  emit('core-status', status)
  await core.call('settings.set', { debugLog: true })
  await core.browserLogin('login', false)
  await core.restart()
  emit('core-status', { state: 'down', elevated: false, generation: 2, revision: 5, reason: 'profile_locked' })
  await core.profileAccess({ action: 'unlock', password: 'attempt' })
  emit('core-status', { state: 'down', elevated: false, generation: 3, revision: 7, reason: 'data_damaged' })
  await core.resetData()
  expect(vi.mocked(invoke).mock.calls).toEqual([
    ['core_call', { generation: 0, method: 'settings.get', params: null }],
    ['core_restart', { revision: 1, tunnel: true }],
    ['core_call', { generation: 1, method: 'settings.set', params: { debugLog: true } }],
    ['app_browser_login', { generation: 1, id: 'login', allow: false }],
    ['core_restart', { revision: 3 }],
    ['core_profile_access', { revision: 5, request: { action: 'unlock', password: 'attempt' } }],
    ['core_reset_data', { revision: 7 }],
  ])
})

it('does not send an unbound call before status, during replacement or while a profile is locked', async () => {
  vi.mocked(listen).mockResolvedValue(vi.fn())
  const core = await createTauriCore()
  await expect(core.restart()).rejects.toMatchObject({ code: CodeNotRunning })
  await expect(core.call('settings.get')).rejects.toMatchObject({ code: CodeNotRunning })
  emit('core-status', { state: 'starting', elevated: false, generation: 1, revision: 1 })
  await expect(core.call('settings.set', { debugLog: true })).rejects.toMatchObject({ code: CodeNotRunning })
  emit('core-status', { state: 'down', elevated: false, generation: 1, revision: 2, reason: 'profile_locked' })
  await expect(core.browserLogin('login', true)).rejects.toMatchObject({ code: CodeNotRunning })
  expect(invoke).not.toHaveBeenCalled()
})
