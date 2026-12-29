import { expect, test } from '@playwright/test'

import en from '../src/i18n/en.json' with { type: 'json' }
import ru from '../src/i18n/ru.json' with { type: 'json' }

for (const language of ['ru', 'en']) {
  test.describe(language, () => {
    test.use({ locale: language === 'ru' ? 'ru-RU' : 'en-US' })
    test('Android announces both engine versions in the check result', async ({ page }) => {
      const t = language === 'ru' ? ru.android : en.android
      await page.setViewportSize({ width: 360, height: 780 })
      await page.addInitScript(() => {
        let checks = 0
        const invoke = async (_: string, args: { method: string }) => {
          if (args.method === 'vpn.state') return { checkMode: true, phase: 'OFF', available: false, remote: false, seconds: 0 }
          if (args.method !== 'app.info') throw new Error('Unexpected request')
          return { singBox: ++checks === 1 ? '1.2.3' : '1.2.4', xray: '4.5.6' }
        }
        Object.defineProperty(window, '__TAURI_INTERNALS__', { value: { invoke } })
      })
      await page.goto('/android.html')
      const result = page.getByRole('status')
      await expect(result).toContainText(t.ready)
      await expect(result.getByRole('term')).toHaveText(['sing-box', 'Xray'])
      await expect(result.getByRole('definition')).toHaveText(['1.2.3', '4.5.6'])
      await expect(result).toHaveAttribute('aria-atomic', 'true')
      await page.getByRole('button', { name: t.check }).click()
      await expect(result.getByRole('definition')).toHaveText(['1.2.4', '4.5.6'])
      await expect(result).toHaveAttribute('aria-busy', 'false')
    })

    test('Android keeps the VPN off when the selected server has changed', async ({ page }) => {
      const t = language === 'ru' ? ru : en
      await page.setViewportSize({ width: 360, height: 780 })
      await page.addInitScript(() => {
        let phase = 'ON'
        const invoke = async (_: string, args: { method: string, params?: { action: string } }) => {
          if (args.method === 'app.info') return { singBox: '1', xray: '2' }
          if (args.method === 'vpn.state') return { phase, seconds: 0, remote: false, available: false, checkMode: false, mode: 'all' }
          if (args.method === 'vpn.stop') { phase = 'OFF'; return }
          if (args.method === 'vpn.start') { phase = 'ON'; return }
          if (args.params?.action === 'library') return {
            groups: [{ id: 'group', name: 'North', kind: 'manual' }],
            servers: ['Oslo', 'Helsinki'].map(name => ({
              id: name, name, group: 'group', protocol: 'vless', supported: true, unencrypted: false, country: '',
            })),
            server: 'Oslo', preset: 'all', presets: [{ id: 'all', name: 'All traffic', builtin: true }],
          }
          if (args.params?.action === 'select') return {}
          throw new Error('Unrecognized Android call')
        }
        Object.defineProperty(window, '__TAURI_INTERNALS__', { value: { invoke } })
      })
      await page.goto('/android.html')
      await page.getByRole('button', { name: 'Oslo' }).click()
      await page.getByRole('button', { name: /Helsinki/ }).click()
      await page.getByRole('dialog').getByRole('button', { name: t.daily.continue }).click()
      await expect(page.getByText(t.daily.errors.selection_changed)).toBeVisible()
      await expect(page.getByRole('button', { name: 'Oslo' })).toBeVisible()
      await expect(page.getByRole('button', { name: t.android.connect, exact: true })).toBeEnabled()
      await page.screenshot({ path: `test-results/shots/android-selection-${language}.png`, animations: 'disabled' })
    })

    test('Android layout, long names, orientation, keyboard and large text', async ({ page }) => {
      const t = language === 'ru' ? ru.daily : en.daily
      const problems: string[] = []
      page.on('pageerror', err => problems.push(err.message))
      page.on('console', entry => {
        if (entry.type() === 'warning' && /intlify/.test(entry.text())) problems.push(entry.text())
      })
      await page.addInitScript(() => {
        const sample = 'Helsinki'.repeat(18)
        const library = {
          groups: [{ id: 'group', name: sample, kind: 'subscription', total: 102400, used: 51200, expire: 0 }],
          servers: [{ id: 'test', name: sample, group: 'group', protocol: 'socks', supported: true, tcpLatency: true, unencrypted: true, country: 'FI' }],
          presets: ['all', 'hardened'].map(id => ({ id, name: id, builtin: true })),
          server: 'test', preset: 'all',
        }
        const invoke = (_: string, args: { method: string, params?: { action: string } }) => {
          if (args.method === 'vpn.state') return Promise.resolve({ phase: 'OFF', available: false, remote: false, seconds: 0, checkMode: false, mode: 'all' })
          if (args.params?.action === 'journal') return Promise.resolve({
            entries: Array.from({ length: 50 }, (_, i) => ({ time: Date.now() - i * 1000, phase: i % 2 ? 'DENIED' : 'OFFLINE' })),
          })
          if (args.params?.action === 'preset') return Promise.resolve({
            id: 'all', builtin: true, name: 'All traffic', dns: '', default: 'proxy',
            lists: { proxy: '', direct: '', block: '' }, advanced: false, hidden: 0,
          })
          if (args.params?.action === 'applications') return Promise.resolve({
            mode: 'all', packages: [], invalid: false,
            apps: [{ name: sample, id: 'dev.test.long' }, { name: 'Maps', id: 'dev.test.maps' }],
          })
          if (args.method === 'app.info') return Promise.resolve({ singBox: '1', xray: '2' })
          if (location.search === '?empty') return Promise.resolve({ ...library, groups: [], servers: [] })
          return Promise.resolve(library)
        }
        Object.defineProperty(window, '__TAURI_INTERNALS__', { value: { invoke } })
      })
      async function fits() {
        await page.evaluate(() => document.fonts.ready)
        const clipped = await page.evaluate(() => Array.from(document.querySelectorAll<HTMLElement>(
          'main, nav, .sheet, .card, .row, button, .stack, .item, h1, h2, .stats, .group, .grow',
        )).filter(el => el.scrollWidth > el.clientWidth + 2 || el.getBoundingClientRect().right > innerWidth + 2)
          .map(el => el.tagName + '.' + el.className))
        expect(clipped).toEqual([])
      }
      for (const [width, height] of [[320, 568], [360, 780], [430, 932], [780, 360]] as const) {
        await page.setViewportSize({ width, height })
        await page.goto('/android.html?empty')
        await page.getByText(t.welcome).waitFor()
        await fits()
        await page.getByRole('button', { name: t.add }).click()
        await page.getByRole('button', { name: t.subscription, exact: true }).click()
        await page.setViewportSize({ width, height: Math.max(260, height - 315) })
        await page.locator('textarea').fill('sample')
        await page.getByRole('button', { name: t.review }).scrollIntoViewIfNeeded()
        await expect(page.getByRole('button', { name: t.review })).toBeInViewport()
        await fits()
        await page.setViewportSize({ width, height })
        await page.goto('/android.html')
        await page.getByRole('navigation').waitFor()
        if (width === 320 || width === 430) await page.addStyleTag({ content: '.daily {font-size:21px!important} .daily nav button {font-size:16px!important} .daily h1 {font-size:30px!important}' })
        for (const name of [t.home, t.servers, t.routes, t.more]) {
          await page.getByRole('navigation').getByRole('button', { name }).click()
          await fits()
        }
        const dialog = page.getByRole('dialog')
        const advanced = page.getByRole('switch', { name: t.advanced })
        if (!(await advanced.isChecked())) await advanced.click()
        await page.getByRole('button', { name: t.journal }).click()
        await dialog.getByRole('heading', { name: t.journal }).waitFor()
        await fits()
        await dialog.getByRole('button', { name: t.clearJournal }).scrollIntoViewIfNeeded()
        await dialog.getByRole('button', { name: t.close }).last().click()
        await expect(dialog).toHaveCount(0)
        await page.getByRole('button', { name: t.apps + ' ' + t.allApps }).click()
        await dialog.getByRole('button', { name: t.modes.only }).click()
        await fits()
        const done = dialog.getByRole('button', { name: t.done })
        await expect(done).toBeDisabled()
        await dialog.getByRole('searchbox').fill('maps')
        await dialog.getByRole('checkbox').check({ timeout: 3500 })
        await expect(done).toBeEnabled()
        await expect(done).toBeInViewport()
        await done.click()
        await expect(dialog).toHaveCount(0)
        await page.getByRole('navigation').getByRole('button', { name: t.routes }).click()
        await page.locator('.item .icon').first().click()
        await dialog.getByRole('heading', { name: t.editRoutes }).waitFor()
        await dialog.getByRole('group', { name: t.routeLists }).getByRole('button', { name: t.routeAction.direct }).click()
        await dialog.locator('textarea').fill('example.org\n192.0.2.1')
        await expect(dialog.getByText(t.directTraffic)).toBeVisible()
        await fits()
        const save = dialog.getByRole('button', { name: t.saveCopy })
        await save.scrollIntoViewIfNeeded()
        await expect(save).toBeInViewport()
        await dialog.getByRole('button', { name: language === 'ru' ? ru.android.cancel : en.android.cancel }).click()
        await page.getByRole('navigation').getByRole('button', { name: t.home }).click()
        await page.locator('.home .primary').click()
        await expect(dialog.getByText(t.unencrypted)).toBeVisible()
        const connect = dialog.getByRole('button', { name: t.continue })
        await expect(connect).toBeDisabled()
        await dialog.getByRole('checkbox').check()
        await expect(connect).toBeEnabled()
        await connect.scrollIntoViewIfNeeded()
        await expect(connect).toBeInViewport()
        await fits()
      }
      expect(problems).toEqual([])
    })
  })
}
