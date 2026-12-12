import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import { serverTitle } from '@/lib/format'
import * as platform from '@/platform'
import { MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import SpeedCard from './SpeedCard.vue'

afterEach(() => vi.restoreAllMocks())

it.each([true, false])('keeps the measured server when selection changes, completed = %s', async (completed) => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
  await core.load()
  const a = core.servers[0]!
  const b = core.servers[1]!
  await core.updateSettings({ server: a.id })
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
