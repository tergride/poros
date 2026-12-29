import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodSubscriptionsAdd, type ServerLinks } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import { useProfileQr } from './useProfileQr'
import { useProfileRows } from './useProfileRows'

let table: ReturnType<typeof useProfileRows>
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
      dialog = useProfileQr(table.one)
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  unmount = () => wrapper.unmount()
})

afterEach(() => {
  unmount()
  start.mockClear()
  vi.restoreAllMocks()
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
