import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import * as capture from '@/composables/useScanScreen'
import { createAppI18n } from '@/i18n'
import { groupCode, hiddenCode } from '@/lib/otp'
import * as platform from '@/platform'
import { MethodOTPCode, MethodOTPList, OTPKindHOTP, OTPKindTOTP, type OTPCode } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import OtpTab from './OtpTab.vue'

const entry: OTPCode = { id: 'one', name: 'One', account: '', kind: OTPKindHOTP, digits: 6, period: 0, code: '', until: 0 }
const expired = () => ({ ...entry, kind: OTPKindTOTP, period: 30, until: Date.now() - 1 })
const shown = '[data-testid="otp-code"]'
const next = '[data-testid="otp-next"]'
const code = '123456'

function tab(...entries: OTPCode[]) {
  useCoreStore().otp = entries
  return mount(OtpTab, {
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: { OtpDialog: true, OtpImportDialog: true, QrDialog: true, Dialog: true },
    },
  })
}

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('only advances a HOTP counter once while the first code is pending', async () => {
  const reply = pending<OTPCode>()
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(reply.promise).mockReturnValueOnce(reply.promise)
  const wrapper = tab(entry)
  await wrapper.get(next).trigger('click')
  await wrapper.get(next).trigger('click')
  core.otp = [{ ...entry }]
  reply.resolve({ ...entry, code })
  await flushPromises()
  expect(call).toHaveBeenCalledExactlyOnceWith(MethodOTPCode, { id: entry.id })
  expect(wrapper.get(shown).text()).toBe(groupCode(code))
  expect(wrapper.get(next).attributes('disabled')).toBeUndefined()
  wrapper.unmount()
})

it.each(['before', 'after'])('discards a HOTP code returned %s core replacement', async (when) => {
  const core = useCoreStore()
  const reply = pending<OTPCode>()
  vi.spyOn(core.core(), 'call').mockReturnValueOnce(reply.promise)
  const wrapper = tab(entry)
  await wrapper.get(next).trigger('click')
  if (when === 'before') {
    reply.resolve({ ...entry, code })
    await flushPromises()
    expect(wrapper.get(shown).text()).toBe(groupCode(code))
  }
  core.generation++
  core.otp = [{ ...entry }]
  reply.resolve({ ...entry, code })
  await flushPromises()
  expect(wrapper.get(shown).text()).toBe(hiddenCode(entry.digits))
  expect(wrapper.get(next).attributes('disabled')).toBeUndefined()
  wrapper.unmount()
})

it('keeps a second HOTP request busy when the old core replies first', async () => {
  const core = useCoreStore()
  const old = pending<OTPCode>()
  const current = pending<OTPCode>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
  const wrapper = tab(entry)
  await wrapper.get(next).trigger('click')
  core.generation++
  await flushPromises()
  await wrapper.get(next).trigger('click')
  old.resolve({ ...entry, code })
  await flushPromises()
  expect(call).toHaveBeenCalledTimes(2)
  expect(wrapper.get(shown).text()).toBe(hiddenCode(entry.digits))
  expect(wrapper.get(next).attributes('disabled')).toBeDefined()
  current.resolve({ ...entry, code: '654321' })
  await flushPromises()
  expect(wrapper.get(shown).text()).toBe('654 321')
  wrapper.unmount()
})

it('hides an expired TOTP until a retry succeeds', async () => {
  vi.useFakeTimers()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce([{ ...expired(), until: Date.now() + 30000, code }])
  const wrapper = tab({ ...expired(), code: '000000' })
  await vi.advanceTimersByTimeAsync(100)
  expect(wrapper.get(shown).text()).toBe(hiddenCode(entry.digits))
  expect(wrapper.get('[data-testid="otp-copy"]').attributes('disabled')).toBeDefined()
  await vi.advanceTimersByTimeAsync(1100)
  expect(call).toHaveBeenCalledTimes(2)
  expect(wrapper.get(shown).text()).toBe(groupCode(code))
  wrapper.unmount()
})

it.each(['event', 'restart', 'close'])('does not replace newer codes after %s during refresh', async (change) => {
  const core = useCoreStore()
  const reply = pending<OTPCode[]>()
  vi.spyOn(core.core(), 'call').mockReturnValueOnce(reply.promise)
  const wrapper = tab(expired())
  if (change === 'restart') core.generation++
  if (change === 'event') core.otp = [entry]
  if (change === 'close') wrapper.unmount()
  const current = core.otp
  reply.resolve([{ ...expired(), code }])
  await flushPromises()
  expect(core.otp).toBe(current)
  if (change !== 'close') wrapper.unmount()
})

it('waits for the pending TOTP refresh before polling again', async () => {
  vi.useFakeTimers()
  const reply = pending<OTPCode[]>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockReturnValue(reply.promise)
  const wrapper = tab(expired())
  await vi.advanceTimersByTimeAsync(2500)
  reply.resolve([{ ...expired(), until: Date.now() + 30000, code }])
  await vi.advanceTimersByTimeAsync(1100)
  expect(call).toHaveBeenCalledExactlyOnceWith(MethodOTPList)
  expect(wrapper.get(shown).text()).toBe(groupCode(code))
  wrapper.unmount()
})

it.each(['close', 'restart'])('does not import screen data after %s', async (change) => {
  const data = pending<string[]>()
  vi.spyOn(capture, 'useScanScreen').mockReturnValue(() => data.promise)
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call').mockResolvedValue({ added: 1, duplicates: 0, problems: [] })
  const wrapper = tab()
  await wrapper.get('[data-testid="otp-scan"]').trigger('click')
  if (change === 'close') wrapper.unmount()
  else core.generation++
  const notice = useUiStore().notice
  data.resolve(['otpauth://totp/test'])
  await flushPromises()
  expect(call).not.toHaveBeenCalled()
  expect(useUiStore().notice).toBe(notice)
  if (change !== 'close') wrapper.unmount()
})
