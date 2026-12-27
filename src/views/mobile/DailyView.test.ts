import { invoke } from '@tauri-apps/api/core'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import ru from '@/i18n/ru.json'

import DailyView from './DailyView.vue'
import { filterGroups } from './client'
import type { Library } from './client'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))
afterEach(() => {
  vi.clearAllMocks()
  history.replaceState(null, '')
})

const library: Library = {
  groups: [{ id: 'group', name: 'North', kind: 'subscription', total: 0, used: 0, expire: 0 }],
  servers: ['Amber', 'Blue'].map(id => ({
    id, name: id, group: 'group', country: '', protocol: 'vless', supported: true,
  })),
  server: 'Amber', preset: 'all', presets: [],
}

it('intersects favorite servers with search by name, group or protocol', () => {
  const ids = new Set(['Amber'])
  expect(filterGroups(library, 'blue', ids, true)).toEqual([])
  expect(filterGroups(library, 'NORTH', ids, true)[0]?.items.map(s => s.id)).toEqual(['Amber'])
  expect(filterGroups(library, 'vless', ids, false)[0]?.items).toHaveLength(2)
})

it.each(['en', 'ru'])('cannot start the VPN until consent in %s', async language => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ phase: 'OFF' })
  const view = mount(DailyView, { global: { plugins: [createAppI18n([language])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    expect(view.get('[role=dialog]').text()).toContain(language === 'ru' ? ru.daily.scope : 'VPN')
    expect(request).toHaveBeenCalledTimes(3)
    await view.get('.sheet .plain').trigger('click')
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(request).toHaveBeenCalledTimes(3)
  } finally { view.unmount() }
})

it('switches servers only after confirmation and stopping the active tunnel', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ phase: 'ON' })
    .mockResolvedValueOnce({}).mockResolvedValueOnce({ phase: 'OFF' })
    .mockResolvedValueOnce({}).mockResolvedValueOnce({ ...library, server: 'Blue' })
    .mockResolvedValueOnce({}).mockResolvedValueOnce({ phase: 'STARTING' })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.choice').trigger('click')
    await view.get('.item:not(.chosen) .row').trigger('click')
    expect(view.get('.sheet').text()).toContain(ru.daily.restart)
    expect(request).toHaveBeenCalledTimes(3)
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request.mock.calls.slice(3).map(([, args]) => args)).toEqual([
      { method: 'vpn.stop', params: null }, { method: 'vpn.state', params: null },
      { method: 'mobile.call', params: { action: 'select', id: 'Blue' } },
      { method: 'mobile.call', params: { action: 'library' } },
      { method: 'vpn.start', params: null }, { method: 'vpn.state', params: null },
    ])
    expect(view.get('.choice').text()).toContain('Blue')
  } finally { view.unmount() }
})

it('discards an unconfirmed preview and removes the entered text', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...library, groups: [], servers: [], server: '' })
    .mockResolvedValueOnce({ phase: 'OFF' })
    .mockResolvedValueOnce({ kind: 'text', count: 1, names: ['Sample'], token: 'review', skipped: 0, duplicates: 0 })
    .mockResolvedValueOnce({})
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    await view.get('.sheet .row').trigger('click')
    await view.get('textarea').setValue('test-input')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(view.get('.sheet').text()).toContain('Sample')
    expect(view.find('textarea').exists()).toBe(false)
    await view.get('.sheet .plain').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'discard' } })
    expect(view.text()).toContain(ru.daily.welcome)
  } finally { view.unmount() }
})
