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
