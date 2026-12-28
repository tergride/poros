import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import { useAppLifecycle } from './useAppLifecycle'
import { useConnect } from './useConnect'

afterEach(() => vi.restoreAllMocks())

it('runs auto-start only after the first successful profile unlock and load', async () => {
  setActivePinia(createPinia())
  const client = createStubCore()
  vi.spyOn(platform, 'useCore').mockResolvedValue(client)
  vi.spyOn(client, 'status').mockResolvedValueOnce({ state: 'down', elevated: false, reason: 'profile_locked' })
  const statuses = vi.spyOn(client, 'onStatus')
  const core = useCoreStore()
  const loadedAtStart: boolean[] = []
  vi.spyOn(useConnect(), 'autoStart').mockImplementation(async () => {
    loadedAtStart.push(core.loaded)
  })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { render: () => null } }] })
  const wrapper = mount(defineComponent({
    setup() {
      useAppLifecycle()
      return () => h('div')
    },
  }), { global: { plugins: [router, createAppI18n(['en'])] } })
  try {
    await flushPromises()
    const status = async (state: platform.CoreStatus['state'], reason?: platform.ProfileIssue) => {
      statuses.mock.calls[0]![0]({ state, elevated: false, reason })
      await flushPromises()
    }
    expect(core.status.reason).toBe('profile_locked')
    expect(loadedAtStart).toEqual([])
    await status('starting')
    await status('down', 'profile_password')
    expect(loadedAtStart).toEqual([])
    await status('starting')
    await status('ready')
    expect(loadedAtStart).toEqual([true])

    await status('starting')
    await status('down', 'profile_locked')
    expect(core.loaded).toBe(false)
    await status('starting')
    await status('ready')
    expect(core.loaded).toBe(true)
    expect(loadedAtStart).toEqual([true])
  } finally {
    wrapper.unmount()
    core.$dispose()
  }
})
