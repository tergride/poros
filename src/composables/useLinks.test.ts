import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodLinksParse, MethodPresetsRead, MethodSubscriptionsAdd } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import { useLinks } from './useLinks'

const encode = (text: string) => btoa(text).replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_')
// A later start of Poros hands its links over; outside Tauri the event stands in for it.
const send = (link: string) => window.dispatchEvent(new CustomEvent('poros-links', { detail: [link] }))

afterEach(() => vi.restoreAllMocks())

async function mountLinks() {
  setActivePinia(createPinia())
  const client = createStubCore()
  vi.spyOn(platform, 'useCore').mockResolvedValue(client)
  const statuses = vi.spyOn(client, 'onStatus')
  const core = useCoreStore()
  const ui = useUiStore()
  await core.start()
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:rest(.*)*', component: { render: () => null } }] })
  await router.push('/main')
  const wrapper = mount(defineComponent({
    setup() {
      useLinks()
      return () => h('div')
    },
  }), { global: { plugins: [router, createAppI18n(['ru-RU'])] } })
  return { wrapper, core, ui, client, status: statuses.mock.calls[0]![0] }
}

function delayReply(client: platform.CoreClient, method: typeof MethodLinksParse | typeof MethodPresetsRead, reject = false) {
  let release!: () => void
  const gate = new Promise<void>((resolve) => (release = resolve))
  const call = client.call.bind(client)
  let first = true
  const requests = vi.spyOn(client, 'call').mockImplementation(async (name, ...params) => {
    if (name === method && first) {
      first = false
      await gate
      if (reject) throw new Error('old core')
    }
    return call(name, ...params)
  })
  return { release, requests }
}

describe('incoming poros:// links', () => {
  it('offer an added subscription to update or show, and wait for that dialog before the next link', async () => {
    const { wrapper, core, ui } = await mountLinks()
    const added = await core.core().call(MethodSubscriptionsAdd, { url: 'https://sub.example.com/u/1', name: '' })
    await core.load()

    send(`poros://addsub/${encode('https://sub.example.com/u/1#Other name')}`)
    send('poros://addsub/https://sub.example.com/u/2?token=a%2Fb&flag=1#My%20VPN')
    await flushPromises()
    expect(ui.knownSubscription).toBe(added.group.id)
    expect(ui.addSubscription).toBe(false)

    ui.knownSubscription = ''
    await flushPromises()
    expect(ui.addSubscription).toBe(true)
    expect(ui.addPrefill).toEqual({ url: 'https://sub.example.com/u/2?token=a%2Fb&flag=1', name: 'My VPN', check: false })

    ui.addSubscription = false
    core.groups = []
    send('poros://addsub/https://sub.example.com/u/1')
    send('poros://invalid/should-not-be-shown')
    await flushPromises()
    expect(ui.knownSubscription).toBe('')
    expect(ui.addSubscription).toBe(false)
    expect(ui.notice?.text).toBe('Не удалось распознать ссылку Poros.')
    wrapper.unmount()
  })

  it.each([false, true])('keeps queued links and ignores an old parse reply, rejected = %s', async (reject) => {
    const { wrapper, ui, client, status } = await mountLinks()
    const { release, requests } = delayReply(client, MethodLinksParse, reject)
    const first = 'poros://addsub/https://example.invalid/first'
    const next = 'https://example.invalid/next'
    try {
      send(first)
      send('poros://addsub/' + next)
      await flushPromises()
      expect(requests).toHaveBeenCalledWith(MethodLinksParse, { link: first })
      status({ state: 'down', elevated: false })
      await flushPromises()
      expect(requests).toHaveBeenCalledOnce()
      status({ state: 'ready', elevated: false })
      await flushPromises()
      expect(ui.addPrefill?.url).toBe(next)
      release()
      await flushPromises()
      expect(ui.addPrefill).toEqual({ url: next, name: '', check: false })
      expect(ui.notice).toBeNull()
    } finally {
      wrapper.unmount()
    }
  })

  it('unsubscribes and ignores a pending preset read on unmount', async () => {
    const stop = vi.fn()
    const links = vi.spyOn(platform, 'onLinks').mockReturnValue(stop)
    const { wrapper, ui, client } = await mountLinks()
    const { release, requests } = delayReply(client, MethodPresetsRead)
    const link = 'poros://route/' + encode('{"kind":"poros-preset","v":1,"name":"Incoming"}')
    links.mock.calls[0]![0]([link])
    await flushPromises()
    expect(requests).toHaveBeenCalledWith(MethodPresetsRead, { link })
    expect(stop).not.toHaveBeenCalled()
    wrapper.unmount()
    expect(stop).toHaveBeenCalledOnce()
    release()
    await flushPromises()
    expect(ui.linkPreset).toBeNull()
    expect(ui.addSubscription).toBe(false)
  })
})
