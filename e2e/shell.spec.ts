import { type Page, expect, test } from '@playwright/test'

import { setupSimple, throughWizard } from './firstStart'

// The simple mode against the core in memory: a first start through the wizard, then the main screen, the dialogs
// around Start and the settings. Screenshots go to test-results/shots for a look.

const shot = (page: Page, name: string) =>
  page.screenshot({ path: `test-results/shots/${name}.png`, animations: 'disabled' })

test('macOS requires explicit PF consent and marks the pending block', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = {
      ...core.info!, canElevate: false, networkHelper: 'ready', pfReset: 'required',
      tunRequiresElevation: false, tunStrictRouteSupported: false, nativeGuard: false,
      windowsFirewallPrompt: false, systemProxyWinInet: false,
    }
  })
  const toggle = page.getByTestId('pf-reset')
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect(page.getByTestId('confirm-pf-reset')).toBeVisible()
  await expect(page.getByRole('dialog')).toContainText('для всех программ и пользователей')
  await shot(page, 'mac-pf-consent')
  await page.keyboard.press('Escape')
  await expect(toggle).not.toBeChecked()
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = { ...core.info!, helperGuard: true, pfReset: 'allowed' }
    core.settings = { ...core.settings!, tun: true }
    core.killSwitch = { ...core.killSwitch, activating: true }
  })
  await expect(toggle).toBeChecked()
  await expect(toggle).toBeDisabled()
  await expect(page.getByTestId('helper-remove')).toBeDisabled()
  await expect(page.getByTestId('guard-activating')).toContainText('Включение защиты')
  await shot(page, 'mac-pf-activating')
})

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

test('the address of the local proxy says what it is and copies its links', async ({ page }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await throughWizard(page)
  // Without TUN and System the hint names the proxy; its address opens the dialog.
  await page.getByTestId('portal-proxy').click()
  const dialog = page.getByRole('dialog', { name: 'Локальный прокси' })
  await expect(dialog).toContainText('Подключаться может только этот компьютер')
  await dialog.getByTestId('proxy-socks5').click()
  await expect(dialog.getByTestId('proxy-socks5')).toContainText('Скопировано')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('socks5://127.0.0.1:2090')
  await shot(page, 'main-proxy')
  await dialog.getByTestId('proxy-http').click()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('http://127.0.0.1:2090')
})

test('the local proxy opens from the app menu and «Connection» with System on and in the advanced mode', async ({ page }) => {
  await throughWizard(page)
  const dialog = page.getByRole('dialog', { name: 'Локальный прокси' })
  // With System the hint names no proxy: the menu and the settings still open it.
  await page.getByTestId('system').click()
  await expect(page.getByTestId('portal-proxy')).toHaveCount(0)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('menu-proxy').click()
  await expect(dialog).toContainText('http://127.0.0.1:2090')
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()

  await page.getByTestId('portal-settings').click()
  await expect(page.getByTestId('kill-switch')).toBeVisible()
  await expect(page.getByText('127.0.0.1:2090 — HTTP и SOCKS5 на одном порту')).toBeVisible()
  await page.getByTestId('conn-proxy').click()
  await expect(dialog).toBeVisible()
  await shot(page, 'settings-conn-proxy')
  await page.keyboard.press('Escape')

  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  await expect(page).toHaveURL(/#\/adv\/settings\/conn$/)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('menu-proxy').click()
  await expect(dialog).toContainText('socks5://127.0.0.1:2090')
})

test('a legacy backup replaces Always with While connected and explains the change once', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Резервная копия', exact: true }).click()
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const file = JSON.parse((await import('node:fs')).readFileSync(await (await saving).path(), 'utf8')) as {
    settings: { killSwitch: string; onboardingDone?: boolean }
  }
  delete file.settings.onboardingDone
  file.settings.killSwitch = 'always'
  await page.getByTestId('backup-file').setInputFiles({ name: 'backup.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)) })
  await expect(page.getByTestId('kill-switch-migration')).toHaveCount(0)
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('kill-switch-migration')).toContainText('До подключения')
  await shot(page, 'settings-kill-switch-migration')
  await page.getByTestId('kill-switch-ack').click()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  await expect(page.getByTestId('segment-connected')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('kill-switch-migration')).toHaveCount(0)
  await page.evaluate(() => { location.hash = '/' })
  await expect(page.getByTestId('portal')).toBeVisible()
  await expect(page.getByTestId('wizard-mode-simple')).toHaveCount(0)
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

test('the first Start asks what to turn on, and TUN asks for rights', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await expect(page.getByRole('dialog', { name: 'Как пускать трафик через сервер' })).toBeVisible()
  await shot(page, 'main-modes')
  await page.getByRole('dialog').getByRole('checkbox').first().click()
  await page.getByRole('dialog').getByRole('checkbox').nth(1).click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('portal')).toContainText('Загрузка')
  await expect(page.getByTestId('system')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('tun')).toHaveAttribute('data-state', 'unchecked')
  await shot(page, 'main-on')

  await page.getByTestId('portal-ip').click()
  await expect(page.getByTestId('leak-verdict')).toContainText('Утечки DNS нет')
  await shot(page, 'main-ip')
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.network = {
      ...core.network,
      direct: { ...core.network.direct, ip: '', ipv6: '' },
      dns: [],
      leak: '',
      errorText: 'without the VPN: dial tcp: i/o timeout',
    }
  })
  await expect(page.getByRole('dialog')).toContainText('Не удалось узнать адрес')
  await expect(page.getByTestId('ip-address').first()).toBeVisible()
  await expect(page.getByTestId('leak-verdict')).toContainText('Проверка не определила серверы DNS')
  await expect(page.getByRole('dialog')).not.toContainText('dial tcp')
  await shot(page, 'main-ip-partial')
  await page.keyboard.press('Escape')

  await page.getByTestId('tun').click()
  await expect(page.getByRole('dialog', { name: 'Для TUN нужны права администратора' })).toBeVisible()
  await shot(page, 'main-admin')
  await page.getByTestId('admin-restart').click()
  await expect(page.getByTestId('admin-chip')).toBeVisible()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('stop').click()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
})

