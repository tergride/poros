import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodSubscriptionsAdd, MethodSubscriptionsUpdate } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import { useAppLifecycle } from './useAppLifecycle'
import { useConnect } from './useConnect'
import { useSetting } from './useSetting'
import { useSubscriptionUpdates } from './useSubscriptionUpdates'

afterEach(() => vi.restoreAllMocks())

function mountApp(locked = false) {
  setActivePinia(createPinia())
  const client = createStubCore()
  vi.spyOn(platform, 'useCore').mockResolvedValue(client)
  if (locked) vi.spyOn(client, 'status').mockResolvedValueOnce({ state: 'down', elevated: false, reason: 'profile_locked' })
  const statuses = vi.spyOn(client, 'onStatus')
  const core = useCoreStore()
  const loadedAtStart: boolean[] = []
  vi.spyOn(useConnect(), 'autoStart').mockImplementation(async () => {
    loadedAtStart.push(core.loaded)
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/', component: { render: () => null } }, { path: '/preset/:id', component: { render: () => null } }],
  })
  let updates!: ReturnType<typeof useSubscriptionUpdates>
  let setting!: ReturnType<typeof useSetting<'allowLan'>>
  const wrapper = mount(defineComponent({
    setup() {
      useAppLifecycle()
      updates = useSubscriptionUpdates()
      setting = useSetting('allowLan')
      return () => h('div')
    },
  }), { global: { plugins: [router, createAppI18n(['en'])] } })
  const status = (state: platform.CoreStatus['state'], reason?: platform.ProfileIssue) => {
    statuses.mock.calls[0]![0]({ state, elevated: false, reason })
    return flushPromises()
  }
  return { wrapper, core, router, loadedAtStart, status, updates, setting, ui: useUiStore() }
}

it('runs auto-start only after the first successful profile unlock and load', async () => {
  const { wrapper, core, loadedAtStart, status } = mountApp(true)
  try {
    await flushPromises()
    expect(core.status.reason).toBe('profile_locked')
    expect(loadedAtStart).toEqual([])
    await status('starting')
    await status('down', 'profile_password')
    expect(loadedAtStart).toEqual([])
    await status('starting')
    await status('ready')
    expect(loadedAtStart).toEqual([true])

    await status('starting')
    await status('down', 'profile_locked')
    expect(core.loaded).toBe(false)
    await status('starting')
    await status('ready')
    expect(core.loaded).toBe(true)
    expect(loadedAtStart).toEqual([true])
  } finally {
    wrapper.unmount()
    core.$dispose()
  }
})

it('discards profile drafts on a prompt, but keeps them across a normal restart', async () => {
  const { wrapper, core, router, status, ui } = mountApp()
  try {
    await flushPromises()
    await router.push('/preset/old')
    ui.addPrefill = { name: 'Private', url: 'https://example.invalid/list', check: false }
    ui.addSubscription = true
    ui.profileEdit = { id: '', target: { groupId: 'old', newGroup: '' }, profile: null }
    ui.notice = { tone: 'warn', text: 'Previous account' }
    ui.focusServer = 'old'
    await status('starting')
    await status('ready')
    expect(ui.addPrefill?.name).toBe('Private')
    expect(ui.profileEdit).not.toBeNull()
    expect(router.currentRoute.value.path).toBe('/preset/old')
    await status('down', 'profile_locked')
    expect(router.currentRoute.value.path).toBe('/')
    expect(ui.addPrefill).toBeNull()
    expect(ui.addSubscription).toBe(false)
    expect(ui.profileEdit).toBeNull()
    expect(ui.notice).toBeNull()
    expect(ui.focusServer).toBe('')
    await status('ready')
    expect(ui.addPrefill).toBeNull()
  } finally {
    wrapper.unmount()
    core.$dispose()
  }
})

it('stops a pending batch at the prompt and leaves new work with the same IDs alone', async () => {
  const { wrapper, core, status, ui, updates, setting } = mountApp()
  try {
    await flushPromises()
    for (const name of ['first', 'second']) {
      await core.core().call(MethodSubscriptionsAdd, { url: `https://example.invalid/${name}`, name })
    }
    await core.load()
    const first = core.groups[0]!.id
    let release!: () => void
    const pending = new Promise<void>((resolve) => { release = resolve })
    const refused = async () => {
      await pending
      throw new Error('previous profile')
    }
    const call = vi.spyOn(core.core(), 'call').mockImplementationOnce(refused)
    vi.spyOn(core, 'updateSettings').mockImplementationOnce(refused)
    const batch = updates.updateAll()
    setting.value = true
    expect(ui.subscriptionBatch).toEqual({ current: 1, total: 2 })
    expect(ui.applying.allowLan).toBe(true)
    await status('down', 'profile_locked')
    expect(ui.subscriptionBatch).toBeNull()
    expect(ui.updatingGroups.size).toBe(0)
    expect(ui.applying).toEqual({})
    await status('ready')
    ui.subscriptionBatch = { current: 1, total: 1 }
    ui.updatingGroups.add(first)
    ui.applying.allowLan = false
    release()
    await batch
    await flushPromises()
    expect(call.mock.calls.filter(([method]) => method === MethodSubscriptionsUpdate)).toHaveLength(1)
    expect(ui.notice).toBeNull()
    expect(ui.subscriptionBatch).toEqual({ current: 1, total: 1 })
    expect(ui.updatingGroups.has(first)).toBe(true)
    expect(ui.applying.allowLan).toBe(false)
  } finally {
    wrapper.unmount()
    core.$dispose()
  }
})
