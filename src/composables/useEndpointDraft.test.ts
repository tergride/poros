import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

import { createAppI18n } from '@/i18n'
import { newRule } from '@/lib/rules'
import * as platform from '@/platform'
import { ActionEndpoint, CondSuffix, MethodEndpointsGet, MethodEndpointsSave, type Endpoint, type EndpointEntry } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { pending } from '@/test/pending'

import { type EndpointDraft, provideEndpointDraft } from './useEndpointDraft'
import { useProfileForms } from './useProfileForms'

function draft(name: string, id = ''): EndpointEntry {
  return {
    id, on: false, need: [],
    profile: { type: 'openvpn', server: 'lab.invalid', server_port: 443, name },
    rules: [newRule(CondSuffix, name.toLowerCase() + '.invalid', ActionEndpoint)],
  }
}

const saved: Endpoint = { id: 'one', name: 'First', type: 'openvpn', on: false, rules: 1, need: [] }

let editor: EndpointDraft
let unmount: () => void

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
  await useProfileForms().load()
  const wrapper = mount(defineComponent({
    setup() {
      editor = provideEndpointDraft()
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  unmount = () => wrapper.unmount()
})

afterEach(() => {
  unmount()
  useCoreStore().$dispose()
  vi.restoreAllMocks()
})

it.each(['reply', 'failure', 'new'])('keeps the active endpoint after a late load (%s)', async (mode) => {
  const reply = pending<EndpointEntry>()
  const newer = draft('Second', mode === 'new' ? '' : 'two')
  vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(reply.promise).mockResolvedValueOnce(newer)
  const reading = editor.load('one')
  if (mode === 'new') editor.start(newer)
  else await editor.load(newer.id)
  if (mode === 'failure') reply.reject(new Error('old endpoint'))
  else reply.resolve(draft('First', 'one'))
  expect(await reading).toBe(false)
  expect(editor.entry.value?.profile.name).toBe('Second')
  expect(editor.rules.draft.value?.rules).toEqual(newer.rules)
  expect(editor.failure.value).toBe('')
})

it.each(['new', 'restart', 'discard'])('does not send an endpoint after %s while preparing the form', async (action) => {
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call')
  editor.start(draft('First'))
  const saving = editor.save()
  if (action === 'new') editor.start(draft('Second'))
  if (action === 'restart') core.generation++
  if (action === 'discard') editor.discard()
  expect(await saving).toBeNull()
  expect(call).not.toHaveBeenCalled()
  expect(editor.failure.value).toBe('')
})

it('does not look up a saved endpoint in a replacement process', async () => {
  const core = useCoreStore()
  const result = pending<Endpoint>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(result.promise)
  editor.start(draft('First'))
  const saving = editor.save()
  await Promise.resolve()
  expect(call).toHaveBeenCalledWith(MethodEndpointsSave, expect.anything())
  core.generation++
  result.resolve(saved)
  expect(await saving).toBeNull()
  expect(call).toHaveBeenCalledOnce()
  expect(editor.entry.value?.id).toBe('')
})

it('keeps edits after creating an endpoint without creating another record on retry', async () => {
  const client = useCoreStore().core()
  const call = vi.spyOn(client, 'call')
  editor.start(draft('First'))
  const saving = editor.save()
  await Promise.resolve()
  editor.entry.value!.profile.name = 'Second'
  editor.rules.draft.value!.rules = []
  const first = await saving
  expect(first?.name).toBe('First')
  expect(editor.entry.value?.id).toBe(first?.id)
  expect(editor.entry.value?.profile.name).toBe('Second')
  expect(editor.rules.draft.value?.rules).toEqual([])
  expect(editor.dirty.value).toBe(true)
  expect((await editor.save())?.id).toBe(first?.id)
  expect(call).toHaveBeenLastCalledWith(MethodEndpointsGet, { id: first!.id })
  expect(useCoreStore().endpoints).toHaveLength(1)
  expect(editor.dirty.value).toBe(false)
})

it('keeps form and rule edits from the same point in time and discards back to that pair', async () => {
  const first = draft('First')
  const newer = draft('Second')
  editor.start(first)
  const saving = editor.save()
  editor.entry.value!.profile.name = newer.profile.name
  editor.rules.draft.value!.rules = newer.rules
  expect((await saving)?.name).toBe('First')
  expect(editor.entry.value?.profile.name).toBe('Second')
  expect(editor.rules.draft.value?.rules).toEqual(newer.rules)
  editor.discard()
  expect(editor.entry.value?.profile.name).toBe('First')
  expect(editor.rules.draft.value?.rules).toEqual(first.rules)
  expect(editor.dirty.value).toBe(false)
})

it('ignores a second submit and a readback for an endpoint no longer open', async () => {
  const stored = pending<EndpointEntry>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce(saved).mockReturnValueOnce(stored.promise)
  editor.start(draft('First'))
  const saving = editor.save()
  expect(await editor.save()).toBeNull()
  await Promise.resolve()
  expect(call).toHaveBeenLastCalledWith(MethodEndpointsGet, { id: saved.id })
  editor.start(draft('Second'))
  stored.resolve(draft('First', saved.id))
  expect(await saving).toBeNull()
  expect(editor.entry.value?.profile.name).toBe('Second')
  expect(editor.dirty.value).toBe(true)
})

it('retains the assigned id and the editable form after a failed readback', async () => {
  const call = vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce(saved)
    .mockRejectedValueOnce(new Error('reload failed')).mockResolvedValueOnce(saved)
    .mockResolvedValueOnce(draft('First', saved.id))
  editor.start(draft('First'))
  expect(await editor.save()).toBeNull()
  expect(editor.entry.value?.id).toBe(saved.id)
  expect(editor.dirty.value).toBe(true)
  expect(editor.failure.value).not.toBe('')
  expect(await editor.save()).toEqual(saved)
  expect(call).toHaveBeenNthCalledWith(3, MethodEndpointsSave, expect.objectContaining({ id: saved.id }))
  expect(editor.dirty.value).toBe(false)
})

it('does not reopen the previous rule editor when a different endpoint is selected', async () => {
  editor.start(draft('First'))
  editor.ruleOpen.value = 0
  editor.listsOpen.value = true
  editor.start(draft('Second'))
  expect(editor.ruleOpen.value).toBeNull()
  expect(editor.listsOpen.value).toBe(false)
})
