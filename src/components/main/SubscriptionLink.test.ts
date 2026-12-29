import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import * as capture from '@/composables/useScanScreen'
import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodSubscriptionsAdd, type SubscriptionUpdate } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import AddSubscriptionDialog from './AddSubscriptionDialog.vue'
import SubscriptionLink from './SubscriptionLink.vue'

const first = 'https://provider.invalid/one'
const second = 'https://provider.invalid/two'
const globalOptions = () => ({ plugins: [createAppI18n(['en'])] })

function delayed<T>() {
  let finish!: (value: T) => void
  let fail!: (error: Error) => void
  const result = new Promise<T>((resolve, reject) => {
    finish = resolve
    fail = reject
  })
  return { result, finish, fail }
}

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it.each(['clipboard', 'screen'])('does not import a late %s result after closing the view', async (source) => {
  const read = delayed<string>()
  vi.stubGlobal('navigator', { clipboard: { readText: () => read.result } })
  vi.spyOn(capture, 'useScanScreen').mockReturnValue(async () => [await read.result])
  const wrapper = mount(SubscriptionLink, { props: { scan: true }, global: globalOptions() })
  const call = vi.spyOn(useCoreStore().core(), 'call')
  await wrapper.get(source === 'clipboard' ? 'button' : '[data-testid="link-scan"]').trigger('click')
  wrapper.unmount()
  read.finish(first)
  await flushPromises()
  expect(call).not.toHaveBeenCalled()
})

it.each(['edit', 'paste', 'restart'])('keeps the newer input after a delayed paste and %s', async (action) => {
  const read = delayed<string>()
  const readText = vi.fn().mockReturnValueOnce(read.result).mockResolvedValueOnce(second)
  vi.stubGlobal('navigator', { clipboard: { readText } })
  const wrapper = mount(SubscriptionLink, { props: { manual: true }, global: globalOptions() })
  const input = wrapper.get('input')
  if (action === 'restart') await input.setValue(second)
  await wrapper.get('button').trigger('click')
  if (action === 'edit') await input.setValue(second)
  if (action === 'paste') await wrapper.get('button').trigger('click')
  if (action === 'restart') await useCoreStore().restartCore(false)
  read.finish(first)
  await flushPromises()
  expect(input.element.value).toBe(second)
  wrapper.unmount()
})

it('accepts a new submission immediately after restart and ignores a late failure', async () => {
  const core = useCoreStore()
  const wrapper = mount(SubscriptionLink, { props: { manual: true }, global: globalOptions() })
  const old = delayed<SubscriptionUpdate>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(old.result)
  const input = wrapper.get('input')
  await input.setValue(first)
  await input.trigger('keydown.enter')
  expect(input.element.disabled).toBe(true)
  await core.restartCore(false)
  const busyAfterRestart = input.element.disabled
  await input.setValue(second)
  await input.trigger('keydown.enter')
  old.fail(new Error('previous core'))
  await flushPromises()
  expect(busyAfterRestart).toBe(false)
  expect(call).toHaveBeenCalledWith(MethodSubscriptionsAdd, { url: second, name: '', selectIfEmpty: true })
  expect(wrapper.find('[data-testid="link-found"]').exists()).toBe(true)
  expect(wrapper.find('[data-testid="link-failure"]').exists()).toBe(false)
  wrapper.unmount()
})

it('retries an unsuccessful link explicitly and clears its result on edit', async () => {
  const wrapper = mount(SubscriptionLink, { global: globalOptions() })
  const client = useCoreStore().core()
  const call = vi.spyOn(client, 'call').mockRejectedValueOnce(new Error('offline'))
  const input = wrapper.get('input')
  await input.setValue(first)
  await input.trigger('blur')
  await flushPromises()
  expect(wrapper.find('[data-testid="link-failure"]').exists()).toBe(true)
  await input.trigger('blur')
  expect(call).toHaveBeenCalledOnce()
  await input.trigger('keydown.enter')
  await flushPromises()
  expect(wrapper.find('[data-testid="link-found"]').exists()).toBe(true)
  await input.trigger('blur')
  expect(call.mock.calls.filter(([method]) => method === MethodSubscriptionsAdd)).toHaveLength(2)
  await input.setValue(second)
  expect(wrapper.find('[data-testid="link-found"]').exists()).toBe(false)
  wrapper.unmount()
})

it('removes a typed link when the profile needs intervention', async () => {
  const core = useCoreStore()
  const wrapper = mount(SubscriptionLink, { global: globalOptions() })
  const input = wrapper.get('input')
  await input.setValue(first)
  core.profileGeneration++
  await flushPromises()
  expect(input.element.value).toBe('')
  wrapper.unmount()
})

it('keeps a reopened dialog when a previous submission finishes', async () => {
  const ui = useUiStore()
  const wrapper = mount(AddSubscriptionDialog, {
    global: { ...globalOptions(), stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } } },
  })
  const old = delayed<SubscriptionUpdate>()
  const client = useCoreStore().core()
  const result = await client.call(MethodSubscriptionsAdd, { url: first, name: '' })
  await flushPromises()
  const call = vi.spyOn(client, 'call').mockReturnValueOnce(old.result)
  await wrapper.setProps({ open: true })
  await wrapper.getComponent(SubscriptionLink).get('input').setValue(first)
  await wrapper.get('[data-testid="add-subscription"]').trigger('click')
  expect(call).toHaveBeenCalledWith(MethodSubscriptionsAdd, expect.objectContaining({ url: first }))
  await wrapper.setProps({ open: false })
  ui.addPrefill = { url: second, name: '', check: true }
  await wrapper.setProps({ open: true })
  await flushPromises()
  expect(wrapper.getComponent(SubscriptionLink).find('[data-testid="link-found"]').exists()).toBe(true)
  old.finish(result)
  await flushPromises()
  expect(wrapper.emitted('update:open')).toBeUndefined()
  wrapper.unmount()
})
