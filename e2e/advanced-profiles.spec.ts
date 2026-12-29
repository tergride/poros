import { type Page, expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'

async function delayCall(page: Page, target: string) {
  await page.evaluate(async (target) => {
    const path = '/src/platform/index.ts'
    const { useCore } = await import(path) as typeof import('../src/platform')
    const core = await useCore()
    const call = core.call.bind(core)
    core.call = async (method, ...params) => {
      if (method === target) {
        core.call = call
        await new Promise<void>((resolve) => window.addEventListener('finish-read', () => resolve(), { once: true }))
      }
      return call(method, ...params)
    }
  }, target)
  return () => page.evaluate(() => window.dispatchEvent(new Event('finish-read')))
}

test('a large list keeps the whole selection and reaches offscreen rows in both modes', async ({ page }) => {
  await toAdvanced(page)
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  const links = Array.from({ length: 1000 }, (_, i) => `trojan://p@node${i}.example.com:443#Profile${i}`)
  await page.getByTestId('import-text').fill(links.join('\n'))
  await page.getByTestId('import-add').click()
  await page.getByTestId('group-item').nth(1).click()
  const rows = page.getByTestId('profile-row')
  await expect(page.getByTestId('profiles-table')).toHaveAttribute('aria-rowcount', '1001')
  await expect(rows.first()).toContainText('Profile0')
  expect(await rows.count()).toBeLessThan(80)
  await rows.first().click()
  await page.keyboard.press('Shift+End')
  await expect(page.getByTestId('bulk-bar')).toContainText('1000')
  await expect(rows.last()).toContainText('Profile999')
  await expect(rows.last()).toBeInViewport()
  await page.keyboard.press('Home')
  await expect(rows.first()).toContainText('Profile0')
  await expect(rows.first()).toHaveAttribute('aria-selected', 'true')
  await page.getByLabel('Поиск профилей').fill('Profile978')
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toContainText('Profile978')
  await page.getByLabel('Поиск профилей').clear()
  await expect(rows.first()).toContainText('Profile0')
  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  const servers = page.getByTestId('server')
  await expect(servers.first()).toBeVisible()
  expect(await servers.count()).toBeLessThan(100)
  await page.locator('[data-row-viewport]').evaluate((el) => (el.scrollTop = el.scrollHeight))
  await expect(servers.last()).toContainText('Profile999')
  await expect(servers.last()).toBeInViewport()
  await page.getByLabel('Найти сервер').fill('Profile893')
  await expect(servers).toHaveCount(1)
  await expect(servers.first()).toContainText('Profile893')
})

test('a pending update stays visible while navigating and does not block the rest of the window', async ({ page }) => {
  await toAdvanced(page)
  const finish = await delayCall(page, 'subscriptions.update')
  const button = page.getByRole('button', { name: 'Обновить', exact: true })
  await button.click()
  await expect(button).toBeDisabled()
  await page.getByTestId('rail-settings').click()
  await expect(page.getByTestId('allow-lan')).toBeEnabled()
  await page.getByTestId('rail-profiles').click()
  await expect(button).toBeDisabled()
  await finish()
  await expect(button).toBeEnabled()
})

test('the editor opens during a slow read and a cancelled read cannot replace another profile', async ({ page }) => {
  await toAdvanced(page)
  const finish = await delayCall(page, 'servers.get')
  const rows = page.getByTestId('profile-row')
  await rows.first().click({ button: 'right' })
  await page.getByTestId('edit-profile').click()
  await expect(page.getByRole('dialog').getByRole('status')).toHaveCSS('opacity', '1')
  await expect(page.getByTestId('profile-save')).toBeDisabled()
  await shot(page, 'profile-loading')
  await page.getByTestId('profile-cancel').click()
  await rows.nth(1).click({ button: 'right' })
  await page.getByTestId('edit-profile').click()
  await expect(page.getByTestId('profile-type')).toBeVisible()
  const name = page.getByRole('dialog').locator('input').first()
  const value = await name.inputValue()
  await finish()
  await expect(name).toHaveValue(value)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('the profiles select as a list of Windows and act on the selection', async ({ page }) => {
  await toAdvanced(page)
  const rows = page.getByTestId('profile-row')
  await expect(rows).toHaveCount(3)
  await rows.nth(0).click()
  await rows.nth(2).click({ modifiers: ['Shift'] })
  await expect(page.getByTestId('bulk-bar')).toContainText('Выбрано: 3')
  await rows.nth(1).click({ modifiers: ['Control'] })
  await expect(page.getByTestId('bulk-bar')).toContainText('Выбрано: 2')
  await shot(page, 'adv-profiles-selected')

  // The right button keeps the selection for its menu.
  await rows.nth(0).click({ button: 'right' })
  await expect(page.getByRole('menu')).toContainText('Выбрано: 2')
  await page.getByRole('menuitem', { name: 'Клонировать' }).click()
  await expect(rows).toHaveCount(5)

  // Outside the selection it takes the row, and Delete removes it after a yes.
  await rows.nth(4).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Удалить' }).click()
  await page.getByTestId('remove-profiles').click()
  await expect(rows).toHaveCount(4)

  await page.getByRole('button', { name: 'Тесты' }).click()
  await page.getByRole('menuitem', { name: 'Проверить задержку группы' }).click()
  await expect(rows.first()).toContainText('42 мс')
  await page.getByRole('button', { name: 'Очистка' }).click()
  await page.getByRole('menuitem', { name: 'Удалить недоступные' }).click()
  await expect(rows).toHaveCount(3)
})

test('moving to a new group uses its ID even if the source has the same name', async ({ page }) => {
  await toAdvanced(page)
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  await page.getByTestId('import-text').fill('trojan://p@one.example.com:443#First')
  await page.getByTestId('import-add').click()
  const groups = page.getByTestId('group-item')
  const rows = page.getByTestId('profile-row')
  await groups.nth(1).click()
  await expect(page.getByTestId('group-title')).toHaveText('Мои серверы')
  await rows.first().click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Переместить в группу…' }).click()
  await page.getByPlaceholder('Название группы').fill('Мои серверы')
  await page.getByTestId('move-apply').click()
  await expect(groups).toHaveCount(3)
  await expect(rows).toHaveCount(0)
  await groups.nth(2).click()
  await expect(rows).toHaveCount(1)
  await expect(rows).toContainText('First')
})

test('multiple files from the system picker keep their order in one manual group', async ({ page }) => {
  await toAdvanced(page)
  await page.getByRole('button', { name: 'Импорт' }).click()
  const choosing = page.waitForEvent('filechooser')
  await page.getByRole('menuitem', { name: 'Из файлов…' }).click()
  await (await choosing).setFiles(['First', 'Second'].map((name) => ({
    name: name + '.txt', mimeType: 'text/plain', buffer: Buffer.from('trojan://demo@server.invalid:443#' + name),
  })))
  const groups = page.getByTestId('group-item')
  await expect(groups).toHaveCount(2)
  await groups.nth(1).click()
  await expect(page.getByTestId('profile-row')).toContainText(['First', 'Second'])
})

test('profiles come from a pasted text and a link, into a group of the user', async ({ page }) => {
  await toAdvanced(page)
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  await page.getByTestId('import-text').fill('trojan://p@one.example.com:443#One\ntrojan://p@two.example.com:443#Two')
  await page.getByTestId('import-add').click()
  await expect(page.getByTestId('notice')).toContainText('Добавлено: 2 сервера.')
  await expect(page.getByTestId('group-item')).toHaveCount(2)
  await page.getByTestId('group-item').nth(1).click()
  await expect(page.getByTestId('group-title')).toHaveText('Мои серверы')
  await expect(page.getByTestId('profile-row')).toHaveCount(2)

  const encode = (text: string) => Buffer.from(text).toString('base64url')
  const server = { type: 'trojan', name: 'Home', server: 'de.example.com', server_port: 443, trojan: { password: 'p' } }
  await page.evaluate(
    (detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })),
    [`poros://add/${encode(JSON.stringify(server))}`],
  )
  const ask = page.getByRole('dialog', { name: 'Добавить сервер из ссылки?' })
  await expect(ask).toContainText('de.example.com:443')
  await shot(page, 'adv-link-server')
  await page.getByTestId('link-add').click()
  await expect(page.getByTestId('profile-row')).toHaveCount(3)

  // A link to the subscription Poros has: «Show» selects its group.
  await page.evaluate(
    (detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })),
    [`poros://addsub/${encode('https://sub.example.com/u/8f3a2c')}`],
  )
  const known = page.getByRole('dialog', { name: 'Подписка уже добавлена' })
  await expect(known).toContainText('Подписка «sub.example.com» уже есть в Poros.')
  await shot(page, 'adv-link-known')
  await known.getByTestId('known-show').click()
  await expect(known).toBeHidden()
  await expect(page.getByTestId('group-title')).toHaveText('sub.example.com')
})

test('the group editor keeps the address and the updates of a subscription', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('edit-group').click()
  const editor = page.getByRole('dialog', { name: 'Группа' })
  const address = editor.getByTestId('group-url')
  await expect(address).toHaveValue('')
  await expect(address).toHaveAttribute('placeholder', 'sub.example.com')
  await shot(page, 'adv-group-link-hidden')
  await editor.getByTestId('group-url-show').click()
  await expect(address).toHaveValue('https://sub.example.com/u/8f3a2c')
  await editor.getByTestId('group-url-show').click()
  await expect(address).toHaveValue('')

  await editor.getByRole('tab', { name: 'Запрос' }).click()
  await editor.getByTestId('group-address').fill('104.16.1.1')
  await editor.getByRole('tab', { name: 'Обновление' }).click()
  await editor.getByTestId('group-test').click()
  await shot(page, 'adv-group-editor')
  await editor.getByTestId('group-save').click()
  await expect(editor).toBeHidden()

  await page.getByTestId('edit-group').click()
  await expect(address).toHaveValue('')
  await editor.getByRole('tab', { name: 'Запрос' }).click()
  await expect(editor.getByTestId('group-address')).toHaveValue('104.16.1.1')
})
