import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

import * as platform from '@/platform'
import { CodeElevationCancelled, type CoreError } from '@/platform'
import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  ConnectionStopping,
  KillSwitchConnected,
  KillSwitchOff,
  MethodConnectionStart,
  MethodConnectionStop,
  MethodGroupsAdd,
  MethodGroupsRemove,
  MethodNetworkHelper,
  MethodServersSave,
  MethodSettingsSet,
  MethodSubscriptionsAdd,
  ReasonKillSwitchFailed,
  ReasonKillSwitchReleaseFailed,
  ReasonLoginCancelled,
  ReasonTunTaken,
  ReasonTunUnavailable,
  type SettingsView,
} from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import { useConnect } from './useConnect'

const settle = () => new Promise((resolve) => setTimeout(resolve, 20))

/** A standard user core with a subscription, with the given settings. */
async function prepare(settings: Parameters<ReturnType<typeof useCoreStore>['updateSettings']>[0]) {
  const core = useCoreStore()
  await core.start()
  await core.core().restart()
  await settle()
  if (!core.servers.length) {
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()
  }
  await core.updateSettings({
    onboardingDone: true,
    server: core.servers[0]!.id,
    tun: false,
    systemProxy: !settings.tun,
    killSwitch: KillSwitchOff,
    autoConnect: true,
    spoofDefault: false,
    ...settings,
  })
  return core
}

describe('Windows service process selection', () => {
  beforeEach(() => setActivePinia(createPinia()))

  async function windows(ready: boolean, tun = false) {
    const client = createStubCore()
    client.windowsService(ready)
    const source = vi.spyOn(platform, 'useCore').mockResolvedValueOnce(client)
    try {
      const core = await prepare({ tun })
      return { client, core, connect: useConnect() }
    } finally {
      source.mockRestore()
    }
  }

  it('keeps the proxy while TLS is pending and carries the confirmed choice only into the requested TUN worker', async () => {
    const { client, core, connect } = await windows(true)
    await connect.start()
    await vi.waitFor(() => expect(core.running).toBe(true))
    await core.updateSettings({ spoofDefault: true, spoofSni: 'other.example.com' })
    const restart = vi.spyOn(client, 'restart')
    await connect.setMode('tun')
    expect(connect.pendingTLS).not.toBeNull()
    expect(restart).not.toHaveBeenCalled()
    expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: false })
    await connect.confirmTLS()
    await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: true }))
    expect(restart).toHaveBeenCalledTimes(1)
    expect(core.info?.windowsTunCore).toBe('installed')
    await connect.setMode('system')
    expect(connect.pendingTLS).not.toBeNull()
    expect(restart).toHaveBeenCalledTimes(1)
    expect(core.connection.tun).toBe(true)
    await connect.stop()
    expect(connect.pendingTLS).toBeNull()
  })

  it.each(['protected', 'unknown', 'stop'])('resets the installed worker with the guard %s', async (outcome) => {
    const { client, core, connect } = await windows(true, true)
    await core.updateSettings({ killSwitch: KillSwitchConnected })
    await connect.start()
    await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: true }))
    const server = core.connection.serverId
    const restart = vi.spyOn(client, 'restart')
    const replace = core.restartCore
    vi.spyOn(core, 'restartCore').mockImplementationOnce(async () => {
      await replace()
      if (outcome === 'unknown') client.loseGuard()
      if (outcome === 'stop') await connect.stop()
    })
    const call = vi.spyOn(client, 'call')
    if (outcome === 'unknown') {
      await expect(connect.resetConnection()).rejects.toMatchObject({ data: { reason: ReasonKillSwitchFailed } })
    } else await connect.resetConnection()
    expect(restart.mock.calls).toEqual([[{ tunnel: true }]])
    expect(core.info?.windowsTunCore).toBe('installed')
    if (outcome === 'protected') {
      await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: true, serverId: server }))
      expect(core.killSwitch).toMatchObject({ on: true, tunnel: true, error: '' })
    } else {
      expect(call.mock.calls.some(([m]) => m === MethodConnectionStart)).toBe(false)
    }
  })

  it('switches a running proxy to the verified worker and back without carrying a request ID', async () => {
    const { client, core, connect } = await windows(true)
    await core.updateSettings({ killSwitch: 'connected' })
    const restart = vi.spyOn(client, 'restart')
    const server = core.settings!.server
    await connect.start()
    await vi.waitFor(() => expect(core.running).toBe(true))
    await connect.setMode('tun')
    await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: true, serverId: server }))
    expect(core.info).toMatchObject({ windowsTunCore: 'installed', elevated: false, helperGuard: true })
    expect(core.killSwitch).toMatchObject({ on: true, tunnel: true, error: '' })
    expect(restart.mock.calls).toEqual([[{ tunnel: true }]])
    await connect.setMode('system')
    await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: false, systemProxy: true, serverId: server }))
    expect(core.info?.windowsTunCore).toBe('portable')
    expect(core.killSwitch.on).toBe(true)
    expect(core.killSwitch.tunnel).toBeFalsy()
    expect(restart.mock.calls).toEqual([[{ tunnel: true }], []])
    expect(core.status.elevated).toBe(false)
  })

  it('installs only with consent and releases the idle worker before removing the service', async () => {
    const { client, core, connect } = await windows(false)
    const restart = vi.spyOn(client, 'restart')
    await connect.setMode('tun', true)
    expect(restart).not.toHaveBeenCalled()
    expect(core.info?.networkHelper).toBe('missing')
    await connect.confirmTun()
    await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: true, systemProxy: false }))
    expect(core.info?.windowsTunCore).toBe('installed')
    await connect.manageHelper('remove')
    expect(core.info?.networkHelper).toBe('ready')
    await connect.stop()
    await vi.waitFor(() => expect(core.connection.state).toBe(ConnectionIdle))
    await connect.manageHelper('remove')
    expect(core.info).toMatchObject({ windowsTunCore: 'portable', networkHelper: 'missing' })
    expect(core.settings).toMatchObject({ tun: false, systemProxy: false })
    expect(restart.mock.calls).toEqual([[{ tunnel: true }], []])
  })

  it.each(['stop', 'selection', 'repeat'])('handles %s during worker preparation without a stale start', async (action) => {
    const { client, core, connect } = await windows(true, true)
    const restart = client.restart
    let finish!: () => void
    const wait = new Promise<void>((resolve) => (finish = resolve))
    const switchCore = vi.spyOn(client, 'restart').mockImplementationOnce(async (options) => {
      await wait
      await restart(options)
    })
    const call = vi.spyOn(client, 'call')
    const first = connect.start()
    expect(connect.restartBusy).toBe(true)
    await vi.waitFor(() => expect(switchCore).toHaveBeenCalledOnce())
    if (action === 'stop') await connect.stop()
    else if (action === 'selection') await core.updateSettings({ server: '' })
    else await connect.start()
    finish()
    await first
    expect(switchCore).toHaveBeenCalledTimes(1)
    expect(call.mock.calls.filter(([method]) => method === MethodConnectionStart)).toHaveLength(action === 'repeat' ? 1 : 0)
    expect(connect.restartBusy).toBe(false)
  })

  it('does not replace the proxy after Stop during the TLS check', async () => {
    const { client, connect } = await windows(true, true)
    const restart = vi.spyOn(client, 'restart')
    let finish!: (value: boolean) => void
    const wait = new Promise<boolean>((resolve) => { finish = resolve })
    vi.spyOn(client, 'call').mockReturnValueOnce(wait)
    const starting = connect.start()
    expect(connect.restartBusy).toBe(true)
    await connect.stop()
    finish(true)
    await starting
    expect(restart).not.toHaveBeenCalled()
    expect(connect.pendingTLS).toBeNull()
    expect(connect.restartBusy).toBe(false)
  })

  it('requires fresh consent if another folder removed the service before startup', async () => {
    const { client, core, connect } = await windows(true, true)
    client.windowsService(false)
    await connect.start()
    expect(connect.pendingTun).toMatchObject({ start: true })
    expect(core.info).toMatchObject({ windowsTunCore: 'portable', networkHelper: 'missing' })
    expect(core.connection.state).toBe(ConnectionIdle)
  })
})

