import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'

import UpdateRows from './UpdateRows.vue'

afterEach(() => vi.unstubAllEnvs())

it.each(['linux-amd64', 'darwin-amd64', 'darwin-arm64'])('shows the correct release status for %s in both languages', (platform) => {
  vi.stubEnv('VITE_POROS_UNIX_VERSION', '1.2.3')
  vi.stubEnv('VITE_POROS_UNIX_PLATFORM', platform)
  for (const locale of ['ru', 'en']) {
    const wrapper = mount(UpdateRows, { global: { plugins: [createPinia(), createAppI18n([locale])] } })
    try {
      const hint = wrapper.get('[data-testid="updates"]').text()
      expect(hint).toContain('1.2.3')
      if (platform === 'linux-amd64') {
        expect(hint).toContain(locale === 'ru' ? 'Бета 1.2.3 для Ubuntu 24.04 x64 с GNOME' : 'Beta 1.2.3 for Ubuntu 24.04 x64 with GNOME')
        expect(hint).not.toMatch(/experimental|test data|экспериментал|тестовые данные/i)
      } else {
        expect(hint).toContain('macOS')
        expect(hint).toContain(locale === 'ru' ? 'только тестовые данные' : 'test data only')
      }
    } finally {
      wrapper.unmount()
    }
  }
})