test('the settings open from the portal, and a list of choices picks a value', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await expect(page.getByRole('heading', { name: 'Подключение', exact: true })).toBeVisible()
  await page.getByRole('link', { name: 'Внешний вид', exact: true }).click()
  await page.getByRole('combobox', { name: 'Язык' }).click()
  await expect(page.getByRole('option', { name: 'English' })).toBeVisible()
  await shot(page, 'select-open')
  await page.getByRole('option', { name: 'English' }).click()
  await expect(page.getByRole('heading', { name: 'Appearance', exact: true })).toBeVisible()
  await expect(page.getByRole('combobox', { name: 'Language' })).toHaveText('English')

  // With large text the list still opens under its button, as the menus do.
  await page.getByRole('combobox', { name: 'Text size' }).click()
  await page.getByRole('option', { name: 'Large' }).click()
  const language = page.getByRole('combobox', { name: 'Language' })
  const button = await language.boundingBox()
  await language.click()
  const list = page.getByRole('listbox')
  await expect(list).toBeVisible()
  const opened = await list.boundingBox()
  expect(Math.abs(opened!.y - (button!.y + button!.height))).toBeLessThan(16)
  expect(Math.abs(opened!.x - button!.x)).toBeLessThan(16)
  await shot(page, 'select-open-large')
})

test('the DNS page saves the default servers and the way of names at once', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'DNS', exact: true })).toBeVisible()
  await page.getByRole('combobox', { name: 'Для трафика через сервер' }).click()
  await page.getByRole('option', { name: 'Cloudflare' }).click()
  await page.getByRole('combobox', { name: 'Для прямого трафика' }).click()
  await page.getByRole('option', { name: 'Свой…' }).click()
  const own = page.getByRole('textbox', { name: 'Для прямого трафика: свой сервер' })
  await own.fill('dns.example')
  await own.press('Enter')
  await expect(page.getByTestId('notice')).toContainText('dns.example')
  await own.fill('tls://dns.example')
  await own.press('Enter')
  await page.getByTestId('dns-routing').getByTestId('segment-proxy').click()
  await page.getByTestId('fake-ip').click()
  await shot(page, 'settings-dns')
  // The hosts file, ready answers and the rest belong to the advanced mode.
  await expect(page.getByTestId('fake-ip-exceptions')).toHaveCount(0)
  await expect(page.getByTestId('dns-answers')).toHaveCount(0)

  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  await expect(page.getByRole('combobox', { name: 'Для трафика через сервер' })).toHaveText('Cloudflare')
  await expect(own).toHaveValue('tls://dns.example')
  await expect(page.getByTestId('dns-routing').getByTestId('segment-proxy')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('fake-ip')).toHaveAttribute('data-state', 'checked')
})

test('starting minimized comes with autostart', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Запуск', exact: true }).click()
  const autostart = page.getByTestId('autostart')
  const minimized = page.getByTestId('start-minimized')
  if ((await autostart.getAttribute('data-state')) === 'checked') await autostart.click()
  await expect(minimized).toBeDisabled()
  await autostart.click()
  await expect(minimized).toBeEnabled()
  await expect(page.getByTestId('run-as-admin')).toHaveAttribute('data-state', 'unchecked')
  await expect(page.getByText('Восстанавливать подключение при запуске', { exact: true })).toBeVisible()
  await expect(page.getByText(/только если при выходе соединение было активно/)).toBeVisible()
  await shot(page, 'settings-start')
})

test('the cleanup lists what Poros left outside its folder and removes it with rights', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Запуск', exact: true }).click()
  const autostart = page.getByTestId('autostart')
  if ((await autostart.getAttribute('data-state')) !== 'checked') await autostart.click()
  await page.getByRole('link', { name: 'Помощь', exact: true }).click()
  await page.getByTestId('cleanup-open').click()
  const dialog = page.getByRole('dialog', { name: 'Удаление следов Poros' })
  await expect(dialog).toContainText('Папка с программой и данными останется')
  await expect(dialog.getByTestId('cleanup-shortcuts')).toHaveText('Ярлыки на рабочем столе и в меню «Пуск»')
  await expect(dialog.getByTestId('cleanup-networks')).toContainText('Сеть poros-net в списке сетей Windows')
  await expect(dialog).toContainText('Для отмеченных нужны права администратора')
  await shot(page, 'settings-cleanup')
  // The core of the stub gets its rights without a prompt; Poros would exit at the end, the page stays.
  await dialog.getByTestId('cleanup-run').click()
  await expect(page.getByTestId('admin-chip')).toBeVisible()
  await expect(dialog.getByTestId('cleanup-run')).toBeEnabled()
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await page.getByTestId('cleanup-open').click()
  await expect(dialog.getByTestId('cleanup-nothing')).toBeVisible()
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await page.getByRole('link', { name: 'Запуск', exact: true }).click()
  await expect(autostart).toHaveAttribute('data-state', 'unchecked')
})

test('the first Start can connect without TUN and System', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await page.getByTestId('modes-none').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('portal')).toContainText('настроенные на прокси 127.0.0.1:2090')
  await page.getByTestId('stop').click()
  await page.getByTestId('start').click()
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
})

