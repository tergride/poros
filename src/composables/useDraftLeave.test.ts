import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

import { createAppI18n } from '@/i18n'
import { useCoreStore } from '@/stores/core'
import { pending } from '@/test/pending'

import { useDraftLeave } from './useDraftLeave'

function setup() {
  const save = vi.fn<() => Promise<boolean>>().mockResolvedValue(true)
  const dirty = vi.fn(() => true)
  const busy = vi.fn(() => false)
  const discard = vi.fn()
  let leave!: ReturnType<typeof useDraftLeave>
  const wrapper = mount(defineComponent({
    setup() {
      leave = useDraftLeave({ save, discard, dirty, busy })
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  return { ...leave, save, discard, dirty, busy, unmount: () => wrapper.unmount() }
}

beforeEach(() => {
  setActivePinia(createPinia())
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.restoreAllMocks()
})

it('only answers the most recent navigation and handles dismissal', async () => {
  const draft = setup()
  const first = draft.ask()
  const second = draft.ask()
  expect(await first).toBe(false)
  expect(draft.asking.value).toBe(true)
  await draft.answer('stay')
  expect(await second).toBe(false)
  expect(draft.discard).not.toHaveBeenCalled()
  const third = draft.ask()
  await draft.answer('leave')
  expect(await third).toBe(true)
  expect(draft.discard).toHaveBeenCalledOnce()
  expect(draft.save).not.toHaveBeenCalled()
  draft.unmount()
})

it.each(['refused', 'changed', 'saved'])('requires a clean saved draft to continue (%s)', async (mode) => {
  const draft = setup()
  const response = pending<boolean>()
  draft.save.mockReturnValueOnce(response.promise)
  const move = draft.ask()
  const saving = draft.answer('save')
  expect(draft.asking.value).toBe(false)
  expect(draft.ask()).toBe(false)
  await draft.answer('leave')
  draft.dirty.mockReturnValue(mode === 'changed')
  response.resolve(mode !== 'refused')
  await saving
  expect(await move).toBe(mode === 'saved')
  expect(draft.discard).not.toHaveBeenCalled()
  draft.unmount()
})

it.each(['restart', 'unmount'])('cancels the question and a pending save on %s', async (action) => {
  const draft = setup()
  const old = pending<boolean>()
  draft.save.mockReturnValueOnce(old.promise)
  const move = draft.ask()
  const saving = draft.answer('save')
  if (action === 'restart') useCoreStore().generation++
  else draft.unmount()
  expect(await move).toBe(false)
  const newer = action === 'restart' ? draft.ask() : false
  old.resolve(true)
  await saving
  if (action === 'restart') {
    expect(draft.asking.value).toBe(true)
    await draft.answer('stay')
    expect(await newer).toBe(false)
    draft.unmount()
  }
})

it('blocks leaving during an explicit save and skips a clean draft', () => {
  const draft = setup()
  draft.busy.mockReturnValueOnce(true)
  expect(draft.ask()).toBe(false)
  draft.dirty.mockReturnValue(false)
  expect(draft.ask()).toBe(true)
  expect(draft.asking.value).toBe(false)
  draft.unmount()
})
