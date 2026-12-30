import { expect, test } from '@playwright/test'

import { shot } from './desktopHelpers'
import { throughWizard } from './firstStart'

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
  await page.getByTestId('segment-system').click()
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

test('an incomplete cleanup scan distinguishes unchecked entries from confirmed traces', async ({ page }) => {
  await throughWizard(page)
  await page.evaluate(async () => {
    const path = '/src/platform/index.ts'
    const { shellCleanup } = (await import(path)) as typeof import('../src/platform')
    const scan = shellCleanup.scan
    shellCleanup.scan = async () => {
      shellCleanup.scan = scan
      return [{ kind: 'autostart', count: 0, error: 'internal scan diagnostic' }]
    }
  })
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Помощь', exact: true }).click()
  await page.getByTestId('cleanup-open').click()
  const dialog = page.getByTestId('cleanup-dialog')
  await expect(dialog.getByTestId('cleanup-autostart')).toContainText('Не удалось проверить')
  await expect(dialog.getByTestId('cleanup-shortcuts')).not.toContainText('Не удалось проверить')
  await expect(dialog).not.toContainText('internal scan diagnostic')
  await expect(dialog).not.toContainText('Будет удалено')
  await shot(page, 'settings-cleanup-incomplete')
  await page.getByRole('button', { name: 'Отмена' }).click()
  await page.getByTestId('cleanup-open').click()
  await expect(dialog).toContainText('Будет удалено')
  await expect(dialog).not.toContainText('Не удалось проверить')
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
  await expect(dialog.getByTestId('cleanup-logonTask')).toContainText('Старое задание запуска Poros при входе или отметка на удаление')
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
