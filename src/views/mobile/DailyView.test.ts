import { invoke } from '@tauri-apps/api/core'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import ru from '@/i18n/ru.json'

import samples from '../../../src-tauri/android/src/androidTest/assets/mobile-previews.json'
import DailyView from './DailyView.vue'
import { filterGroups } from './client'
import type { Library, PresetView, Preview } from './client'

vi.mock('@tauri-apps/api/core', () => ({ invoke: vi.fn() }))
afterEach(() => {
  vi.resetAllMocks()
  history.replaceState(null, '')
})

const off = { phase: 'OFF', available: false, remote: false, seconds: 0 }
const library: Library = {
  groups: [{ id: 'group', name: 'North', kind: 'subscription', total: 0, used: 0, expire: 0 }],
  servers: ['Amber', 'Blue'].map(id => ({
    id, name: id, group: 'group', country: '', protocol: 'vless', supported: true, tcpLatency: true, tcpOnly: false, unencrypted: false,
  })),
  server: 'Amber', preset: 'all', presets: [],
}

it('opens the library without displaying malformed engine metadata', async () => {
  vi.mocked(invoke).mockResolvedValueOnce({ singBox: { internal: 'private' }, xray: '4.5.6' })
    .mockResolvedValueOnce(library).mockResolvedValueOnce(off)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    expect(view.text()).toContain('Amber')
    await view.get('nav button:last-child').trigger('click')
    expect(view.text()).not.toContain('private')
    expect(view.text()).not.toContain('4.5.6')
  } finally { view.unmount() }
})

it.each(['ready', 'expired', 'online', 'share'] as const)('handles a tile press only in the foreground (%s)', async mode => {
  const state = {
    ...off,
    phase: mode === 'online' ? 'ON' : 'OFF',
    pendingTile: 'test-tile',
    pendingImport: mode === 'share' ? 'incoming' : undefined,
  }
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce({
    ...library, servers: library.servers.map(server => ({ ...server, unencrypted: true })),
  }).mockResolvedValueOnce(state).mockResolvedValueOnce({ claimed: mode !== 'expired' })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'claimTile', token: 'test-tile' } })
    if (mode === 'ready') {
      expect(view.get('.sheet input[type="checkbox"]').element).toHaveProperty('checked', false)
      expect(view.get('.sheet .primary').attributes('disabled')).toBeDefined()
    } else if (mode === 'share') {
      expect(view.get('.sheet').text()).toContain(ru.daily.review)
    } else {
      expect(view.find('.sheet').exists()).toBe(false)
    }
    expect(request).toHaveBeenCalledTimes(4)
  } finally { view.unmount() }
})

it('keeps the mode across views and reads or clears VPN events only on demand', async () => {
  const state = { ...off, phase: 'ON', seconds: 62, rx: 4194304, tx: 4096 }
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(state).mockResolvedValueOnce({}).mockResolvedValueOnce(library).mockResolvedValueOnce(state)
    .mockResolvedValueOnce({ entries: [{ phase: 'OFFLINE', time: 1738000000000 }] }).mockResolvedValueOnce({ entries: [] })
  const open = () => mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  let view = open()
  try {
    await flushPromises()
    await view.get('nav button:last-child').trigger('click')
    expect(view.text()).not.toContain(ru.daily.journal)
    await view.get('[role=switch]').trigger('click')
    expect(view.get('[role=switch]').attributes('aria-checked')).toBe('true')
    expect(view.text()).toContain(ru.daily.journal)
    view.unmount()
    view = open()
    await flushPromises()
    await view.get('nav button:last-child').trigger('click')
    expect(view.get('[role=switch]').attributes('aria-checked')).toBe('true')
    const row = (label: string) => view.findAll('button').find(b => b.text() === label)!
    await row(ru.daily.stats).trigger('click')
    expect(view.get('.sheet').text()).toContain('00:01:02')
    expect(view.get('.sheet').text()).toContain('4 MB')
    expect(request).toHaveBeenCalledTimes(6)
    await view.get('.sheet .plain').trigger('click')
    await row(ru.daily.journal).trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'journal' } })
    expect(view.get('.sheet').text()).toContain(ru.android.phase.OFFLINE)
    await row(ru.daily.clearJournal).trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'clearJournal' } })
    expect(view.get('.sheet').text()).toContain(ru.daily.noEvents)
    expect(view.get('.sheet').text()).not.toContain(ru.android.phase.OFFLINE)
  } finally {
    view.unmount()
    localStorage.removeItem('poros-advanced')
  }
})

