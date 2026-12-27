import { expect, test } from '@playwright/test'

import { shot } from './desktopHelpers'
import { setupSimple, throughWizard } from './firstStart'

test('the shell renders with its fonts and the system language', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Свернуть' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Закрыть' })).toBeVisible()
  // The title bar mounts before the wizard requests its heading and step fonts.
  await expect(page.getByRole('heading', { name: 'Выберите режим интерфейса' })).toBeVisible()
  const loaded = () => page.evaluate(() =>
    [...document.fonts].filter((font) => font.status === 'loaded').map((font) => font.family.replaceAll('"', '')),
  )
  await expect.poll(loaded).toEqual(expect.arrayContaining(['Onest', 'Unbounded', 'JetBrains Mono']))
})

test('a first start goes through the wizard to the servers', async ({ page }) => {
  await page.goto('/')
  await setupSimple(page, (name) => shot(page, name))
  await expect(page.getByTestId('server')).toHaveCount(3)
  await shot(page, 'main-off')

  await page.getByRole('button', { name: 'Проверить серверы' }).click()
  await expect(page.getByTestId('server').first()).toContainText('42 мс')
  await expect(page.getByTestId('server').nth(2)).toContainText('нет ответа')
  await page.getByTestId('server').first().getByText('42 мс', { exact: true }).hover()
  await expect(page.getByTestId('tooltip')).toContainText('HTTP-запроса через сервер')
  await shot(page, 'main-latency')
})

test('a completed setup cannot be opened through the former URL, menu or help', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Пропустить' }).click()
  await expect(page).toHaveURL(/#\/main$/)
  await page.evaluate(() => { location.hash = '/wizard/1' })
  await expect(page).toHaveURL(/#\/main$/)
  await expect(page.getByTestId('wizard-mode-simple')).toHaveCount(0)
  await page.getByRole('button', { name: 'Меню', exact: true }).click()
  await expect(page.getByRole('menu')).toBeVisible()
  await expect(page.getByText(/Быстрая настройка/)).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Помощь', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Помощь' })).toBeVisible()
  await expect(page.getByText(/Быстрая настройка/)).toHaveCount(0)
})

test('the empty list in simple mode explains how to add a single server', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Пропустить' }).click()
  await page.getByLabel('Ссылка подписки').fill('trojan://p@tr.example.com:443#Home')
  await page.getByLabel('Ссылка подписки').press('Enter')
  await expect(page.getByTestId('link-failure')).toHaveText(
    'Это ссылка на один сервер, а не подписка. Серверы вручную добавляются в расширенном режиме.',
  )
  await shot(page, 'main-empty-single')
})

test('a clipboard read failure keeps the typed subscription and allows manual entry', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Пропустить' }).click()
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }))
  const input = page.getByLabel('Ссылка подписки')
  await input.fill('https://sub.example.com/u/8f3a2c')
  await page.getByRole('button', { name: 'Вставить', exact: true }).click()
  await expect(page.getByTestId('link-failure')).toContainText('Не удалось прочитать буфер обмена')
  await expect(input).toHaveValue('https://sub.example.com/u/8f3a2c')
  await input.press('Enter')
  await expect(page.getByTestId('server')).toHaveCount(3)
})

test('copying a subscription on either screen leaves its address hidden', async ({ page }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await throughWizard(page)
  const subscription = 'https://sub.example.com/u/8f3a2c'
  for (const actions of ['Действия с подпиской', 'Действия с группой']) {
    await page.evaluate(() => navigator.clipboard.writeText(''))
    await page.getByRole('button', { name: actions }).click()
    await page.getByRole('menuitem', { name: 'Скопировать ссылку', exact: true }).click()
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(subscription)
    await expect(page.locator('body')).not.toContainText('/u/8f3a2c')
    if (actions === 'Действия с подпиской') {
      await page.getByRole('button', { name: 'Меню' }).click()
      await page.getByTestId('segment-advanced').click()
      await expect(page.getByTestId('profiles-table')).toBeVisible()
    }
  }
})

