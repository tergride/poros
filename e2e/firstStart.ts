import { type Page, expect } from '@playwright/test'

/** Completes the two startup steps, then imports the subscription from the empty list. */
export async function setupSimple(page: Page, capture?: (name: string) => Promise<unknown>): Promise<void> {
  await expect(page.getByTestId('wizard-mode-simple').getByRole('radio')).toBeChecked()
  await capture?.('wizard-1-mode')
  await page.getByRole('button', { name: 'Далее' }).click()
  await expect(page.getByRole('heading', { name: 'Как запускать Poros' })).toBeVisible()
  await expect(page.getByTestId('wizard-links')).toBeChecked()
  await capture?.('wizard-2-start')
  await page.getByRole('button', { name: 'Готово' }).click()
  await expect(page).toHaveURL(/#\/main$/)
  const link = page.getByLabel('Ссылка подписки')
  await expect(link).toBeVisible()
  await capture?.('main-empty')
  await link.fill('https://sub.example.com/u/8f3a2c')
  await link.press('Enter')
  await expect(page.getByTestId('portal-server')).toHaveText('Germany')
}

export async function throughWizard(page: Page): Promise<void> {
  await page.goto('/')
  await setupSimple(page)
}
