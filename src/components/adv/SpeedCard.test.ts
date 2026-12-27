import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

import { createAppI18n } from '@/i18n'
import { serverTitle } from '@/lib/format'
import * as platform from '@/platform'
import { MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import SpeedCard from './SpeedCard.vue'

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
  await core.load()
  await core.updateSettings({ server: core.servers[0]!.id })
})
afterEach(() => vi.restoreAllMocks())

it.each([true, false])('keeps the measured server when selection changes, completed = %s', async (completed) => {
  const core = useCoreStore()
  const a = core.servers[0]!
  const b = core.servers[1]!
  const wrapper = mount(SpeedCard, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await wrapper.get('[data-testid="speed-start"]').trigger('click')
    const result = () => wrapper.find('[data-testid="speed-result"]')
    if (completed) await vi.waitFor(() => expect(result().exists()).toBe(true))
    await core.updateSettings({ server: b.id })
    if (!completed) expect(wrapper.get('[data-testid="speed-running"]').text()).toContain(serverTitle(a.name, a.country))
    await vi.waitFor(() => expect(result().exists()).toBe(true))
    expect(result().text()).toContain(serverTitle(a.name, a.country))
    expect(result().text()).not.toContain(serverTitle(b.name, b.country))
  } finally {
    wrapper.unmount()
  }
})

it('ends a pending measurement when stopped from another screen without a report', async () => {
  const core = useCoreStore()
  vi.spyOn(core.core(), 'call').mockResolvedValueOnce(null)
  const wrapper = mount(SpeedCard, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await wrapper.get('[data-testid="speed-start"]').trigger('click')
    expect(wrapper.find('[data-testid="speed-running"]').exists()).toBe(true)
    await core.stopTests()
    await nextTick()
    expect(wrapper.find('[data-testid="speed-running"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="speed-start"]').exists()).toBe(true)
  } finally {
    wrapper.unmount()
  }
})

it('keeps the measured speed when another server and an empty final report arrive in the same tick', async () => {
  const core = useCoreStore()
  vi.spyOn(core, 'speedTestServers').mockResolvedValue(undefined)
  const wrapper = mount(SpeedCard, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await wrapper.get('[data-testid="speed-start"]').trigger('click')
    const own = { serverId: core.servers[0]!.id, download: '12 Mbps', upload: '', country: '', error: '' }
    core.speedReport = { results: [own], done: false }
    core.speedReport = { results: [{ ...own, serverId: core.servers[1]!.id, download: '34 Mbps' }], done: false }
    core.speedReport = { results: [], done: true }
    await nextTick()
    expect(wrapper.get('[data-testid="speed-down"]').text()).toBe(own.download)
  } finally {
    wrapper.unmount()
  }
})
