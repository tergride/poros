import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

import { useConnect } from '@/composables/useConnect'
import { useConnectionView } from '@/composables/useConnectionView'
import { useProfileActions } from '@/composables/useProfileActions'
import { createAppI18n } from '@/i18n'
import { serverTitle } from '@/lib/format'
import * as platform from '@/platform'
import { MethodConnectionStart, MethodServersRemove, MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

beforeEach(() => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
})
afterEach(() => vi.restoreAllMocks())

async function prepare() {
  const core = useCoreStore()
  await core.start()
  await core.core().call(MethodSubscriptionsAdd, { url: 'https://example.invalid/list', name: 'Group' })
  await core.load()
  const [a, b] = core.servers
  if (!a || !b || a.name === b.name) throw new Error('need two different servers')
  await core.updateSettings({ server: a.id, tun: false, systemProxy: true })
  return { core, a, b }
}

it.each([true, false])('starts a profile once from the menu, running = %s', async (running) => {
  const { core, b } = await prepare()
  let actions!: ReturnType<typeof useProfileActions>
  const wrapper = mount(defineComponent({
    setup() {
      actions = useProfileActions()
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  try {
    if (running) {
      await useConnect().connect()
      await vi.waitFor(() => expect(core.running).toBe(true))
    }
    const rpc = vi.spyOn(core.core(), 'call')
    await Promise.all([actions.start(b.id), actions.start(b.id)])
    await vi.waitFor(() => expect(core.connection.serverId).toBe(b.id))
    expect(rpc.mock.calls.filter(([method]) => method === MethodConnectionStart)).toHaveLength(1)
  } finally {
    wrapper.unmount()
  }
})

it('keeps the original server when selected again before a pending change is saved', async () => {
  const { core, a, b } = await prepare()
  const connect = useConnect()
  const write = core.updateSettings
  let release!: () => void
  const pending = new Promise<void>((resolve) => (release = resolve))
  vi.spyOn(core, 'updateSettings').mockImplementationOnce(async (patch) => {
    await pending
    return write(patch)
  })
  const first = connect.chooseServer(b.id)
  const last = connect.chooseServer(a.id)
  release()
  await Promise.all([first, last])
  expect(core.server?.id).toBe(a.id)
  expect(connect.picking).toBe('')
})

it('shows a removed active profile until the replacement actually connects', async () => {
  const { core, a, b } = await prepare()
  const connect = useConnect()
  let view!: ReturnType<typeof useConnectionView>
  const wrapper = mount(defineComponent({
    setup() {
      view = useConnectionView()
      return () => h('div')
    },
  }), { global: { plugins: [createAppI18n(['en'])] } })
  try {
    await connect.connect()
    await vi.waitFor(() => expect(core.running).toBe(true))
    await core.core().call(MethodServersRemove, { ids: [a.id] })
    await vi.waitFor(() => expect(core.server?.id).toBe(b.id))
    expect(core.connection.serverId).toBe(a.id)
    expect(view.serverName.value).toBe('Active profile removed')
    expect(view.group.value).toBeUndefined()
    expect(view.server.value).toBeUndefined()
    await connect.chooseServer(b.id)
    await vi.waitFor(() => expect(core.connection.serverId).toBe(b.id))
    expect(view.serverName.value).toBe(serverTitle(b.name, b.country))
  } finally {
    wrapper.unmount()
  }
})