test('a preset copy is made, saved and chosen', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await expect(page.getByRole('heading', { name: 'Пресеты', exact: true })).toBeVisible()
  await shot(page, 'settings-presets')
  // A copy asks its kind and is made at once under a free name.
  await page.getByTestId('preset-copy').first().click()
  const kind = page.getByRole('dialog', { name: 'Копия пресета «Весь трафик»' })
  await expect(kind.getByTestId('new-preset-simple')).toBeChecked()
  await shot(page, 'preset-new-kind')
  await kind.getByTestId('new-preset-create').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Весь трафик — копия')
  await expect(page.getByTestId('preset-base')).toHaveText('Копия пресета «Весь трафик»')
  await page.getByTestId('preset-name').fill('Дом')

  // One list of rules: a narrower rule rises over a wider one, a wrong value is told at once.
  await page.getByTestId('rule-new-value').fill('example.org')
  await page.getByTestId('rule-new-value').press('Enter')
  await page.getByTestId('rule-new-value').fill('https://Ads.Example.org/banner')
  await page.getByTestId('rule-add').click()
  await expect(page.getByTestId('rule-value')).toHaveCount(2)
  await expect(page.getByTestId('rule-value').first()).toHaveValue('ads.example.org')
  await page.getByTestId('rule-new-value').fill('not a site')
  await page.getByTestId('rule-add').click()
  await expect(page.getByTestId('preset-failure')).toHaveText('«not a site» — не домен.')
  await expect(page.getByTestId('rule-value')).toHaveCount(2)
  await page.getByTestId('rule-new-kind').click()
  await page.getByRole('option', { name: 'Программа', exact: true }).click()
  await page.getByTestId('rule-new-value').fill('steam')
  await page.getByTestId('rule-add').click()
  await expect(page.getByTestId('rule-value').nth(2)).toHaveValue('steam.exe')
  await expect(page.getByTestId('preset-failure')).toBeHidden()
  // A running program gives its file name, or its path to «Путь к программе», which leaves out those without one.
  await page.getByTestId('rule-new-program').click()
  const running = page.getByRole('dialog', { name: 'Запущенные программы' })
  await expect(running.getByTestId('programs-search')).toBeFocused()
  await expect(running.getByTestId('program').first()).toContainText('chrome.exe')
  await expect(running.getByTestId('program').last()).toContainText('svchost.exe')
  await expect(running).toContainText('Системные')
  await shot(page, 'preset-running-programs')
  await running.getByTestId('programs-search').fill('TELE')
  await expect(running.getByTestId('program')).toHaveCount(1)
  await running.getByTestId('programs-search').press('Enter')
  await expect(running).toBeHidden()
  await expect(page.getByTestId('rule-new-value')).toHaveValue('Telegram.exe')
  await page.getByTestId('rule-new-kind').click()
  await page.getByRole('option', { name: 'Путь к программе', exact: true }).click()
  await page.getByTestId('rule-new-program').click()
  await expect(running.getByTestId('program')).toHaveCount(7)
  await running.getByTestId('program').filter({ hasText: 'steam.exe' }).click()
  await expect(page.getByTestId('rule-new-value')).toHaveValue('C:\\Program Files (x86)\\Steam\\steam.exe')
  await shot(page, 'preset-program-path')
  await page.getByTestId('rule-new-value').fill('')
  await page.getByTestId('rule-new-kind').click()
  await page.getByRole('option', { name: 'Домен', exact: true }).click()
  await expect(page.getByTestId('rule-new-program')).toHaveCount(0)
  // Down does not take a narrower rule under a wider one.
  await page.getByTestId('rule-row').first().getByRole('button', { name: 'Вниз' }).click()
  await expect(page.getByTestId('rule-value').first()).toHaveValue('ads.example.org')
  await expect(page.getByTestId('rules')).toContainText('Локальные сети')

  await page.getByTestId('preset-default').getByTestId('segment-direct').click()
  await expect(page.getByTestId('preset-default').getByTestId('segment-direct')).toHaveAttribute('data-state', 'checked')
  await shot(page, 'preset-edit')
  await page.getByTestId('preset-save').click()
  await expect(page.getByText('На основе «Весь трафик»: 3 правила.')).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Дом' })).toBeChecked()

  // A preset from scratch, made advanced before saving: the warning says it cannot go back.
  await page.getByTestId('preset-create').click()
  await page.getByRole('dialog', { name: 'Новый пресет' }).getByTestId('new-preset-create').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Новый пресет')
  await expect(page.getByTestId('preset-base')).toHaveCount(0)
  await page.getByTestId('preset-name').fill('Работа')
  await page.getByTestId('preset-to-advanced').click()
  await expect(page.getByRole('dialog', { name: 'Сделать пресет расширенным?' })).toContainText('Вернуть пресет в простой будет нельзя.')
  await shot(page, 'preset-to-advanced')
  await page.getByTestId('to-advanced-confirm').click()
  await expect(page.getByTestId('preset-advanced')).toBeVisible()
  await expect(page.getByTestId('preset-to-advanced')).toHaveCount(0)
  await expect(page.getByTestId('rule-rest')).toContainText('Через сервер')
  await shot(page, 'preset-new')
  await page.getByTestId('preset-save').click()
  await expect(page.getByText('Свой пресет: нет правил.')).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Работа' })).toBeChecked()

  // A copy of the user's preset takes its base, rules and default; a copy of an advanced one is advanced too.
  const copyOf = async (name: string, menuShot = '') => {
    await page.getByTestId('preset').filter({ has: page.getByRole('radio', { name, exact: true }) }).getByRole('button', { name: 'Ещё' }).click()
    if (menuShot) await shot(page, menuShot)
    await page.getByRole('menuitem', { name: 'Создать копию' }).click()
    return page.getByRole('dialog', { name: `Копия пресета «${name}»` })
  }
  const home = await copyOf('Дом', 'preset-menu')
  await expect(home.getByTestId('new-preset-simple')).toBeChecked()
  await shot(page, 'preset-copy-simple')
  await home.getByTestId('new-preset-create').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Дом — копия')
  await expect(page.getByTestId('preset-base')).toHaveText('Копия пресета «Весь трафик»')
  await expect(page.getByTestId('rule-value')).toHaveCount(3)
  await expect(page.getByTestId('preset-default').getByTestId('segment-direct')).toHaveAttribute('data-state', 'checked')
  await page.getByTestId('preset-save').click()
  await expect(page.getByText('На основе «Весь трафик»: 3 правила.')).toHaveCount(2)
  const work = await copyOf('Работа')
  await expect(work.getByTestId('new-preset-simple')).toBeDisabled()
  await expect(work.getByTestId('new-preset-advanced')).toBeChecked()
  await shot(page, 'preset-copy-advanced')
  await work.getByTestId('new-preset-create').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Работа — копия')
  await expect(page.getByTestId('preset-advanced')).toBeVisible()
  await expect(page.getByTestId('preset-base')).toHaveCount(0)
  await page.getByTestId('preset-save').click()
  await expect(page.getByText('Свой пресет: нет правил.')).toHaveCount(2)

  // Leaving the editor with changes, by «Presets» or «Cancel», asks first: Esc stays, «Leave without saving» drops them,
  // «Save» saves and chooses the preset. Without changes it leaves at once.
  const unsaved = page.getByRole('dialog', { name: 'Сохранить изменения?' })
  const back = page.getByRole('button', { name: 'Пресеты', exact: true })
  const edit = async (name: string) => {
    await page.getByTestId('preset').filter({ has: page.getByRole('radio', { name, exact: true }) }).getByRole('button', { name: 'Изменить' }).click()
    await expect(page.getByTestId('preset-name')).toHaveValue(name)
  }
  await edit('Дом — копия')
  await page.getByTestId('preset-cancel').click()
  await expect(page.getByRole('radio', { name: 'Дом — копия', exact: true })).toBeVisible()
  await expect(unsaved).toBeHidden()
  await edit('Дом — копия')
  await page.getByTestId('preset-name').fill('Дача')
  await back.click()
  await expect(unsaved).toBeVisible()
  await shot(page, 'preset-unsaved')
  await page.keyboard.press('Escape')
  await expect(unsaved).toBeHidden()
  await expect(page.getByTestId('preset-name')).toHaveValue('Дача')
  await page.getByTestId('preset-cancel').click()
  await expect(unsaved).toBeVisible()
  await unsaved.getByTestId('unsaved-leave').click()
  await expect(page.getByRole('radio', { name: 'Дом — копия', exact: true })).toBeVisible()
  await edit('Дом — копия')
  await page.getByTestId('preset-name').fill('Дача')
  await back.click()
  await unsaved.getByTestId('unsaved-save').click()
  await expect(page.getByRole('radio', { name: 'Дача', exact: true })).toBeChecked()
  await expect(page.getByRole('radio', { name: 'Дом — копия', exact: true })).toHaveCount(0)

  for (const [link, heading] of [
    ['Подключение', 'Подключение'],
    ['Подписки', 'Подписки'],
    ['Запуск', 'Запуск'],
    ['Внешний вид', 'Внешний вид'],
    ['Помощь', 'Помощь'],
  ] as const) {
    await page.getByRole('link', { name: link, exact: true }).click()
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible()
    await shot(page, `settings-${link}`)
  }

  // The wizard took the poros:// links; the switch shows that and gives them up at once.
  await page.getByRole('link', { name: 'Запуск', exact: true }).click()
  const links = page.getByTestId('url-scheme')
  await expect(links).toHaveAttribute('data-state', 'checked')
  await links.click()
  await expect(links).toHaveAttribute('data-state', 'unchecked')
})

