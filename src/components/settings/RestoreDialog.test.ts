import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import { type AppInfo, type BackupInfo, BackupSettings, MethodAppInfo, MethodBackupInspect, MethodBackupRestore } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import RestoreDialog from './RestoreDialog.vue'

const backup: BackupInfo = { created: 1, version: '1', parts: [BackupSettings], groups: 0, servers: 0, presets: 0, endpoints: 0, codes: 0 }
const password = '[data-testid="restore-password"]'
const unlock = '[data-testid="restore-unlock"]'
const confirm = '[data-testid="restore-confirm"]'

function pending<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: Error) => void
  const promise = new Promise<T>((done, fail) => {
    resolve = done
    reject = fail
  })
  return { promise, resolve, reject }
}

function mountDialog(info: BackupInfo | null) {
  return mount(RestoreDialog, {
    props: { open: true, file: 'one.json', text: 'one', info, advanced: true },
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } },
    },
  })
}

beforeEach(async () => {
  setActivePinia(createPinia())
  await useCoreStore().start()
})
afterEach(() => vi.restoreAllMocks())

it.each(['restart', 'reopen', 'edit'])('keeps the current password and inspection after a late reply on %s', async (action) => {
  const core = useCoreStore()
  const old = pending<BackupInfo>()
  const current = pending<BackupInfo>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
  const dialog = mountDialog(null)
  try {
    const input = dialog.get<HTMLInputElement>(password)
    await input.setValue('first')
    await dialog.get(unlock).trigger('click')
    expect(call).toHaveBeenCalledWith(MethodBackupInspect, { text: 'one', password: 'first' })
    if (action === 'restart') core.generation++
    if (action === 'reopen') {
      await dialog.setProps({ open: false })
      expect(input.element.value).toBe('')
      await dialog.setProps({ open: true, file: 'two.json', text: 'two' })
    }
    await input.setValue('second')
    await dialog.get(unlock).trigger('click')
    expect(call).toHaveBeenCalledTimes(2)
    if (action === 'edit') old.reject(new Error('old error'))
    else old.resolve(backup)
    await flushPromises()
    expect(dialog.find('[data-testid="restore-error"]').exists()).toBe(false)
    expect(dialog.get<HTMLInputElement>(password).element.value).toBe('second')
    expect(dialog.get(unlock).attributes('disabled')).toBeDefined()
    current.resolve(backup)
    await flushPromises()
    call.mockResolvedValueOnce(backup).mockResolvedValueOnce({ ...core.info!, killSwitchMigrated: true })
    await dialog.get(confirm).trigger('click')
    await flushPromises()
    expect(call).toHaveBeenCalledWith(MethodBackupRestore, { text: action === 'reopen' ? 'two' : 'one', parts: backup.parts, password: 'second' })
    expect(dialog.emitted('restored')).toEqual([[backup]])
    expect(dialog.emitted('update:open')).toEqual([[false]])
    expect(dialog.get<HTMLInputElement>(password).element.value).toBe('')
    expect(core.info?.killSwitchMigrated).toBe(true)
  } finally {
    dialog.unmount()
  }
})

it.each(['restart', 'reopen', 'replace'])('ignores a previous restore while the next one is running after %s', async (action) => {
  const core = useCoreStore()
  const old = pending<BackupInfo>()
  const current = pending<BackupInfo>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
  const dialog = mountDialog(backup)
  try {
    await dialog.get(confirm).trigger('click')
    if (action === 'restart') core.generation++
    else {
      if (action === 'reopen') await dialog.setProps({ open: false })
      await dialog.setProps({ open: true, file: 'two.json', text: 'two' })
    }
    await flushPromises()
    await dialog.get(confirm).trigger('click')
    expect(call).toHaveBeenCalledTimes(2)
    if (action === 'replace') old.reject(new Error('old error'))
    else old.resolve(backup)
    await flushPromises()
    expect(call).not.toHaveBeenCalledWith(MethodAppInfo)
    expect(dialog.emitted('restored')).toBeUndefined()
    expect(dialog.emitted('update:open')).toBeUndefined()
    expect(dialog.find('[data-testid="restore-error"]').exists()).toBe(false)
    expect(dialog.get(confirm).attributes('disabled')).toBeDefined()
    current.reject(new Error('current error'))
    await flushPromises()
    expect(dialog.get('[data-testid="restore-error"]').text()).toContain('Current error')
    expect(dialog.get(confirm).attributes('disabled')).toBeUndefined()
  } finally {
    dialog.unmount()
  }
})

it('keeps the migration notice when closing also discards the restored file', async () => {
  const core = useCoreStore()
  const pendingInfo = pending<AppInfo>()
  vi.spyOn(core.core(), 'call').mockResolvedValueOnce(backup).mockReturnValueOnce(pendingInfo.promise)
  const dialog = mountDialog(backup)
  try {
    await dialog.get(confirm).trigger('click')
    await flushPromises()
    await dialog.setProps({ open: false, file: '', text: '', info: null })
    pendingInfo.resolve({ ...core.info!, killSwitchMigrated: true })
    await flushPromises()
    expect(core.info?.killSwitchMigrated).toBe(true)
  } finally {
    dialog.unmount()
  }
})

it.each(['restart', 'reopen', 'refresh'])('ignores late app info after %s', async (action) => {
  const core = useCoreStore()
  const old = pending<AppInfo>()
  const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce(backup).mockReturnValueOnce(old.promise)
  const dialog = mountDialog(backup)
  try {
    await dialog.get(confirm).trigger('click')
    await flushPromises()
    expect(call).toHaveBeenLastCalledWith(MethodAppInfo)
    expect(dialog.emitted('restored')).toEqual([[backup]])
    if (action === 'restart') core.generation++
    if (action === 'refresh') core.info = { ...core.info! }
    if (action === 'reopen') {
      await dialog.setProps({ open: false })
      await dialog.setProps({ open: true, file: 'two.json', text: 'two' })
    }
    const current = core.info!
    old.resolve({ ...current, killSwitchMigrated: true })
    await flushPromises()
    expect(core.info).toBe(current)
  } finally {
    dialog.unmount()
  }
})
