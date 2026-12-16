import { afterEach, expect, it, vi } from 'vitest'

import { appControls } from '@/platform'

import { observeStartup } from './startup'

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('reports a stall once, excluding the normal timer interval and time before observation', () => {
  vi.useFakeTimers()
  vi.stubGlobal('__TAURI_INTERNALS__', {})
  const log = vi.spyOn(appControls, 'log').mockImplementation(() => undefined)
  let pause = 0
  const initial = Date.now()
  vi.spyOn(performance, 'now').mockImplementation(() => 800 + Date.now() - initial + pause)

  observeStartup()
  vi.advanceTimersByTime(500)
  pause = 2300
  vi.advanceTimersByTime(12_100)
  expect(log).not.toHaveBeenCalled()
  vi.advanceTimersByTime(16_000)
  expect(log).toHaveBeenCalledTimes(1)
  expect(log).toHaveBeenCalledWith('startup: longest page timer delay 2300 ms at +500 ms')
})