describe('desktop capabilities', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('starts TUN directly with an available system helper', async () => {
    const core = await prepare({ tun: true })
    core.info = { ...core.info!, windowsTunCore: undefined, helperGuard: true, networkHelper: 'ready' }
    const connect = useConnect()
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce(core.connection)
    await connect.start()
    expect(connect.pendingTun).toBeNull()
    expect(call).toHaveBeenCalledWith(MethodConnectionStart)
    call.mockRestore()
  })

  it('keeps PF consent separate from TUN installation and connection settings', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    const connect = useConnect()
    const info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'ready', pfReset: 'required', helperGuard: false }
    core.info = info
    const call = vi.spyOn(core.core(), 'call')
    call.mockResolvedValueOnce({ ...info, pfReset: 'allowed', helperGuard: true })
    expect(await connect.manageHelper('allowPFReset')).toBe(true)
    expect(core.info?.helperGuard).toBe(true)
    call.mockResolvedValueOnce(info)
    expect(await connect.manageHelper('denyPFReset')).toBe(true)
    call.mockRestore()
    expect(core.info?.helperGuard).toBe(false)
    expect(core.settings).toMatchObject({ tun: false, killSwitch: KillSwitchConnected })
    await connect.setMode('tun')
    expect(connect.pendingTun).not.toBeNull()
  })

  it('keeps helper changes blocked until the system block is accounted for', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, networkHelper: 'ready', helperGuard: true, pfReset: 'allowed' }
    const connect = useConnect()
    const call = vi.spyOn(core.core(), 'call').mockResolvedValue(core.info)
    try {
      const idle = core.killSwitch
      for (const change of [{ guardUnknown: true }, { error: ReasonKillSwitchReleaseFailed }, { on: true, full: true }]) {
        core.killSwitch = { ...idle, ...change }
        for (const action of ['install', 'remove', 'denyPFReset', 'allowPFReset'] as const) {
          expect(await connect.manageHelper(action)).toBe(false)
        }
      }
      expect(call).not.toHaveBeenCalled()
      expect(await connect.manageHelper('check')).toBe(true)
      core.killSwitch = { ...idle, on: true }
      expect(await connect.manageHelper('allowPFReset')).toBe(true)
      expect(call).toHaveBeenCalledTimes(2)
    } finally {
      call.mockRestore()
    }
  })

  it.each(['newer', 'unavailable'])('does not request Windows maintenance when the component is %s', async (status) => {
    const core = await prepare({})
    core.info = { ...core.info!, windowsTunCore: 'portable', networkHelper: status }
    const connect = useConnect()
    const call = vi.spyOn(core.core(), 'call')
    await connect.setMode('tun', true)
    expect(connect.tunIssue).toBe(`helper.${status}`)
    expect(connect.pendingTun).not.toBeNull()
    await connect.confirmTun()
    expect(await connect.manageHelper('install')).toBe(false)
    expect(await connect.manageHelper('remove')).toBe(false)
    expect(call).not.toHaveBeenCalled()
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true })
    call.mockResolvedValueOnce({ ...core.info, networkHelper: 'ready' })
    expect(await connect.manageHelper('check')).toBe(true)
    expect(connect.tunIssue).toBeUndefined()
    call.mockRestore()
  })

  it('retains the selected Windows protection when the service cannot enforce it', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: 'portable', networkHelper: 'missing', helperGuard: false }
    const connect = useConnect()
    const call = vi.spyOn(core.core(), 'call')
    await connect.setMode('tun')
    expect(connect.tunIssue).toBe('helper.windowsGuard')
    await connect.confirmTun()
    expect(call).not.toHaveBeenCalled()
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true, killSwitch: KillSwitchConnected })
    call.mockRestore()
  })

  it('keeps Windows proxy settings and the same process when installation is refused', async () => {
    const core = await prepare({})
    core.info = { ...core.info!, windowsTunCore: 'portable', networkHelper: 'missing' }
    const connect = useConnect()
    const generation = core.generation
    const call = vi.spyOn(core.core(), 'call').mockRejectedValueOnce({ code: CodeElevationCancelled, message: 'cancelled' })
    await connect.setMode('tun', true)
    await connect.confirmTun()
    expect(call).toHaveBeenCalledExactlyOnceWith(MethodNetworkHelper, { action: 'install' })
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true })
    expect(core.generation).toBe(generation)
    expect(connect.pendingTun).toBeNull()
    expect(connect.helperBusy).toBe(false)
    call.mockRestore()
  })

  it('keeps the previous modes if helper installation or the warning is declined', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'missing' }
    const connect = useConnect()
    await connect.setMode('tun', true)
    expect(connect.pendingTun).toMatchObject({ start: true })
    connect.pendingTun = null
    await connect.confirmTun()
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true, killSwitch: KillSwitchConnected })
    await connect.setMode('tun')
    const call = vi.spyOn(core.core(), 'call').mockRejectedValueOnce(new Error('declined'))
    await expect(connect.confirmTun()).rejects.toThrow('declined')
    call.mockRestore()
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true, killSwitch: KillSwitchConnected })
    expect(connect.helperBusy).toBe(false)
  })

  it.each([ReasonTunUnavailable, ReasonTunTaken])('clears only the previous %s warning after the helper becomes ready', async (reason) => {
    const core = await prepare({})
    const connect = useConnect()
    const ui = useUiStore()
    const ready = { ...core.info!, windowsTunCore: undefined, networkHelper: 'ready', helperGuard: false }
    const call = vi.spyOn(core.core(), 'call')
    ui.notice = { tone: 'warn', text: 'Previous warning', reason }
    call.mockResolvedValueOnce(ready)
    await connect.manageHelper('install')
    expect(ui.notice).toBeNull()

    ui.notice = { tone: 'warn', text: 'Unrelated' }
    call.mockResolvedValueOnce(ready)
    await connect.manageHelper('check')
    expect(ui.notice?.text).toBe('Unrelated')

    ui.notice = { tone: 'warn', text: 'Previous', reason }
    call.mockResolvedValueOnce(ready)
    const retry = connect.manageHelper('check')
    ui.notice = { tone: 'warn', text: 'New failure', reason }
    await retry
    expect(ui.notice?.text).toBe('New failure')
    call.mockRestore()
  })

  it('enables TUN without a system block only after consent and a successful helper check', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'ready', helperGuard: false }
    const connect = useConnect()
    await connect.setMode('tun')
    expect(core.settings?.tun).toBe(false)
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce(core.info)
    await connect.confirmTun()
    call.mockRestore()
    expect(core.settings).toMatchObject({ tun: true, killSwitch: KillSwitchOff })
    expect(core.status.elevated).toBe(false)
  })

  it('preserves the selected protection when the helper provides a system guard', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'missing', helperGuard: true }
    const connect = useConnect()
    await connect.setMode('tun')
    expect(connect.pendingTun).not.toBeNull()
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce({ ...core.info, networkHelper: 'ready' })
    await connect.confirmTun()
    call.mockRestore()
    expect(core.settings).toMatchObject({ tun: true, killSwitch: KillSwitchConnected })
    expect(core.status.elevated).toBe(false)
  })

  it('asks again if the newly installed helper cannot keep the selected protection', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'missing', helperGuard: true }
    const connect = useConnect()
    await connect.setMode('tun')
    const call = vi.spyOn(core.core(), 'call')
      .mockResolvedValueOnce({ ...core.info, networkHelper: 'ready', helperGuard: false })
    try {
      await connect.confirmTun()
      expect(connect.pendingTun).not.toBeNull()
      expect(core.settings).toMatchObject({ tun: false, killSwitch: KillSwitchConnected })
      expect(call.mock.calls).toEqual([[MethodNetworkHelper, { action: 'install' }]])
      call.mockResolvedValueOnce(core.info)
      await connect.confirmTun()
      expect(core.settings).toMatchObject({ tun: true, killSwitch: KillSwitchOff })
      expect(connect.pendingTun).toBeNull()
    } finally {
      call.mockRestore()
    }
  })

  it('respects Stop while waiting for the network helper', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'missing', helperGuard: true }
    const connect = useConnect()
    await connect.setMode('tun', true)
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce({ ...core.info, networkHelper: 'ready' })
    try {
      const confirming = connect.confirmTun()
      await connect.stop()
      await confirming
      expect(core.settings).toMatchObject({ tun: false, systemProxy: true })
      expect(call).not.toHaveBeenCalledWith(MethodConnectionStart)
    } finally {
      call.mockRestore()
    }
  })

  it('ignores a late helper installation after TUN was turned off', async () => {
    const core = await prepare({ killSwitch: KillSwitchConnected })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'missing', helperGuard: false }
    const connect = useConnect()
    await connect.setMode('tun', true)
    expect(connect.pendingTun).not.toBeNull()
    const ready = { ...core.info, networkHelper: 'ready' }
    let installed!: (info: typeof ready) => void
    const pending = new Promise<typeof ready>((resolve) => (installed = resolve))
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
    try {
      const confirming = connect.confirmTun()
      await connect.setMode('system')
      installed(ready)
      await confirming
      expect(core.settings).toMatchObject({ tun: false, systemProxy: true, killSwitch: KillSwitchConnected })
      expect(core.connection.state).toBe(ConnectionIdle)
    } finally {
      call.mockRestore()
      await connect.stop()
    }
  })

  it.each(['install', 'remove', 'failure'])('ignores a late helper %s after core replacement', async (outcome) => {
    const removing = outcome === 'remove'
    const core = await prepare({ tun: removing })
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: removing ? 'ready' : 'missing' }
    const connect = useConnect()
    if (!removing) await connect.setMode('tun', true)
    const ui = useUiStore()
    ui.notice = { tone: 'warn', text: 'Unavailable', reason: ReasonTunUnavailable }
    const reply = { ...core.info, networkHelper: removing ? 'missing' : 'ready' }
    let finish!: () => void
    const pending = new Promise<typeof reply>((resolve, reject) => {
      finish = () => outcome === 'failure' ? reject(new Error('old helper failed')) : resolve(reply)
    })
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
    try {
      const request = removing ? connect.manageHelper('remove') : connect.confirmTun()
      expect(connect.helperBusy).toBe(true)
      await core.restartCore()
      const current = core.info
      expect(connect.helperBusy).toBe(false)
      finish()
      await request
      expect(core.info).toBe(current)
      expect(ui.notice?.reason).toBe(ReasonTunUnavailable)
      expect(core.settings?.tun).toBe(removing)
      expect(call).not.toHaveBeenCalledWith(MethodSettingsSet, expect.anything())
      expect(call).not.toHaveBeenCalledWith(MethodConnectionStart)
    } finally {
      call.mockRestore()
    }
  })

  it('keeps the core unprivileged and prevents unsupported mode changes', async () => {
    const core = await prepare({ systemProxy: false, autoConnect: false })
    core.info = { ...core.info!, tunSupported: false, systemProxySupported: false }
    const connect = useConnect()
    await connect.autoStart()
    await connect.setMode('tun')
    await connect.setMode('system')
    expect(core.status.elevated).toBe(false)
    expect(connect.pendingTun).toBeNull()
    expect(core.settings).toMatchObject({ tun: false, systemProxy: false })
  })

  it('lets the user turn off unsupported modes saved on a different system', async () => {
    const core = await prepare({ tun: true })
    core.info = { ...core.info!, tunSupported: false, systemProxySupported: false }
    const connect = useConnect()
    await connect.setMode('proxy')
    expect(core.settings).toMatchObject({ tun: false, systemProxy: false })
    expect(connect.pendingTun).toBeNull()
  })
})

