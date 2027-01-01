import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import {
  MethodConnectionStart, MethodConnectionStop, MethodServersClearResults, MethodServersGet,
  MethodServersSave, MethodServersTest, MethodSettingsSet, MethodSubscriptionsAdd, type ServerLinks,
} from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import { useProfileQr } from './useProfileQr'
import { useProfileRows } from './useProfileRows'
import { useServerLatency } from './useServerLatency'

let table: ReturnType<typeof useProfileRows>
let delays: ReturnType<typeof useServerLatency>
let dialog: ReturnType<typeof useProfileQr>
let unmount: () => void
const start = vi.fn()

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  for (const name of ['First', 'Second']) {
    await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/' + name, name })
  }
  await core.load()
  const wrapper = mount(defineComponent({
    setup() {
      table = useProfileRows(ref(null), start)
      delays = useServerLatency()
      dialog = useProfileQr(table.one)
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  unmount = () => wrapper.unmount()
})

afterEach(() => {
  vi.useRealTimers()
  unmount()
  start.mockClear()
  vi.restoreAllMocks()
})

it('shows the running route delay without measuring the edited profile', async () => {
  vi.useFakeTimers()
  const store = useCoreStore()
  const client = store.core()
  const id = store.servers[0]!.id
  const query = { groupId: '', ids: [id] }
  await client.call(MethodSettingsSet, { server: id })
  await client.call(MethodConnectionStart)
  await vi.advanceTimersByTimeAsync(500)
  const { profile } = await client.call(MethodServersGet, { id })
  await client.call(MethodServersSave, { id, groupId: '', profile: { ...profile, server: 'edited.invalid' } })
  await client.call(MethodServersTest, query)
  await vi.advanceTimersByTimeAsync(100)
  const row = store.byId.get(id)!
  expect(row.latency).toBe(0)
  expect(delays.latencyOf(row)).toBe(42)
  expect(delays.latencyHint(row)).toContain('current connection')
  expect(delays.latencyOf(store.servers[1]!)).toBe(0)
  await client.call(MethodServersClearResults, query)
  expect(delays.latencyOf(row)).toBe(0)
  await client.call(MethodServersTest, query)
  await vi.advanceTimersByTimeAsync(100)
  await client.call(MethodConnectionStop)
  await vi.advanceTimersByTimeAsync(500)
  expect(delays.latencyOf(row)).toBe(0)
})

it('selects the result in its own group and clears the table search before Enter', async () => {
  const ui = useUiStore()
  const server = useCoreStore().servers.at(-1)!
  table.query.value = 'no rows match'
  ui.focusServer = server.id
  await nextTick()
  expect(ui.focusServer).toBe('')
  expect(table.groupId.value).toBe(server.groupId)
  expect(table.query.value).toBe('')
  table.onKey(new KeyboardEvent('keydown', { key: 'Enter' }))
  expect(start).toHaveBeenCalledWith(server.id)
})

it('keeps a more recent selection made before the requested row scrolls into view', async () => {
  const [first, second] = table.rows.value
  useUiStore().focusServer = first!.id
  await nextTick()
  table.selection.click(second!.id)
  await nextTick()
  expect(table.one.value?.id).toBe(second!.id)
})

it('forgets a pending selection if the user switches away and back before a render', async () => {
  const initial = table.groupId.value
  table.selection.click(table.rows.value[0]!.id)
  table.groupId.value = useCoreStore().groups[1]!.id
  table.groupId.value = initial
  await nextTick()
  expect(table.selection.selected.value).toEqual([])
})

it('discards a delayed link after moving to another row and back', async () => {
  const [first, second] = table.rows.value
  table.selection.click(first!.id)
  const reply = pending<ServerLinks>()
  vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(reply.promise)
  const request = dialog.showQr()
  table.selection.click(second!.id)
  table.selection.click(first!.id)
  reply.resolve({ links: ['old'] })
  await request
  expect(dialog.qr.value).toBeNull()
})

it('drops an older failure when the new request already opened the dialog', async () => {
  const server = table.rows.value[0]!
  table.selection.click(server.id)
  const reply = pending<ServerLinks>()
  vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(reply.promise).mockResolvedValueOnce({ links: ['latest'] })
  const request = dialog.showQr()
  await dialog.showQr()
  reply.reject(new Error('old request failed'))
  await request
  expect(dialog.qr.value?.link).toBe('latest')
  expect(useUiStore().notice).toBeNull()
})

it('keeps the open link for a measurement but clears it when its row is replaced', async () => {
  const server = table.rows.value[0]!
  table.selection.click(server.id)
  vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce({ links: ['selected'] })
  await dialog.showQr()
  server.latency++
  expect(dialog.qr.value?.link).toBe('selected')
  const core = useCoreStore()
  core.servers = core.servers.map((s) => s.id === server.id ? { ...s, name: 'Updated' } : s)
  expect(dialog.qr.value).toBeNull()
})

it('closes the link when the core changes', async () => {
  const server = table.rows.value[0]!
  table.selection.click(server.id)
  vi.spyOn(useCoreStore().core(), 'call').mockResolvedValueOnce({ links: ['selected'] })
  await dialog.showQr()
  expect(dialog.qrOpen.value).toBe(true)
  useCoreStore().generation++
  expect(dialog.qr.value).toBeNull()
})
