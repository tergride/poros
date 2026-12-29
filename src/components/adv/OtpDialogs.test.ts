import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodOTPImport, MethodOTPParse, type OTPEntry, type OTPImported, type OTPParsed } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import OtpDialog from './OtpDialog.vue'
import OtpImportDialog from './OtpImportDialog.vue'

const entry: OTPEntry = {
  id: 'one', name: 'First', account: '', secret: 'example', kind: 'totp', algorithm: 'SHA1', digits: 6, period: 30, counter: 0,
}
const parsed: OTPParsed = { entries: [entry], problems: [] }
const imported: OTPImported = { added: 1, duplicates: 0, problems: [] }
const link = '[data-testid="otp-link"]'
const name = '[data-testid="otp-name"]'
const save = '[data-testid="otp-save"]'
const text = '[data-testid="otp-import-text"]'
const submit = '[data-testid="otp-import"]'
const global = () => ({
  plugins: [createAppI18n(['en'])],
  stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } },
})

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
  vi.useFakeTimers()
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('invalidates the previous secret on input, before the next parse starts', async () => {
  const call = vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce(parsed)
  const dialog = mount(OtpDialog, { props: { open: true, editId: '' }, global: global() })
  const input = dialog.get(link)
  await input.setValue('one')
  await vi.advanceTimersByTimeAsync(200)
  expect(dialog.get(save).attributes('disabled')).toBeUndefined()
  await input.setValue('two')
  await dialog.get(save).trigger('click')
  expect(call).toHaveBeenCalledExactlyOnceWith(MethodOTPParse, { text: 'one' })
  expect(dialog.get(save).attributes('disabled')).toBeDefined()
  dialog.unmount()
})

it('allows a new preview after a parse error and ignores an earlier failure', async () => {
  const old = pending<OTPParsed>()
  vi.spyOn(useCoreStore().core(), 'call').mockRejectedValueOnce(new Error('unavailable'))
    .mockReturnValueOnce(old.promise).mockResolvedValueOnce(parsed)
  const dialog = mount(OtpDialog, { props: { open: true, editId: '' }, global: global() })
  const input = dialog.get(link)
  const error = '[data-testid="otp-error"]'
  await input.setValue('one')
  await vi.advanceTimersByTimeAsync(200)
  expect(dialog.find(error).exists()).toBe(true)
  expect(dialog.get(save).attributes('disabled')).toBeDefined()
  await input.setValue('two')
  await vi.advanceTimersByTimeAsync(200)
  await input.setValue('three')
  await vi.advanceTimersByTimeAsync(200)
  old.reject(new Error('late'))
  await vi.advanceTimersByTimeAsync(0)
  expect(dialog.find(error).exists()).toBe(false)
  expect(dialog.get(save).attributes('disabled')).toBeUndefined()
  dialog.unmount()
})

it('keeps the name and secret from the latest parse', async () => {
  const old = pending<OTPParsed>()
  vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(old.promise)
    .mockResolvedValueOnce({ entries: [{ ...entry, name: 'New' }], problems: [] })
  const dialog = mount(OtpDialog, { props: { open: true, editId: '' }, global: global() })
  await dialog.get(link).setValue('first')
  await vi.advanceTimersByTimeAsync(200)
  await dialog.get(link).setValue('second')
  await vi.advanceTimersByTimeAsync(200)
  old.resolve(parsed)
  await vi.advanceTimersByTimeAsync(0)
  expect(dialog.get<HTMLInputElement>(name).element.value).toBe('New')
  dialog.unmount()
})

it('discards the previous secret after reopening the editor for another code', async () => {
  const old = pending<OTPEntry>()
  vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(old.promise)
    .mockResolvedValueOnce({ ...entry, secret: 'new', name: 'Second', id: 'two' })
  const dialog = mount(OtpDialog, { props: { open: false, editId: 'one' }, global: global() })
  await dialog.setProps({ open: true })
  await dialog.setProps({ open: false })
  await dialog.setProps({ open: true, editId: 'two' })
  await vi.advanceTimersByTimeAsync(0)
  old.resolve(entry)
  await vi.advanceTimersByTimeAsync(0)
  expect(dialog.get<HTMLInputElement>('[data-testid="otp-secret"]').element.value).toBe('new')
  await dialog.setProps({ open: false })
  expect(dialog.get<HTMLInputElement>('[data-testid="otp-secret"]').element.value).toBe('')
  dialog.unmount()
})

it('keeps a reopened editor independent of an earlier save', async () => {
  const saved = pending<OTPEntry>()
  vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce(parsed).mockReturnValueOnce(saved.promise)
    .mockResolvedValueOnce(parsed)
  const dialog = mount(OtpDialog, { props: { open: true, editId: '' }, global: global() })
  await dialog.get(link).setValue('first')
  await vi.advanceTimersByTimeAsync(200)
  await dialog.get(save).trigger('click')
  await dialog.setProps({ open: false })
  await dialog.setProps({ open: true })
  await dialog.get(link).setValue('second')
  await vi.advanceTimersByTimeAsync(200)
  saved.resolve(entry)
  await vi.advanceTimersByTimeAsync(0)
  expect(dialog.emitted('update:open')).toBeUndefined()
  expect(dialog.get(save).attributes('disabled')).toBeUndefined()
  dialog.unmount()
})

