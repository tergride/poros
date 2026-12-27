import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { type Group, GroupManual, MethodSubscriptionsAdd, MethodSubscriptionsReveal } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import { useCopySubscription } from './useProfileActions'

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  vi.spyOn(platform.appControls, 'copy').mockResolvedValue()
  const core = useCoreStore()
  await core.start()
  await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
  await core.load()
})
afterEach(() => vi.restoreAllMocks())

function menu(group?: Group) {
  const selected = ref<Group | null>(group ?? null)
  let copy!: ReturnType<typeof useCopySubscription>
  const wrapper = mount(defineComponent({
    setup() {
      copy = useCopySubscription(group ? selected : undefined)
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  return { wrapper, copy, selected }
}

it('requests a link only when copying an existing subscription with a saved URL', async () => {
  const core = useCoreStore()
  const group = core.groups[0]!
  const call = vi.spyOn(core.core(), 'call')
  const { wrapper, copy } = menu()
  try {
    core.groups.push({ ...group, id: 'manual', kind: GroupManual, host: '' }, { ...group, id: 'lost', host: '', need: ['url'] })
    await copy(core.groups[1]!)
    await copy(core.groups[2]!)
    await copy({ ...group, id: 'missing' })
    expect(call).not.toHaveBeenCalled()
    await copy(group)
    expect(call).toHaveBeenCalledWith(MethodSubscriptionsReveal, { id: group.id })
    expect(platform.appControls.copy).toHaveBeenCalledOnce()
    expect(platform.appControls.copy).toHaveBeenCalledWith('https://example.invalid/list')
  } finally {
    wrapper.unmount()
  }
})

it.each(['switching groups', 'removal', 'restarting', 'leaving the page'])('does not copy a link returned after %s', async (action) => {
  const core = useCoreStore()
  const group = core.groups[0]!
  const call = vi.spyOn(core.core(), 'call')
  const { wrapper, copy, selected } = menu(group)
  try {
    const pending = copy(group)
    expect(call).toHaveBeenCalledWith(MethodSubscriptionsReveal, { id: group.id })
    if (action === 'switching groups') {
      selected.value = null
      selected.value = group
    } else if (action === 'removal') core.groups = []
    else if (action === 'restarting') core.generation++
    else wrapper.unmount()
    await pending
    expect(platform.appControls.copy).not.toHaveBeenCalled()
  } finally {
    if (action !== 'leaving the page') wrapper.unmount()
  }
})
