import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import * as platform from '@/platform'
import { MethodOTPList, MethodSettingsGet, MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'

import { useCoreStore } from './core'

const settle = () => new Promise((resolve) => setTimeout(resolve, 10))

describe('the core store over a new core', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  })
  afterEach(() => vi.restoreAllMocks())

  it('ends a test the old core ran and keeps what was measured until the new one measures again', async () => {
    const core = useCoreStore()
    await core.start()
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()
    expect(core.servers.length).toBeGreaterThan(0)
    // What the old core measured, and a test it never finished.
    core.servers = core.servers.map((server, i) => ({ ...server, latency: 40 + i }))
    core.network = { ...core.network, checkedAt: 1, direct: { ip: '192.0.2.1', ipv6: '', countryCode: 'DE', city: '', isp: '', asn: 0 } }
    core.testing = true

    await core.core().restart()
    await settle()
    expect(core.status.state).toBe('ready')
    expect(core.testing).toBe(false)
    expect(core.servers.every((server, i) => server.latency === 40 + i)).toBe(true)
    expect(core.network.direct.ip).toBe('192.0.2.1')
  })

  it.each([false, true])('retries an initial read without duplicating listeners, ready event = %s', async (event) => {
    const client = await platform.useCore()
    const listen = vi.spyOn(client, 'onStatus')
    if (event) {
      vi.spyOn(client, 'status').mockImplementationOnce(async () => {
        listen.mock.calls[0]![0]({ state: 'ready', elevated: false })
        return { state: 'starting', elevated: false }
      })
    }
    const call = client.call.bind(client)
    let attempts = 0
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodOTPList && ++attempts < 3) throw new Error('transient failure')
      return call(method, ...params)
    })
    const core = useCoreStore()
    await core.start().catch(() => undefined)
    expect(core.ready).toBe(true)
    expect(core.loadFailed).toBe(true)
    expect(core.loaded).toBe(false)
    await expect(core.start()).rejects.toThrow('transient failure')
    await Promise.all([core.start(), core.start()])
    expect(core.loaded).toBe(true)
    expect(core.loadFailed).toBe(false)
    expect(attempts).toBe(3)
    expect(listen).toHaveBeenCalledOnce()
  })

  it('keeps both settings after overlapping writes', async () => {
    const core = useCoreStore()
    await core.start()
    const debugLog = !core.settings!.debugLog
    const showChanges = !core.settings!.showChanges
    await Promise.all([core.updateSettings({ debugLog }), core.updateSettings({ showChanges })])
    expect(await core.core().call(MethodSettingsGet)).toMatchObject({ debugLog, showChanges })
    expect(core.settings).toMatchObject({ debugLog, showChanges })
  })

  it('keeps a settings event that arrives during other initial reads', async () => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    const call = client.call.bind(client)
    let finishOTP!: () => void
    const gate = new Promise<void>((resolve) => (finishOTP = resolve))
    vi.spyOn(client, 'call').mockImplementation(async (method, ...params) => {
      if (method === MethodOTPList) await gate
      return call(method, ...params)
    })
    const loading = core.load()
    const closeToTray = !core.settings!.closeToTray
    await core.updateSettings({ closeToTray })
    finishOTP()
    await loading
    expect(core.settings?.closeToTray).toBe(closeToTray)
  })

  it.each([false, true])('accepts a fully loaded replacement before the restart command returns (%s)', async (elevated) => {
    const core = useCoreStore()
    await core.start()
    const client = core.core()
    const method = elevated ? 'elevate' : 'restart'
    const original = client[method].bind(client)
    vi.spyOn(client, method).mockImplementation(async () => {
      await original()
      await vi.waitFor(() => expect(core.status).toMatchObject({ state: 'ready', elevated }))
    })
    await core.restartCore(elevated)
  })

  it('stops waiting when a replacement never becomes ready', async () => {
    const core = useCoreStore()
    await core.start()
    vi.spyOn(core.core(), 'restart').mockResolvedValue()
    vi.useFakeTimers()
    try {
      const result = expect(core.restartCore(false)).rejects.toThrow('the core did not become ready')
      await vi.advanceTimersByTimeAsync(120_000)
      await result
    } finally {
      vi.useRealTimers()
    }
  })
})
