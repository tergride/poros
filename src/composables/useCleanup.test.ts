import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import * as platform from '@/platform'
import { CodeElevationCancelled, type CoreClient, type CoreError, appControls, shellCleanup } from '@/platform'
import {
  type CleanupItem,
  CleanupFirewall,
  CleanupProfile,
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

async function ready(elevated = false) {
  const core = useCoreStore()
  await core.start()
  await (elevated ? core.core().elevate() : core.core().restart())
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
      const elevate = vi.spyOn(core.core(), 'elevate')
      const shell = vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
      const cleanup = useCleanup()
      await expect(cleanup.run()).rejects.toBe(failure)
      expect(shell).not.toHaveBeenCalled()
      expect(elevate).not.toHaveBeenCalled()
      expect(appControls.exit).not.toHaveBeenCalled()
      expect(cleanup.busy.value).toBe(false)
    },
  )

  it('asks for rights once for what takes them, then exits with nothing left', async () => {
    const core = await ready()
    const calls = fakeCleanup(core.core(), [shortcuts, firewall], [[firewall], []])
    const elevate = vi.spyOn(core.core(), 'elevate')
    const shell = vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(elevate).toHaveBeenCalledOnce()
    expect(calls.runs).toBe(2)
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
    const elevate = vi.spyOn(client, 'elevate')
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
    expect(elevate).not.toHaveBeenCalled()
    expect(shell).toHaveBeenCalledTimes(step === 'core' ? 0 : 1)
    expect(appControls.exit).not.toHaveBeenCalled()
    expect(cleanup.busy.value).toBe(false)
  })

  it('tells what stays when the rights are refused, and does not exit', async () => {
    const core = await ready()
    fakeCleanup(core.core(), [firewall], [[firewall]])
    const cancelled: CoreError = { code: CodeElevationCancelled, message: 'administrator rights were not given' }
    vi.spyOn(core.core(), 'elevate').mockRejectedValue(cancelled)
    vi.spyOn(shellCleanup, 'run').mockResolvedValue([{ kind: 'urlScheme', count: 1, error: 'access denied' }])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(cleanup.left.value).toEqual([{ kind: 'urlScheme', count: 1, error: 'access denied' }, firewall])
    expect(appControls.exit).not.toHaveBeenCalled()
  })

  it('does not ask for rights for a trace that failed with them', async () => {
    const core = await ready(true)
    const failed = { ...firewall, error: 'netsh failed' }
    fakeCleanup(core.core(), [firewall], [[failed]])
    const elevate = vi.spyOn(core.core(), 'elevate')
    vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(elevate).not.toHaveBeenCalled()
    expect(cleanup.left.value).toEqual([failed])
  })

  it('looks at the user profile with a core without rights after one of another account', async () => {
    const core = await ready(true)
    const calls = fakeCleanup(core.core(), [], [[{ kind: CleanupProfile, count: 0 }], []])
    const restart = vi.spyOn(core.core(), 'restart')
    vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(restart).toHaveBeenCalledOnce()
    expect(calls.runs).toBe(2)
    expect(appControls.exit).toHaveBeenCalledOnce()
  })

  it('takes the profile as cleaned when a core of another account comes with the rights', async () => {
    const core = await ready()
    fakeCleanup(core.core(), [firewall], [[firewall], [{ kind: CleanupProfile, count: 0 }]])
    const restart = vi.spyOn(core.core(), 'restart')
    vi.spyOn(shellCleanup, 'run').mockResolvedValue([])
    const cleanup = useCleanup()
    await cleanup.run()
    expect(restart).not.toHaveBeenCalled()
    expect(appControls.exit).toHaveBeenCalledOnce()
  })
})