test('the lists of a preset take a pasted list, name bad lines and save with the preset', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await page.getByTestId('preset-copy').first().click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('preset-name').fill('Дом')
  await page.getByTestId('rule-new-value').fill('example.org')
  await page.getByTestId('rule-new-value').press('Enter')
  await expect(page.getByTestId('rule-value')).toHaveCount(1)
  await page.getByTestId('preset-lists').click()

  const lists = page.getByRole('dialog', { name: 'Списки пресета «Дом»' })
  const text = lists.getByTestId('lists-text')
  await expect(text).toHaveValue('suffix:example.org')
  await expect(lists.getByTestId('lists-tab-proxy')).toHaveText('Через сервер · 1')

  // A line without a colon offers the prefixes of the kinds, typing narrows them, Enter or a click puts one in.
  const prefixes = lists.getByTestId('lists-prefix')
  await text.click()
  await text.press('Control+End')
  await expect(prefixes).toHaveCount(0)
  await text.press('Enter')
  await expect(prefixes).toHaveText(['suffix:Домен', 'ip:IP или подсеть', 'processName:Программа', 'processPath:Путь к программе'])
  await text.pressSequentially('pro')
  await expect(prefixes).toHaveText(['processName:Программа', 'processPath:Путь к программе'])
  await shot(page, 'preset-lists-prefixes')
  await text.press('ArrowDown')
  await text.press('Enter')
  await expect(text).toHaveValue('suffix:example.org\nprocessPath:')
  await expect(prefixes).toHaveCount(0)
  await text.pressSequentially('C:\\Games\\game.exe')
  await text.press('Enter')
  await expect(prefixes).toHaveCount(4)
  await text.press('Escape')
  await expect(prefixes).toHaveCount(0)
  await expect(lists).toBeVisible()
  await text.pressSequentially('i')
  await prefixes.filter({ hasText: 'suffix:' }).click()
  await text.pressSequentially('example.net')
  await expect(text).toHaveValue('suffix:example.org\nprocessPath:C:\\Games\\game.exe\nsuffix:example.net')

  await lists.getByTestId('lists-help').click()
  const help = page.getByRole('dialog', { name: 'Как писать списки' })
  await expect(help.getByTestId('lists-help-kinds').locator('tbody tr')).toHaveCount(4)
  await shot(page, 'preset-lists-help')
  await page.keyboard.press('Escape')
  await expect(help).toBeHidden()
  await expect(lists).toBeVisible()

  // A wrong line keeps the height of the field, and the list of prefixes for the last line opens past the field.
  const field = (await text.boundingBox())!
  await text.fill(Array.from({ length: 30 }, (_, i) => `suffix:site${i}.example.com`).join('\n'))
  await text.press('Control+End')
  await text.press('Enter')
  await text.pressSequentially('s')
  await expect(lists.getByTestId('lists-invalid')).toHaveText('Не распознана 1 строка: 31 «s» — нет приставки. Исправьте или удалите её.')
  expect((await text.boundingBox())!.height).toBe(field.height)
  expect((await lists.getByTestId('lists-prefixes').boundingBox())!.y).toBeGreaterThan(field.y + field.height - 30)
  await shot(page, 'preset-lists-last-line')

  await text.fill('suffix:example.org\nsuffix:video.example.com\n# работа\nmail.example.net\nsuffix:*.\nport:443')
  await expect(lists.getByTestId('lists-invalid')).toHaveText(
    'Не распознаны 3 строки: 4 «mail.example.net» — нет приставки, 5 «suffix:*.» — не домен, 6 «port:443» — этот вид — в расширенном пресете. Исправьте или удалите их.',
  )
  await expect(lists.getByTestId('lists-apply')).toBeDisabled()
  await shot(page, 'preset-lists-invalid')
  await text.fill('suffix:example.org\nsuffix:video.example.com\n# работа\nsuffix:mail.example.net')

  await lists.getByTestId('lists-tab-direct').click()
  await text.fill('ip:192.168.50.0/24\nprocessName:steam.exe\nprocessPath:C:\\Games\\game.exe\nsuffix:Video.example.com')
  await expect(lists.getByTestId('lists-duplicate')).toContainText('4 «suffix:Video.example.com» (Через сервер)')
  await expect(lists.getByTestId('lists-apply')).toBeDisabled()
  await text.fill('ip:192.168.50.0/24\nprocessName:steam.exe\nprocessPath:C:\\Games\\game.exe')
  await expect(lists.getByTestId('lists-tab-direct')).toHaveText('Напрямую · 3')
  await expect(lists.getByTestId('lists-tab-proxy')).toHaveText('Через сервер · 3')
  await expect(lists.getByTestId('lists-apply')).toBeEnabled()
  await shot(page, 'preset-lists')
  await lists.getByTestId('lists-apply').click()
  await expect(lists).toBeHidden()
  // The line of the rule there was keeps its place; new lines come after it.
  await expect(page.getByTestId('rule-value')).toHaveCount(6)
  await expect(page.getByTestId('rule-value').first()).toHaveValue('example.org')

  await page.getByTestId('preset-save').click()
  await expect(page.getByText('На основе «Весь трафик»: 6 правил.')).toBeVisible()
})

