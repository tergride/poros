import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'

import { createAppI18n } from '@/i18n'
import type { Group, Server } from '@/platform/core-types'
import { GroupManual, GroupSubscription } from '@/platform/core-types'

import ServerGroup from './ServerGroup.vue'

const group: Group = {
  id: 'g1',
  kind: GroupSubscription,
  name: 'Main',
  host: 'sub.example.com',
  addedAt: 1,
  updatedAt: 0,
  servers: 2,
  skipped: 0,
  upload: 1_000_000_000,
  download: 2_000_000_000,
  total: 10_000_000_000,
  expire: 0,
  webPageUrl: '',
  supportUrl: '',
  announce: '',
  error: '',
  errorText: '',
  settings: {
    serverAddress: '',
    frontProxy: '',
    landingProxy: '',
    userAgent: '',
    tls: '',
    http: '',
    deviceInfo: '',
    deviceId: '',
    os: '',
    osVersion: '',
    deviceModel: '',
    update: '',
    updateHours: 0,
    keepWorking: false,
    removeDuplicates: false,
    removeInsecure: false,
    test: false,
    removeUnavailable: false,
    sortByLatency: false,
  },
}
const servers: Server[] = [
  { id: 's1', groupId: 'g1', name: 'Germany', protocol: 'vless', host: 'de.example.com', port: 443, country: 'DE', latency: 42, security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '' },
  { id: 's2', groupId: 'g1', name: 'Finland', protocol: 'trojan', host: 'fi.example.com', port: 443, country: 'FI', latency: 0, security: '', upload: 0, download: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '' },
]

function mountGroup(props: Partial<{ group: Group; servers: Server[] }>) {
  return mount(ServerGroup, {
    props: { group, servers, selected: 's1', open: true, updating: false, ...props },
    global: { plugins: [createPinia(), createAppI18n(['ru-RU'])] },
  })
}

describe('a group of servers', () => {
  it('shows the quota and the update of a subscription', () => {
    const wrapper = mountGroup({})
    expect(wrapper.find('[data-testid="quota"]').exists()).toBe(true)
    expect(wrapper.find('button[aria-label="Обновить подписку"]').exists()).toBe(true)
    expect(wrapper.find('button[aria-label="Действия с подпиской"]').exists()).toBe(true)
  })

  it('turns red what runs out and says why on hover', () => {
    const calm = mountGroup({})
    expect(calm.find('[data-testid="quota"]').attributes('data-running-out')).toBeUndefined()
    const low = mountGroup({ group: { ...group, download: 9_500_000_000, upload: 0, expire: Date.now() + 86_400_000 } })
    expect(low.find('[data-testid="quota"]').attributes('data-running-out')).toBe('')
    expect(low.find('[data-testid="quota-traffic"]').classes()).toContain('text-bad')
    expect(low.find('[data-testid="quota-time"]').classes()).toContain('text-bad')
  })

  it('shows the country of a server as a flag named in the hint', () => {
    const flags = mountGroup({}).findAll('[data-testid="flag"]')
    expect(flags.map((f) => f.text())).toEqual(['🇩🇪', '🇫🇮'])
    expect(flags[0]!.attributes('data-tooltip')).toBe('DE — Германия')
  })

  it('tells a group of the user apart and leaves out what only a subscription has', () => {
    const wrapper = mountGroup({ group: { ...group, kind: GroupManual, name: 'Mine', host: '', upload: 0, download: 0, total: 0 } })
    expect(wrapper.text()).toContain('2 сервера · своя группа')
    expect(wrapper.find('[data-testid="quota"]').exists()).toBe(false)
    expect(wrapper.find('button[aria-label="Обновить подписку"]').exists()).toBe(false)
    expect(wrapper.find('button[aria-label="Действия с группой"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-testid="server"]')).toHaveLength(2)
  })

  it('takes the link of a subscription saved on another computer instead of an update, and marks its servers', async () => {
    const wrapper = mountGroup({
      group: { ...group, host: '', need: ['url'] },
      servers: servers.map((s) => ({ ...s, need: [`${s.protocol}.uuid`] })),
    })
    expect(wrapper.text()).toContain('2 сервера · ждёт ссылку')
    expect(wrapper.find('button[aria-label="Обновить подписку"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-testid="server-lost"]')).toHaveLength(2)
    expect(wrapper.find('[data-testid="server-lost"]').attributes('data-tooltip')).toBe('Пароли и ключи сохранены на другом компьютере')
    await wrapper.find('[data-testid="group-link-again"]').trigger('click')
    expect(wrapper.emitted('linkAgain')).toHaveLength(1)
    expect(mountGroup({}).find('[data-testid="server-lost"]').exists()).toBe(false)
  })
})
