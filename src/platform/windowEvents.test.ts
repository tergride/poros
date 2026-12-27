import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import { afterEach, expect, it, vi } from 'vitest'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))
vi.mock('@tauri-apps/api/event', () => ({ listen: vi.fn() }))

afterEach(() => {
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})

it('removes a late shell listener without consuming links meant for the replacement window', async () => {
  vi.stubGlobal('__TAURI_INTERNALS__', {})
  const { onLinks } = await import('./index')
  const remove = vi.fn()
  vi.mocked(listen).mockResolvedValue(remove)
  vi.mocked(invoke).mockResolvedValue([])
  const handle = vi.fn()
  const close = onLinks(handle)
  close()
  vi.mocked(listen).mock.calls[0]![1]({ event: 'app-links', id: 1, payload: null })
  await Promise.resolve()
  expect(remove).toHaveBeenCalledOnce()
  expect(invoke).not.toHaveBeenCalled()
  expect(handle).not.toHaveBeenCalled()
})

it('discards an in-flight batch of links after the window goes away', async () => {
  vi.stubGlobal('__TAURI_INTERNALS__', {})
  const { onLinks } = await import('./index')
  const remove = vi.fn()
  vi.mocked(listen).mockResolvedValue(remove)
  let release!: (links: string[]) => void
  const pending = new Promise<string[]>((resolve) => (release = resolve))
  vi.mocked(invoke).mockReturnValue(pending)
  const handle = vi.fn()
  const close = onLinks(handle)
  await Promise.resolve()
  expect(invoke).toHaveBeenCalledWith('take_links')
  close()
  release(['poros://example'])
  await pending
  expect(remove).toHaveBeenCalledOnce()
  expect(handle).not.toHaveBeenCalled()
})
