import { type Page, expect, test } from '@playwright/test'

import { shot } from './desktopHelpers'
import { throughWizard } from './firstStart'
import { dialogByKeyboard, recordFocus, tabAround, tabTo } from './keyboard'

test.beforeEach(async ({ page }) => {
  await page.addInitScript(recordFocus)
})

async function showPrompt(page: Page, reason: 'profile_locked' | 'profile_choice'): Promise<void> {
  await page.goto('/')
  await expect(page.getByTestId('wizard-mode-simple')).toBeVisible()
  await page.evaluate(async (reason) => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.$patch({
      status: { state: 'down', elevated: false, reason },
      profileBlocked: true, settings: null, info: null, loaded: false, homeReady: false,
    })
    const client = core.core()
    const access = client.profileAccess.bind(client)
    client.profileAccess = async (request) => {
      if (request.action === 'unlock' && request.password !== 'valid') throw new Error('test rejection')
      await access(request)
    }
  }, reason)
  await expect(page.getByTestId('profile-prompt')).toBeVisible()
}

test('unlock starts in the password field and a rejected attempt is ready for another try', async ({ page }) => {
  await showPrompt(page, 'profile_locked')
  const password = page.getByTestId('profile-password')
  await expect(password).toBeFocused()
  await page.keyboard.type('rejected')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(password).toHaveValue('')
  await expect(password).toBeFocused()
  await shot(page, 'profile-keyboard-retry')
  await page.keyboard.type('valid')
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('wizard-mode-simple')).toBeVisible()
})

test('migration waits for an explicit choice and matching passwords by keyboard', async ({ page }) => {
  await showPrompt(page, 'profile_choice')
  const submit = page.getByTestId('profile-submit')
  await expect(submit).toBeDisabled()
  await tabAround(page, 'profile-choice')
  await tabTo(page, page.getByTestId('profile-protected'))
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('profile-password')).toBeFocused()
  await shot(page, 'profile-keyboard-choice')
  await page.keyboard.type('new')
  await page.keyboard.press('Tab')
  await expect(page.getByTestId('profile-repeat')).toBeFocused()
  await page.keyboard.type('ne')
  await page.keyboard.press('Enter')
  await expect(submit).toBeDisabled()
  await expect(page.getByRole('alert')).toBeVisible()
  await page.keyboard.type('w')
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('wizard-mode-simple')).toBeVisible()
})

test('profile dialogs return focus after cancel, save and removal of the opener', async ({ page }) => {
  await throughWizard(page)
  await tabTo(page, page.getByTestId('portal-settings'))
  await page.keyboard.press('Enter')
  await tabTo(page, page.locator('a[href="#/settings/backup"]'))
  await page.keyboard.press('Enter')
  const manage = page.getByTestId('profile-manage')
  const disable = page.getByTestId('profile-disable')
  const dialog = page.getByRole('dialog')
  await tabTo(page, manage)
  await page.keyboard.press('Enter')
  await dialogByKeyboard(page, dialog, 'profile-enable')
  await expect(manage).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('profile-password')).toBeFocused()
  await page.keyboard.type('new')
  await page.keyboard.press('Tab')
  await page.keyboard.type('new')
  await tabTo(page, page.getByTestId('profile-confirm'))
  await page.keyboard.press('Enter')
  await expect(disable).toBeVisible()
  await expect(manage).toBeFocused()
  await tabTo(page, disable, true)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('profile-cancel')).toBeFocused()
  await tabAround(page, 'profile-disable')
  await tabTo(page, page.getByTestId('profile-confirm'))
  await page.keyboard.press('Enter')
  await expect(disable).toHaveCount(0)
  await expect(manage).toBeFocused()
})
