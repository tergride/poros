import { type Page, expect, test } from '@playwright/test'

import { dialogByKeyboard, keyboardProblems, recordFocus, tabAround, tabTo } from './keyboard'

test.beforeEach(async ({ page }) => {
  await page.addInitScript(recordFocus)
})

// A radio checks on an arrow only while the key is still down, as a person holds it for a moment.
const held = { delay: 50 }

/** Opens a menu with the keyboard and reaches an item by the arrows. */
async function menuItem(page: Page, key: 'Enter' | 'Shift+F10', name: string): Promise<void> {
  // Moving the pointer after the opening key can cancel the menu's keyboard focus.
  await page.mouse.move(0, 0)
  await page.keyboard.press(key)
  const item = page.getByRole('menuitem', { name })
  await expect(item).toBeVisible()
  await expect(page.locator('[role="menu"]:focus-within').filter({ has: item })).toBeVisible()
  for (let i = 0; i < 20 && !(await item.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press('ArrowDown')
  await expect(item).toBeFocused()
  await page.keyboard.press('Enter')
}

test('the keyboard check finds what Tab misses and a focus that does not show', async ({ page }) => {
  await page.setContent(`
    <button>reached</button>
    <button style="outline: none">no ring</button>
    <div style="cursor: pointer">clicked only</div>
    <button tabindex="-1">skipped</button>
    <div role="radiogroup"><button role="radio" tabindex="0">one</button><button role="radio" tabindex="-1">two</button></div>
    <input type="file" style="display: none">`)
  await page.evaluate(recordFocus)
  expect(await keyboardProblems(page, 'sample')).toEqual([
    'sample: the focus does not show on <button> «no ring»',
    'sample: Tab does not reach <div> «clicked only»',
    'sample: Tab does not reach <button> «skipped»',
  ])
})

async function throughWizardByKeyboard(page: Page, checked: boolean): Promise<void> {
  const around = (name: string) => (checked ? tabAround(page, name) : Promise.resolve())
  const next = page.getByRole('button', { name: 'Далее' })
  await page.goto('/')
  await expect(page.getByTestId('wizard-mode-simple')).toBeVisible()
  await around('wizard-1')
  // The mode is a group of radios: the arrows pick the other one and come back.
  const simple = page.getByTestId('wizard-mode-simple').getByRole('radio')
  await tabTo(page, simple)
  await page.keyboard.press('ArrowRight', held)
  await expect(page.getByTestId('wizard-mode-advanced').getByRole('radio')).toBeChecked()
  await page.keyboard.press('ArrowLeft', held)
  await expect(simple).toBeChecked()
  await tabTo(page, next)
  await page.keyboard.press('Enter')

  const links = page.getByTestId('wizard-links')
  await expect(links).toBeVisible()
  await around('wizard-2')
  await tabTo(page, links)
  await page.keyboard.press('Space')
  await expect(links).not.toBeChecked()
  await page.keyboard.press('Space')
  await expect(links).toBeChecked()
  await tabTo(page, page.getByRole('button', { name: 'Готово' }))
  await page.keyboard.press('Enter')

  const link = page.getByLabel('Ссылка подписки')
  await expect(link).toBeVisible()
  await around('main-empty')
  await tabTo(page, link)
  await page.keyboard.type('https://sub.example.com/u/8f3a2c')
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('portal-server')).toHaveText('Germany')
}

test('the simple mode: the wizard, Start and Stop, the dialogs and the settings', async ({ page }) => {
  test.setTimeout(180_000)
  await throughWizardByKeyboard(page, true)
  await tabAround(page, 'main')

  // The first Start asks for the modes: Escape leaves the question, then choose System.
  const start = page.getByTestId('start')
  await tabTo(page, start)
  await page.keyboard.press('Enter')
  const modes = page.getByRole('dialog', { name: 'Как пускать трафик через сервер' })
  await dialogByKeyboard(page, modes, 'dialog-modes')
  await tabTo(page, start)
  await page.keyboard.press('Enter')
  await expect(modes).toBeVisible()
  await tabTo(page, modes.getByRole('radio', { checked: true }))
  await page.keyboard.press('Home')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Space')
  await expect(page.getByTestId('modes-system')).toBeChecked()
  await tabTo(page, page.getByTestId('modes-connect'))
  await page.keyboard.press('Enter')
  const portal = page.getByTestId('portal')
  await expect(portal).toHaveAttribute('data-state', 'running')
  // Stop and Start again, the remembered modes connect at once: the focus stays where the button changes, so Enter
  // goes on toggling.
  await tabTo(page, page.getByTestId('stop'))
  await page.keyboard.press('Enter')
  await expect(portal).toHaveAttribute('data-state', 'idle')
  await expect(start).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(portal).toHaveAttribute('data-state', 'running')
  await expect(page.getByTestId('stop')).toBeFocused()
  await tabAround(page, 'main-connected')

  await tabTo(page, page.getByTestId('portal-ip'))
  await page.keyboard.press('Enter')
  await dialogByKeyboard(page, page.getByRole('dialog', { name: 'IP и DNS' }), 'dialog-ip')

  // An update downloaded while connected asks before the restart.
  await tabTo(page, page.getByRole('button', { name: 'Меню' }))
  await menuItem(page, 'Enter', 'Проверить обновления')
  await expect(page.getByTestId('updates')).toContainText('Версия 0.1.1 загружена и готова к установке.')
  await tabTo(page, page.getByRole('link', { name: 'К серверам' }))
  await page.keyboard.press('Enter')
  await tabTo(page, page.getByTestId('update-ready').getByRole('button', { name: 'Перезапустить и обновить' }))
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('update-dismiss')).toBeFocused()
  await dialogByKeyboard(page, page.getByRole('dialog', { name: 'Сначала отключитесь' }), 'dialog-update')

  await tabTo(page, page.getByTestId('mode-chip'))
  await page.keyboard.press('Enter')
  await dialogByKeyboard(page, page.getByRole('dialog', { name: 'Перейти в расширенный режим?' }), 'dialog-mode')

  // Every page of the settings from its link.
  await tabTo(page, page.getByTestId('portal-settings'))
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/settings\/conn$/)
  const pages = await page.locator('a[href^="#/settings/"]').evaluateAll((links) => links.map((a) => a.getAttribute('href')!))
  expect(pages).toContain('#/settings/backup')
  for (const href of pages) {
    await tabTo(page, page.locator(`a[href="${href}"]`))
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(new RegExp(`${href}$`))
    await tabAround(page, href.slice(2).replace('/', '-'))
  }

  // A setting changed under the running connection waits for its restart.
  await tabTo(page, page.locator('a[href="#/settings/conn"]'))
  await page.keyboard.press('Enter')
  await tabTo(page, page.getByTestId('allow-lan'))
  await page.keyboard.press('Space')
  await tabTo(page, page.getByTestId('restart-chip'))
  await page.keyboard.press('Enter')
  await dialogByKeyboard(page, page.getByRole('dialog', { name: 'Настройки не применены' }), 'dialog-restart')

  // A backup made and chosen again by the keyboard; the chooser of Windows is Playwright's here.
  await tabTo(page, page.locator('a[href="#/settings/backup"]'))
  await page.keyboard.press('Enter')
  await tabTo(page, page.getByTestId('backup-create'))
  const saving = page.waitForEvent('download')
  await page.keyboard.press('Enter')
  const file = await (await saving).path()
  await tabTo(page, page.getByTestId('backup-choose'))
  const choosing = page.waitForEvent('filechooser')
  // On the button itself: on a busy run of all the tests the key once went elsewhere and no chooser opened.
  await page.getByTestId('backup-choose').press('Enter')
  await (await choosing).setFiles(file)
  await dialogByKeyboard(page, page.getByRole('dialog', { name: 'Восстановить из копии?' }), 'dialog-restore')
})

