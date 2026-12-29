import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import {
  MethodGroupsList, MethodServersCheck, MethodServersGet, MethodServersList, MethodServersSave,
  type Server, type ServerCheck,
} from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { checkProfile, readShareLink } from '@/platform/stubProfiles'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import { useProfileDraft } from './useProfileDraft'

const profile = () => readShareLink('trojan://demo@server.invalid:443#First')!
const newEdit = () => ({ id: '', profile: profile(), target: { groupId: '', newGroup: 'Local' } })

let editor: ReturnType<typeof useProfileDraft>
let unmount: () => void

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
  useUiStore().profileEdit = newEdit()
  const wrapper = mount(defineComponent({
    setup() {
      editor = useProfileDraft()
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  unmount = () => wrapper.unmount()
  await flushPromises()
})

afterEach(() => {
  unmount()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('keeps edits made during the first save and updates the same server on retry', async () => {
  const ui = useUiStore()
  const client = useCoreStore().core()
  const saving = editor.save()
  editor.draft.value!.name = 'Second'
  await saving
  const [first] = await client.call(MethodServersList, { groupId: '' })
  expect(first?.name).toBe('First')
  expect(ui.profileEdit?.id).toBe(first!.id)
  expect(ui.profileEdit?.target).toEqual({ groupId: first!.groupId, newGroup: '' })
  expect(editor.changed()).toBe(true)
  expect(editor.draft.value?.name).toBe('Second')
  await editor.save()
  expect(ui.profileEdit).toBeNull()
  expect(await client.call(MethodGroupsList)).toHaveLength(1)
  expect(await client.call(MethodServersList, { groupId: '' })).toMatchObject([{ id: first!.id, name: 'Second' }])
})

it('keeps incomplete JSON entered after submitting and forgets it on close', async () => {
  editor.tab.value = 'json'
  await nextTick()
  const saving = editor.save()
  editor.onJson('{"name":')
  await saving
  expect(useUiStore().profileEdit?.id).toBeTruthy()
  expect(editor.canSave.value).toBe(false)
  expect(editor.changed()).toBe(true)
  expect(editor.jsonText.value).toBe('{"name":')
  useUiStore().profileEdit = null
  await nextTick()
  expect(editor.jsonText.value).toBe('')
  expect(editor.draft.value).toBeNull()
  expect(editor.check.value).toBeNull()
})

it('ignores a stale save while a new profile is being saved', async () => {
  const client = useCoreStore().core()
  const previous = pending<Server>()
  const latest = pending<Server>()
  const call = vi.spyOn(client, 'call').mockReturnValueOnce(previous.promise)
  const first = editor.save()
  useUiStore().profileEdit = newEdit()
  await flushPromises()
  call.mockReturnValueOnce(latest.promise)
  const second = editor.save()
  previous.reject(new Error('older write'))
  await first
  expect(editor.saving.value).toBe(true)
  expect(editor.failure.value).toBe('')
  expect(call.mock.calls.filter(([method]) => method === MethodServersSave)).toHaveLength(2)
  latest.reject(new Error('current write'))
  await second
  expect(editor.saving.value).toBe(false)
  expect(editor.failure.value).toBeTruthy()
})

it('ignores a late profile returned after closing and reopening the same server', async () => {
  const client = useCoreStore().core()
  const saved = await client.call(MethodServersSave, { id: '', groupId: '', newGroup: 'Local', profile: profile() })
  const info = await client.call(MethodServersGet, { id: saved.id })
  const old = pending<typeof info>()
  vi.spyOn(client, 'call').mockReturnValueOnce(old.promise)
  const ui = useUiStore()
  const edit = { id: saved.id, target: { groupId: '', newGroup: '' }, profile: null }
  ui.profileEdit = edit
  await nextTick()
  ui.profileEdit = null
  await nextTick()
  ui.profileEdit = edit
  await flushPromises()
  old.resolve({ ...info, profile: { ...info.profile, name: 'Old' } })
  await flushPromises()
  expect(editor.draft.value?.name).toBe('First')
})

it('checks the current draft again after a restart without showing the previous link', async () => {
  vi.useFakeTimers()
  const core = useCoreStore()
  const result = pending<ServerCheck>()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(result.promise)
  editor.draft.value!.name = 'New'
  await nextTick()
  await vi.advanceTimersByTimeAsync(310)
  expect(call).toHaveBeenCalledWith(MethodServersCheck, expect.anything())
  core.generation++
  result.resolve(checkProfile(profile()))
  await nextTick()
  expect(editor.check.value).toBeNull()
  await vi.advanceTimersByTimeAsync(310)
  expect(editor.check.value?.link).toContain('#New')
  expect(editor.draft.value?.name).toBe('New')
})