it.each(['subscription', 'server'] as const)('uses the chosen %s action for the same HTTPS address', async kind => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...library, groups: [], servers: [], server: '' })
    .mockResolvedValueOnce(off)
    .mockResolvedValueOnce({ kind: 'text', count: 1, names: ['Sample'], token: 'new', skipped: 0, duplicates: 0 })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    await view.findAll('.sheet .row').find(button => button.text() === ru.daily[kind])!.trigger('click')
    expect(view.get('.sheet').text()).toContain(kind === 'server' ? ru.daily.localPreview : ru.daily.fetch)
    const text = 'https://proxy.example:8443'
    await view.get('textarea').setValue(text)
    expect(request).toHaveBeenCalledTimes(3)
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'preview', kind, name: '', text } })
    expect(view.get('.sheet').text()).toContain('Sample')
  } finally { view.unmount() }
})

it.each(['dismiss', 'preview', 'locked'])('requires consent before handling a shared link (%s)', async action => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ ...off, phase: action === 'locked' ? 'ON' : 'OFF', pendingImport: 'external' })
    .mockResolvedValueOnce({ kind: 'link', token: 'choice', count: 0, names: [] })
    .mockResolvedValueOnce({ kind: 'text', token: 'preview', count: 1, names: ['Local'] })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    expect(view.get('.sheet').text()).toContain(ru.daily.incoming)
    expect(request).toHaveBeenCalledTimes(3)
    if (action !== 'preview') {
      if (action === 'locked') expect(view.get('.sheet .primary').attributes('disabled')).toBeDefined()
      await view.get('.sheet .plain').trigger('click')
      await flushPromises()
      expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'discardShare', token: 'external' } })
      expect(view.find('.sheet').exists()).toBe(false)
      return
    }
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'reviewShare', token: 'external' } })
    expect(view.get('.sheet').text()).toContain(ru.daily.chooseLink)
    await view.get('.sheet .row:last-child').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'resolveLink', kind: 'server', token: 'choice' } })
    expect(view.get('.sheet').text()).toContain('Local')
    expect(request).toHaveBeenCalledTimes(5)
  } finally { view.unmount() }
})

it('opens the camera only on request and keeps image import available after denial', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...library, groups: [], servers: [], server: '' })
    .mockResolvedValueOnce(off)
    .mockRejectedValueOnce({ code: -33003, message: 'camera_permission' })
    .mockResolvedValueOnce({ kind: 'text', token: 'qr', count: 1, names: ['Sample'] })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    const option = (name: string) => view.findAll('.sheet .row').find(button => button.text() === name)!
    expect(request).toHaveBeenCalledTimes(3)
    await option(ru.daily.camera).trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'camera', title: ru.daily.cameraHint } })
    expect(view.get('[role=alert]').text()).toContain(ru.daily.errors.camera_permission)
    await option(ru.daily.qr).trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'open', kind: 'qr' } })
    expect(view.get('.sheet').text()).toContain('Sample')
  } finally { view.unmount() }
})

it('intersects favorite servers with search by name, group or protocol', () => {
  const ids = new Set(['Amber'])
  expect(filterGroups(library, 'blue', ids, true)).toEqual([])
  expect(filterGroups(library, 'NORTH', ids, true)[0]?.items.map(s => s.id)).toEqual(['Amber'])
  expect(filterGroups(library, 'vless', ids, false)[0]?.items).toHaveLength(2)
})

it('skips UDP endpoints in TCP latency checks even when they can connect', async () => {
  const servers = library.servers.map(s => s.id === 'Blue' ? { ...s, protocol: 'tuic', tcpLatency: false } : s)
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce({ ...library, servers })
    .mockResolvedValueOnce(off).mockResolvedValueOnce({ ms: 15 })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await flushPromises()
    await view.get('.choice').trigger('click')
    await view.get('.tools .secondary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(4)
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'latency', id: 'Amber' } })
    await view.get('.search input').setValue('tuic')
    expect(view.get('.tools .secondary').attributes('disabled')).toBeDefined()
  } finally { view.unmount() }
})

