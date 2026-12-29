import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodPresetsFile, MethodPresetsImport } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import SharePresetDialog from './SharePresetDialog.vue'

afterEach(() => vi.restoreAllMocks())

it.each(['restart', 'close', 'error'])('keeps an obsolete preset file out of the save dialog after %s', async (step) => {
  setActivePinia(createPinia())
  const client = createStubCore()
  vi.spyOn(platform, 'useCore').mockResolvedValue(client)
  const core = useCoreStore()
  await core.start()
  const link = 'poros://route/' + btoa('{"kind":"poros-preset","v":1,"name":"Share"}').replace(/=+$/, '')
  const preset = await client.call(MethodPresetsImport, { link })
  const save = vi.spyOn(platform.appControls, 'saveFile').mockResolvedValue('test.json')
  const dialog = mount(SharePresetDialog, {
    props: { open: true, preset },
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } },
    },
  })
  try {
    await flushPromises()
    let release!: () => void
    const wait = new Promise<void>((resolve) => (release = resolve))
    const call = vi.spyOn(client, 'call').mockReturnValueOnce(wait.then(() => {
      if (step === 'error') throw new Error('previous dialog')
      return { name: 'test.json', text: 'test' }
    }))
    await dialog.get('[data-testid="share-export"]').trigger('click')
    expect(call).toHaveBeenCalledWith(MethodPresetsFile, { id: preset.id })
    if (step === 'restart') core.generation++
    else await dialog.setProps({ open: false })
    release()
    await flushPromises()
    expect(save).not.toHaveBeenCalled()
    expect(useUiStore().notice).toBeNull()
  } finally {
    dialog.unmount()
  }
})
