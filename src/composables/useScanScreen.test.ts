import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import * as platform from '@/platform'
import { MethodQRScan, type QRScan } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { pending } from '@/test/pending'

import { useScanScreen } from './useScanScreen'

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
  vi.useFakeTimers()
  vi.spyOn(platform.appControls, 'excludeFromCapture').mockResolvedValue()
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('restores the window without capturing when the view closes during composition', async () => {
  const call = vi.spyOn(useCoreStore().core(), 'call')
  let open = true
  const result = useScanScreen()(() => open)
  await vi.advanceTimersByTimeAsync(10)
  open = false
  await vi.advanceTimersByTimeAsync(500)
  expect(call).not.toHaveBeenCalled()
  expect(vi.mocked(platform.appControls.excludeFromCapture).mock.calls).toEqual([[true], [false]])
  await expect(result).resolves.toEqual([])
})

it('keeps exclusion scoped to one screen request across views, even on failure', async () => {
  const first = pending<QRScan>()
  const call = vi.spyOn(useCoreStore().core(), 'call')
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce({ texts: ['second'] })
  const failed = expect(useScanScreen()(() => true)).rejects.toThrow('first')
  await vi.advanceTimersByTimeAsync(300)
  const next = useScanScreen()(() => true)
  await vi.advanceTimersByTimeAsync(300)
  const during = vi.mocked(platform.appControls.excludeFromCapture).mock.calls.slice()
  first.reject(new Error('first'))
  await failed
  await vi.advanceTimersByTimeAsync(300)
  await expect(next).resolves.toEqual(['second'])
  expect(call).toHaveBeenCalledWith(MethodQRScan)
  expect(during).toEqual([[true]])
  expect(vi.mocked(platform.appControls.excludeFromCapture).mock.calls).toEqual([[true], [false], [true], [false]])
})

it('drops an obsolete queued scan without starting another capture', async () => {
  const first = pending<QRScan>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(first.promise)
  const scan = useScanScreen()
  const current = useCoreStore().requestGuard()
  const left = scan(current)
  await vi.advanceTimersByTimeAsync(300)
  const right = scan(current)
  useCoreStore().generation++
  first.resolve({ texts: ['obsolete'] })
  await vi.advanceTimersByTimeAsync(500)
  await expect(Promise.all([left, right])).resolves.toEqual([[], []])
  expect(call).toHaveBeenCalledTimes(1)
  expect(vi.mocked(platform.appControls.excludeFromCapture).mock.calls).toEqual([[true], [false]])
})