describe('TLS spoofing', () => {
  beforeEach(() => setActivePinia(createPinia()))

  const saved = { spoofDefault: true, spoofSni: 'www.example.com' }

  beforeEach(() => {
    const source = vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
    return () => { source.mockRestore() }
  })

  it('asks before restoring a connection and grants exactly one start without changing the saved options', async () => {
    const core = await prepare(saved)
    core.info!.resumeServer = core.settings!.server
    const connect = useConnect()
    await connect.autoStart()
    expect(connect.pendingTLS).not.toBeNull()
    expect(core.connection.state).toBe(ConnectionIdle)
    const call = vi.spyOn(core.core(), 'call')
    try {
      await Promise.all([connect.confirmTLS(), connect.confirmTLS()])
      await vi.waitFor(() => expect(core.running).toBe(true))
      expect(call.mock.calls.filter(([method]) => method === MethodConnectionStart)).toHaveLength(1)
    } finally {
      call.mockRestore()
    }
    expect(core.status.elevated).toBe(false)
    expect(connect.pendingTLS).toBeNull()
    expect(core.settings).toMatchObject(saved)
    const current = core.connection.requestId
    await connect.start()
    expect(connect.pendingTLS).not.toBeNull()
    connect.pendingTLS = null
    await connect.confirmTLS()
    expect(core.connection.requestId).toBe(current)
    expect(core.running).toBe(true)
  })

  it('drops pending consent after a mode change, a settings edit or Stop', async () => {
    const core = await prepare(saved)
    const connect = useConnect()
    await connect.start()
    expect(connect.pendingTLS).not.toBeNull()
    await connect.setMode('proxy')
    await connect.confirmTLS()
    expect(core.connection.state).toBe(ConnectionIdle)
    await connect.start()
    expect(connect.pendingTLS).not.toBeNull()
    await core.updateSettings({ spoofSni: 'other.example.com' })
    expect(connect.pendingTLS).toBeNull()
    await connect.start()
    await connect.stop()
    expect(connect.pendingTLS).toBeNull()
    await connect.confirmTLS()
    await settle()
    expect(core.connection.state).toBe(ConnectionIdle)
  })

  it('checks a reset before giving up a working proxy', async () => {
    const core = await prepare({})
    const connect = useConnect()
    await connect.start()
    await vi.waitFor(() => expect(core.running).toBe(true))
    const generation = core.generation
    await core.updateSettings(saved)
    await connect.resetConnection()
    expect(connect.pendingTLS?.reset).toBe(true)
    expect(core.generation).toBe(generation)
    expect(core.running).toBe(true)
    await connect.confirmTLS()
    await vi.waitFor(() => expect(core.running).toBe(true))
    expect(core.generation).toBeGreaterThan(generation)
    expect(core.settings).toMatchObject(saved)
  })
})

