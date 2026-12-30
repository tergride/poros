import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import * as platform from '@/platform'
import { type CoreClient, appControls, shellCleanup } from '@/platform'
import {
  type CleanupItem,
  CleanupFirewall,
  CleanupShortcuts,
  MethodCleanupRun,
  MethodCleanupScan,
  ReasonKillSwitchReleaseFailed,
  ReasonStopFailed,
  ReasonStopTimeout,
  ReasonSystemProxyReleaseFailed,
} from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import { useCleanup } from './useCleanup'

const settle = () => new Promise((resolve) => setTimeout(resolve, 20))

/** A core whose cleanup finds `found` and leaves what `runs` gives, one run after another. */
function fakeCleanup(client: CoreClient, found: CleanupItem[], runs: CleanupItem[][]) {
  const call = client.call.bind(client)
  const calls = { runs: 0 }
  vi.spyOn(client, 'call').mockImplementation(((method: string, ...params: never[]) => {
    if (method === MethodCleanupScan) return Promise.resolve({ items: found })
    if (method === MethodCleanupRun) return Promise.resolve({ items: runs[calls.runs++] ?? [] })
    return (call as (m: string, ...p: never[]) => Promise<unknown>)(method, ...params)
  }) as CoreClient['call'])
  return calls
}

async function ready() {
  const core = useCoreStore()
  await core.start()
  await core.core().restart()
  await settle()
  return core
}

const shortcuts: CleanupItem = { kind: CleanupShortcuts, count: 2 }
const firewall: CleanupItem = { kind: CleanupFirewall, count: 1, rights: true }

describe('the removal of Poros traces', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(appControls, 'exit').mockResolvedValue()
  })
  afterEach(() => vi.restoreAllMocks())

  it('lists the traces of the core after those of the shell', async () => {
    const core = await ready()
    fakeCleanup(core.core(), [shortcuts, firewall], [])
    vi.spyOn(shellCleanup, 'scan').mockResolvedValue([{ kind: 'autostart', count: 1 }])
    const cleanup = useCleanup()
    await cleanup.scan()
    expect(cleanup.found.value?.map((item) => item.kind)).toEqual(['autostart', CleanupShortcuts, CleanupFirewall])
  })

  it.each(['finish', 'fail'])('ignores a previous scan that ends late (%s)', async (result) => {
    const core = await ready()
    fakeCleanup(core.core(), [shortcuts], [])
    let finish!: () => void
    const gate = new Promise<void>((resolve) => { finish = resolve })
    vi.spyOn(shellCleanup, 'scan').mockResolvedValue([]).mockImplementationOnce(async () => {
      await gate
      if (result === 'fail') throw new Error('stale failure')
      return [{ kind: 'autostart', count: 1 }]
    })
    const cleanup = useCleanup()
    const first = cleanup.scan()
    await cleanup.scan()
    finish()
    await first
    expect(cleanup.found.value).toEqual([shortcuts])
  })

  it.each([ReasonKillSwitchReleaseFailed, ReasonSystemProxyReleaseFailed, ReasonStopFailed, ReasonStopTimeout])(
    'keeps the window open and skips shell removal on %s',
    async (reason) => {
      const core = await ready()
      const failure = { code: -32000, message: 'disconnect failed', data: { reason } }
      vi.spyOn(core.core(), 'call').mockRejectedValueOnce(failure)
      const shell = vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
      const cleanup = useCleanup()
      await expect(cleanup.run()).rejects.toBe(failure)
      expect(shell).not.toHaveBeenCalled()
      expect(appControls.exit).not.toHaveBeenCalled()
      expect(cleanup.busy.value).toBe(false)
    },
  )

  it('exits when a single pass removes all entries', async () => {
    const core = await ready()
    const calls = fakeCleanup(core.core(), [shortcuts], [[]])
    const shell = vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(calls.runs).toBe(1)
    // The shell goes after the core: the autostart is off by then.
    expect(shell).toHaveBeenCalledOnce()
    expect(appControls.exit).toHaveBeenCalledOnce()
    expect(cleanup.left.value).toBeNull()
  })

  it.each(['core', 'shell'])('does not continue a previous cleanup after unlocking during the %s step', async (step) => {
    const client = createStubCore()
    vi.spyOn(platform, 'useCore').mockResolvedValue(client)
    const statuses = vi.spyOn(client, 'onStatus')
    const core = await ready()
    const status = statuses.mock.calls[0]![0]
    const lockAndReopen = async () => {
      status({ state: 'down', elevated: false, reason: 'profile_locked' })
      status({ state: 'ready', elevated: false })
      await core.load()
    }
    const shell = vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    if (step === 'core') {
      vi.spyOn(client, 'call').mockImplementationOnce(async () => {
        await lockAndReopen()
        return { items: [firewall] }
      })
    } else {
      fakeCleanup(client, [], [[]])
      shell.mockImplementationOnce(async () => {
        await lockAndReopen()
        return []
      })
    }
    const cleanup = useCleanup()
    await cleanup.run()
    expect(shell).toHaveBeenCalledTimes(step === 'core' ? 0 : 1)
    expect(appControls.exit).not.toHaveBeenCalled()
    expect(cleanup.busy.value).toBe(false)
  })

  it('reports inaccessible entries from both processes without restarting or exiting', async () => {
    const core = await ready()
    const restart = vi.spyOn(core.core(), 'restart')
    const calls = fakeCleanup(core.core(), [firewall], [[firewall]])
    vi.spyOn(shellCleanup, 'run').mockResolvedValue([{ kind: 'urlScheme', count: 1, error: 'access denied' }])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(calls.runs).toBe(1)
    expect(restart).not.toHaveBeenCalled()
    expect(cleanup.left.value).toEqual([{ kind: 'urlScheme', count: 1, error: 'access denied' }, firewall])
    expect(appControls.exit).not.toHaveBeenCalled()
  })

  it('preserves the error reported for a trace that could not be removed', async () => {
    const core = await ready()
    const failed = { ...firewall, error: 'netsh failed' }
    fakeCleanup(core.core(), [firewall], [[failed]])
    vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(cleanup.left.value).toEqual([failed])
  })
})
