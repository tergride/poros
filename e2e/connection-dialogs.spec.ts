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
  await expect(page.getByTestId('modes-system')).toBeChecked()
  await page.getByTestId('modes-tun').click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('confirm-network-helper')).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(1)
  await page.screenshot({ path: 'test-results/shots/help-start-service.png', animations: 'disabled' })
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
  const dialog = page.getByRole('dialog', { name: 'Служба Poros' })
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByTestId('segment-system')).toBeChecked()
  await expect(page.getByTestId('segment-tun')).not.toBeChecked()
  await expect(page.getByTestId('restart-chip')).toBeHidden()
  await expect(state).toContainText('Подключено')
})
