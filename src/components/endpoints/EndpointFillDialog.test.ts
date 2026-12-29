import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'

import { type EndpointDraft, provideEndpointDraft } from '@/composables/useEndpointDraft'
import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import type { Endpoint, EndpointEntry } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { pending } from '@/test/pending'

import EndpointFillDialog from './EndpointFillDialog.vue'

function entry(id: string): EndpointEntry {
  return { id, on: false, profile: { type: 'openvpn', server: id + '.invalid', server_port: 1194 }, need: [], rules: [] }
}

async function setup() {
  let editor!: EndpointDraft
  const open = ref(false)
  const result = pending<Endpoint>()
  const wrapper = mount(defineComponent({
    setup() {
      editor = provideEndpointDraft()
      editor.start(entry('first'))
      vi.spyOn(editor, 'save').mockReturnValueOnce(result.promise)
      return () => h(EndpointFillDialog, { open: open.value, 'onUpdate:open': (value: boolean) => { open.value = value } })
    },
  }), {
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } },
    },
  })
  open.value = true
  await nextTick()
  return { wrapper, editor, open, result }
}

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  await useCoreStore().start()
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.restoreAllMocks()
})

it('never restores the first profile over a different endpoint', async () => {
  const { wrapper, editor, open } = await setup()
  editor.start(entry('second'))
  await nextTick()
  if (open.value) await wrapper.get('[data-testid="endpoint-fill-later"]').trigger('click')
  expect(editor.entry.value?.profile.server).toBe('second.invalid')
  expect(open.value).toBe(false)
  wrapper.unmount()
})

it('reverts only the original form and ignores a save finishing after reopening', async () => {
  const { wrapper, editor, open, result } = await setup()
  editor.entry.value!.profile.server = 'modified.invalid'
  await wrapper.get('[data-testid="endpoint-fill-done"]').trigger('click')
  await wrapper.get('[data-testid="endpoint-fill-later"]').trigger('click')
  expect(editor.entry.value?.profile.server).toBe('first.invalid')
  open.value = true
  await nextTick()
  result.resolve({ id: 'first', type: 'openvpn', name: 'Lab', on: false, rules: 0, need: [] })
  await flushPromises()
  expect(open.value).toBe(true)
  expect(wrapper.get('[data-testid="endpoint-fill-done"]').attributes('disabled')).toBeUndefined()
  wrapper.unmount()
})
