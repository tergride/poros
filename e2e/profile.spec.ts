import { type Page, expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'
import { throughWizard } from './firstStart'

async function fillPassword(page: Page, password: string): Promise<void> {
  await page.getByTestId('profile-password').fill(password)
  await page.getByTestId('profile-repeat').fill(password)
}

test('simple mode keeps the connection running until profile protection is confirmed', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await page.getByTestId('modes-proxy').click()
  await page.getByTestId('modes-connect').click()
  const portal = page.getByTestId('portal')
  const openBackup = async () => {
    await expect(portal).toHaveAttribute('data-state', 'running')
    await page.getByTestId('portal-settings').click()
    await page.locator('a[href="#/settings/backup"]').click()
  }
  await openBackup()
  await page.getByTestId('profile-manage').scrollIntoViewIfNeeded()
  await shot(page, 'profile-simple')
  await page.getByTestId('profile-manage').click()
  await expect(page.getByTestId('profile-stop')).toBeVisible()
  await shot(page, 'profile-stop')
  await fillPassword(page, 'canceled password')
  await page.getByTestId('profile-cancel').click()
  await expect(page.getByTestId('profile-disable')).toHaveCount(0)
  await page.getByRole('link', { name: 'К серверам' }).click()

  await openBackup()
  await page.getByTestId('profile-manage').click()
  await expect(page.getByTestId('profile-stop')).toBeVisible()
  await fillPassword(page, 'simple profile password')
  await page.getByTestId('profile-confirm').click()
  await expect(page.getByTestId('profile-disable')).toBeVisible()
  await page.getByRole('link', { name: 'К серверам' }).click()
  await expect(portal).toHaveAttribute('data-state', 'idle')
})

test('changing protection requires consent to release an idle kill switch', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await page.getByTestId('modes-proxy').click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('portal')).toHaveAttribute('data-state', 'running')
  await page.evaluate(async () => {
    const path = '/src/platform/index.ts'
    const { useCore } = (await import(path)) as typeof import('../src/platform')
    await (await useCore()).restart()
  })
  const chip = page.getByTestId('kill-switch-chip')
  await expect(chip).toHaveAttribute('data-blocking', 'held')
  await page.getByTestId('portal-settings').click()
  await page.locator('a[href="#/settings/backup"]').click()
  const manage = page.getByTestId('profile-manage')
  await manage.click()
  await expect(page.getByTestId('profile-stop')).toContainText('снимет блокировку Kill switch')
  await shot(page, 'profile-stop-held')
  await page.getByTestId('profile-cancel').click()
  await expect(chip).toHaveAttribute('data-blocking', 'held')
  await manage.click()
  await fillPassword(page, 'temporary profile password')
  await page.getByTestId('profile-confirm').click()
  await expect(page.getByTestId('profile-disable')).toBeVisible()
  await expect(chip).not.toHaveAttribute('data-blocking')
})

test('a failed data refresh after a protection change offers a read, not another write', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.locator('a[href="#/settings/backup"]').click()
  const manage = page.getByTestId('profile-manage')
  await manage.click()
  await fillPassword(page, 'temporary profile password')
  await page.evaluate(async () => {
    const path = '/src/platform/index.ts'
    const { useCore } = (await import(path)) as typeof import('../src/platform')
    const client = await useCore()
    const call = client.call.bind(client)
    client.call = (method, ...params) => {
      if (method === 'app.info') {
        client.call = call
        return Promise.reject(new Error('interrupted snapshot'))
      }
      return call(method, ...params)
    }
  })
  await page.getByTestId('profile-confirm').click()
  const banner = page.getByTestId('core-banner')
  await expect(banner).toContainText('Не удалось загрузить данные ядра')
  await expect(page.getByTestId('profile-confirm')).toBeHidden()
  await expect(manage).toBeHidden()
  await expect(page.getByText('Режим защиты пока не подтверждён.')).toBeVisible()
  await expect(page.getByText('Без шифрования.', { exact: false })).toBeHidden()
  await shot(page, 'profile-refresh-failed')
  await banner.getByRole('button', { name: 'Повторить' }).click()
  await expect(banner).toBeHidden()
  await expect(manage).toBeEnabled()
  await expect(page.getByTestId('profile-disable')).toBeVisible()
  await expect(page.getByTestId('profile-confirm')).toBeHidden()
})

test('advanced mode changes the profile password and confirms removing protection', async ({ page }) => {
  await toAdvanced(page)
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('мастер-пароль')
  await expect(page.getByTestId('palette-item').first()).toContainText('Защита профилей и настроек')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/settings\/backup$/)
  const manage = page.getByTestId('profile-manage')
  const disable = page.getByTestId('profile-disable')
  const confirm = page.getByTestId('profile-confirm')
  await manage.scrollIntoViewIfNeeded()
  await shot(page, 'profile-advanced')
  await manage.click()
  await fillPassword(page, 'first profile password')
  await confirm.click()
  await expect(disable).toBeVisible()

  await manage.click()
  await expect(page.getByTestId('profile-password')).toHaveValue('')
  await expect(page.getByTestId('profile-repeat')).toHaveValue('')
  await expect(page.getByTestId('profile-stop')).toHaveCount(0)
  await shot(page, 'profile-change')
  await fillPassword(page, 'second profile password')
  await confirm.click()
  await expect(confirm).toBeHidden()
  await disable.click()
  await expect(confirm).toBeVisible()
  await expect(page.getByTestId('profile-password')).toHaveCount(0)
  await shot(page, 'profile-disable')
  await confirm.click()
  await expect(confirm).toBeHidden()
  await expect(disable).toHaveCount(0)
  await expect(manage).toBeEnabled()
})
