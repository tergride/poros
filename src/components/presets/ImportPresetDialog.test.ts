import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import LinkPresetDialog from '@/components/main/LinkPresetDialog.vue'
import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodPresetsImport, MethodPresetsRead, MethodPresetsReplace, type Preset, type PresetPreview } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import ImportPresetDialog from './ImportPresetDialog.vue'
import SameNamePresetDialog from './SameNamePresetDialog.vue'

const link = 'poros://route/' + btoa('{"kind":"poros-preset","v":1,"name":"Incoming"}').replace(/=+$/, '')
const global = () => ({
  plugins: [createAppI18n(['en'])],
  stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } },
})

function pending<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => (resolve = done))
  return { promise, resolve }
}

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
})

afterEach(() => vi.restoreAllMocks())

it.each(['restart', 'reopen', 'unmount'])('does not import a late preview after %s', async (action) => {
  const core = useCoreStore()
  const preview = await core.core().call(MethodPresetsRead, { link })
  const delayed = pending<PresetPreview>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(delayed.promise)
  const dialog = mount(ImportPresetDialog, { props: { open: true }, global: global() })
  try {
    await dialog.get('[data-testid="import-link"]').setValue(link)
    await dialog.get('[data-testid="import-add"]').trigger('click')
    expect(call).toHaveBeenCalledWith(MethodPresetsRead, { link })
    if (action === 'restart') core.generation++
    if (action === 'unmount') dialog.unmount()
    if (action === 'reopen') {
      await dialog.setProps({ open: false })
      await dialog.setProps({ open: true })
    }
    delayed.resolve(preview)
    await flushPromises()
    expect(call).toHaveBeenCalledTimes(1)
    expect(dialog.emitted('added')).toBeUndefined()
  } finally {
    if (action !== 'unmount') dialog.unmount()
  }
})

it.each(['application/json', 'image/png'])('does not send %s data to a new process after a delayed file read', async (type) => {
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call')
  const dialog = mount(ImportPresetDialog, { props: { open: true }, global: global() })
  try {
    const file = new File(['test'], 'input', { type })
    const gate = pending<void>()
    vi.spyOn(file, 'text').mockImplementation(() => gate.promise.then(() => link))
    vi.spyOn(file, 'arrayBuffer').mockImplementation(() => gate.promise.then(() => new ArrayBuffer(4)))
    const input = dialog.get('[data-testid="import-file"]')
    Object.defineProperty(input.element, 'files', { value: [file] })
    await input.trigger('change')
    core.generation++
    gate.resolve()
    await flushPromises()
    expect(call).not.toHaveBeenCalled()
  } finally {
    dialog.unmount()
  }
})

it('does not close a newer link when the previous import completes', async () => {
  const core = useCoreStore()
  const ui = useUiStore()
  const preview = await core.core().call(MethodPresetsRead, { link })
  const saved = await core.core().call(MethodPresetsImport, { link })
  ui.linkPreset = { ...preview, link }
  const delayed = pending<Preset>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(delayed.promise)
  const dialog = mount(LinkPresetDialog, { global: global() })
  try {
    await dialog.get('[data-testid="link-preset-add"]').trigger('click')
    expect(call).toHaveBeenCalledWith(MethodPresetsImport, { link })
    ui.linkPreset = null
    await flushPromises()
    ui.linkPreset = { ...preview, link }
    delayed.resolve(saved)
    await flushPromises()
    expect(ui.linkPreset?.link).toBe(link)
  } finally {
    dialog.unmount()
  }
})

it('does not publish an old replacement after leaving the dialog', async () => {
  const core = useCoreStore()
  const preset = await core.core().call(MethodPresetsImport, { link })
  const incoming = { ...await core.core().call(MethodPresetsRead, { link }), link }
  const delayed = pending<Preset>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(delayed.promise)
  const dialog = mount(SameNamePresetDialog, { props: { incoming }, global: global() })
  await dialog.get('[data-testid="same-preset-replace"]').trigger('click')
  expect(call).toHaveBeenCalledWith(MethodPresetsReplace, { id: preset.id, link })
  dialog.unmount()
  delayed.resolve(preset)
  await flushPromises()
  expect(useUiStore().replacedPreset).toBeNull()
})

it('does not request a new preview when a locked profile clears its presets', async () => {
  const core = useCoreStore()
  await core.core().call(MethodPresetsImport, { link })
  const incoming = { ...await core.core().call(MethodPresetsRead, { link }), link }
  const call = vi.spyOn(core.core(), 'call')
  const dialog = mount(SameNamePresetDialog, { props: { incoming }, global: global() })
  try {
    core.profileBlocked = true
    core.presets = []
    expect(call).not.toHaveBeenCalled()
  } finally {
    dialog.unmount()
  }
})
