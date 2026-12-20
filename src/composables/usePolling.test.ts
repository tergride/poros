import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

import { createAppI18n } from '@/i18n'

import { usePolling } from './usePolling'

it('skips overlapping polls, coalesces explicit refreshes and stops on unmount', async () => {
  vi.useFakeTimers()
  let release!: () => void
  const read = vi.fn(() => new Promise<void>((resolve) => (release = resolve)))
  let polling!: ReturnType<typeof usePolling>
  const wrapper = mount(defineComponent({
    setup() {
      polling = usePolling(read, 1000)
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await vi.advanceTimersByTimeAsync(3500)
    expect(read).toHaveBeenCalledTimes(1)
    expect(polling.initial.value).toBe(true)
    void polling.refresh()
    void polling.refresh()
    release()
    await vi.advanceTimersByTimeAsync(0)
    expect(read).toHaveBeenCalledTimes(2)
    expect(polling.initial.value).toBe(false)
    void polling.refresh()
    wrapper.unmount()
    release()
    await vi.advanceTimersByTimeAsync(4000)
    expect(read).toHaveBeenCalledTimes(2)
  } finally {
    vi.useRealTimers()
  }
})