test('a preset is shared as a QR code, a link and a file, and imported from each', async ({ page }) => {
  await throughWizard(page)
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await page.getByTestId('preset-copy').first().click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('preset-name').fill('Канал')
  await page.getByTestId('rule-new-value').fill('example.org')
  await page.getByTestId('rule-new-value').press('Enter')
  await page.getByTestId('preset-save').click()
  const mine = page.getByTestId('preset').filter({ hasText: 'Канал' })
  await expect(mine).toBeVisible()

  // «Share»: the code, the link to copy, the picture of the code and the file.
  await mine.getByRole('button', { name: 'Ещё' }).click()
  await page.getByTestId('preset-share').click()
  const share = page.getByRole('dialog', { name: 'Поделиться «Канал»' })
  await expect(share.getByTestId('share-qr')).toBeVisible()
  await shot(page, 'preset-share')
  const link = await share.getByTestId('share-link').inputValue()
  expect(link).toMatch(/^poros:\/\/route\//)
  await share.getByTestId('share-copy-link').click()
  await expect(share.getByTestId('share-copy-link')).toHaveText('Скопировано')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link)
  await share.getByTestId('share-copy-qr').click()
  await expect(share.getByTestId('share-copy-qr')).toHaveText('QR-код скопирован')
  await expect.poll(() => page.evaluate(async () => (await navigator.clipboard.read()).flatMap((item) => item.types))).toContain('image/png')
  const saving = page.waitForEvent('download')
  await share.getByTestId('share-export').click()
  const download = await saving
  expect(download.suggestedFilename()).toBe('Канал.json')
  const file = (await import('node:fs')).readFileSync(await download.path())
  expect(JSON.parse(file.toString('utf8'))).toMatchObject({ kind: 'poros-preset', v: 1, name: 'Канал' })
  await expect(share.getByTestId('share-saved')).toHaveText('Сохранено: Канал.json')
  await shot(page, 'preset-share-done')
  await page.keyboard.press('Escape')
  await expect(share).toBeHidden()

  // «Import a preset»: a pasted picture, a picked picture and file, a dropped picture and a link. The stub reads
  // every picture as what the page puts into window.porosPictureQr.
  await page.evaluate((text) => {
    ;(window as { porosPictureQr?: string[] }).porosPictureQr = [text]
  }, link)
  const dialog = page.getByRole('dialog', { name: 'Импорт пресета' })
  const importing = async () => {
    await page.getByTestId('preset-import').click()
    await expect(dialog).toBeVisible()
  }
  // Each brings the name of a preset there is: Poros asks, and here it adds a new one.
  const added = async (name: string) => {
    await page.getByTestId('same-preset-create').click()
    await expect(dialog, `the dialog closes on «${name}» added`).toBeHidden()
    await expect(page.getByText(`Пресет «${name}» добавлен.`)).toBeVisible()
  }
  const send = (type: 'dragover' | 'drop', target: string) =>
    page.evaluate(
      ([kind, testid]) => {
        const zone = document.querySelector(`[data-testid="${testid}"]`)
        if (!zone) throw new Error(`no ${testid}`)
        const data = new DataTransfer()
        data.items.add(new File(['png'], 'preset.png', { type: 'image/png' }))
        const init = { bubbles: true, cancelable: true }
        zone.dispatchEvent(new DragEvent(kind, { ...init, dataTransfer: data }))
      },
      [type, target] as const,
    )
  const picture = { name: 'preset.png', mimeType: 'image/png', buffer: Buffer.from('png') }

  // The picture of the code copied in «Share» is still in the clipboard.
  await importing()
  await shot(page, 'preset-import')
  await page.keyboard.press('Control+V')
  await added('Канал 2')

  await importing()
  await dialog.getByTestId('import-file').setInputFiles(picture)
  await added('Канал 3')

  await importing()
  await dialog.getByTestId('import-file').setInputFiles({ name: 'Канал.json', mimeType: 'application/json', buffer: file })
  await added('Канал 4')

  await importing()
  await send('dragover', 'import-drop')
  await expect(dialog.getByTestId('import-drop')).toHaveClass(/border-act/)
  await send('drop', 'import-drop')
  await added('Канал 5')

  await importing()
  await dialog.getByTestId('import-link').fill(link)
  await dialog.getByTestId('import-link').press('Enter')
  await added('Канал 6')

  // What fails is said in the dialog, which stays open.
  await importing()
  await page.evaluate(() => {
    ;(window as { porosPictureQr?: string[] }).porosPictureQr = ['https://example.com/']
  })
  await dialog.getByTestId('import-file').setInputFiles(picture)
  await expect(dialog.getByTestId('import-error')).toHaveText('На картинке нет QR-кода пресета Poros.')
  await dialog.getByTestId('import-file').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('x') })
  await expect(dialog.getByTestId('import-error')).toHaveText('Подходит картинка PNG, JPEG или GIF с QR-кодом или файл пресета .json.')
  await dialog.getByTestId('import-file').setInputFiles({ name: 'other.json', mimeType: 'application/json', buffer: Buffer.from('{"kind":"other"}') })
  await expect(dialog.getByTestId('import-error')).toHaveText('В файле нет пресета Poros.')
  await dialog.getByTestId('import-link').fill('https://example.com/')
  await dialog.getByTestId('import-add').click()
  await expect(dialog.getByTestId('import-error')).toContainText('Это не ссылка на пресет Poros')
  await shot(page, 'preset-import-error')
  await page.keyboard.press('Escape')
  // Two built-in presets and six of the user's.
  await expect(page.getByTestId('preset')).toHaveCount(8)
})

