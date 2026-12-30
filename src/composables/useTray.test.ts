import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { ConnectionRunning, MethodOTPCode, MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import { useConnect } from './useConnect'
import { useTray } from './useTray'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

function mountTray() {
  vi.useFakeTimers()
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const stopHotkeys = vi.fn()
  const stopMenu = vi.fn()
  vi.spyOn(platform.hotkeys, 'onAction').mockReturnValue(stopHotkeys)
  const menu = vi.spyOn(platform, 'onTrayMenu').mockReturnValue(stopMenu)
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
  return { wrapper, core, open: menu.mock.calls[0]![0], popup, tooltip, exit, stopHotkeys, stopMenu }
}

it('removes both listeners and cancels the pending tooltip on unmount', async () => {
  const { wrapper, stopHotkeys, stopMenu, tooltip } = mountTray()
  expect(stopHotkeys).not.toHaveBeenCalled()
  expect(stopMenu).not.toHaveBeenCalled()
  wrapper.unmount()
  await vi.advanceTimersByTimeAsync(200)
  expect(stopHotkeys).toHaveBeenCalledOnce()
  expect(stopMenu).toHaveBeenCalledOnce()
  expect(tooltip).not.toHaveBeenCalled()
})

it.each(['missing', 'ready'])('shows a hidden window for a helper prompt or a failed check, helper = %s', async (networkHelper) => {
  const { wrapper, core, open, popup } = mountTray()
  const show = vi.spyOn(platform.appControls, 'show').mockResolvedValue()
  try {
    await core.start()
    core.info = { ...core.info!, canElevate: false, helperGuard: true, networkHelper }
    if (networkHelper === 'ready') vi.spyOn(core.core(), 'call').mockRejectedValueOnce(new Error('helper unavailable'))
    open()
    const tun = popup.mock.calls[0]![0].find((item) => item.kind === 'check' && item.text === 'TUN')
    if (tun?.kind !== 'check') throw new Error('no TUN switch')
    tun.action()
    await vi.advanceTimersByTimeAsync(0)
    expect(show).toHaveBeenCalledOnce()
    expect(core.settings?.tun).toBe(false)
  } finally {
    wrapper.unmount()
  }
})

it('shows a hidden window when restoring a connection requires TLS consent', async () => {
  const { wrapper, core } = mountTray()
  const show = vi.spyOn(platform.appControls, 'show').mockResolvedValue()
  try {
    await core.start()
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
    await core.load()
    const server = core.servers[0]!.id
    await core.updateSettings({ server, onboardingDone: true, autoConnect: true, spoofDefault: true, spoofSni: 'other.example.com' })
    core.info!.resumeServer = server
    await useConnect().autoStart()
    await vi.advanceTimersByTimeAsync(0)
    expect(show).toHaveBeenCalledOnce()
    expect(useConnect().pendingTLS).not.toBeNull()
    expect(core.running).toBe(false)
  } finally {
    wrapper.unmount()
  }
})

it('opens the current menu only on request and keeps Exit working across traffic updates', async () => {
  const { wrapper, core, open, popup, tooltip, exit } = mountTray()
  try {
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

it('does not use a previous tray menu or copy an OTP received after a restart', async () => {
  const { wrapper, core, open, popup } = mountTray()
  const copy = vi.spyOn(platform.appControls, 'copy').mockResolvedValue()
  try {
    await core.start()
    const otp = { id: 'one', name: 'Entry', account: '', kind: 'hotp', digits: 6, period: 0, code: '123456', until: 0 }
    core.otp = [otp]
    const call = vi.spyOn(core.core(), 'call').mockResolvedValue(otp)
    const openCode = () => {
      open()
      const items = popup.mock.calls.at(-1)![0]
      const menu = items.find((item) => item.kind === 'submenu' && item.items[0]?.kind === 'item' && item.items[0].text === otp.name)
      const code = menu?.kind === 'submenu' && menu.items[0]
      if (!code || code.kind !== 'item' || !code.action) throw new Error('no OTP entry')
      return code.action
    }
    const previous = openCode()
    previous()
    void core.requestOtp(otp.id)
    expect(call).toHaveBeenCalledExactlyOnceWith(MethodOTPCode, { id: otp.id })
    core.generation++
    await vi.advanceTimersByTimeAsync(0)
    expect(copy).not.toHaveBeenCalled()
    previous()
    await vi.advanceTimersByTimeAsync(0)
    expect(call).toHaveBeenCalledOnce()
    openCode()()
    await vi.advanceTimersByTimeAsync(0)
    expect(copy).toHaveBeenCalledExactlyOnceWith(otp.code)
  } finally {
    wrapper.unmount()
  }
})
