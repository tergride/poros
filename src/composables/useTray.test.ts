import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { ConnectionRunning, MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import { useTray } from './useTray'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('opens the current menu only on request and keeps Exit working across traffic updates', async () => {
  vi.useFakeTimers()
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  vi.spyOn(platform.hotkeys, 'onAction').mockResolvedValue()
  const menu = vi.spyOn(platform, 'onTrayMenu').mockResolvedValue()
  const popup = vi.spyOn(platform, 'popupMenu').mockResolvedValue()
  const tooltip = vi.spyOn(platform, 'setTrayTooltip').mockResolvedValue()
  const exit = vi.spyOn(platform.appControls, 'exit').mockResolvedValue()
  const core = useCoreStore()
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { render: () => null } }] })
  const wrapper = mount(defineComponent({
    setup() {
      useTray()
      return () => h('div')
    },
  }), { global: { plugins: [router, createAppI18n(['en'])] } })
  try {
    const open = menu.mock.calls[0]![0]
    open()
    expect(popup.mock.calls[0]![0].at(-1)).toMatchObject({ text: 'Exit' })

    await core.start()
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
    await core.load()
    const server = { ...core.servers[0]!, name: 'First' }
    core.servers = [server]
    core.connection = { ...core.connection, state: ConnectionRunning, serverId: server.id }
    await vi.advanceTimersByTimeAsync(200)
    expect(tooltip).toHaveBeenLastCalledWith('Poros · Connected · First')
    tooltip.mockClear()
    core.servers = [{ ...server, download: 1024 }]
    await vi.advanceTimersByTimeAsync(200)
    expect(tooltip).not.toHaveBeenCalled()
    expect(popup).toHaveBeenCalledOnce()

    core.servers = [{ ...server, name: 'Renamed' }]
    open()
    const items = popup.mock.calls[1]![0]
    expect(items[0]).toMatchObject({ text: 'Connected · Renamed' })
    await vi.advanceTimersByTimeAsync(200)
    expect(tooltip).toHaveBeenLastCalledWith('Poros · Connected · Renamed')
    const quit = items.at(-1)
    if (quit?.kind !== 'item') throw new Error('no Exit')
    quit.action?.()
    expect(exit).toHaveBeenCalledOnce()
  } finally {
    wrapper.unmount()
  }
})
