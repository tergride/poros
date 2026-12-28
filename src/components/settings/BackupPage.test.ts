import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import { type BackupInfo, BackupSettings, MethodBackupInspect } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import BackupPage from './BackupPage.vue'
import RestoreDialog from './RestoreDialog.vue'

const info: BackupInfo = { created: 1, version: '1', parts: [BackupSettings], groups: 0, servers: 0, presets: 0, endpoints: 0, codes: 0 }

async function setup() {
  setActivePinia(createPinia())
  const core = useCoreStore()
  await core.start()
  const page = shallowMount(BackupPage, { global: { plugins: [createAppI18n(['en'])] } })
  const input = page.get('[data-testid="backup-file"]')
  async function choose(name: string, text = Promise.resolve(name)) {
    Object.defineProperty(input.element, 'files', { configurable: true, value: [{ name: `${name}.json`, text: () => text }] })
    await input.trigger('change')
    await flushPromises()
  }
  let release!: () => void
  const wait = new Promise<void>((resolve) => (release = resolve))
  const call = vi.spyOn(core.core(), 'call')
  return { page, choose, call, core, wait, release }
}

afterEach(() => vi.restoreAllMocks())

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
