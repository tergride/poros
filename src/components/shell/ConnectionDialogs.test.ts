import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import { MethodAppAcknowledgeConnectionMode, MethodAppAcknowledgeKillSwitch } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import ConnectionDialogs from './ConnectionDialogs.vue'

it.each([
  ['mode', 'connectionModeMigrated', MethodAppAcknowledgeConnectionMode],
  ['kill-switch', 'killSwitchMigrated', MethodAppAcknowledgeKillSwitch],
] as const)('does not acknowledge a %s migration with a reply for the previous profile', async (key, flag, method) => {
  setActivePinia(createPinia())
  const core = useCoreStore()
  await core.start()
  core.info = { ...core.info!, [flag]: true }
  let release!: (value: null) => void
  const pending = new Promise<null>((resolve) => (release = resolve))
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
  const wrapper = mount(ConnectionDialogs, {
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: { Dialog: { template: '<div><slot name="footer" /></div>' } },
    },
  })
  try {
    await wrapper.get(`[data-testid="${key}-ack"]`).trigger('click')
    expect(call).toHaveBeenCalledWith(method)
    core.info = { ...core.info, [flag]: true }
    release(null)
    await vi.waitFor(() => expect(wrapper.get(`[data-testid="${key}-ack"]`).attributes('disabled')).toBeUndefined())
    expect(core.info[flag]).toBe(true)
  } finally {
    call.mockRestore()
    wrapper.unmount()
  }
})