it.each(['en', 'ru'])('cannot start the VPN until consent in %s', async language => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(off)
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

it.each([false, true])('explains TCP-only servers and checks the preset DNS (udp=%s)', async udp => {
  const servers = library.servers.map(s => ({ ...s, protocol: 'ssh', tcpOnly: true }))
  vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce({ ...library, servers, udpDns: [udp ? 'all' : 'custom'] })
    .mockResolvedValueOnce(off)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    expect(view.get('.sheet').text()).toContain(ru.daily.tcpOnly)
    expect(view.get('.sheet').text().includes(ru.daily.tcpOnlyDns)).toBe(udp)
    expect(view.get('.sheet .primary').attributes('disabled') !== undefined).toBe(udp)
  } finally { view.unmount() }
})

it('clears consent to an unencrypted first hop when the sheet is dismissed', async () => {
  const servers = library.servers.map(s => ({ ...s, unencrypted: true }))
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce({ ...library, servers })
    .mockResolvedValueOnce(off).mockResolvedValueOnce({}).mockResolvedValueOnce({ ...off, phase: 'STARTING' })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    expect(view.get('.sheet').text()).toContain(ru.daily.unencrypted)
    expect(view.get('.sheet .primary').attributes('disabled')).toBeDefined()
    await view.get('.sheet input').setValue(true)
    await view.get('.sheet .plain').trigger('click')
    await view.get('.primary').trigger('click')
    expect(view.get('.sheet .primary').attributes('disabled')).toBeDefined()
    expect(request).toHaveBeenCalledTimes(3)
    await view.get('.sheet input').setValue(true)
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenNthCalledWith(4, 'core_call', { method: 'vpn.start', params: { approvedServer: 'Amber' } })
  } finally { view.unmount() }
})

it.each([false, true])('confirms the destination before switching servers (unencrypted=%s)', async unencrypted => {
  const servers = library.servers.map(s => s.id === 'Blue' ? { ...s, unencrypted } : s)
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce({ ...library, servers })
    .mockResolvedValueOnce({ ...off, phase: 'ON' })
    .mockResolvedValueOnce({}).mockResolvedValueOnce(off)
    .mockResolvedValueOnce({}).mockResolvedValueOnce({ ...library, servers, server: 'Blue' })
    .mockResolvedValueOnce({}).mockResolvedValueOnce({ ...off, phase: 'STARTING' })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.choice').trigger('click')
    await view.get('.item:not(.chosen) .row').trigger('click')
    expect(view.get('.sheet').text()).toContain(ru.daily.restart)
    expect(view.get('.sheet').text()).toContain('Blue')
    expect(view.find('.sheet input').exists()).toBe(unencrypted)
    if (unencrypted) {
      expect(view.get('.sheet .primary').attributes('disabled')).toBeDefined()
      await view.get('.sheet input').setValue(true)
    }
    expect(request).toHaveBeenCalledTimes(3)
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request.mock.calls.slice(3).map(([, args]) => args)).toEqual([
      { method: 'vpn.stop', params: null }, { method: 'vpn.state', params: null },
      { method: 'mobile.call', params: { action: 'select', id: 'Blue' } },
      { method: 'mobile.call', params: { action: 'library' } },
      { method: 'vpn.start', params: unencrypted ? { approvedServer: 'Blue' } : null }, { method: 'vpn.state', params: null },
    ])
    expect(view.get('.choice').text()).toContain('Blue')
  } finally { view.unmount() }
})

it.each(['select', 'library'] as const)('does not continue a VPN switch after closing during %s', async pending => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ ...off, phase: 'ON' }).mockResolvedValueOnce({}).mockResolvedValueOnce(off)
  const updated = { ...library, server: 'Blue' }
  let finish!: () => void
  if (pending === 'library') request.mockResolvedValueOnce({})
  request.mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve(pending === 'select' ? {} : updated)
  }))
  if (pending === 'select') request.mockResolvedValueOnce(updated)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  await flushPromises()
  await view.get('.choice').trigger('click')
  await view.get('.item:not(.chosen) .row').trigger('click')
  await view.get('.sheet .primary').trigger('click')
  await flushPromises()
  const params = pending === 'select' ? { action: pending, id: 'Blue' } : { action: pending }
  expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params })
  view.unmount()
  request.mockClear()
  finish()
  await flushPromises()
  expect(request).not.toHaveBeenCalled()
})

