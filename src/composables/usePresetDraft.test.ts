import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

import { createAppI18n } from '@/i18n'
import { newRule } from '@/lib/rules'
import * as platform from '@/platform'
import { ActionProxy, CondSuffix, MethodPresetsGet, MethodPresetsSave, type PresetCopy } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { pending } from '@/test/pending'

import { type PresetDraft, providePresetDraft } from './usePresetDraft'

let editor: PresetDraft
let unmount: () => void
beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  const wrapper = mount(
    defineComponent({
      setup() {
        editor = providePresetDraft()
        return () => h('div')
      },
    }),
    { global: { plugins: [createAppI18n(['en'])] } },
  )
  unmount = () => wrapper.unmount()
  const base = await core.core().call(MethodPresetsGet, { id: 'all' })
  const preset = await core.core().call(MethodPresetsSave, { ...base, builtin: false, id: '', name: 'Original' })
  await editor.load(preset.id)
})

afterEach(() => {
  unmount()
  vi.restoreAllMocks()
})

it('keeps the most recently opened preset when an earlier load finishes last', async () => {
  const client = useCoreStore().core()
  const old = await client.call(MethodPresetsGet, { id: 'all' })
  let release!: (copy: PresetCopy) => void
  const pending = new Promise<PresetCopy>((resolve) => (release = resolve))
  vi.spyOn(client, 'call').mockReturnValueOnce(pending)
  const first = editor.load('all')
  expect(await editor.load('hardened')).toBe(true)
  release(old)
  expect(await first).toBe(false)
  expect(editor.draft.value?.id).toBe('hardened')
})

it.each(['restart', 'unmount'])('ignores a preset loaded after %s', async (action) => {
  const core = useCoreStore()
  const loading = editor.load('all')
  if (action === 'restart') core.generation++
  else unmount()
  expect(await loading).toBe(false)
  expect(editor.draft.value).toBeNull()
})

it.each(['restart', 'unmount'])('does not reload a saved preset after %s', async (action) => {
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call')
  editor.draft.value!.name = 'Updated'
  const saving = editor.save()
  if (action === 'restart') core.generation++
  else unmount()
  expect(await saving).toBeNull()
  expect(call).toHaveBeenCalledOnce()
  expect(editor.dirty.value).toBe(true)
})

it('drops a rule check failure after replacement', async () => {
  const response = pending<never>()
  const core = useCoreStore()
  vi.spyOn(core.core(), 'call').mockReturnValueOnce(response.promise)
  const checking = editor.checked([])
  core.generation++
  response.reject(new Error('obsolete error'))
  expect(await checking).toBeNull()
  expect(editor.failure.value).toBe('')
})

it('keeps edits made during a save and discards them back to the saved version', async () => {
  editor.draft.value!.name = 'First'
  const saving = editor.save()
  editor.draft.value!.name = 'Second'
  expect((await saving)?.name).toBe('First')
  expect(editor.draft.value?.name).toBe('Second')
  expect(editor.dirty.value).toBe(true)
  editor.discard()
  expect(editor.draft.value?.name).toBe('First')
  expect(editor.dirty.value).toBe(false)
})

it('does not reapply a rule discarded while the core was checking it', async () => {
  const checking = editor.apply([newRule(CondSuffix, 'example.org', ActionProxy)])
  editor.discard()
  expect(await checking).toBe(false)
  expect(editor.draft.value?.rules).toEqual([])
  expect(editor.dirty.value).toBe(false)
})

it('ignores a delayed validation failure after a newer rule passed', async () => {
  let refuse!: (error: Error) => void
  const pending = new Promise<never>((_, reject) => (refuse = reject))
  vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(pending)
  const first = editor.apply([newRule(CondSuffix, 'bad value', ActionProxy)])
  expect(await editor.apply([newRule(CondSuffix, 'https://Example.org/page', ActionProxy)])).toBe(true)
  refuse(new Error('Invalid rule'))
  expect(await first).toBe(false)
  expect(editor.failure.value).toBe('')
  expect(editor.draft.value?.rules).toEqual([newRule(CondSuffix, 'example.org', ActionProxy)])
})