test('poros:// links open a dialog and add only after a yes', async ({ page }) => {
  await throughWizard(page)
  const encode = (text: string) => Buffer.from(text).toString('base64url')
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])

  await send(`poros://addsub/${encode('https://vpn.example.org/s/71bd#Work')}`)
  const add = page.getByRole('dialog', { name: 'Добавить подписку' })
  await expect(add.getByLabel('Ссылка подписки')).toHaveValue('https://vpn.example.org/s/71bd')
  await expect(add.getByPlaceholder('Возьмём из подписки')).toHaveValue('Work')
  await shot(page, 'link-subscription')
  await add.getByTestId('add-subscription').click()
  await expect(add).toBeHidden()
  await expect(page.getByTestId('server-group')).toHaveCount(2)

  // The same subscription again, and as the plain URL: nothing to add, it is updated or shown, from any screen.
  await send(`poros://addsub/${encode('https://vpn.example.org/s/71bd#Другое название')}`)
  const known = page.getByRole('dialog', { name: 'Подписка уже добавлена' })
  await expect(known).toContainText('Подписка «Work» уже есть в Poros.')
  await expect(known.getByTestId('known-summary')).toContainText('3 сервера · обновлена')
  await shot(page, 'link-known')
  await known.getByTestId('known-update').click()
  await expect(known).toBeHidden()
  await expect(page.getByTestId('server-group')).toHaveCount(2)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Настройки' }).click()
  await send('poros://addsub/https://vpn.example.org/s/71bd')
  await known.getByTestId('known-show').click()
  await expect(known).toBeHidden()
  await expect(page).toHaveURL(/#\/main$/)
  await expect(page.getByTestId('server-group').filter({ hasText: 'Work' }).getByTestId('server')).toHaveCount(3)

  const preset = encode(
    JSON.stringify({
      kind: 'poros-preset',
      v: 1,
      based_on: 'all',
      name: 'Дом',
      rules: [{ name: '', conditions: [{ kind: 'suffix', values: ['example.org'] }], invert: false, off: false, action: 'block' }],
      dns: 'tls://1.1.1.1',
    }),
  )
  await send(`poros://route/${preset}`)
  const ask = page.getByRole('dialog', { name: 'Добавить пресет из ссылки?' })
  await expect(ask).toContainText('Пресет «Дом» появится в «Моих пресетах»')
  await expect(ask.getByTestId('link-preset-summary')).toHaveText(
    'На основе «Весь трафик»: 1 правило. Свой DNS.',
  )
  await shot(page, 'link-preset')
  await ask.getByTestId('link-preset-add').click()
  await expect(ask).toBeHidden()

  const server = { type: 'trojan', name: 'Home', server: 'de.example.com', server_port: 443, trojan: { password: 'p' } }
  await send(`poros://add/${encode(JSON.stringify(server))}`)
  await expect(add.getByTestId('link-failure')).toContainText('Это ссылка на один сервер')
  await page.keyboard.press('Escape')
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await expect(page.getByText('Дом', { exact: true })).toBeVisible()
})

