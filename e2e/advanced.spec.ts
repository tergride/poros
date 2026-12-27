import { expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'
import { throughWizard } from './firstStart'

test('the mode chip moves to the advanced mode on the same screen and back', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await expect(page).toHaveURL(/#\/settings\/conn$/)

  await page.getByTestId('mode-chip').click()
  await expect(page.getByRole('dialog', { name: 'Перейти в расширенный режим?' })).toBeVisible()
  await page.getByTestId('mode-switch').click()
  // The same settings page, in the advanced frame.
  await expect(page).toHaveURL(/#\/adv\/settings\/conn$/)
  await expect(page.getByTestId('connbar')).toBeVisible()
  await expect(page.getByTestId('mode-chip')).toHaveText('Расширенный режим')
  await shot(page, 'adv-settings')

  await page.getByTestId('rail-profiles').click()
  await expect(page.getByTestId('profile-row')).toHaveCount(3)
  await page.getByTestId('rail-tools').click()
  await expect(page.getByTestId('otp-empty')).toBeVisible()
  await page.getByTestId('rail-profiles').click()
  await shot(page, 'adv-profiles')

  // A start from the connection bar, as from the portal.
  await page.getByTestId('start').click()
  // System alone: TUN would ask for rights.
  await page.getByRole('dialog').getByRole('checkbox').first().click()
  await page.getByRole('dialog').getByRole('checkbox').nth(1).click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('connbar')).toHaveAttribute('data-state', 'running')
  await expect(page.getByTestId('connbar-state')).toHaveText('Germany')

  // Back: the profiles stand for the servers, and the connection runs on.
  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  await expect(page).toHaveURL(/#\/main$/)
  await expect(page.getByTestId('portal')).toHaveAttribute('data-state', 'running')
})

test('the first start remembers the advanced mode and the startup choices without a subscription', async ({ page }) => {
  await page.goto('/')
  const advanced = page.getByTestId('wizard-mode-advanced')
  await advanced.click()
  await expect(advanced.getByRole('radio')).toBeChecked()
  await shot(page, 'wizard-mode-advanced')
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByTestId('wizard-links').click()
  await page.getByTestId('wizard-autoConnect').click()
  await page.getByRole('button', { name: 'Назад' }).click()
  await expect(advanced.getByRole('radio')).toBeChecked()
  await page.getByRole('button', { name: 'Далее' }).click()
  await expect(page.getByTestId('wizard-links')).not.toBeChecked()
  await expect(page.getByTestId('wizard-autoConnect')).not.toBeChecked()
  await page.getByRole('button', { name: 'Готово' }).click()
  await expect(page).toHaveURL(/#\/adv\/profiles$/)
  await expect(page.getByTestId('profile-row')).toHaveCount(0)
  await expect(page.getByTestId('mode-chip')).toHaveText('Расширенный режим')
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'Запуск', exact: true }).click()
  await expect(page.getByTestId('restore-connection')).not.toBeChecked()
  await expect(page.getByTestId('url-scheme-action')).toHaveText('Настроить')
})

test('unsupported desktop actions stay out of setup and shortcuts without losing saved keys', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('wizard-mode-simple')).toBeVisible()
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = { ...core.info!, screenScanSupported: false, globalHotkeysSupported: false, urlSchemeSupported: false }
    core.updates = { ...core.updates, available: false }
    await core.updateSettings({ menuKeys: { ...core.settings!.menuKeys, scanQr: 'F7', logs: 'F8' } })
  })
  await page.getByRole('button', { name: 'Далее' }).click()
  await expect(page.getByTestId('wizard-autoConnect')).toBeVisible()
  await expect(page.getByTestId('wizard-links')).toHaveCount(0)
  await page.getByRole('button', { name: 'Готово' }).click()
  await expect(page.getByLabel('Ссылка подписки')).toBeVisible()
  await expect(page.getByTestId('link-scan')).toHaveCount(0)
  await page.getByLabel('Ссылка подписки').fill('https://sub.example.com/u/8f3a2c')
  await page.getByLabel('Ссылка подписки').press('Enter')
  await expect(page.getByTestId('portal-server')).toHaveText('Germany')
  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  await page.getByRole('button', { name: 'Импорт' }).click()
  await expect(page.getByTestId('import-scan')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByTestId('rail-tools').click()
  await expect(page.getByTestId('otp-add')).toBeVisible()
  await expect(page.getByTestId('otp-scan')).toHaveCount(0)
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'Запуск', exact: true }).click()
  await expect(page.getByTestId('restore-connection')).toBeVisible()
  await expect(page.getByTestId('url-scheme-action')).toHaveCount(0)
  await page.locator('a[href="#/adv/settings/help"]').click()
  await expect(page.getByTestId('updates')).toBeVisible()
  await expect(page.getByTestId('update-beta')).toHaveCount(0)
  await page.locator('a[href="#/adv/settings/hotkeys"]').click()
  await page.getByTestId('menu-keys-open').click()
  await expect(page.getByTestId('hotkey-system')).toHaveCount(0)
  await expect(page.getByTestId('menu-key-scanQr')).toHaveCount(0)
  await expect(page.getByTestId('menu-key-wizard')).toHaveCount(0)
  await page.getByTestId('menu-keys-defaults').click()
  await page.getByTestId('menu-keys-done').click()
  await expect.poll(() => page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const keys = useCoreStore().settings!.menuKeys
    return [keys.scanQr, keys.logs]
  })).toEqual(['F7', ''])
})