it.each(['lost', 'alwaysOn'] as const)('does not select a server without a confirmed manual stop (%s)', async failure => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ ...off, phase: 'ON' }).mockResolvedValueOnce({})
  if (failure === 'lost') request.mockRejectedValueOnce(new Error('offline'))
  else request.mockResolvedValueOnce({ ...off, alwaysOn: true })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.choice').trigger('click')
    await view.get('.item:not(.chosen) .row').trigger('click')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(5)
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'vpn.state', params: null })
    expect(view.get('.sheet [role="alert"]').text()).toBe(
      failure === 'lost' ? ru.android.stateError : ru.daily.errors.always_on,
    )
  } finally { view.unmount() }
})

it.each(['server', 'preset', 'unencrypted', 'unsupported', 'dns'] as const)(
  'does not reconnect when the confirmed selection changes (%s)', async changed => {
    const next = {
      ...library,
      server: changed === 'server' ? 'Amber' : 'Blue',
      preset: changed === 'preset' ? 'other' : library.preset,
      udpDns: changed === 'dns' ? ['all'] : [],
      servers: library.servers.map(server => server.id !== 'Blue' ? server : {
        ...server, unencrypted: changed === 'unencrypted', supported: changed !== 'unsupported', tcpOnly: changed === 'dns',
      }),
    }
    const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
      .mockResolvedValueOnce({ ...off, phase: 'ON' }).mockResolvedValueOnce({}).mockResolvedValueOnce(off)
      .mockResolvedValueOnce({}).mockResolvedValueOnce(next)
    const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
    try {
      await flushPromises()
      await view.get('.choice').trigger('click')
      await view.get('.item:not(.chosen) .row').trigger('click')
      await view.get('.sheet .primary').trigger('click')
      await flushPromises()
      expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'library' } })
      expect(request).not.toHaveBeenCalledWith('core_call', { method: 'vpn.start', params: null })
      expect(view.get('aside').text()).toContain(ru.daily.errors.selection_changed)
    } finally { view.unmount() }
  },
)

const base = { id: 'all', builtin: true, name: 'All traffic', basedOn: '', rules: 2, advanced: false }
const personal = { ...base, id: 'other', name: 'Custom', basedOn: 'all', builtin: false }
const routes: Library = { ...library, presets: [base, personal] }
function presetView(copy = base): PresetView {
  return { id: copy.id, name: copy.name, builtin: copy.builtin, advanced: false, hidden: 0,
    default: 'proxy', dns: '', lists: { proxy: '', direct: '', block: '' } }
}

it('retains the draft on line errors and saves a builtin as an unselected copy', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(routes)
    .mockResolvedValueOnce(off).mockResolvedValueOnce(presetView())
    .mockResolvedValueOnce({ problem: { action: 'direct', line: 2, reason: 'duplicate' } })
    .mockResolvedValueOnce({ saved: personal }).mockResolvedValueOnce(routes)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await flushPromises()
    await view.get('nav button:nth-child(3)').trigger('click')
    await view.get('.item .icon').trigger('click')
    await flushPromises()
    expect(view.get('.sheet').text()).toContain('built-in')
    const [name, dns] = view.findAll('.sheet input')
    await name!.setValue('Custom')
    await dns!.setValue('tls://192.0.2.53')
    await view.get('.sheet textarea').setValue('example.org')
    await view.get('.sheet .modes button:nth-child(2)').trigger('click')
    await view.get('.sheet textarea').setValue('192.0.2.1\nexample.org')
    await view.get('.sheet .modes button:nth-child(3)').trigger('click')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('Line 2')
    expect(view.get('textarea').element.value).toBe('192.0.2.1\nexample.org')
    await view.get('textarea').setValue('192.0.2.1')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenNthCalledWith(6, 'core_call', { method: 'mobile.call', params: {
      action: 'savePreset', edit: { id: 'all', name: 'Custom', dns: 'tls://192.0.2.53', default: 'proxy',
        lists: { proxy: 'example.org', direct: '192.0.2.1', block: '' } },
    } })
    expect(request).toHaveBeenCalledTimes(7)
    expect(view.find('.sheet').exists()).toBe(false)
    expect(view.get('.item .row[aria-pressed=true]').text()).toContain('All traffic')
  } finally { view.unmount() }
})

