import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { Input } from '@/components/ui'
import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { type Group, MethodGroupsConfigure, MethodGroupsList, MethodSubscriptionsAdd, MethodSubscriptionsReveal } from '@/platform/core-types'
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

it('reveals only on request and keeps the saved link out of a rename even while visible', async () => {
  const core = useCoreStore()
  const group = core.groups[0]!
  const call = vi.spyOn(core.core(), 'call')
  const wrapper = editor(group)
  try {
    const input = wrapper.get<HTMLInputElement>('[data-testid="group-url"]')
    const show = wrapper.get('[data-testid="group-url-show"]')
    expect(input.element.value).toBe('')
    expect(input.element.placeholder).toBe('example.invalid')
    expect(call).not.toHaveBeenCalled()
    await show.trigger('click')
    await flushPromises()
    expect(call).toHaveBeenCalledWith(MethodSubscriptionsReveal, { id: group.id })
    expect(input.element.value).toBe('https://example.invalid/list')
    await show.trigger('click')
    expect(input.element.value).toBe('')
    await show.trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="group-name"]').setValue('Renamed')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    expect(call).toHaveBeenCalledWith(MethodGroupsConfigure, expect.objectContaining({ name: 'Renamed', url: '' }))
  } finally {
    wrapper.unmount()
  }
})

it.each(['editing', 'closing', 'switching groups', 'restarting'])('ignores a saved link returned after %s', async (action) => {
  const core = useCoreStore()
  const group = core.groups[0]!
  let release!: (reply: { url: string }) => void
  const pending = new Promise<{ url: string }>((resolve) => (release = resolve))
  vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
  const wrapper = editor(group)
  try {
    const input = () => wrapper.get<HTMLInputElement>('[data-testid="group-url"]')
    await wrapper.get('[data-testid="group-url-show"]').trigger('click')
    if (action === 'editing') await input().setValue('https://new.invalid/list')
    else if (action === 'restarting') core.generation++
    else {
      await wrapper.setProps({ group: action === 'closing' ? null : { ...group, id: 'other' } })
      await wrapper.setProps({ group })
    }
    release({ url: 'https://old.invalid/list' })
    await flushPromises()
    expect(input().element.type).toBe('password')
    expect(input().element.value).toBe(action === 'editing' ? 'https://new.invalid/list' : '')
  } finally {
    wrapper.unmount()
  }
})

it('keeps a replacement entered while a previous save was in flight', async () => {
  const core = useCoreStore()
  const group = core.groups[0]!
  let release!: (reply: Group) => void
  const pending = new Promise<Group>((resolve) => (release = resolve))
  vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending)
  const wrapper = editor(group)
  try {
    const input = wrapper.get<HTMLInputElement>('[data-testid="group-url"]')
    await input.setValue('https://first.invalid/list')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    await input.setValue('https://second.invalid/list')
    release(group)
    await flushPromises()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(input.element.value).toBe('https://second.invalid/list')
    expect(wrapper.get('[data-testid="group-save"]').attributes('disabled')).toBeUndefined()
  } finally {
    wrapper.unmount()
  }
})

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
  const call = vi.spyOn(client, 'call')
  const wrapper = editor(group)
  try {
    await wrapper.get('[data-testid="group-name"]').setValue('Renamed')
    await wrapper.get('[data-testid="group-url"]').setValue('invalid')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    await vi.waitFor(() => expect(wrapper.find('[data-testid="group-failure"]').exists()).toBe(true))
    expect((await client.call(MethodGroupsList))[0]?.name).toBe(group.name)
    await wrapper.get('[data-testid="group-url"]').setValue('https://example.invalid/another')
    await wrapper.get('[data-testid="group-save"]').trigger('click')
    await vi.waitFor(() => expect(core.groups[0]).toMatchObject({ name: 'Renamed', host: 'example.invalid' }))
    expect(call).not.toHaveBeenCalledWith(MethodSubscriptionsReveal, expect.anything())
    expect(await client.call(MethodSubscriptionsReveal, { id: group.id })).toEqual({ url: 'https://example.invalid/another' })
  } finally {
    wrapper.unmount()
  }
})