describe('changing an active connection', () => {
  beforeEach(() => setActivePinia(createPinia()))

  async function runningProxy() {
    const core = await prepare({})
    const connect = useConnect()
    await connect.connect()
    await vi.waitFor(() => expect(core.running).toBe(true))
    expect(core.connection.requestId).toBeGreaterThan(0)
    const { server, preset } = core.settings!
    return { core, connect, target: { requestId: core.connection.requestId, server, preset, tun: true, systemProxy: false } }
  }

  it('switches between System and the local proxy without restarting the current connection', async () => {
    const { core, connect } = await runningProxy()
    const call = vi.spyOn(core.core(), 'call')
    const requestId = core.connection.requestId
    try {
      await connect.setMode('proxy')
      await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, requestId, tun: false, systemProxy: false }))
      await connect.setMode('system')
      await vi.waitFor(() => expect(core.connection).toMatchObject({ state: ConnectionRunning, requestId, tun: false, systemProxy: true }))
      expect(call.mock.calls.map(([method]) => method)).toEqual([MethodSettingsSet, MethodSettingsSet])
    } finally {
      call.mockRestore()
      await connect.stop()
    }
  })

  async function selectTunOverProxy() {
    const proxy = await runningProxy()
    await proxy.connect.setMode('tun')
    expect(proxy.connect.pendingTun).not.toBeNull()
    return proxy
  }

  it('does not reconnect a different selection after a reset', async () => {
    const { core, connect } = await runningProxy()
    const restart = core.restartCore
    const replacing = vi.spyOn(core, 'restartCore').mockImplementationOnce(async () => {
      await restart()
      await core.updateSettings({ server: core.servers[1]!.id })
    })
    const call = vi.spyOn(core.core(), 'call')
    try {
      await connect.resetConnection()
      expect(call.mock.calls.some(([method]) => method === MethodConnectionStart)).toBe(false)
      expect(connect.resetting).toBe(false)
    } finally {
      replacing.mockRestore()
      call.mockRestore()
    }
  })

  it.each(['Stop', 'core replacement'])('ignores a late installation after %s', async (action) => {
    const { core, connect } = await selectTunOverProxy()
    expect(core.settings).toMatchObject({ tun: false, systemProxy: true })
    expect(core.connection).toMatchObject({ state: ConnectionRunning, tun: false, systemProxy: true })
    if (action === 'Stop') await connect.stop()
    else await core.restartCore()
    const call = vi.spyOn(core.core(), 'call')
    try {
      expect(connect.pendingTun).toBeNull()
      await connect.confirmTun()
      expect(call).not.toHaveBeenCalled()
      expect(core.status.elevated).toBe(false)
    } finally {
      call.mockRestore()
    }
  })

  it('keeps the original proxy request when installing the TUN helper', async () => {
    const { core, connect, target } = await runningProxy()
    core.info = { ...core.info!, windowsTunCore: undefined, networkHelper: 'missing', helperGuard: true }
    const ready = { ...core.info, networkHelper: 'ready' }
    const client = core.core()
    const invoke = client.call.bind(client)
    const call = vi.spyOn(client, 'call')
      .mockResolvedValueOnce(ready)
      .mockImplementationOnce(invoke)
      .mockResolvedValueOnce(core.connection)
    try {
      await connect.setMode('tun')
      expect(connect.pendingTun).not.toBeNull()
      expect(call).not.toHaveBeenCalled()
      await connect.confirmTun()
      expect(core.settings?.tun).toBe(true)
      expect(call.mock.calls).toEqual([
        [MethodNetworkHelper, { action: 'install' }],
        [MethodSettingsSet, { tun: true, systemProxy: false }],
        [MethodConnectionStart, { target }],
      ])
    } finally {
      call.mockRestore()
      await connect.stop()
    }
  })

  it.each(['Stop', 'core replacement'])('ignores a late TUN refusal after %s', async (action) => {
    const { core, connect } = await selectTunOverProxy()
    let refuse!: (error: CoreError) => void
    const pending = new Promise<never>((_, reject) => (refuse = reject))
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
    try {
      const attempt = connect.confirmTun()
      if (action === 'Stop') await connect.stop()
      else await core.restartCore()
      refuse({ code: 1, message: 'service unavailable', data: { reason: ReasonTunUnavailable } })
      await attempt
      expect(connect.pendingTun).toBeNull()
    } finally {
      call.mockRestore()
    }
  })

  it.each(['server', 'preset', 'TUN', 'Stop'])('honors %s when F5 reports idle before the settings reply', async (action) => {
    const core = await prepare({})
    const connect = useConnect()
    const client = core.core()
    const server = core.servers[0]!
    const preset = core.presets.find((p) => p.id !== core.settings!.preset)!
    const group = await client.call(MethodGroupsAdd, { name: 'F5' })
    const gateway = await client.call(MethodServersSave, {
      id: '',
      groupId: group.id,
      profile: { type: 'openconnect', server: 'vpn.example.org', server_port: 443, openconnect: { flavor: 'f5', saml: true } },
    })
    await core.load()
    await core.updateSettings({ server: gateway.id })
    await connect.start()
    await vi.waitFor(() => expect(core.connection.login).toBeDefined())
    const requestId = core.connection.requestId
    const update = core.updateSettings
    const save = vi.spyOn(core, 'updateSettings').mockImplementationOnce(async (patch) => {
      const saved = await update(patch)
      expect(core.connection).toMatchObject({ state: ConnectionIdle, error: ReasonLoginCancelled, requestId })
      if (action === 'Stop') await connect.stop()
      return saved
    })
    try {
      if (action === 'TUN') await connect.setMode('tun')
      else if (action === 'preset') await connect.choosePreset(preset.id)
      else await connect.chooseServer(server.id)

      if (action === 'Stop') {
        expect(core.settings?.server).toBe(server.id)
        expect(core.connection.state).toBe(ConnectionIdle)
      } else if (action === 'TUN') {
        expect(connect.pendingTun).not.toBeNull()
        expect(save).not.toHaveBeenCalled()
        expect(core.connection.login).toBeDefined()
      } else {
        if (action === 'preset') {
          await vi.waitFor(() => expect(core.connection.login).toBeDefined())
          await client.browserLogin(core.connection.login!.id, true)
        }
        await vi.waitFor(() => expect(core.running).toBe(true))
        if (action === 'preset') expect(core.connection.preset).toBe(preset.id)
        else expect(core.connection.serverId).toBe(server.id)
      }
    } finally {
      save.mockRestore()
      await connect.stop()
      await client.call(MethodGroupsRemove, { id: group.id })
    }
  })

  it.each([false, true])('waits for the selected server before Start, stopped=%s', async (stop) => {
    const core = await prepare({})
    const connect = useConnect()
    const other = core.servers.find((s) => s.id !== core.settings!.server)!
    const update = core.updateSettings
    const save = vi.spyOn(core, 'updateSettings').mockImplementationOnce(async (patch) => {
      await nextTick()
      return update(patch)
    })
    const call = vi.spyOn(core.core(), 'call')
    try {
      const selecting = connect.chooseServer(other.id)
      const starting = connect.start()
      if (stop) await connect.stop()
      await Promise.all([selecting, starting])
      expect(core.settings?.server).toBe(other.id)
      const methods = call.mock.calls.map(([method]) => method)
      if (stop) {
        expect(methods).not.toContain(MethodConnectionStart)
      } else {
        expect(methods.indexOf(MethodConnectionStart)).toBeGreaterThan(methods.indexOf(MethodSettingsSet))
        await vi.waitFor(() => expect(core.connection.serverId).toBe(other.id))
      }
    } finally {
      save.mockRestore()
      call.mockRestore()
      await connect.stop()
    }
  })

  it('keeps the original preset when it is reselected before the first write finishes', async () => {
    const core = await prepare({})
    const connect = useConnect()
    await connect.connect()
    await vi.waitFor(() => expect(core.running).toBe(true))
    const original = core.settings!.preset
    const other = core.presets.find((p) => p.id !== original)!
    const since = core.connection.since
    const update = core.updateSettings
    const save = vi.spyOn(core, 'updateSettings').mockImplementationOnce(async (patch) => {
      await nextTick()
      return update(patch)
    })
    try {
      await Promise.all([connect.choosePreset(other.id), connect.choosePreset(original)])
      expect(core.settings?.preset).toBe(original)
      expect(core.connection).toMatchObject({ state: ConnectionRunning, preset: original, since })
    } finally {
      save.mockRestore()
      await connect.stop()
    }
  })
})

