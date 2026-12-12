import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { Input } from '@/components/ui'
import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { type Group, MethodGroupsList, MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import GroupEditor from './GroupEditor.vue'

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
  await core.load()
})
afterEach(() => vi.restoreAllMocks())

function editor(group: Group) {
  const content = { template: '<div><slot /></div>' }
  return mount(GroupEditor, {
    props: { group },
    global: {
      plugins: [createAppI18n(['en'])],
      stubs: {
        Dialog: { template: '<div><slot /><slot name="footer" :close="() => {}" /></div>' },
        Tabs: content, TabsContent: content, Select: true, Checkbox: true,
      },
    },
  })
}

it('shows the saved custom subscription interval', async () => {
  const core = useCoreStore()
  const group = core.groups[0]!
  const wrapper = editor({ ...group, settings: { ...group.settings, update: 'hours', updateHours: 9 } })
  try {
    const input = wrapper.get('input[type="number"]').element as HTMLInputElement
    expect(input.value).toBe('9')
    await wrapper.setProps({ group: { ...group, id: 'other', settings: { ...group.settings, update: 'hours', updateHours: 60 } } })
    expect(input.value).toBe('60')
  } finally {
    wrapper.unmount()
  }
})

it('keeps the custom interval editable while typing 18 hours', async () => {
  const core = useCoreStore()
  const group = core.groups[0]!
  const wrapper = editor({ ...group, settings: { ...group.settings, update: 'hours', updateHours: 12 } })
  try {
    const input = () => wrapper.find('input[type="number"]')
    await input().setValue('')
    expect(wrapper.get('[data-testid="group-save"]').attributes('disabled')).toBeDefined()
    await input().setValue('169')
    expect(wrapper.get('[data-testid="group-save"]').attributes('disabled')).toBeDefined()
    await input().setValue('1')
    expect(input().exists()).toBe(true)
    await input().setValue('18')
    const hours = wrapper.findAllComponents(Input).find((field) => field.attributes('type') === 'number')
    expect(hours?.props('modelValue')).toBe('18')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    await vi.waitFor(() => expect(core.groups[0]?.settings.updateHours).toBe(18))
  } finally {
    wrapper.unmount()
  }
})

it('does not commit the group name when saving the rest fails', async () => {
  const core = useCoreStore()
  const group = core.groups[0]!
  const client = core.core()
  const wrapper = editor(group)
  try {
    await wrapper.get('[data-testid="group-name"]').setValue('Renamed')
    await wrapper.get('[data-testid="group-url"]').setValue('invalid')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    await vi.waitFor(() => expect(wrapper.find('[data-testid="group-failure"]').exists()).toBe(true))
    expect((await client.call(MethodGroupsList))[0]?.name).toBe(group.name)
    await wrapper.get('[data-testid="group-url"]').setValue('https://example.invalid/another')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    await vi.waitFor(() => expect(core.groups[0]).toMatchObject({ name: 'Renamed', url: 'https://example.invalid/another' }))
  } finally {
    wrapper.unmount()
  }
})
