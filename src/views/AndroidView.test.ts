import { invoke } from '@tauri-apps/api/core'
import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import ru from '@/i18n/ru.json'

import AndroidView from './AndroidView.vue'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))

it.each([
  ['library_missing', ru.android.library],
  ['key_unavailable', ru.android.key],
  ['data_damaged', ru.android.data],
  ['unexpected internal detail', ru.android.failed],
])('explains %s without exposing native errors and allows retry', async (message, description) => {
  const request = vi.mocked(invoke)
  request.mockRejectedValueOnce({ code: -33003, message })
    .mockResolvedValueOnce({ singBox: '1.2.3', xray: '4.5.6' })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  await flushPromises()
  expect(request).toHaveBeenLastCalledWith('core_call', { method: 'app.info', params: null })
  expect(view.get('[role="status"]').text()).toBe(description)
  expect(view.find('dl').exists()).toBe(false)
  await view.get('button').trigger('click')
  await flushPromises()
  expect(view.get('[role="status"]').text()).toBe(ru.android.ready)
  expect(view.findAll('dd').map(row => row.text())).toEqual(['1.2.3', '4.5.6'])
  view.unmount()
})