it.each(['close', 'restart', 'unmount'])('cancels the scheduled import preview on %s', async (action) => {
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call').mockResolvedValue(parsed)
  const dialog = mount(OtpImportDialog, { props: { open: true }, global: global() })
  await dialog.get(text).setValue('old')
  if (action === 'restart') core.generation++
  if (action === 'close') await dialog.setProps({ open: false })
  if (action === 'unmount') dialog.unmount()
  await vi.advanceTimersByTimeAsync(200)
  expect(call).not.toHaveBeenCalled()
  if (action !== 'unmount') dialog.unmount()
})

it('invalidates an import preview immediately and ignores a late preview', async () => {
  const old = pending<OTPParsed>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce(parsed).mockReturnValueOnce(old.promise)
    .mockResolvedValueOnce({ entries: [], problems: [] })
  const dialog = mount(OtpImportDialog, { props: { open: true }, global: global() })
  const input = dialog.get(text)
  await input.setValue('one')
  await vi.advanceTimersByTimeAsync(200)
  await input.setValue('two')
  expect(dialog.get(submit).attributes('disabled')).toBeDefined()
  await vi.advanceTimersByTimeAsync(200)
  await input.setValue('empty')
  await vi.advanceTimersByTimeAsync(200)
  old.resolve(parsed)
  await vi.advanceTimersByTimeAsync(0)
  expect(call).toHaveBeenCalledTimes(3)
  expect(dialog.get(submit).attributes('disabled')).toBeDefined()
  dialog.unmount()
})

it.each(['edit', 'restart', 'reopen'])('does not replace import input after %s during a file read', async (action) => {
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call').mockResolvedValue(parsed)
  const file = new File(['old'], 'test.txt')
  const old = pending<string>()
  vi.spyOn(file, 'text').mockReturnValue(old.promise)
  const dialog = mount(OtpImportDialog, { props: { open: true }, global: global() })
  const input = dialog.get('input[type="file"]')
  Object.defineProperty(input.element, 'files', { value: [file] })
  await input.trigger('change')
  if (action === 'restart') core.generation++
  if (action === 'reopen') {
    await dialog.setProps({ open: false })
    await dialog.setProps({ open: true })
  }
  if (action === 'edit') await dialog.get(text).setValue('typed')
  old.resolve('old')
  await vi.advanceTimersByTimeAsync(200)
  expect(call).not.toHaveBeenCalledWith(MethodOTPParse, { text: 'old' })
  expect(dialog.get<HTMLTextAreaElement>(text).element.value).toBe(action === 'edit' ? 'typed' : '')
  dialog.unmount()
})

it('accepts only the last selected file even if an earlier read fails', async () => {
  const call = vi.spyOn(useCoreStore().core(), 'call').mockResolvedValue(parsed)
  const old = pending<string>()
  const file = new File([], 'test.txt')
  vi.spyOn(file, 'text').mockReturnValueOnce(old.promise).mockResolvedValueOnce('new')
  const dialog = mount(OtpImportDialog, { props: { open: true }, global: global() })
  const input = dialog.get('input[type="file"]')
  Object.defineProperty(input.element, 'files', { value: [file] })
  const notice = useUiStore().notice
  await input.trigger('change')
  await input.trigger('change')
  await vi.advanceTimersByTimeAsync(200)
  old.reject(new Error('first file unavailable'))
  await vi.advanceTimersByTimeAsync(0)
  expect(call).toHaveBeenCalledExactlyOnceWith(MethodOTPParse, { text: 'new' })
  expect(dialog.get(submit).attributes('disabled')).toBeUndefined()
  expect(useUiStore().notice).toBe(notice)
  dialog.unmount()
})

it('submits once and does not close a newer import dialog when the first reply arrives', async () => {
  const old = pending<OTPImported>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce(parsed).mockReturnValue(old.promise)
  const dialog = mount(OtpImportDialog, { props: { open: true }, global: global() })
  await dialog.get(text).setValue('one')
  await vi.advanceTimersByTimeAsync(200)
  await dialog.get(submit).trigger('click')
  await dialog.get(submit).trigger('click')
  await dialog.setProps({ open: false })
  await dialog.setProps({ open: true })
  const notice = useUiStore().notice
  old.resolve(imported)
  await vi.advanceTimersByTimeAsync(0)
  expect(call.mock.calls.filter(([method]) => method === MethodOTPImport)).toHaveLength(1)
  expect(dialog.emitted('update:open')).toBeUndefined()
  expect(useUiStore().notice).toBe(notice)
  dialog.unmount()
})