test('an import under a taken name asks to replace the preset or to add a new one', async ({ page }) => {
  await throughWizard(page)
  const linkTo = (name: string, sites: string[]) =>
    `poros://route/${Buffer.from(
      JSON.stringify({
        kind: 'poros-preset',
        v: 1,
        name,
        rules: sites.map((site) => ({ conditions: [{ kind: 'suffix', values: [site] }], action: 'proxy' })),
        default: 'direct',
      }),
    ).toString('base64url')}`
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  const asking = page.getByRole('dialog', { name: 'Пресет с таким названием уже есть' })
  const presets = page.getByTestId('preset')

  await send(linkTo('Игры', ['old.example']))
  await page.getByTestId('link-preset-add').click()
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await presets.filter({ hasText: 'Игры' }).getByRole('radio').click()
  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')

  // A link from the browser: what there is and what comes, and nothing changes without an answer.
  await send(linkTo('игры', ['new.example', 'more.example']))
  await expect(asking).toContainText('В «Моих пресетах» уже есть «Игры»')
  await expect(asking.getByTestId('same-preset-current')).toContainText('1 правило')
  await expect(asking.getByTestId('same-preset-incoming')).toContainText('2 правила')
  await expect(asking.getByTestId('same-preset-incoming')).toContainText('По умолчанию трафик идёт напрямую.')
  await expect(asking).toContainText('появится «игры 2»')
  await expect(asking.getByTestId('same-preset-in-use')).toBeVisible()
  await expect(asking.getByRole('button', { name: 'Отмена' }), 'Enter at once replaces nothing').toBeFocused()
  await shot(page, 'same-preset')
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await expect(presets).toHaveCount(3)
  await expect(presets.nth(2)).toContainText('1 правило')
  await expect(page.getByTestId('restart-chip')).toBeHidden()

  await send(linkTo('игры', ['new.example', 'more.example']))
  await asking.getByTestId('same-preset-create').click()
  await expect(asking).toBeHidden()
  await expect(presets).toHaveCount(4)
  await expect(presets.nth(3)).toContainText('игры 2')
  await expect(page.getByTestId('restart-chip')).toBeHidden()

  // The editor has changes of its own: replaced, it shows the new preset and cannot save the old one back.
  await presets.nth(2).getByRole('button', { name: 'Изменить' }).click()
  await page.getByTestId('rule-new-value').fill('edited.example')
  await page.getByTestId('rule-new-value').press('Enter')
  await expect(page.getByTestId('rule-value')).toHaveCount(2)
  await send(linkTo('Игры', ['new.example', 'more.example', 'third.example']))
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await expect(page.getByTestId('rule-value')).toHaveCount(3)
  await expect(page.getByTestId('rule-value').first()).toHaveValue('new.example')
  await expect(page.getByTestId('restart-chip'), 'the running connection has the old preset').toBeVisible()
  await page.getByTestId('preset-save').click()
  await expect(presets).toHaveCount(4)
  await expect(presets.nth(2)).toContainText('3 правила')
  await expect(presets.nth(2).getByRole('radio')).toBeChecked()

  // «Import a preset»: Cancel goes back to it with the link still there, Replace closes both.
  await page.getByTestId('preset-import').click()
  const importing = page.getByRole('dialog', { name: 'Импорт пресета' })
  const last = linkTo('Игры', ['last.example'])
  await importing.getByTestId('import-link').fill(last)
  await importing.getByTestId('import-link').press('Enter')
  await expect(asking).toBeVisible()
  await expect(importing).toBeHidden()
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()
  await expect(importing.getByTestId('import-link')).toHaveValue(last)
  await importing.getByTestId('import-add').click()
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await expect(importing).toBeHidden()
  await expect(page.getByText('Пресет «Игры» заменён.')).toBeVisible()
  await expect(presets).toHaveCount(4)
  await expect(presets.nth(2)).toContainText('1 правило')
  await expect(presets.nth(2).getByRole('radio')).toBeChecked()
})

test('a replaced preset of the connection waits for a restart, chosen or not', async ({ page }) => {
  await throughWizard(page)
  const send = (name: string, site: string) => {
    const rules = [{ conditions: [{ kind: 'suffix', values: [site] }], action: 'proxy' }]
    const link = `poros://route/${Buffer.from(JSON.stringify({ kind: 'poros-preset', v: 1, name, rules })).toString('base64url')}`
    return page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  }
  const asking = page.getByRole('dialog', { name: 'Пресет с таким названием уже есть' })
  const presets = page.getByTestId('preset')
  const choose = (name: string) => presets.filter({ hasText: name }).getByRole('radio').click()

  for (const name of ['Работа', 'Музыка']) {
    await send(name, 'old.example')
    await page.getByTestId('link-preset-add').click()
    await expect(page.getByTestId('link-preset-add')).toBeHidden()
  }
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await choose('Работа')
  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await choose('Музыка')

  await send('Музыка', 'music.example')
  await expect(asking).toBeVisible()
  await expect(asking.getByTestId('same-preset-in-use'), 'the chosen one is not the one of the connection').toBeHidden()
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()

  await send('Работа', 'work.example')
  await expect(asking.getByTestId('same-preset-in-use')).toBeVisible()
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await choose('Работа')
  await expect(page.getByTestId('restart-chip'), 'the connection has the old rules').toBeVisible()
})