it('keeps edits after canceling deletion and requires confirmation to remove a preset', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(routes)
    .mockResolvedValueOnce(off).mockResolvedValueOnce(presetView(personal))
    .mockResolvedValueOnce({}).mockResolvedValueOnce({ ...routes, presets: [base] })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('nav button:nth-child(3)').trigger('click')
    await view.get('.item:last-child .icon').trigger('click')
    await flushPromises()
    await view.get('.sheet input').setValue('New')
    await view.get('.sheet .secondary').trigger('click')
    expect(view.get('.sheet').text()).toContain('Custom')
    await view.get('.sheet .plain').trigger('click')
    expect(view.get('input').element.value).toBe('New')
    expect(request).toHaveBeenCalledTimes(4)
    await view.get('.sheet .secondary').trigger('click')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenNthCalledWith(5, 'core_call', { method: 'mobile.call', params: { action: 'removePreset', id: 'other' } })
    expect(view.findAll('.item')).toHaveLength(1)
  } finally { view.unmount() }
})

it('keeps preset and DNS read-only while the VPN is running', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(routes)
    .mockResolvedValueOnce({ ...off, phase: 'ON' }).mockResolvedValueOnce(presetView())
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('nav button:nth-child(3)').trigger('click')
    await view.get('.page .card:last-of-type .row').trigger('click')
    await flushPromises()
    expect(view.get('.sheet').text()).toContain(ru.daily.errors.disconnect_first)
    expect(view.get('.sheet .primary').attributes('disabled')).toBeDefined()
    expect(view.get('textarea').attributes('disabled')).toBeDefined()
    expect(request).toHaveBeenCalledTimes(4)
  } finally { view.unmount() }
})

it.each([
  ['applications', 'replace'], ['applications', 'close'], ['applications', 'failure'],
  ['journal', 'replace'], ['journal', 'close'], ['journal', 'failure'],
] as const)('ignores a late %s result after a view change (%s)', async (action, change) => {
  localStorage.setItem('poros-advanced', 'true')
  let finish!: () => void
  const result = action === 'applications' ? { mode: 'all', packages: [], apps: [] } : { entries: [] }
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(off)
    .mockImplementationOnce(() => new Promise((resolve, reject) => {
      finish = () => change === 'failure' ? reject(new Error('late')) : resolve(result)
    }))
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  let closed = false
  const push = vi.spyOn(history, 'pushState')
  try {
    await flushPromises()
    await view.get('nav button:last-child').trigger('click')
    const row = (label: string) => view.findAll('.page button').find(button => button.text().startsWith(label))!
    await row(action === 'applications' ? ru.daily.apps : ru.daily.journal).trigger('click')
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action } })
    if (change !== 'close') await row(ru.daily.protection).trigger('click')
    else {
      view.unmount()
      closed = true
    }
    finish()
    await flushPromises()
    if (closed) expect(push).not.toHaveBeenCalled()
    else {
      expect(view.get('.sheet h2').text()).toBe(ru.daily.protection)
      expect(view.find('.sheet [role=alert]').exists()).toBe(false)
    }
  } finally {
    if (!closed) view.unmount()
    push.mockRestore()
    localStorage.removeItem('poros-advanced')
  }
})

it.each([{ phase: 'UNKNOWN' }, { seconds: -1 }, { remote: 'false' }, { available: null }])(
  'keeps the active VPN controls when a status field is malformed (%o)', async invalid => {
    const active = { ...off, phase: 'ON', seconds: 5 }
    vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
      .mockResolvedValueOnce(active).mockResolvedValueOnce({ ...off, ...invalid })
    const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
    try {
      await flushPromises()
      document.dispatchEvent(new Event('visibilitychange'))
      await flushPromises()
      expect(view.get('.status').text()).toContain(ru.android.phase.ON)
      expect(view.get('aside').text()).toBe(ru.android.stateError)
    } finally { view.unmount() }
  },
)

it('ignores a stale foreground state if the app was hidden during the read', async () => {
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  let finish!: () => void
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(off)
    .mockImplementationOnce(() => new Promise(resolve => {
      finish = () => resolve({ ...off, phase: 'ON', seconds: 42 })
    })).mockResolvedValueOnce(off)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    document.dispatchEvent(new Event('visibilitychange'))
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'vpn.state', params: null })
    hidden.mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    finish()
    await flushPromises()
    expect(view.get('.status').text()).toBe(ru.android.phase.OFF)
    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(5)
  } finally {
    view.unmount()
    hidden.mockRestore()
  }
})

