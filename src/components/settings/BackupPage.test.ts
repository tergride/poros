import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import { appControls } from '@/platform'
import { type BackupInfo, BackupSettings, MethodBackupCreate, MethodBackupInspect } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import BackupPage from './BackupPage.vue'
import BackupPassword from './BackupPassword.vue'
import RestoreDialog from './RestoreDialog.vue'

const info: BackupInfo = { created: 1, version: '1', parts: [BackupSettings], groups: 0, servers: 0, presets: 0, endpoints: 0, codes: 0 }

async function setup(sensitive = false) {
  setActivePinia(createPinia())
  const core = useCoreStore()
  await core.start()
  const call = vi.spyOn(core.core(), 'call')
  if (sensitive) call.mockResolvedValueOnce([BackupSettings])
  const page = shallowMount(BackupPage, {
    global: { plugins: [createAppI18n(['en'])], renderStubDefaultSlot: true },
  })
  await flushPromises()
  const input = page.get('[data-testid="backup-file"]')
  async function choose(name: string, text = Promise.resolve(name)) {
    Object.defineProperty(input.element, 'files', { configurable: true, value: [{ name: `${name}.json`, text: () => text }] })
    await input.trigger('change')
    await flushPromises()
  }
  let release!: () => void
  const wait = new Promise<void>((resolve) => (release = resolve))
  return { page, choose, call, core, wait, release }
}

afterEach(() => vi.restoreAllMocks())

it.each(['restart', 'unmount', 'saving', 'failure'])('keeps an old backup export out of the next view after %s', async (step) => {
  const { page, call, core, wait, release } = await setup()
  const file = { name: 'test.json', text: 'test' }
  const save = vi.spyOn(appControls, 'saveFile').mockResolvedValue(file.name)
  if (step === 'saving') save.mockReturnValueOnce(wait.then(() => file.name))
  call.mockImplementationOnce(async () => {
    if (step !== 'saving') await wait
    if (step === 'failure') throw new Error('previous export')
    return file
  })
  try {
    await page.get('[data-testid="backup-create"]').trigger('click')
    await flushPromises()
    expect(call).toHaveBeenCalledWith(MethodBackupCreate, expect.anything())
    if (step === 'unmount') page.unmount()
    else core.generation++
    release()
    await flushPromises()
    expect(save).toHaveBeenCalledTimes(step === 'saving' ? 1 : 0)
    expect(useUiStore().notice).toBeNull()
  } finally {
    if (step !== 'unmount') page.unmount()
  }
})

it('drops an unprotected export if the user selects password protection while waiting', async () => {
  const { page, call, wait, release } = await setup(true)
  const save = vi.spyOn(appControls, 'saveFile').mockResolvedValue('test.json')
  call.mockReturnValueOnce(wait.then(() => ({ name: 'test.json', text: 'test' })))
  try {
    await page.get('[data-testid="backup-create"]').trigger('click')
    const request = call.mock.calls.find(([method]) => method === MethodBackupCreate)
    expect(request?.[1]).toHaveProperty('parts')
    expect(request?.[1]).not.toHaveProperty('password')
    page.getComponent(BackupPassword).vm.$emit('update:on', true)
    release()
    await flushPromises()
    expect(save).not.toHaveBeenCalled()
  } finally {
    page.unmount()
  }
})

it('opens one save dialog for repeated requests while a backup is being created', async () => {
  const { page, call, wait, release } = await setup()
  const save = vi.spyOn(appControls, 'saveFile').mockResolvedValue('test.json')
  call.mockReturnValue(wait.then(() => ({ name: 'test.json', text: 'test' })))
  try {
    const button = page.get('[data-testid="backup-create"]')
    await button.trigger('click')
    await button.trigger('click')
    release()
    await flushPromises()
    expect(save).toHaveBeenCalledOnce()
  } finally {
    page.unmount()
  }
})

it.each(['read', 'inspection', 'failure'])('keeps the second backup open after a late first %s', async (step) => {
  const { page, choose, call, wait, release } = await setup()
  try {
    if (step === 'read') await choose('one', wait.then(() => 'one'))
    else {
      call.mockReturnValueOnce(wait.then(() => {
        if (step === 'failure') throw new Error('first inspection failed')
        return { ...info, version: 'old' }
      }))
      await choose('one')
      expect(call).toHaveBeenCalledWith(MethodBackupInspect, { text: 'one' })
    }
    call.mockResolvedValueOnce(info)
    await choose('two')
    const second = { open: true, file: 'two.json', text: 'two', info }
    expect(page.getComponent(RestoreDialog).props()).toMatchObject(second)
    release()
    await flushPromises()
    expect(page.getComponent(RestoreDialog).props()).toMatchObject(second)
    expect(useUiStore().notice).toBeNull()
    if (step === 'read') expect(call).not.toHaveBeenCalledWith(MethodBackupInspect, { text: 'one' })
  } finally {
    page.unmount()
  }
})

it('discards the inspection of a backup after the core restarts', async () => {
  const { page, choose, call, core, wait, release } = await setup()
  try {
    call.mockReturnValueOnce(wait.then(() => info))
    await choose('one')
    expect(call).toHaveBeenCalledWith(MethodBackupInspect, { text: 'one' })
    core.generation++
    release()
    await flushPromises()
    expect(page.getComponent(RestoreDialog).props('open')).toBe(false)
    expect(useUiStore().notice).toBeNull()
  } finally {
    page.unmount()
  }
})
