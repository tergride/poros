import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import {
  type Group,
  GroupManual,
  MethodGroupsAdd,
  MethodServersExport,
  MethodServersMove,
  MethodSubscriptionsAdd,
  MethodSubscriptionsReveal,
} from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import { useCopySubscription, useProfileActions } from './useProfileActions'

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
  let actions!: ReturnType<typeof useProfileActions>
  const wrapper = mount(defineComponent({
    setup() {
      copy = useCopySubscription(group ? selected : undefined)
      actions = useProfileActions(() => selected.value?.id)
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  return { wrapper, copy, selected, actions }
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

it.each(['copyLinks', 'copyDeepLinks', 'exportConfigs'] as const)('discards %s across a core replacement', async (action) => {
  const core = useCoreStore()
  const ids = core.servers.slice(0, 2).map((server) => server.id)
  expect(ids).toHaveLength(2)
  const { wrapper, actions } = menu()
  try {
    const call = vi.spyOn(core.core(), 'call')
    const pending = actions[action](ids)
    core.generation++
    await pending
    if (action === 'exportConfigs') {
      expect(call.mock.calls.filter(([method]) => method === MethodServersExport)).toHaveLength(1)
    }
    expect(platform.appControls.copy).not.toHaveBeenCalled()
    expect(useUiStore().notice).toBeNull()
    await actions[action](ids)
    expect(platform.appControls.copy).toHaveBeenCalledOnce()
  } finally {
    wrapper.unmount()
  }
})

it('drops an OpenVPN draft when the user leaves the view or the destination group during import', async () => {
  const ui = useUiStore()
  const file = 'client\nremote vpn.example.invalid 1194\nca ca.pem'
  const first = menu()
  const pending = first.actions.addText(file, null)
  first.wrapper.unmount()
  await pending
  expect(ui.profileEdit).toBeNull()
  expect(ui.notice).toBeNull()

  const group = useCoreStore().groups[0]!
  const second = menu(group)
  try {
    const stale = second.actions.addText(file, group)
    second.selected.value = null
    second.selected.value = group
    await stale
    expect(ui.profileEdit).toBeNull()
    expect(ui.notice).toBeNull()
    await second.actions.addText(file, group)
    expect(ui.profileEdit?.profile?.server).toBe('vpn.example.invalid')
  } finally {
    second.wrapper.unmount()
  }
})

it('moves to a new group in one request, even if the core changes before the answer', async () => {
  const core = useCoreStore()
  const { wrapper, actions } = menu()
  try {
    const call = vi.spyOn(core.core(), 'call')
    const ids = [core.servers[0]!.id]
    const pending = actions.moveTo(ids, { groupId: '', newGroup: 'Target' })
    core.generation++
    await pending
    expect(call).toHaveBeenCalledWith(MethodServersMove, { ids, groupId: '', newGroup: 'Target' })
    expect(call.mock.calls.some(([method]) => method === MethodGroupsAdd)).toBe(false)
    expect(useUiStore().notice).toBeNull()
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