test('the search, Ctrl+K, opens settings, profiles and presets', async ({ page }) => {
  await toAdvanced(page)
  await page.keyboard.press('Control+KeyK')
  const palette = page.getByTestId('palette')
  await expect(palette).toBeVisible()
  await expect(palette.getByTestId('palette-item').first()).toHaveText('Новый профиль')
  await page.getByTestId('palette-input').fill('strict')
  await expect(palette.getByTestId('palette-item').first()).toContainText('Strict Route')
  await shot(page, 'adv-palette')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/settings\/tun$/)
  await expect(palette).toBeHidden()

  // A setting low on its page: the page scrolls to it.
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('path mtu')
  await expect(palette.getByTestId('palette-item').first()).toContainText('Disable Path MTU Discovery')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/settings\/protocols$/)
  await expect(page.getByText('Disable Path MTU Discovery', { exact: true })).toBeInViewport()

  // A profile by its address: its row is selected in «Profiles».
  await page.getByTestId('rail-search').click()
  await page.getByTestId('palette-input').fill('nl.example')
  await expect(palette.getByTestId('palette-item')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/profiles$/)
  await expect(page.locator('[data-testid="profile-row"][aria-selected="true"]')).toContainText('Netherlands')

  // A preset by a word of its name, a click on it.
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('весь трафик')
  await palette.getByTestId('palette-item').filter({ hasText: 'Весь трафик' }).click()
  await expect(page).toHaveURL(/#\/adv\/routing\/rules\/all$/)
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('zzzz')
  await expect(palette.getByTestId('palette-empty')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(palette).toBeHidden()
})

test('«Hotkeys» records shortcuts, names the wrong ones, and the window and Windows act on them', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.locator('a[href="#/adv/settings/hotkeys"]').click()
  const system = page.getByTestId('hotkey-system')
  await system.getByTestId('key-recorder').click()
  await expect(system.getByTestId('key-recorder')).toHaveText('Нажмите сочетание…')
  await page.keyboard.press('Control+Alt+KeyY')
  await expect(system.getByTestId('key-recorder')).toHaveText('Ctrl+Alt+Y')
  // No modifier, and the keys of another action, are named.
  const show = page.getByTestId('hotkey-show')
  await show.getByTestId('key-recorder').click()
  await page.keyboard.press('KeyP')
  await expect(show.getByTestId('hotkey-problem')).toHaveText('Нужен Ctrl, Alt, Shift или Win.')
  await show.getByTestId('key-recorder').click()
  await page.keyboard.press('Control+Alt+KeyY')
  await expect(show.getByTestId('hotkey-problem')).toHaveText('Это сочетание уже у «System вкл/выкл».')
  await show.getByTestId('key-clear').click()
  await expect(show.getByTestId('hotkey-problem')).toHaveCount(0)

  // The window's own: F7 for the log, Ctrl+K twice is refused.
  await page.getByTestId('menu-keys-open').click()
  const logs = page.getByTestId('menu-key-logs')
  await logs.getByTestId('key-recorder').click()
  await page.keyboard.press('F7')
  const startStop = page.getByTestId('menu-key-startStop')
  await startStop.getByTestId('key-recorder').click()
  await page.keyboard.press('Control+KeyK')
  await expect(startStop.getByTestId('menu-key-problem')).toHaveText('Это сочетание уже у «Поиск».')
  await expect(page.getByTestId('menu-keys-done')).toBeDisabled()
  await shot(page, 'adv-menu-keys')
  await startStop.getByTestId('key-clear').click()
  await page.getByTestId('menu-keys-done').click()
  await shot(page, 'adv-hotkeys')
  // The window's own apply on Done, the shortcuts of Windows on Apply of their card.
  await page.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)

  await page.getByTestId('rail-profiles').click()
  await page.getByTestId('profiles-table').click()
  await page.keyboard.press('F7')
  await expect(page).toHaveURL(/#\/adv\/logs$/)
  await page.getByTestId('rail-profiles').click()
  await page.getByRole('button', { name: 'Импорт' }).click()
  await expect(page.getByRole('menuitem', { name: 'Из буфера обмена' })).toContainText('Ctrl+V')
  await page.keyboard.press('Escape')

  // A shortcut of Windows: System comes on as from the tray.
  await expect(page.getByTestId('system')).toHaveAttribute('aria-checked', 'false')
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('poros-hotkey', { detail: 'system' })))
  await expect(page.getByTestId('system')).toHaveAttribute('aria-checked', 'true')
})