test('the message, the site and the support of a provider show with its subscription in both modes', async ({ page }) => {
  await throughWizard(page)
  // A backup of this Poros with what a provider sends: a message, its site, and a support address that is no web page.
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Резервная копия', exact: true }).click()
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const file = JSON.parse((await import('node:fs')).readFileSync(await (await saving).path(), 'utf8')) as { groups: Record<string, unknown>[] }
  Object.assign(file.groups[0]!, {
    announce: 'Плановые работы 30 ноября с 02:00 до 05:00.\nПродлите подписку заранее.',
    webPageUrl: 'https://provider.example.com/account',
    supportUrl: 'javascript:alert(1)',
  })
  await page.getByTestId('backup-file').setInputFiles({ name: 'poros-backup.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)) })
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('backup-restored')).toBeVisible()
  await page.getByRole('link', { name: 'К серверам' }).click()

  const opened = () => page.evaluate(() => (window as { porosOpenedUrls?: string[] }).porosOpenedUrls ?? [])
  await expect(page.getByTestId('group-announce')).toHaveText('Плановые работы 30 ноября с 02:00 до 05:00.\nПродлите подписку заранее.')
  await page.getByTestId('server-group').getByRole('button', { name: 'Действия с подпиской' }).click()
  // Only a web page is offered: the shell would not open the other one either.
  await expect(page.getByTestId('group-support')).toHaveCount(0)
  await shot(page, 'main-provider')
  await page.getByTestId('group-web-page').click()
  expect(await opened()).toEqual(['https://provider.example.com/account'])

  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await expect(page.getByTestId('profiles-table')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('group-announce')).toContainText('Плановые работы 30 ноября')
  await page.getByRole('button', { name: 'Действия с группой' }).click()
  await expect(page.getByTestId('group-support')).toHaveCount(0)
  await page.getByTestId('group-web-page').click()
  expect(await opened()).toEqual(['https://provider.example.com/account', 'https://provider.example.com/account'])
})

test('Help opens the installed release notes on request in both modes', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Помощь', exact: true }).click()
  const project = page.getByTestId('project-links')
  const opened = () => page.evaluate(() => (window as { porosOpenedUrls?: string[] }).porosOpenedUrls ?? [])
  await project.getByRole('button', { name: 'Документация' }).click()
  await project.getByRole('button', { name: 'Поддержка' }).click()
  await expect.poll(opened).toEqual([
    'https://github.com/tergride/poros/blob/main/README.ru.md',
    'https://github.com/tergride/poros/issues',
  ])
  const updates = page.getByTestId('updates')
  await updates.getByRole('button', { name: 'Что нового' }).click()
  const notes = page.getByRole('dialog', { name: 'Что нового' })
  await expect(notes.getByRole('article')).toContainText('Первый выпуск Poros')
  await expect(notes).toContainText('Установлена')
  await shot(page, 'release-notes')
  await page.keyboard.press('Tab')
  await expect(notes.getByRole('region')).toBeFocused()
  await page.keyboard.press('End')
  await expect(notes.getByRole('paragraph').last()).toBeInViewport({ ratio: 1 })
  await page.keyboard.press('Escape')
  await expect(notes).toBeHidden()
  await expect(updates).toContainText('Текущая версия: 0.1.0.')

  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  await page.locator('a[href="#/adv/settings/look"]').click()
  await page.getByRole('combobox', { name: 'Язык' }).click()
  await page.getByRole('option', { name: 'English' }).click()
  await page.locator('a[href="#/adv/settings/help"]').click()
  await project.getByRole('button', { name: 'Documentation' }).click()
  await expect.poll(async () => (await opened()).at(-1)).toBe('https://github.com/tergride/poros#readme')
  await updates.getByRole('button', { name: "What's new" }).click()
  const english = page.getByRole('dialog', { name: "What's new" })
  await expect(english.getByRole('article')).toContainText('The first release of Poros')
  await expect(english).not.toContainText('Первый выпуск')
  await shot(page, 'adv-release-notes-en')
  await english.getByRole('button', { name: 'Close' }).click()
  await expect(english).toBeHidden()
})

test('an update is checked from the menu, downloaded and offered over the servers', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Проверить обновления' }).click()
  await expect(page.getByTestId('updates')).toContainText('Версия 0.1.1 загружена и готова к установке.')
  await expect(page.getByTestId('updates').getByRole('button', { name: 'Перезапустить и обновить' })).toBeVisible()
  await expect(page.getByText('Проверять обновления автоматически')).toBeVisible()
  await shot(page, 'settings-help-ready')
  // Without a connection the update installs at once, without a question.
  await page.getByTestId('updates').getByRole('button', { name: 'Перезапустить и обновить' }).click()
  await expect(page.getByRole('dialog', { name: 'Сначала отключитесь' })).toBeHidden()

  await page.getByRole('link', { name: 'К серверам' }).click()
  await expect(page.getByTestId('update-ready')).toHaveText(/Готово обновление Poros 0\.1\.1\./)
  await expect(page.getByTestId('update-ready')).not.toContainText('Перед установкой')
  const notes = page.getByRole('dialog', { name: 'Что нового' })
  await expect(notes).toBeHidden()
  await page.getByTestId('update-ready').getByRole('button', { name: 'Что нового' }).click()
  const releases = notes.getByRole('article')
  await expect(releases.first()).toContainText('Poros 0.1.1')
  await expect(releases.first()).toContainText('Готова к установке')
  await expect(releases.first().locator('code').last()).toHaveText('1.14.1')
  await expect(releases.nth(1)).toContainText('Poros 0.1.0')
  await shot(page, 'update-release-notes')
  await page.keyboard.press('Escape')
  await expect(notes).toBeHidden()
  await expect(page.getByTestId('update-ready')).toBeVisible()
  await page.getByTestId('system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('update-ready')).toContainText('Перед установкой нажмите «Стоп».')
  await shot(page, 'main-update-ready')
  const install = page.getByTestId('update-ready').getByRole('button', { name: 'Перезапустить и обновить' })
  await install.click()
  const notice = page.getByRole('dialog', { name: 'Сначала отключитесь' })
  await expect(notice).toContainText('Во время установки Kill switch не действует.')
  await expect(notice.getByRole('button', { name: 'Перезапустить и обновить' })).toHaveCount(0)
  await shot(page, 'main-update-disconnect')
  await page.getByTestId('update-dismiss').click()
  await expect(notice).toBeHidden()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('stop').click()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
  await expect(page.getByTestId('update-ready')).not.toContainText('Перед установкой')
  await install.click()
  await expect(notice).toBeHidden()
  await page.getByTestId('update-ready').getByRole('button', { name: 'Позже' }).click()
  await expect(page.getByTestId('update-ready')).toBeHidden()
})
