import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import RoutingWarp from '@/components/presets/RoutingWarp.vue'
import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodSettingsReveal, type SettingsView } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import InboundPage from './InboundPage.vue'

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  await core.updateSettings({ proxyAuth: true, proxyUsername: 'user', proxyPassword: 'saved' })
})
afterEach(() => vi.restoreAllMocks())

it('reveals only on request, hides without editing and discards an explicit clear', async () => {
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call')
  const page = mount(InboundPage, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    const input = page.get<HTMLInputElement>('[data-testid="proxy-password"]')
    const show = page.get('[data-testid="proxy-password-show"]')
    expect(input.element.value).toBe('')
    expect(input.attributes('placeholder')).toBeTruthy()
    expect(call).not.toHaveBeenCalled()
    await show.trigger('click')
    await flushPromises()
    expect(call).toHaveBeenCalledWith(MethodSettingsReveal, { field: 'proxyPassword' })
    expect(input.element.value).toBe('saved')
    expect(page.find('[data-testid="block-bar"]').exists()).toBe(false)
    await show.trigger('click')
    expect(input.element.value).toBe('')
    await page.get('[data-testid="proxy-password-clear"]').trigger('click')
    expect(input.attributes('placeholder')).toBe('')
    await page.get('[data-testid="block-discard"]').trigger('click')
    expect(input.attributes('placeholder')).toBeTruthy()
    expect(call).toHaveBeenCalledOnce()
  } finally {
    page.unmount()
  }
})

it.each(['editing', 'restarting'])('ignores a saved password returned after %s', async (action) => {
  const core = useCoreStore()
  let release!: (reply: { value: string }) => void
  const pending = new Promise<{ value: string }>((resolve) => (release = resolve))
  vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
  const page = mount(InboundPage, { global: { plugins: [createAppI18n(['en'])] } })
  try {
    const input = page.get<HTMLInputElement>('[data-testid="proxy-password"]')
    await page.get('[data-testid="proxy-password-show"]').trigger('click')
    if (action === 'editing') await input.setValue('replacement')
    else core.generation++
    release({ value: 'outdated' })
    await flushPromises()
    expect(input.element.type).toBe('password')
    expect(input.element.value).toBe(action === 'editing' ? 'replacement' : '')
  } finally {
    page.unmount()
  }
})

it('keeps a newer key while accepting the other fields from WARP registration', async () => {
  const core = useCoreStore()
  const page = mount(RoutingWarp, {
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: { Dialog: { template: '<div><slot name="footer" :close="() => {}" /></div>' }, Select: true, Segmented: true },
    },
  })
  try {
    const input = page.get<HTMLInputElement>('[data-testid="warp-private-key"]')
    await input.setValue('old')
    let finish!: (saved: SettingsView) => void
    const pending = new Promise<SettingsView>((resolve) => (finish = resolve))
    vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
    await page.get('[data-testid="warp-register"]').trigger('click')
    await page.get('[data-testid="warp-accept"]').trigger('click')
    await input.setValue('new')
    const saved = core.settings!
    finish({ ...saved, warpWireGuard: { ...saved.warpWireGuard, hasPrivateKey: true, endpoint: '192.0.2.1:2408' } })
    await flushPromises()
    expect(input.element.value).toBe('new')
    expect(page.get<HTMLInputElement>('[data-testid="warp-endpoint"]').element.value).toBe('192.0.2.1:2408')
  } finally {
    page.unmount()
  }
})
