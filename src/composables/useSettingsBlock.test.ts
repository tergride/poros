import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import type { SettingsView } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { pending as delayed } from '@/test/pending'

import { type SettingsBlock, type SettingsPage, provideSettingsPage, useSettingsBlock } from './useSettingsBlock'

describe('the blocks of a settings page', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  })

  afterEach(() => {
    useCoreStore().$dispose()
    vi.restoreAllMocks()
  })

  it.each([0, 12091])('keeps a second edit to %i while the first save is pending', async (value) => {
    const core = useCoreStore()
    await core.start()
    await core.updateSettings({ proxyPort: 0 })
    let block!: SettingsBlock
    const wrapper = mount(
      defineComponent({
        setup() {
          block = useSettingsBlock()
          return () => h('div')
        },
      }),
      { global: { plugins: [createAppI18n(['en'])] } },
    )
    const save = core.updateSettings.bind(core)
    let release!: () => void
    const gate = new Promise<void>((resolve) => (release = resolve))
    const pending = vi.spyOn(core, 'updateSettings').mockImplementationOnce(async (patch) => {
      await gate
      return save(patch)
    })
    try {
      const port = block.setting('proxyPort')
      port.value = 12090
      const first = block.apply()
      port.value = value
      release()
      expect(await first).toBe(false)
      expect(core.settings!.proxyPort).toBe(12090)
      expect(port.value).toBe(value)
      expect(block.dirty).toBe(true)
      expect(await block.apply()).toBe(true)
      expect(core.settings!.proxyPort).toBe(value)
    } finally {
      release()
      pending.mockRestore()
      wrapper.unmount()
    }
  })

  it('hold their changes until Apply and send them together', async () => {
    const core = useCoreStore()
    await core.start()
    let block!: SettingsBlock
    mount(
      defineComponent({
        setup() {
          block = useSettingsBlock()
          return () => h('div')
        },
      }),
      { global: { plugins: [createAppI18n(['en'])] } },
    )
    const auth = block.setting('proxyAuth')
    const username = block.setting('proxyUsername')
    const password = block.draft('proxyPassword')

    auth.value = true
    expect(auth.value).toBe(true)
    expect(core.settings!.proxyAuth).toBe(false)
    expect(block.dirty).toBe(true)
    // Back to what is saved is no change.
    auth.value = false
    expect(block.dirty).toBe(false)

    auth.value = true
    username.value = 'me'
    password.value = 'secret'
    expect(await block.apply()).toBe(true)
    expect(core.settings).toMatchObject({ proxyAuth: true, proxyUsername: 'me', hasProxyPassword: true })
    expect(core.settings).not.toHaveProperty('proxyPassword')
    expect(password.value).toBeUndefined()
    expect(block.dirty).toBe(false)

    password.value = ''
    expect(await block.apply()).toBe(false)
    expect(password.value).toBe('')
    auth.value = false
    expect(await block.apply()).toBe(true)
    expect(core.settings?.hasProxyPassword).toBe(false)
  })

  it('keeps new device edits during Apply and never resends an acknowledged key or a presence flag', async () => {
    const core = useCoreStore()
    await core.start()
    let block!: SettingsBlock
    const wrapper = mount(defineComponent({
      setup() {
        block = useSettingsBlock()
        return () => h('div')
      },
    }), { global: { plugins: [createAppI18n(['en'])] } })
    const save = vi.spyOn(core, 'updateSettings')
    try {
      const wireGuard = block.draft('warpWireGuard')
      const masque = block.draft('warpMasque')
      wireGuard.value = { privateKey: 'first' }
      masque.value = { privateKey: 'second' }
      const first = block.apply()
      wireGuard.value = { ...wireGuard.value, endpoint: '192.0.2.1:2408' }
      masque.value = { privateKey: 'replacement' }
      expect(await first).toBe(false)
      expect(wireGuard.value).toEqual({ endpoint: '192.0.2.1:2408' })
      expect(masque.value).toEqual({ privateKey: 'replacement' })
      expect(await block.apply()).toBe(true)
      expect(save).toHaveBeenLastCalledWith({
        warpWireGuard: { endpoint: '192.0.2.1:2408' },
        warpMasque: { privateKey: 'replacement' },
      })
      expect(masque.value).toBeUndefined()
      expect(core.settings?.warpWireGuard.hasPrivateKey).toBe(true)
      masque.value = { privateKey: '' }
      expect(block.dirty).toBe(true)
      block.discard()
      expect(masque.value).toBeUndefined()
    } finally {
      save.mockRestore()
      wrapper.unmount()
    }
  })

  it('keep refused values with the reason until they are fixed or discarded', async () => {
    const core = useCoreStore()
    await core.start()
    let block!: SettingsBlock
    mount(
      defineComponent({
        setup() {
          block = useSettingsBlock()
          return () => h('div')
        },
      }),
      { global: { plugins: [createAppI18n(['en'])] } },
    )
    const url = block.setting('latencyUrl')
    const lines = block.setting('logLines')
    const saved = { latencyUrl: core.settings!.latencyUrl, logLines: core.settings!.logLines }

    // Too few lines are refused, and nothing of the block is saved.
    url.value = 'http://example.com/test'
    lines.value = 50
    expect(await block.apply()).toBe(false)
    expect(block.problem).toContain('Invalid value')
    expect(lines.value).toBe(50)
    expect(core.settings).toMatchObject(saved)
    // A change clears the reason; Discard brings back what is saved.
    lines.value = 60
    expect(block.problem).toBe('')
    const pending = block.apply()
    lines.value = 800
    expect(await pending).toBe(false)
    expect(block.problem).toBe('')
    expect(lines.value).toBe(800)
    block.discard()
    expect(block.dirty).toBe(false)
    expect(url.value).toBe(saved.latencyUrl)
    expect(lines.value).toBe(saved.logLines)
  })

  function mountPage() {
    let page!: SettingsPage
    let first!: SettingsBlock
    let second!: SettingsBlock
    const Page = defineComponent({
      setup() {
        first = useSettingsBlock()
        second = useSettingsBlock()
        return () => h('div')
      },
    })
    const wrapper = mount(
      defineComponent({
        setup() {
          page = provideSettingsPage()
          return () => h(Page)
        },
      }),
      { global: { plugins: [createAppI18n(['en'])] } },
    )
    return { page, first, second, wrapper }
  }

  it.each(['clean', 'edited', 'restart', 'unmount'])('only submits the cards confirmed before waiting (%s)', async (mode) => {
    const core = useCoreStore()
    await core.start()
    const { page, first, second, wrapper } = mountPage()
    const gate = delayed<SettingsView>()
    const save = vi.spyOn(core, 'updateSettings').mockReturnValueOnce(gate.promise).mockResolvedValue(core.settings!)
    first.setting('logLines').value = core.settings!.logLines + 100
    const password = second.draft('proxyPassword')
    if (mode !== 'clean') password.value = 'first edit'
    const result = page.apply()
    if (mode === 'edited' || mode === 'clean') password.value = 'new edit'
    if (mode === 'restart') core.generation++
    if (mode === 'unmount') wrapper.unmount()
    gate.resolve(core.settings!)
    expect(await result).toBe(false)
    expect(save).toHaveBeenCalledOnce()
    if (mode !== 'unmount') {
      expect(second.dirty).toBe(true)
      wrapper.unmount()
    }
  })

  it('does not send later cards from a second page submission while the first is running', async () => {
    const core = useCoreStore()
    await core.start()
    const { page, first, second, wrapper } = mountPage()
    const gate = delayed<SettingsView>()
    const save = vi.spyOn(core, 'updateSettings').mockReturnValueOnce(gate.promise).mockResolvedValue(core.settings!)
    first.setting('logLines').value = core.settings!.logLines + 100
    second.draft('proxyPassword').value = 'edit'
    const result = page.apply()
    expect(await page.apply()).toBe(false)
    expect(save).toHaveBeenCalledOnce()
    gate.resolve(core.settings!)
    expect(await result).toBe(true)
    expect(save).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('keeps unsent edits across ordinary replacement but forgets drafts on profile interruption', async () => {
    const core = useCoreStore()
    await core.start()
    const { first, second, wrapper } = mountPage()
    const old = delayed<SettingsView>()
    const next = delayed<SettingsView>()
    const save = vi.spyOn(core, 'updateSettings').mockReturnValueOnce(old.promise).mockReturnValueOnce(next.promise)
    const port = first.setting('proxyPort')
    const password = second.draft('proxyPassword')
    port.value = 12090
    password.value = 'draft'
    const firstSave = first.apply()
    core.generation++
    expect(first.applying).toBe(false)
    expect(password.value).toBe('draft')
    port.value = 12091
    const retry = first.apply()
    expect(save).toHaveBeenCalledTimes(2)
    old.reject(new Error('previous process'))
    expect(await firstSave).toBe(false)
    expect(first.applying).toBe(true)
    expect(first.problem).toBe('')
    expect(port.value).toBe(12091)
    core.profileGeneration++
    expect(password.value).toBeUndefined()
    expect(first.applying).toBe(false)
    next.resolve(core.settings!)
    expect(await retry).toBe(false)
    expect(first.dirty).toBe(false)
    wrapper.unmount()
  })

  it('make the page ask before leaving, and apply or discard all of them', async () => {
    const core = useCoreStore()
    await core.start()
    const { page, first: lines, second: tun, wrapper } = mountPage()

    lines.setting('logLines').value = 900
    tun.setting('tunIpv4').value = '172.20.1.1/24'
    expect(page.dirty).toBe(true)
    page.discard()
    expect(page.dirty).toBe(false)

    // One refused block keeps the page; the other is applied.
    lines.setting('logLines').value = 50
    tun.setting('tunIpv4').value = '172.20.1.1/24'
    expect(await page.apply()).toBe(false)
    expect(core.settings!.tunIpv4).toBe('172.20.1.1/24')
    expect(lines.problem).not.toBe('')
    expect(page.dirty).toBe(true)
    lines.setting('logLines').value = 900
    expect(await page.apply()).toBe(true)
    expect(core.settings!.logLines).toBe(900)
    expect(page.dirty).toBe(false)

    // Applying a later card must not authorize navigation past a newer edit in an earlier card.
    tun.setting('tunIpv4').value = '172.20.2.1/24'
    const applying = page.apply()
    lines.setting('logLines').value = 950
    expect(await applying).toBe(false)
    expect(core.settings!.logLines).toBe(900)
    expect(page.dirty).toBe(true)

    // A page that is gone leaves its blocks behind.
    wrapper.unmount()
    expect(page.dirty).toBe(false)
  })
})