test('settings of a running connection offer a restart', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Настройки' }).click()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  await page.getByRole('switch').first().click()
  // The setting is saved, and the connection keeps running until the user restarts it from the chip.
  const chip = page.getByTestId('restart-chip')
  await expect(chip).toBeVisible()
  await expect(chip).toHaveAttribute('data-tooltip', /не применены/)
  await chip.click()
  const dialog = page.getByRole('dialog', { name: 'Настройки не применены' })
  await expect(dialog).toContainText('подключение нужно перезапустить')
  await shot(page, 'settings-restart')
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toBeHidden()
  await expect(chip).toBeVisible()
  await chip.click()
  await dialog.getByTestId('restart-apply').click()
  await expect(chip).toBeHidden()
  await expect(page.getByTestId('restart-text')).toBeHidden()
})

test('System warns before OS confirmation and preserves an existing block on restart', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('system').click()
  const pending = page.getByTestId('system-unconfirmed')
  const showStart = (protectedAlready: boolean, tun = false) => page.evaluate(async ({ protectedAlready, tun }) => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.settings = { ...core.settings!, systemProxy: true, tun }
    core.connection = { ...core.connection, state: 'starting' }
    core.killSwitch.on = protectedAlready
  }, { protectedAlready, tun })
  await showStart(false)
  await expect(pending).toContainText('трафик может идти напрямую')
  await expect(page.getByTestId('portal')).toContainText('После включения прокси')
  await expect(page.getByTestId('kill-switch-chip')).toBeHidden()
  await shot(page, 'main-system-before-proxy')
  await showStart(true)
  await expect(pending).toBeHidden()
  await expect(page.getByTestId('kill-switch-chip')).toBeVisible()
  await showStart(false, true)
  await expect(page.getByTestId('guard-activating')).toContainText('До подтверждения')
  await expect(page.getByTestId('portal')).toContainText('После запуска TUN')
  await expect(pending).toBeHidden()
  await showStart(true, true)
  await expect(page.getByTestId('guard-activating')).toBeHidden()
})

test('the kill switch guards System without rights and releases on Stop', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('system').click()
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Настройки' }).click()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  // On connection is the mode a new Poros starts with.
  await expect(page.getByTestId('segment-connected')).toHaveAttribute('data-state', 'checked')
  await shot(page, 'settings-conn')

  // With System alone the kill switch needs no rights; how it works shows while the pointer rests on the setting.
  await expect(page.getByTestId('kill-switch')).not.toContainText('Если связь с сервером пропадёт')
  const note = page.getByTestId('kill-switch').getByTestId('option-text')
  await note.hover()
  await expect(page.getByTestId('tooltip')).toContainText('Если связь с сервером пропадёт')
  await shot(page, 'settings-conn-note')
  await page.mouse.move(0, 0)
  await expect(page.getByTestId('tooltip')).toBeHidden()
  // Navigate from the adjacent radio so the browser applies :focus-visible.
  await page.getByTestId('segment-connected').press('Shift+Tab')
  await expect(note).toBeFocused()
  await expect(page.getByTestId('tooltip')).toContainText('Если связь с сервером пропадёт')
  await page.keyboard.press('Tab')
  await expect(note).not.toBeFocused()
  await expect(page.getByTestId('tooltip')).toBeHidden()
  await expect(page.getByTestId('kill-switch')).toContainText('Poros блокирует прямой выход трафика VPN')

  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('stop').getByTestId('kill-switch-lock')).toBeVisible()
  // The chip of the title bar shows the mode, guarding and not blocking yet.
  const chip = page.getByTestId('kill-switch-chip')
  await expect(chip).toHaveAttribute('data-tooltip', /^Kill switch при подключении/)
  await expect(chip).not.toHaveAttribute('data-blocking')
  await chip.hover()
  await expect(page.getByTestId('tooltip')).toContainText('Kill switch при подключении')
  await shot(page, 'main-ks-on')
  await page.getByTestId('stop').click()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
  await expect(page.getByTestId('kill-switch-lock')).toBeHidden()

  await page.getByTestId('tun').click()
  await chip.click()
  await expect(page.getByTestId('kill-switch')).toBeVisible()
  await expect(page.getByTestId('segment-always')).toHaveCount(0)
  await page.getByTestId('segment-off').click()
  await expect(chip).toBeHidden()
  await page.getByTestId('segment-connected').click()
  await expect(chip).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.getByRole('link', { name: 'К серверам' }).click()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
  await expect(page.getByTestId('kill-switch-lock')).toBeHidden()
})

test('a mark next to the kill switch chip tells its compatible mode', async ({ page }) => {
  await page.addInitScript(() => {
    ;(window as { porosWinDivert?: boolean }).porosWinDivert = true
  })
  await throughWizard(page)
  const mark = page.getByTestId('kill-switch-compatible')
  await page.getByTestId('tun').click()
  await page.getByTestId('start').click()
  await expect(mark).toBeHidden()
  await page.getByTestId('admin-restart').click()
  await expect(page.getByTestId('admin-chip')).toBeVisible()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(mark).toBeVisible()
  await expect(mark).toHaveAttribute('data-tooltip', /^Обнаружен конфликт: загружен драйвер WinDivert.*совместимом режиме/)
  await expect(page.getByTestId('kill-switch-chip')).not.toHaveAttribute('data-blocking')
  await shot(page, 'main-ks-compatible')
  await mark.click()
  await expect(page.getByTestId('kill-switch')).toBeVisible()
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
