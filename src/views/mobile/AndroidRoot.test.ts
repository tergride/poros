import { invoke } from '@tauri-apps/api/core'
import { mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import ru from '@/i18n/ru.json'

import AndroidRoot from './AndroidRoot.vue'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))

function launch() {
  vi.useFakeTimers()
  return mount(AndroidRoot, {
    global: {
      plugins: [createAppI18n(['ru'])],
      stubs: { AndroidView: true, DailyView: true },
    },
  })
}

afterEach(() => {
  vi.resetAllMocks()
  vi.useRealTimers()
})

it('waits for a valid service mode when the native plugin is still attaching', async () => {
  const request = vi.mocked(invoke)
    .mockRejectedValueOnce(new Error('not attached'))
    .mockResolvedValueOnce({ checkMode: 'false' })
    .mockResolvedValueOnce({ checkMode: true })
  const view = launch()
  await vi.advanceTimersByTimeAsync(749)
  expect(view.get('[role="status"]').text()).toBe(ru.android.loading)
  await vi.advanceTimersByTimeAsync(1)
  expect(view.find('android-view-stub').exists()).toBe(true)
  expect(request.mock.calls).toEqual(Array(3).fill(['core_call', { method: 'vpn.state', params: null }]))
  view.unmount()
})

it('ignores a late reply to an expired read after the daily view opens', async () => {
  let reply!: (state: { checkMode: boolean }) => void
  vi.mocked(invoke)
    .mockReturnValueOnce(new Promise(resolve => { reply = resolve }))
    .mockResolvedValueOnce({ checkMode: false })
  const view = launch()
  await vi.advanceTimersByTimeAsync(4250)
  expect(view.find('daily-view-stub').exists()).toBe(true)
  reply({ checkMode: true })
  await vi.advanceTimersByTimeAsync(5000)
  expect(view.find('daily-view-stub').exists()).toBe(true)
  expect(invoke).toHaveBeenCalledTimes(2)
  view.unmount()
})

it('offers a manual retry after bounded retries and cancels pending reads on unmount', async () => {
  const request = vi.mocked(invoke).mockRejectedValue(new Error('internal detail'))
  const view = launch()
  await vi.advanceTimersByTimeAsync(15000)
  expect(request).toHaveBeenCalledTimes(3)
  expect(view.get('[role="status"]').text()).toBe(ru.android.stateError)
  await view.get('button').trigger('click')
  expect(request).toHaveBeenCalledTimes(4)
  view.unmount()
  await vi.advanceTimersByTimeAsync(15000)
  expect(request).toHaveBeenCalledTimes(4)
})
