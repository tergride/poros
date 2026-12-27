import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'

import { ConnectionRunning, ConnectionStarting, KillSwitchOff, MethodPresetsSave, MethodSubscriptionsAdd } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { useConnect } from './useConnect'
import { useRestartNeeded } from './useRestartNeeded'

const settle = () => new Promise((resolve) => setTimeout(resolve, 20))

/** A running connection over System on the stub core. */
async function running() {
  const core = useCoreStore()
  await core.start()
  if (!core.servers.length) {
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()
  }
  await core.updateSettings({ onboardingDone: true, server: core.servers[0]!.id, tun: false, systemProxy: true })
  await useConnect().connect()
  await settle()
  expect(core.connection.state).toBe(ConnectionRunning)
  return core
}

describe('settings saved under a running connection', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('wait for a restart the user asks for, and the connection keeps running', async () => {
    const core = await running()
    const restart = useRestartNeeded()
    expect(restart.needed).toBe(false)

    // On the fly: no restart is needed for the kill switch or System.
    await core.updateSettings({ killSwitch: KillSwitchOff, systemProxy: false })
    expect(restart.needed).toBe(false)

    const debugLog = core.settings!.debugLog
    await core.updateSettings({ debugLog: !debugLog })
    expect(restart.needed).toBe(true)
    await core.updateSettings({ debugLog })
    expect(restart.needed).toBe(false)

    await core.updateSettings({ allowLan: true })
    expect(restart.needed).toBe(true)
    expect(core.connection.state).toBe(ConnectionRunning)

    restart.dialogOpen = true
    await restart.apply()
    await settle()
    expect(restart.dialogOpen).toBe(false)
    expect(restart.needed).toBe(false)
  })

  it('remembers the settings read during startup and accepts an undo', async () => {
    const core = await running()
    const restart = useRestartNeeded()
    const runningState = core.connection
    const original = core.settings!.allowLan
    core.connection = { ...runningState, state: ConnectionStarting, preset: core.settings!.preset }
    await core.updateSettings({ allowLan: !original })
    core.connection = runningState
    expect(restart.needed).toBe(true)
    await core.updateSettings({ allowLan: original })
    expect(restart.needed).toBe(false)
  })

  it('keeps the original snapshot and preset edits through browser login events', async () => {
    const core = await running()
    const restart = useRestartNeeded()
    const connected = core.connection
    const original = core.settings!.allowLan
    const starting = { ...connected, state: ConnectionStarting }
    const login = { id: 'login', gateway: 'vpn.example.org', opened: false }
    core.connection = starting
    await core.updateSettings({ allowLan: !original })
    core.connection = { ...starting, login }
    core.connection = { ...starting, login: { ...login, opened: true } }
    core.connection = connected
    expect(restart.needed).toBe(true)
    await core.updateSettings({ allowLan: original })
    expect(restart.needed).toBe(false)

    core.connection = starting
    restart.presetSaved(connected.preset!)
    core.connection = { ...starting, login }
    core.connection = connected
    expect(restart.needed).toBe(true)
  })

  it('matches edits during startup against the links and endpoints reported at completion', async () => {
    const core = await running()
    const restart = useRestartNeeded()
    const connected = { ...core.connection, servers: [core.connection.serverId, 'link'], endpoints: ['endpoint'] }
    const starting = { ...core.connection, state: ConnectionStarting, servers: undefined, endpoints: undefined }
    core.connection = starting
    restart.serverSaved('other')
    restart.endpointChanged('unused', false)
    core.connection = connected
    expect(restart.needed).toBe(false)

    core.connection = starting
    restart.serverSaved('link')
    restart.endpointChanged('endpoint', false)
    core.connection = connected
    expect(restart.serverEdited).toBe(true)
    expect(restart.endpointEdited).toBe(true)

    core.connection = starting
    restart.endpointChanged('new', true)
    core.connection = connected
    expect(restart.serverEdited).toBe(false)
    expect(restart.endpointEdited).toBe(true)
  })

  it('count a preset saved while it runs, and leave nothing to apply once the connection stops', async () => {
    const core = await running()
    const restart = useRestartNeeded()
    restart.presetSaved(core.connection.preset!)
    expect(restart.needed).toBe(true)
    restart.dialogOpen = true

    await useConnect().stop()
    await settle()
    expect(restart.needed).toBe(false)
    expect(restart.dialogOpen).toBe(false)
    expect(core.running).toBe(false)
  })

  it('go by the preset the connection was built of, not by the chosen one', async () => {
    const core = await running()
    const restart = useRestartNeeded()
    const make = (name: string) =>
      core.core().call(MethodPresetsSave, { id: '', builtin: false, basedOn: '', name, advanced: false, rules: [], dns: '', directDns: '', default: '', inherited: [] })
    const [first, second] = [await make('First'), await make('Second')]
    await core.updateSettings({ preset: first.id })
    // Saved before the start reads it: the connection has it.
    restart.presetSaved(first.id)
    await useConnect().connect()
    await settle()
    expect(restart.needed).toBe(false)

    await core.updateSettings({ preset: second.id })
    expect(restart.presetInUse(first.id)).toBe(true)
    expect(restart.presetInUse(second.id)).toBe(false)
    restart.presetSaved(second.id)
    await core.updateSettings({ preset: first.id })
    expect(restart.needed).toBe(false)

    await core.updateSettings({ preset: second.id })
    restart.presetSaved(first.id)
    await core.updateSettings({ preset: first.id })
    expect(restart.needed).toBe(true)

    await useConnect().connect()
    expect(core.connection.state).toBe(ConnectionStarting)
    expect(restart.presetInUse(first.id)).toBe(true)
    restart.presetSaved(first.id)
    await settle()
    expect(core.connection.state).toBe(ConnectionRunning)
    expect(restart.needed).toBe(true)

    // Chosen while it starts: the connection still comes up with the one before.
    await useConnect().connect()
    await core.updateSettings({ preset: second.id })
    await settle()
    expect(core.connection.preset).toBe(first.id)
    expect(restart.needed).toBe(true)
    await core.updateSettings({ preset: first.id })
    expect(restart.needed).toBe(false)
  })
})