describe('restoring the last session', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('does not connect on a first launch or ask to install the TUN service after Stop', async () => {
    const core = await prepare({ tun: true })
    await useConnect().autoStart()
    expect(core.status.elevated).toBe(false)
    expect(core.connection.state).toBe(ConnectionIdle)
  })

  it('does not override a manual Stop while the remaining startup requests finish', async () => {
    const core = await prepare({})
    core.info!.resumeServer = core.settings!.server
    const connect = useConnect()
    await connect.stop()
    await settle()
    await connect.autoStart()
    expect(core.status.elevated).toBe(false)
    expect(core.connection.state).toBe(ConnectionIdle)
  })

  it('respects Stop when a server change is saved before the connection event arrives', async () => {
    const core = useCoreStore()
    await core.start()
    const connect = useConnect()
    core.settings = { ...core.settings!, server: 'a', tun: false, systemProxy: true }
    core.connection = { ...core.connection, state: ConnectionRunning, serverId: 'a', systemProxy: true }
    let release!: (settings: SettingsView) => void
    const pending = new Promise<SettingsView>((resolve) => (release = resolve))
    const call = vi.spyOn(core.core(), 'call')
      .mockReturnValueOnce(pending)
      .mockResolvedValueOnce({ ...core.connection, state: ConnectionStopping })
    try {
      const choosing = connect.chooseServer('b')
      expect(call).toHaveBeenCalledWith(MethodSettingsSet, { server: 'b' })
      await connect.stop()
      expect(call).toHaveBeenCalledWith(MethodConnectionStop)
      release({ ...core.settings, server: 'b' })
      await choosing
      expect(core.settings.server).toBe('b')
      expect(connect.picking).toBe('')
      expect(call).not.toHaveBeenCalledWith(MethodConnectionStart)
    } finally {
      call.mockRestore()
    }
  })

  it('restarts an unfinished connection for a different server, preset or TUN mode', async () => {
    const core = await prepare({})
    const connect = useConnect()
    const other = core.servers.find((s) => s.id !== core.settings!.server)!
    const preset = core.presets.find((p) => p.id !== core.settings!.preset)!
    await connect.start()
    expect(core.connection.state).toBe(ConnectionStarting)
    const call = vi.spyOn(core.core(), 'call')
    try {
      await connect.chooseServer(other.id)
      expect(call.mock.calls.filter(([method]) => method === MethodConnectionStart)).toHaveLength(1)
      await connect.choosePreset(preset.id)
      expect(core.connection.preset).toBe(preset.id)
      await connect.setMode('tun')
      expect(connect.pendingTun).not.toBeNull()
    } finally {
      call.mockRestore()
      await connect.stop()
    }
  })

  it('restores the same running server even for a local-only connection', async () => {
    const core = await prepare({ systemProxy: false })
    core.info!.resumeServer = core.settings!.server
    await useConnect().autoStart()
    await settle()
    expect(core.connection.serverId).toBe(core.settings!.server)
    expect(core.connection.state).not.toBe(ConnectionIdle)
  })

  it('resets a local-only connection once without asking for the modes again', async () => {
    const core = await prepare({ systemProxy: false })
    const connect = useConnect()
    await connect.connect()
    await settle()
    expect(core.running).toBe(true)
    const restart = vi.spyOn(core, 'restartCore')
    try {
      await Promise.all([connect.resetConnection(), useConnect().resetConnection()])
      await settle()
      expect(restart).toHaveBeenCalledOnce()
      expect(connect.resetting).toBe(false)
      expect(connect.modesOpen).toBe(false)
      expect(core.running).toBe(true)
    } finally {
      restart.mockRestore()
    }
  })

  it('does not reconnect after the user retries a failed replacement snapshot', async () => {
    const client = createStubCore()
    const useCore = vi.spyOn(platform, 'useCore').mockResolvedValue(client)
    try {
      const core = await prepare({})
      const connect = useConnect()
      await connect.connect()
      await vi.waitFor(() => expect(core.running).toBe(true))
      const call = vi.spyOn(client, 'call')
        .mockResolvedValueOnce(false) // No TLS confirmation before the planned reset.
        .mockRejectedValueOnce(new Error('incomplete snapshot'))
      const result = connect.resetConnection().then(() => 'continued', () => 'cancelled')
      await vi.waitFor(() => expect(core.loadFailed).toBe(true))
      await core.start()
      const outcome = await result
      expect(call.mock.calls.some(([method]) => method === MethodConnectionStart)).toBe(false)
      expect(outcome).toBe('cancelled')
      expect(connect.resetting).toBe(false)
      expect(core.connection.state).toBe(ConnectionIdle)
    } finally {
      useCore.mockRestore()
    }
  })

  it('respects Stop while a reset is replacing the core', async () => {
    const core = await prepare({})
    const connect = useConnect()
    await connect.connect()
    await vi.waitFor(() => expect(core.running).toBe(true))
    const restart = core.restartCore
    const replacing = vi.spyOn(core, 'restartCore').mockImplementationOnce(async () => {
      await restart()
      await connect.stop()
    })
    const call = vi.spyOn(core.core(), 'call')
    try {
      await connect.resetConnection()
      expect(call).toHaveBeenCalledWith(MethodConnectionStop)
      expect(call.mock.calls.filter(([method]) => method === MethodConnectionStart)).toHaveLength(0)
      expect(connect.resetting).toBe(false)
    } finally {
      call.mockRestore()
      replacing.mockRestore()
    }
  })

  it('allows automatic restore after the initial profile prompt', async () => {
    const client = createStubCore()
    const useCore = vi.spyOn(platform, 'useCore').mockResolvedValue(client)
    vi.spyOn(client, 'status').mockResolvedValueOnce({ state: 'down', elevated: false, reason: 'profile_locked' })
    try {
      const connect = useConnect()
      const core = await prepare({})
      core.info!.resumeServer = core.settings!.server
      await connect.autoStart()
      await vi.waitFor(() => expect(core.running).toBe(true))
    } finally {
      useCore.mockRestore()
    }
  })

  it('discards the previous reset and pending installation prompt when a profile needs input', async () => {
    const client = createStubCore()
    const useCore = vi.spyOn(platform, 'useCore').mockResolvedValue(client)
    const statuses = vi.spyOn(client, 'onStatus')
    try {
      const core = await prepare({})
      const connect = useConnect()
      await connect.connect()
      await vi.waitFor(() => expect(core.running).toBe(true))
      const status = statuses.mock.calls[0]![0]
      const call = vi.spyOn(client, 'call')
      const restart = core.restartCore
      vi.spyOn(core, 'restartCore').mockImplementationOnce(async () => {
        connect.pendingTun = { start: true }
        status({ state: 'down', elevated: false, reason: 'profile_locked' })
        await restart()
      })
      await connect.resetConnection()
      expect(connect.resetting).toBe(false)
      expect(connect.pendingTun).toBeNull()
      expect(call.mock.calls.some(([method]) => method === MethodConnectionStart)).toBe(false)
    } finally {
      useCore.mockRestore()
    }
  })

  it('respects disabled restoration and skips a different selected server', async () => {
    const core = await prepare({ autoConnect: false })
    core.info!.resumeServer = core.settings!.server
    await useConnect().autoStart()
    expect(core.connection.state).toBe(ConnectionIdle)
    await core.updateSettings({ autoConnect: true })
    core.info!.resumeServer = 'other'
    await useConnect().autoStart()
    expect(core.connection.state).toBe(ConnectionIdle)
  })
})
