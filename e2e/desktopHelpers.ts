import { type Page, expect } from '@playwright/test'

import { throughWizard } from './firstStart'

export const shot = (page: Page, name: string) =>
  page.screenshot({ path: `test-results/shots/${name}.png`, animations: 'disabled' })

export async function toAdvanced(page: Page): Promise<void> {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await expect(page.getByTestId('profiles-table')).toBeVisible()
}

// A click on the shade around the open dialog. reka-ui listens for clicks outside a dialog from a timer it sets again
// after the dialog renders, so a click within a few milliseconds of typing goes unseen; a person's never comes so soon.
export async function clickMask(page: Page): Promise<void> {
  await page.waitForTimeout(100)
  await page.mouse.click(4, 4)
}
