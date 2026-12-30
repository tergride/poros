import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { KillSwitchConnected, KillSwitchOff, MethodConnectionStart, MethodConnectionStop, MethodNetworkHelper, MethodSettingsSet } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { useConnect } from './useConnect'

async function modes(tun = false) {
  const core = useCoreStore()
  await core.start()
  await core.updateSettings({ tun, systemProxy: !tun, killSwitch: KillSwitchOff })
  core.info = { ...core.info!, tunSupported: true, systemProxySupported: true, tunRequiresElevation: true, canElevate: true, networkHelper: '' }
  return { core, connect: useConnect() }
}

function delayFirstWrite(core: ReturnType<typeof useCoreStore>) {
  let release!: () => void
  const wait = new Promise<void>((resolve) => (release = resolve))
  const update = core.updateSettings
  const save = vi.spyOn(core, 'updateSettings').mockImplementationOnce(async (patch) => {
    await wait
    return update(patch)
  })
  return { save, release }
}

describe('connection settings shared by dialogs, tray and mode switches', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => vi.restoreAllMocks())

  it.each(['dialog', 'helper', 'fallback'])('honors reselecting TUN while the %s write is pending', async (entry) => {
    const original = entry === 'fallback'
    const { core, connect } = await modes(original)
    const call = vi.spyOn(core.core(), 'call')
    const { save, release } = delayFirstWrite(core)
    if (entry === 'helper') {
      core.info = { ...core.info!, networkHelper: 'missing', helperGuard: true }
      await connect.setMode('tun', true)
      call.mockResolvedValueOnce({ ...core.info, networkHelper: 'ready' })
    }
    const first = entry === 'helper' ? connect.confirmTun()
      : entry === 'dialog' ? connect.setMode('tun', true) : connect.useSystemInstead()
    await vi.waitFor(() => expect(save).toHaveBeenCalledOnce())
    const last = connect.setMode(original ? 'tun' : 'system')
    release()
    await Promise.all([first, last])
    expect(core.settings?.tun).toBe(original)
    expect(save).toHaveBeenLastCalledWith({ tun: original, systemProxy: !original })
    expect(call.mock.calls.some(([method]) => method === MethodConnectionStart)).toBe(false)
    expect(connect.adminOpen).toBe(false)
  })

  it('orders System and proxy choices even when the first reply is delayed', async () => {
    const { core, connect } = await modes()
    const { release } = delayFirstWrite(core)
    const first = connect.setMode('proxy')
    const latest = connect.setMode('system')
    release()
    await Promise.all([first, latest])
    expect(core.settings?.systemProxy).toBe(true)
  })

  it('waits for the mode dialog write before checking rights for a new Start', async () => {
    const { core, connect } = await modes()
    const call = vi.spyOn(core.core(), 'call')
    const { release } = delayFirstWrite(core)
    const first = connect.setMode('tun', true)
    const start = connect.start()
    release()
    await Promise.all([first, start])
    expect(connect.adminOpen).toBe(true)
    expect(call.mock.calls.some(([method]) => method === MethodConnectionStart)).toBe(false)
  })

  it.each(['dialog', 'toggle'])('waits for a queued %s choice before starting', async (entry) => {
    const { core, connect } = await modes()
    const call = vi.spyOn(core.core(), 'call')
    const { release } = delayFirstWrite(core)
    const previous = connect.setMode('proxy')
    const choice = entry === 'dialog' ? connect.setMode('tun', true) : connect.setMode('tun')
    const start = connect.start()
    release()
    await Promise.all([previous, choice, start])
    expect(core.settings).toMatchObject({ tun: true, systemProxy: false })
    expect(connect.adminOpen).toBe(true)
    expect(call.mock.calls.some(([method]) => method === MethodConnectionStart)).toBe(false)
  })

  it.each(['tryWithoutRights', 'elevateFromDialog', 'useSystemInstead'] as const)('drops a late %s after the preset changed', async (reply) => {
    const { core, connect } = await modes(true)
    await connect.start()
    expect(connect.adminOpen).toBe(true)
    const call = vi.spyOn(core.core(), 'call').mockResolvedValue(core.connection)
    const elevate = vi.spyOn(core, 'restartCore').mockResolvedValue()
    core.settings = { ...core.settings!, preset: 'after-dialog' }
    if (reply === 'useSystemInstead') await connect.useSystemInstead('dialog')
    else await connect[reply]()
    expect(elevate).not.toHaveBeenCalled()
    expect(call).not.toHaveBeenCalled()
    expect(connect.adminOpen).toBe(false)
  })

  it('keeps the System fallback available for the current TUN prompt', async () => {
    const { core, connect } = await modes(true)
    await connect.start()
    expect(connect.adminOpen).toBe(true)
    const call = vi.spyOn(core.core(), 'call')
      .mockResolvedValueOnce({ ...core.settings!, tun: false, systemProxy: true })
      .mockResolvedValueOnce(core.connection)
    await connect.useSystemInstead('dialog')
    expect(call.mock.calls).toEqual([
      [MethodSettingsSet, { tun: false, systemProxy: true }],
      [MethodConnectionStart],
    ])
  })

  it('does not grant a helper request after selection changed and changed back', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'missing', helperGuard: true }
    await connect.setMode('tun', true)
    expect(connect.pendingTun).not.toBeNull()
    const original = core.settings!
    core.settings = { ...original, server: 'transient' }
    core.settings = original
    const call = vi.spyOn(core.core(), 'call').mockResolvedValue({ ...core.info, networkHelper: 'ready' })
    await connect.confirmTun()
    expect(connect.pendingTun).toBeNull()
    expect(call).not.toHaveBeenCalled()
  })

  it('does not transfer a pending request to a new protection choice during a helper check', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'missing', helperGuard: false }
    await connect.setMode('tun')
    const ready = { ...core.info, networkHelper: 'ready' }
    let installed!: () => void
    const installing = new Promise<typeof ready>((resolve) => (installed = () => resolve(ready)))
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(installing)
    const choice = connect.confirmTun()
    core.settings = { ...core.settings!, killSwitch: KillSwitchConnected }
    installed()
    await choice
    expect(call.mock.calls.map(([method]) => method)).toEqual([MethodNetworkHelper])
    expect(core.settings).toMatchObject({ tun: false, killSwitch: KillSwitchConnected })
    expect(connect.pendingTun).toBeNull()
  })

  it('does not turn protection off after waiting for an earlier System write', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'missing', helperGuard: false }
    await connect.setMode('tun')
    const { release } = delayFirstWrite(core)
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce({ ...core.info, networkHelper: 'ready' })
    const approval = connect.confirmTun()
    const system = connect.setMode('proxy')
    try {
      await vi.waitFor(() => expect(connect.helperBusy).toBe(false))
      await core.updateSettings({ killSwitch: KillSwitchConnected })
    } finally {
      release()
      await Promise.all([approval, system])
    }
    expect(call.mock.calls.filter(([method]) => method === MethodSettingsSet).map(([, patch]) => patch))
      .toEqual([{ killSwitch: KillSwitchConnected }, { tun: false, systemProxy: false }])
    expect(core.settings).toMatchObject({ tun: false, systemProxy: false, killSwitch: KillSwitchConnected })
  })

  it('cancels the TUN request when the user chooses the local proxy during helper approval', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'missing', helperGuard: true }
    await connect.setMode('tun', true)
    const ready = { ...core.info, networkHelper: 'ready' }
    let installed!: () => void
    const installing = new Promise<typeof ready>((resolve) => (installed = () => resolve(ready)))
    vi.spyOn(core.core(), 'call').mockReturnValueOnce(installing)
    const confirmation = connect.confirmTun()
    await connect.setMode('proxy')
    installed()
    await confirmation
    expect(core.settings).toMatchObject({ tun: false, systemProxy: false })
    expect(connect.pendingTun).toBeNull()
  })

  it('keeps the pending TUN consent when Start comes from another surface', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'missing', helperGuard: true }
    const call = vi.spyOn(core.core(), 'call').mockResolvedValue(core.connection)
    await connect.setMode('tun')
    await connect.start()
    expect(connect.pendingTun).toMatchObject({ start: true })
    expect(call).not.toHaveBeenCalled()
  })

  it.each(['install', 'dialog', 'toggle'])('joins the pending TUN %s on a repeated Start', async (entry) => {
    const { core, connect } = await modes()
    const ready = { ...core.info!, networkHelper: 'ready', helperGuard: true, tunRequiresElevation: false, canElevate: false }
    core.info = entry === 'install' ? { ...ready, networkHelper: 'missing' } : ready
    if (entry === 'install') await connect.setMode('tun')
    let finish!: () => void
    const pending = new Promise<typeof ready>((resolve) => (finish = () => resolve(ready)))
    const call = vi.spyOn(core.core(), 'call')
      .mockReturnValueOnce(pending)
      .mockResolvedValueOnce({ ...core.settings!, tun: true, systemProxy: false })
      .mockResolvedValueOnce(core.connection)
    const choice = entry === 'install' ? connect.confirmTun()
      : entry === 'toggle' ? connect.setMode('tun') : connect.setMode('tun', true)
    const start = connect.start()
    const again = connect.start()
    const beforeReply = call.mock.calls.map(([method]) => method)
    finish()
    await Promise.all([choice, start, again])
    expect(beforeReply).toEqual([MethodNetworkHelper])
    expect(call.mock.calls.map(([method]) => method)).toEqual([MethodNetworkHelper, MethodSettingsSet, MethodConnectionStart])
    expect(core.settings?.tun).toBe(true)
  })

  it('does not start the previous mode when helper approval is declined after a second Start', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'missing', helperGuard: true }
    await connect.setMode('tun', true)
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce(core.info).mockResolvedValue(core.connection)
    await Promise.all([connect.confirmTun(), connect.start()])
    expect(call.mock.calls).toEqual([[MethodNetworkHelper, { action: 'install' }]])
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true })
  })

  it('lets Stop cancel a repeated Start while the helper reply is still pending', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'ready', helperGuard: true }
    let fail!: () => void
    const pending = new Promise<never>((_, reject) => (fail = () => reject(new Error('late helper error'))))
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
    const choice = connect.setMode('tun')
    await connect.start()
    await connect.stop()
    fail()
    await choice
    expect(call.mock.calls.map(([method]) => method)).toEqual([MethodNetworkHelper, MethodConnectionStop])
    expect(core.settings?.tun).toBe(false)
    expect(connect.pendingTun).toBeNull()
  })

  it('keeps Start pending across a previous System write and the helper check', async () => {
    const { core, connect } = await modes()
    core.info = { ...core.info!, networkHelper: 'ready', helperGuard: true }
    const { release } = delayFirstWrite(core)
    const invoke = core.core().call.bind(core.core())
    const call = vi.spyOn(core.core(), 'call').mockImplementationOnce(invoke).mockResolvedValueOnce(core.info)
    const system = connect.setMode('proxy')
    const tun = connect.setMode('tun')
    const start = connect.start()
    release()
    await Promise.all([system, tun, start])
    expect(call.mock.calls.map(([method]) => method)).toEqual([MethodSettingsSet, MethodNetworkHelper, MethodSettingsSet])
    expect(core.settings).toMatchObject({ tun: true, systemProxy: false })
    expect(connect.adminOpen).toBe(true)
  })

  it('discards queued writes and the old failure when the core is replaced', async () => {
    const { core, connect } = await modes()
    let fail!: () => void
    const pending = new Promise<never>((_, reject) => (fail = () => reject(new Error('previous core closed'))))
    const write = vi.spyOn(core, 'updateSettings').mockReturnValueOnce(pending)
    const first = connect.setMode('proxy')
    const second = connect.setMode('system')
    await core.restartCore(false)
    fail()
    const result = await Promise.allSettled([first, second])
    expect(result.map((r) => r.status)).toEqual(['fulfilled', 'fulfilled'])
    expect(write).toHaveBeenCalledOnce()
  })

  it('discards a superseded failure and applies the latest mode', async () => {
    const { core, connect } = await modes()
    const error = new Error('system setting failed')
    vi.spyOn(core, 'updateSettings').mockRejectedValueOnce(error)
    const first = connect.setMode('proxy')
    const next = connect.setMode('tun')
    await Promise.all([first, next])
    expect(core.settings).toMatchObject({ tun: true, systemProxy: false })
  })

  it('lets Stop overtake writes and cancel a queued connection', async () => {
    const { core, connect } = await modes()
    const call = vi.spyOn(core.core(), 'call')
    const { release } = delayFirstWrite(core)
    const system = connect.setMode('proxy')
    const choice = connect.setMode('tun', true)
    await connect.stop()
    expect(call.mock.calls).toEqual([[MethodConnectionStop]])
    release()
    await Promise.all([system, choice])
    expect(core.settings).toMatchObject({ tun: false, systemProxy: false })
    expect(call.mock.calls).toEqual([[MethodConnectionStop], [MethodSettingsSet, { tun: false, systemProxy: false }]])
  })
})