test('the advanced mode: the rail, the tabs, the settings and the table of profiles', async ({ page }) => {
  test.setTimeout(180_000)
  await throughWizardByKeyboard(page, false)
  await tabTo(page, page.getByTestId('mode-chip'))
  await page.keyboard.press('Enter')
  await tabTo(page, page.getByTestId('mode-switch'))
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/profiles$/)

  for (const section of ['profiles', 'connections', 'routing', 'logs', 'stats', 'tools', 'settings']) {
    await tabTo(page, page.getByTestId(`rail-${section}`))
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(new RegExp(`#/adv/${section}`))
    await tabAround(page, `adv-${section}`)
  }

  // The tabs of a section go by the arrows.
  await tabTo(page, page.getByTestId('rail-routing'))
  await page.keyboard.press('Enter')
  await tabTo(page, page.getByRole('tab', { name: 'Пресеты и правила' }))
  await page.keyboard.press('ArrowRight')
  await expect(page).toHaveURL(/#\/adv\/routing\/endpoints$/)
  await tabAround(page, 'adv-routing-endpoints')
  await tabTo(page, page.getByRole('tab', { name: 'Конечные точки' }), true)
  await page.keyboard.press('ArrowRight')
  await expect(page).toHaveURL(/#\/adv\/routing\/warp$/)
  await tabAround(page, 'adv-routing-warp')
  await tabTo(page, page.getByRole('tab', { name: 'WARP' }), true)
  await page.keyboard.press('ArrowRight')
  await expect(page).toHaveURL(/#\/adv\/routing\/common$/)
  await tabAround(page, 'adv-routing-common')

  await tabTo(page, page.getByTestId('rail-settings'))
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/settings\/conn$/)
  const pages = await page.locator('a[href^="#/adv/settings/"]').evaluateAll((links) => links.map((a) => a.getAttribute('href')!))
  expect(pages).toContain('#/adv/settings/hotkeys')
  for (const href of pages) {
    await tabTo(page, page.locator(`a[href="${href}"]`))
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(new RegExp(`${href}$`))
    await tabAround(page, href.slice(2).replaceAll('/', '-'))
  }

  // The table of profiles as a list of Windows: the arrows, Shift, Home and End select, the menu key opens its menu,
  // Enter connects.
  await tabTo(page, page.getByTestId('rail-profiles'))
  await page.keyboard.press('Enter')
  const rows = page.getByTestId('profile-row')
  await tabTo(page, page.getByTestId('profiles-table').locator('xpath=..'))
  await page.keyboard.press('ArrowDown')
  await expect(rows.nth(0)).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('ArrowDown')
  await expect(rows.nth(1)).toHaveAttribute('aria-selected', 'true')
  await expect(rows.nth(0)).toHaveAttribute('aria-selected', 'false')
  await page.keyboard.press('Shift+ArrowDown')
  await expect(rows.nth(1)).toHaveAttribute('aria-selected', 'true')
  await expect(rows.nth(2)).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('Home')
  await expect(rows.nth(0)).toHaveAttribute('aria-selected', 'true')
  await expect(rows.nth(2)).toHaveAttribute('aria-selected', 'false')
  await page.keyboard.press('End')
  await expect(rows.nth(2)).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('Home')

  await menuItem(page, 'Shift+F10', 'QR-код и ссылка')
  await dialogByKeyboard(page, page.getByRole('dialog', { name: 'Germany' }), 'dialog-qr')

  await tabTo(page, page.getByTestId('profiles-table').locator('xpath=..'))
  await page.keyboard.press('Enter')
  await expect(page.getByRole('dialog', { name: 'Как пускать трафик через сервер' })).toBeVisible()
  await tabTo(page, page.getByRole('dialog').getByRole('radio', { checked: true }))
  await page.keyboard.press('Home')
  await page.keyboard.press('Space')
  await expect(page.getByTestId('modes-proxy')).toBeChecked()
  await tabTo(page, page.getByTestId('modes-connect'))
  await page.keyboard.press('Enter')
  const connbar = page.getByTestId('connbar')
  await expect(connbar).toHaveAttribute('data-state', 'running')
  await tabTo(page, connbar.getByTestId('stop'))
  await page.keyboard.press('Enter')
  await expect(connbar).toHaveAttribute('data-state', 'idle')
  await expect(connbar.getByTestId('start')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(connbar).toHaveAttribute('data-state', 'running')
  await expect(connbar.getByTestId('stop')).toBeFocused()
})
