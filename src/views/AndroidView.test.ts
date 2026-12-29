import { invoke } from '@tauri-apps/api/core'
import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import ru from '@/i18n/ru.json'
import { pending } from '@/test/pending'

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
    .mockResolvedValueOnce({ phase: 'OFF', available: false, remote: false, seconds: 0 })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  await flushPromises()
  expect(request).toHaveBeenLastCalledWith('core_call', { method: 'app.info', params: null })
  expect(view.get('[role="status"]').text()).toBe(description)
  expect(view.find('dl').exists()).toBe(false)
  await view.get('button').trigger('click')
  await flushPromises()
  const result = view.get('[role="status"]')
  expect(result.text()).toContain(ru.android.ready)
  expect(result.findAll('dd').map(row => row.text())).toEqual(['1.2.3', '4.5.6'])
  expect(result.attributes('aria-atomic')).toBe('true')
  expect(view.text()).toContain(ru.android.note)
  expect(view.text()).not.toContain(ru.android.connect)
  view.unmount()
})

it.each([
  { singBox: { detail: 'private' }, xray: '2.0' },
  { singBox: '1.0', xray: true },
  { singBox: '1.0', xray: '  ' },
])('rejects invalid engine version values and reports the next complete pair', async invalid => {
  const request = vi.mocked(invoke)
  request.mockResolvedValueOnce(invalid)
    .mockResolvedValueOnce({ singBox: ' 1.2.3 ', xray: '4.5.6' })
    .mockResolvedValueOnce({ phase: 'OFF', available: false, remote: false, seconds: 0 })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    const status = view.get('[role="status"]')
    expect(status.text()).toBe(ru.android.failed)
    expect(status.find('dl').exists()).toBe(false)
    await view.get('button').trigger('click')
    await flushPromises()
    expect(status.findAll('dd').map(row => row.text())).toEqual(['1.2.3', '4.5.6'])
  } finally {
    view.unmount()
    request.mockReset()
  }
})

it('reports loading and replaces the whole result when both versions arrive', async () => {
  const request = vi.mocked(invoke)
  const reply = pending<{ singBox: string; xray: string }>()
  request.mockResolvedValueOnce({ singBox: '1.0', xray: '2.0' })
    .mockResolvedValueOnce({ phase: 'OFF', available: false, remote: false, seconds: 0 })
    .mockReturnValueOnce(reply.promise)
    .mockResolvedValueOnce({ phase: 'OFF', available: false, remote: false, seconds: 0 })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    const status = view.get('[role="status"]')
    await view.get('button').trigger('click')
    expect(status.text()).toBe(ru.android.loading)
    expect(status.attributes('aria-busy')).not.toBe('true')
    expect(view.get('button').attributes('disabled')).toBeDefined()
    reply.resolve({ singBox: '3.0', xray: '4.0' })
    await flushPromises()
    expect(status.findAll('dd').map(row => row.text())).toEqual(['3.0', '4.0'])
  } finally {
    view.unmount()
    request.mockReset()
  }
})

it.each(['app.info', 'vpn.start'])('does not resume polling after %s completes on a closed screen', async method => {
  vi.useFakeTimers()
  const request = vi.mocked(invoke)
  const versions = { singBox: '1.2.3', xray: '4.5.6' }
  const state = { phase: 'OFF', available: true, remote: false, seconds: 0 }
  let finish!: () => void
  if (method === 'vpn.start') request.mockResolvedValueOnce(versions).mockResolvedValueOnce(state)
  request.mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve(method === 'app.info' ? versions : null)
  })).mockResolvedValue(state)
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    if (method === 'vpn.start') await view.get('button').trigger('click')
    expect(request).toHaveBeenLastCalledWith('core_call', { method, params: null })
    view.unmount()
    request.mockClear()
    finish()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(2100)
    expect(request).not.toHaveBeenCalled()
  } finally {
    request.mockReset()
    vi.useRealTimers()
  }
})

it('pauses version screen polling in the background and refreshes it once on return', async () => {
  vi.useFakeTimers()
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  const request = vi.mocked(invoke).mockResolvedValueOnce({ singBox: '1.2.3', xray: '4.5.6' })
    .mockResolvedValue({ phase: 'OFF', available: true, remote: false, seconds: 0 })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    request.mockClear()
    hidden.mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(1200)
    expect(request).not.toHaveBeenCalled()
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'vpn.state', params: null })
  } finally {
    view.unmount()
    hidden.mockRestore()
    request.mockReset()
    vi.useRealTimers()
  }
})

it('restores the service clock, stops, and offers a retry after denial', async () => {
  const request = vi.mocked(invoke)
    .mockResolvedValueOnce({ singBox: '1.2.3', xray: '4.5.6' })
    .mockResolvedValueOnce({ phase: 'ON', available: true, remote: false, seconds: 3661 })
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ phase: 'OFF', available: true, remote: false, seconds: 0 })
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ phase: 'DENIED', available: true, remote: false, seconds: 0 })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  await flushPromises()
  expect(view.text()).toContain('01:01:01')
  expect(view.get('button').text()).toBe(ru.android.disconnect)
  await view.get('button').trigger('click')
  await flushPromises()
  expect(request).toHaveBeenCalledWith('core_call', { method: 'vpn.stop', params: null })
  expect(view.text()).not.toContain('01:01:01')
  await view.get('button').trigger('click')
  await flushPromises()
  expect(request).toHaveBeenCalledWith('core_call', { method: 'vpn.start', params: null })
  expect(view.text()).toContain(ru.android.phase.DENIED)
  expect(view.get('button').text()).toBe(ru.android.connect)
  view.unmount()
})

it('ignores a second tap after a fast start but allows cancellation afterward', async () => {
  vi.useFakeTimers()
  const off = { phase: 'OFF', available: true, remote: false, seconds: 0 }
  const request = vi.mocked(invoke)
    .mockResolvedValueOnce({ singBox: '1.2.3', xray: '4.5.6' })
    .mockResolvedValueOnce(off)
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ ...off, phase: 'STARTING' })
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce(off)
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.get('button').text()).toBe(ru.android.cancel)
    await vi.advanceTimersByTimeAsync(200)
    await view.get('button').trigger('click')
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'vpn.state', params: null })
    await vi.advanceTimersByTimeAsync(350)
    await view.get('button').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenCalledWith('core_call', { method: 'vpn.stop', params: null })
    expect(view.get('button').text()).toBe(ru.android.connect)
  } finally {
    view.unmount()
    vi.useRealTimers()
  }
})

it.each(['OFFLINE', 'RETRYING'] as const)('can stop %s after the remote fixture was consumed', async phase => {
  const request = vi.mocked(invoke)
    .mockResolvedValueOnce({ singBox: '1.2.3', xray: '4.5.6' })
    .mockResolvedValueOnce({ phase, remote: true, available: false, seconds: 0 })
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ phase: 'OFF', remote: false, available: false, seconds: 0 })
  const view = mount(AndroidView, { global: { plugins: [createAppI18n(['ru'])] } })
  await flushPromises()
  expect(view.text()).toContain(ru.android.remote)
  expect(view.text()).toContain(ru.android.phase[phase])
  expect(view.text()).toContain(ru.android.risk)
  expect(view.get('button').text()).toBe(ru.android.disconnect)
  await view.get('button').trigger('click')
  await flushPromises()
  expect(request).toHaveBeenCalledWith('core_call', { method: 'vpn.stop', params: null })
  expect(view.text()).toContain(ru.android.note)
  view.unmount()
})