it('does not reuse a diagnosis after the VPN has disconnected', async () => {
  let complete!: () => void
  const active = { ...off, phase: 'ON' }
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(active)
    .mockImplementationOnce(() => new Promise(resolve => { complete = () => resolve({ ip: '192.0.2.3', ms: 73 }) }))
    .mockResolvedValueOnce(off).mockResolvedValueOnce(active)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.home .row.muted').trigger('click')
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'vpn.diagnose', params: null })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(view.get('.sheet').text()).toContain(ru.daily.needVpn)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    complete()
    await flushPromises()
    expect(view.get('.sheet').text()).not.toContain('192.0.2.3')
    expect(view.get('.stats').text()).not.toContain('73 ' + ru.daily.ms)
  } finally { view.unmount() }
})

it('requires a new confirmation after lockdown changes during app selection', async () => {
  const active = { ...off, phase: 'ON', mode: 'all', alwaysOn: true, lockdown: true }
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(active).mockResolvedValueOnce({
      mode: 'all', packages: [], apps: [{ name: 'Maps', id: 'app.maps' }], invalid: false,
    }).mockResolvedValueOnce({ ...active, lockdown: false }).mockResolvedValueOnce(active)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.home .card .row:last-child').trigger('click')
    await flushPromises()
    await view.get('.app-picker .modes button:nth-child(2)').trigger('click')
    await view.get('.app-picker input[type=checkbox]').setValue(true)
    await view.get('.app-picker .primary').trigger('click')
    await view.get('.app-picker input[type=checkbox]').setValue(true)
    expect(view.get('.app-picker .primary').attributes('disabled')).toBeUndefined()
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(view.text()).not.toContain(ru.daily.confirmBlock)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(view.text()).toContain(ru.daily.confirmBlock)
    expect(view.get('.app-picker .primary').attributes('disabled')).toBeDefined()
    expect(request).toHaveBeenCalledTimes(6)
  } finally { view.unmount() }
})

it('cannot save a missing or empty allowlist and requires a separate lockdown confirmation', async () => {
  const active = { ...off, phase: 'ON', mode: 'only', count: 1, alwaysOn: true, lockdown: true }
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce(active).mockResolvedValueOnce({
      mode: 'only', packages: ['app.gone'], apps: [{ name: 'Maps', id: 'app.maps' }], invalid: false,
    }).mockResolvedValueOnce({}).mockResolvedValueOnce(active)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    expect(view.get('.home .secondary').text()).toContain(ru.daily.vpnSettings)
    expect(view.text()).not.toContain(ru.android.disconnect)
    await view.get('.home .card .row:last-child').trigger('click')
    await flushPromises()
    const done = () => view.get('.app-picker .primary')
    expect(done().attributes('disabled')).toBeDefined()
    await view.get('.app-picker .row.warn').trigger('click')
    expect(done().attributes('disabled')).toBeDefined()
    await view.get('.app-picker input[type=checkbox]').setValue(true)
    expect(done().attributes('disabled')).toBeUndefined()
    await done().trigger('click')
    expect(view.text()).toContain(ru.daily.confirmBlock)
    expect(done().attributes('disabled')).toBeDefined()
    expect(request).toHaveBeenCalledTimes(4)
    await view.get('.app-picker input[type=checkbox]').setValue(true)
    await done().trigger('click')
    await flushPromises()
    expect(request).toHaveBeenNthCalledWith(5, 'core_call', { method: 'mobile.call', params: {
      action: 'applyApps', mode: 'only', packages: ['app.maps'], reconnect: true, blockConfirmed: true,
    } })
  } finally { view.unmount() }
})

it('keeps the active tunnel when an unchanged selection is confirmed', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ ...off, phase: 'ON', mode: 'only', count: 1 }).mockResolvedValueOnce({
      apps: [{ name: 'Maps', id: 'app.maps' }], mode: 'only', packages: ['app.maps'], invalid: false,
    })
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.home .card .row:last-child').trigger('click')
    await flushPromises()
    await view.get('.app-picker .primary').trigger('click')
    await flushPromises()
    expect(view.find('.app-picker').exists()).toBe(false)
    expect(request).toHaveBeenCalledTimes(4)
  } finally { view.unmount() }
})

