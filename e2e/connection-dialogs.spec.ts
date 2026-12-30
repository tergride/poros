import { expect, test } from '@playwright/test'

import { throughWizard } from './firstStart'

test('a global Start opens both connection dialogs over Help without leaving the page', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Помощь', exact: true }).click()
  const debug = page.getByTestId('debug-log')
  await debug.click()
  await expect(debug).toBeChecked()

  await page.evaluate(() => window.dispatchEvent(new CustomEvent('poros-hotkey', { detail: 'start' })))
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('admin-restart')).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(1)
  await page.screenshot({ path: 'test-results/shots/help-start-rights.png', animations: 'disabled' })
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page).toHaveURL(/#\/settings\/help$/)
  await expect(debug).toBeChecked()
})

test('a refused switch to TUN leaves System connected', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('segment-system').click()
  await page.getByTestId('start').click()
  const state = page.getByTestId('portal-state')
  await expect(state).toContainText('Подключено')
  await page.getByTestId('segment-tun').click()
  await page.getByRole('button', { name: 'Попробовать без прав' }).click()
  await expect(page.getByTestId('tun-failed')).toBeVisible()
  await expect(page.getByTestId('segment-tun')).toBeChecked()
  await expect(page.getByTestId('restart-chip')).toBeVisible()
  await expect(state).toContainText('Подключено')
  await page.getByTestId('segment-system').click()
  await expect(page.getByTestId('tun-failed')).toBeHidden()
  await expect(page.getByTestId('restart-chip')).toBeHidden()
  await expect(state).toContainText('Подключено')
})
