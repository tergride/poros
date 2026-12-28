import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { appControls } from '@/platform'
import { ReasonKillSwitchReleaseFailed } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { useUpdates } from './useUpdates'

afterEach(() => vi.restoreAllMocks())

it('waits for manual release of a held, pending or unconfirmed block even when the connection is idle', async () => {
  setActivePinia(createPinia())
  const core = useCoreStore()
  const updates = useUpdates()
  const install = vi.spyOn(appControls, 'update').mockResolvedValue()
  const idle = { ...core.killSwitch }
  for (const protection of [{ on: true }, { activating: true }, { error: ReasonKillSwitchReleaseFailed }]) {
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
  expect(install).toHaveBeenCalledOnce()
})