it('shows unknown system state while stopped and opens Android settings on request', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({}).mockResolvedValueOnce(library)
    .mockResolvedValueOnce({ ...off, phase: 'OFF', alwaysOn: null, lockdown: null }).mockResolvedValueOnce({})
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.shield').trigger('click')
    expect(view.findAll('.sheet .end').map(label => label.text())).toEqual([ru.daily.unknown, ru.daily.unknown])
    await view.get('.sheet .primary').trigger('click')
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'vpnSettings' } })
  } finally { view.unmount() }
})

function previewSample(kind: 'text' | 'backup'): Preview {
  const sample = samples[kind]
  expect(sample.kind).toBe(kind)
  return { ...sample, kind }
}

it.each(['profiles', 'routes', 'incompatible'])('requires consent before restoring a mobile backup (%s)', async mode => {
  const preview = previewSample('backup')
  if (mode === 'incompatible') preview.routing = false
  const request = vi.mocked(invoke).mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...library, groups: [], servers: [], server: '' })
    .mockResolvedValueOnce(off)
    .mockResolvedValueOnce(preview)
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce(library)
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.home .plain').trigger('click')
    await view.get('.sheet input[type=password]').setValue('sample')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'open', kind: 'backup', password: 'sample' } })
    expect(view.get('.sheet').text()).toContain('Москва')
    expect(view.get('.sheet').text()).toContain(ru.daily.replace)
    expect(view.find('input[type=password]').exists()).toBe(false)
    const routes = view.find<HTMLInputElement>('.sheet input[type=checkbox]')
    if (mode === 'incompatible') {
      expect(routes.exists()).toBe(false)
      expect(view.get('.sheet').text()).toContain(ru.daily.incompatible)
    } else {
      expect(routes.element.checked).toBe(false)
      if (mode === 'routes') await routes.setValue(true)
    }
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenNthCalledWith(5, 'core_call', {
      method: 'mobile.call', params: { action: 'confirm', token: preview.token, routing: mode === 'routes' },
    })
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'library' } })
  } finally { view.unmount() }
})

it('discards an unconfirmed preview and removes the entered text', async () => {
  const request = vi.mocked(invoke).mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...library, groups: [], servers: [], server: '' })
    .mockResolvedValueOnce(off)
    .mockResolvedValueOnce(previewSample('text'))
    .mockResolvedValueOnce({})
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  try {
    await flushPromises()
    await view.get('.primary').trigger('click')
    await view.get('.sheet .row').trigger('click')
    await view.get('textarea').setValue('test-input')
    await view.get('.sheet .primary').trigger('click')
    await flushPromises()
    expect(view.get('.sheet').text()).toContain('Москва')
    expect(view.find('textarea').exists()).toBe(false)
    await view.get('.sheet .plain').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'discard', token: samples.text.token } })
    expect(view.text()).toContain(ru.daily.welcome)
  } finally { view.unmount() }
})

it.each(['visible', 'reading'] as const)('discards only the current preview when the view closes while %s', async phase => {
  let complete!: (preview: Preview) => void
  const request = vi.mocked(invoke).mockResolvedValueOnce({})
    .mockResolvedValueOnce({ ...library, groups: [], servers: [], server: '' })
    .mockResolvedValueOnce(off)
    .mockImplementationOnce(() => new Promise<Preview>(resolve => { complete = resolve }))
    .mockResolvedValueOnce({})
  const view = mount(DailyView, { global: { plugins: [createAppI18n(['ru'])] } })
  await flushPromises()
  await view.get('.home .secondary').trigger('click')
  if (phase === 'visible') {
    complete(previewSample('text'))
    await flushPromises()
    expect(view.get('.sheet').text()).toContain('Москва')
  }
  const push = vi.spyOn(history, 'pushState')
  try {
    view.unmount()
    if (phase === 'reading') complete(previewSample('text'))
    await flushPromises()
    expect(request).toHaveBeenLastCalledWith('core_call', { method: 'mobile.call', params: { action: 'discard', token: samples.text.token } })
    expect(request).toHaveBeenCalledTimes(5)
    expect(push).not.toHaveBeenCalled()
  } finally { push.mockRestore() }
})
