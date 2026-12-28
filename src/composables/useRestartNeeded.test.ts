import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

import { ConnectionRunning, ConnectionStarting, ConnectionStopping } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { useConnect } from './useConnect'
import { useRestartNeeded } from './useRestartNeeded'

describe('restart prompt', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('restores a pending restart from the first snapshot and keeps the dialog open on a repeat', () => {
    const core = useCoreStore()
    const running = { ...core.connection, state: ConnectionRunning }
    core.connection = { ...running, restartRequired: true }
    const restart = useRestartNeeded()
    expect(restart.needed).toBe(true)
    expect(restart.dialogOpen).toBe(false)

    restart.dialogOpen = true
    core.connection = { ...core.connection }
    expect(restart.dialogOpen).toBe(true)
    expect(restart.needed).toBe(true)

    core.connection = running
    expect(restart.needed).toBe(false)
    core.connection = { ...running, restartRequired: true }
    expect(restart.needed).toBe(true)
    expect(restart.dialogOpen).toBe(false)
  })

  it('only reconnects on Apply and leaves the chip until the core clears it', async () => {
    const core = useCoreStore()
    const restart = useRestartNeeded()
    const connect = vi.spyOn(useConnect(), 'connect').mockResolvedValue()
    core.connection = { ...core.connection, state: ConnectionRunning, restartRequired: true }
    restart.dialogOpen = true
    await nextTick()
    restart.dialogOpen = false
    await nextTick()
    expect(connect).not.toHaveBeenCalled()
    expect(restart.needed).toBe(true)

    restart.dialogOpen = true
    await restart.apply()
    expect(connect).toHaveBeenCalledOnce()
    expect(restart.dialogOpen).toBe(false)
    expect(restart.needed).toBe(true)
    core.connection = { ...core.connection, restartRequired: false }
    expect(restart.needed).toBe(false)
  })

  it.each(['Cancel', 'Stop', 'a new request in the same tick'])('ignores a late Apply after %s', async (action) => {
    const core = useCoreStore()
    const restart = useRestartNeeded()
    const connect = vi.spyOn(useConnect(), 'connect').mockResolvedValue()
    const idle = core.connection
    const pending = { ...idle, state: ConnectionRunning, restartRequired: true }
    core.connection = pending
    restart.dialogOpen = true

    if (action === 'Cancel') {
      restart.dialogOpen = false
    } else {
      core.connection = { ...idle, state: ConnectionStopping }
      if (action !== 'Stop') core.connection = pending
    }
    expect(restart.dialogOpen).toBe(false)
    expect(restart.needed).toBe(action !== 'Stop')
    await restart.apply()
    expect(connect).not.toHaveBeenCalled()
  })

  it('tracks the preset through startup and closes the dialog when the connection stops', () => {
    const core = useCoreStore()
    const restart = useRestartNeeded()
    const idle = core.connection
    core.connection = { ...idle, state: ConnectionStarting, preset: 'active' }
    expect(restart.presetInUse('active')).toBe(true)
    expect(restart.needed).toBe(false)

    core.connection = { ...core.connection, state: ConnectionRunning, restartRequired: true }
    expect(restart.presetInUse('active')).toBe(true)
    expect(restart.presetInUse('other')).toBe(false)
    restart.dialogOpen = true
    core.connection = { ...idle, state: ConnectionStopping, preset: 'active' }
    expect(restart.presetInUse('active')).toBe(false)
    expect(restart.needed).toBe(false)
    expect(restart.dialogOpen).toBe(false)
  })
})
