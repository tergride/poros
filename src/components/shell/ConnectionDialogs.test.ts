import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import { MethodAppAcknowledgeKillSwitch } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import ConnectionDialogs from './ConnectionDialogs.vue'

it('does not acknowledge a new migration with a reply for the previous profile', async () => {
  setActivePinia(createPinia())
  const core = useCoreStore()
  await core.start()
  core.info = { ...core.info!, killSwitchMigrated: true }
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
    await wrapper.get('[data-testid="kill-switch-ack"]').trigger('click')
    expect(call).toHaveBeenCalledWith(MethodAppAcknowledgeKillSwitch)
    core.info = { ...core.info, killSwitchMigrated: true }
    release(null)
    await vi.waitFor(() => expect(wrapper.get('[data-testid="kill-switch-ack"]').attributes('disabled')).toBeUndefined())
    expect(core.info.killSwitchMigrated).toBe(true)
  } finally {
    call.mockRestore()
    wrapper.unmount()
  }
})
