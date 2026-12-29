import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { type Group, MethodGroupsAdd, MethodQRScan } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import { useProfileImport } from './useProfileImport'

const selected = ref<Group | null>(null)
const addText = vi.fn(async (_text: string, _target: Group | null) => {})
const link = 'trojan://demo@server.invalid:443#First'
let other: Group
let importer: ReturnType<typeof useProfileImport>
let unmount: () => void
let input: HTMLInputElement

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  selected.value = await core.core().call(MethodGroupsAdd, { name: 'Selected' })
  other = await core.core().call(MethodGroupsAdd, { name: 'Other' })
  input = document.createElement('input')
  input.type = 'file'
  const wrapper = mount(defineComponent({
    setup() {
      importer = useProfileImport(selected, addText)
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  unmount = () => wrapper.unmount()
})

afterEach(() => {
  unmount()
  addText.mockClear()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function selectedFiles(...files: { text: () => Promise<string> }[]) {
  Object.defineProperty(input, 'files', { value: files, configurable: true })
  const event = new Event('change')
  Object.defineProperty(event, 'target', { value: input })
  return importer.fromFiles(event)
}

it('does not retarget a pending paste after leaving and returning to the group', async () => {
  const read = pending<string>()
  vi.stubGlobal('navigator', { clipboard: { readText: () => read.promise } })
  const pasting = importer.fromClipboard()
  const previous = selected.value
  selected.value = other
  selected.value = previous
  read.resolve(link)
  await pasting
  expect(addText).not.toHaveBeenCalled()
  expect(useUiStore().notice).toBeNull()
})

it('allows a group refresh during a paste without redirecting it', async () => {
  vi.stubGlobal('navigator', { clipboard: { readText: async () => link } })
  const pasting = importer.fromClipboard()
  selected.value = { ...selected.value!, name: 'Renamed' }
  await pasting
  expect(addText).toHaveBeenCalledExactlyOnceWith(link, selected.value)
})

it.each(['restart', 'group change'])('rejects a file picked before a %s without reading it', async (action) => {
  importer.pickFiles(input)
  if (action === 'restart') useCoreStore().generation++
  else selected.value = other
  const text = vi.fn(async () => link)
  await selectedFiles({ text })
  expect(text).not.toHaveBeenCalled()
  expect(addText).not.toHaveBeenCalled()
})

it('does not continue the file list when the destination changes during a read', async () => {
  const first = pending<string>()
  const next = vi.fn(async () => link)
  importer.pickFiles(input)
  const reading = selectedFiles({ text: () => first.promise }, { text: next })
  selected.value = other
  first.resolve(link)
  await reading
  expect(addText).not.toHaveBeenCalled()
  expect(next).not.toHaveBeenCalled()
})

it('drops repeated scan shortcuts and ignores the result for a different group', async () => {
  vi.useFakeTimers()
  vi.spyOn(platform.appControls, 'excludeFromCapture').mockResolvedValue()
  const result = pending<{ texts: string[] }>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(result.promise)
  const first = importer.fromScreen()
  const repeat = importer.fromScreen()
  await vi.advanceTimersByTimeAsync(200)
  selected.value = other
  result.resolve({ texts: ['https://provider.invalid/sub'] })
  await vi.advanceTimersByTimeAsync(300)
  await Promise.all([first, repeat])
  expect(call.mock.calls.filter(([method]) => method === MethodQRScan)).toHaveLength(1)
  expect(importer.scanning.value).toBe(false)
  expect(useUiStore().addPrefill).toBeNull()
  expect(addText).not.toHaveBeenCalled()
})

it('discards the manual import text when its dialog closes', async () => {
  importer.importOpen.value = true
  importer.importText.value = link
  await nextTick()
  importer.importOpen.value = false
  await nextTick()
  expect(importer.importText.value).toBe('')
  expect(addText).not.toHaveBeenCalled()
})
