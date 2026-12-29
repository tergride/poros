import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import * as platform from '@/platform'
import { appControls } from '@/platform'
import { ReasonKillSwitchReleaseFailed, UpdateIdle, UpdateReady } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import { useUpdates } from './useUpdates'

afterEach(() => vi.restoreAllMocks())

async function setup() {
  setActivePinia(createPinia())
  const client = createStubCore()
  vi.spyOn(platform, 'useCore').mockResolvedValue(client)
  const core = useCoreStore()
  await core.start()
  core.updates = { ...core.updates, state: UpdateReady, version: '0.1.1' }
  const install = vi.spyOn(appControls, 'update').mockResolvedValue()
  return { client, core, updates: useUpdates(), install }
}

it('waits for manual release of a held, pending or unconfirmed block even when the connection is idle', async () => {
  const { core, updates, install } = await setup()
  const idle = { ...core.killSwitch }
  for (const protection of [{ on: true }, { activating: true }, { guardUnknown: true }, { error: ReasonKillSwitchReleaseFailed }]) {
    core.killSwitch = { ...idle, ...protection }
    await updates.install()
    expect(updates.disconnectOpen).toBe(true)
    updates.disconnectOpen = false
  }
  core.killSwitch = idle
  core.connection.proxyReleaseFailed = true
  await updates.install()
  expect(updates.disconnectOpen).toBe(true)
  updates.disconnectOpen = false
  core.connection.proxyReleaseFailed = false
  expect(install).not.toHaveBeenCalled()
  await updates.install()
  expect(install.mock.calls).toEqual([[core.status.generation, '0.1.1']])
})

it('keeps the original release on a pending request and lets the next offer be chosen separately', async () => {
  const { core, updates, install } = await setup()
  let fail!: (cause: Error) => void
  install.mockImplementationOnce(() => new Promise((_, reject) => (fail = reject)))
  const first = updates.install()
  core.updates.version = '0.1.2'
  await updates.install()
  expect(install.mock.calls).toEqual([[core.status.generation, '0.1.1']])
  fail(new Error('the chosen version is no longer ready'))
  await expect(first).resolves.toBeUndefined()
  await updates.install()
  expect(install).toHaveBeenLastCalledWith(core.status.generation, '0.1.2')
})

it('requires a ready release and a complete snapshot of the current core', async () => {
  const { core, updates, install } = await setup()
  expect(updates.offer).toBe(true)
  core.synchronized = false
  await updates.install()
  expect(updates.offer).toBe(false)
  core.synchronized = true
  core.updates.state = UpdateIdle
  await updates.install()
  core.updates.state = UpdateReady
  core.updates.version = ''
  await updates.install()
  expect(install).not.toHaveBeenCalled()
})

it('shares a pending installation across the banner and settings and allows a retry after failure', async () => {
  const { updates, install } = await setup()
  let fail!: (cause: Error) => void
  install.mockImplementationOnce(() => new Promise((_, reject) => (fail = reject)))
  const first = updates.install()
  await useUpdates().install()
  expect(install).toHaveBeenCalledOnce()
  fail(new Error('could not start'))
  await expect(first).rejects.toThrow('could not start')
  await updates.install()
  expect(install).toHaveBeenCalledTimes(2)
})

it('closes the old disconnect notice on restart but still defers the same release', async () => {
  const { core, updates } = await setup()
  const downloaded = core.updates
  updates.putOff()
  core.killSwitch.on = true
  await updates.install()
  expect(updates.disconnectOpen).toBe(true)
  await core.restartCore(false)
  expect(updates.disconnectOpen).toBe(false)
  core.updates = downloaded
  expect(updates.offer).toBe(false)
  core.updates.version = '0.1.2'
  expect(updates.offer).toBe(true)
})

it('discards late installer failures and open dialogs across a profile prompt', async () => {
  const { client, core, updates, install } = await setup()
  let fail!: (cause: Error) => void
  install.mockImplementationOnce(() => new Promise((_, reject) => (fail = reject)))
  const first = updates.install()
  updates.notesOpen = true
  updates.checkedByHand = true
  client.failNextOpen('profile_locked')
  await client.restart()
  await vi.waitFor(() => expect(core.profileBlocked).toBe(true))
  fail(new Error('late error'))
  await expect(first).resolves.toBeUndefined()
  expect(updates.notesOpen).toBe(false)
  expect(updates.checkedByHand).toBe(false)
  expect(updates.offer).toBe(false)
})

it('does not report a rejected check as a successful manual check', async () => {
  const { client, core, updates } = await setup()
  core.updates.state = UpdateIdle
  vi.spyOn(client, 'call').mockRejectedValueOnce(new Error('request refused'))
  await expect(updates.check()).rejects.toThrow('request refused')
  expect(updates.checkedByHand).toBe(false)
})
