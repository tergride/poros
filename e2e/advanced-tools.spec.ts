import { expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'

test('«Tools → OTP» adds codes from a link or by import, shows HOTP on request, and OpenVPN picks one for {otp}', async ({ page }) => {
  await toAdvanced(page)
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.getByTestId('rail-tools').click()
  await expect(page).toHaveURL(/#\/adv\/tools\/otp$/)
  await expect(page.getByTestId('otp-empty')).toBeVisible()

  // A wrong secret is named before anything is added.
  await page.getByTestId('otp-add').click()
  const dialog = page.getByTestId('otp-dialog')
  await dialog.getByTestId('otp-link').fill('JBSWY3DPEHPK3PX1')
  await expect(dialog.getByTestId('otp-error')).toContainText('Секрет — не Base32')
  await expect(page.getByTestId('otp-save')).toBeDisabled()
  await shot(page, 'adv-otp-add-error')
  // A link fills the name and the account.
  await dialog.getByTestId('otp-link').fill('otpauth://totp/GitHub:poros-dev?secret=JBSWY3DPEHPK3PXP&issuer=GitHub')
  await expect(dialog.getByTestId('otp-name')).toHaveValue('GitHub')
  await expect(dialog.getByTestId('otp-account')).toHaveValue('poros-dev')
  await page.getByTestId('otp-save').click()
  const rows = page.getByTestId('otp-row')
  await expect(rows).toHaveCount(1)
  await expect(rows.first().getByTestId('otp-code')).toHaveText(/^\d{3} \d{3}$/)
  await expect(rows.first().getByTestId('otp-left')).toHaveText(/^\d+ с$/)

  // Import: the line it cannot read is named, the rest is added.
  await page.getByTestId('otp-import-open').click()
  await page.getByTestId('otp-import-text').fill('otpauth://hotp/Office?secret=KRSXG5BAMFZXG5BA&counter=3\nnot a code')
  await expect(page.getByTestId('otp-import-state')).toContainText('Найден 1 код. Строка 2: это не ссылка otpauth://, не JSON и не секрет.')
  await shot(page, 'adv-otp-import')
  await page.getByTestId('otp-import').click()
  await expect(page.getByTestId('notice')).toContainText('Добавлен 1 код.')
  await expect(rows).toHaveCount(2)
  const office = rows.nth(1)
  await expect(office.getByTestId('otp-code')).toHaveText('••• •••')
  await expect(office.getByTestId('otp-copy')).toBeDisabled()
  await office.getByTestId('otp-next').click()
  await expect(office.getByTestId('otp-code')).toHaveText(/^\d{3} \d{3}$/)
  await shot(page, 'adv-otp')

  // Up the list, renamed, and removed after a question.
  await office.getByTestId('otp-menu').click()
  await page.getByTestId('otp-up').click()
  await expect(rows.first()).toContainText('Office')
  await rows.nth(1).getByTestId('otp-menu').click()
  await page.getByTestId('otp-edit').click()
  await expect(dialog.getByTestId('otp-secret')).toHaveValue('JBSWY3DPEHPK3PXP')
  await dialog.getByTestId('otp-name').fill('GitHub, work')
  await page.getByTestId('otp-save').click()
  await expect(rows.nth(1)).toContainText('GitHub, work')
  await rows.first().getByTestId('otp-menu').click()
  await page.getByTestId('otp-remove').click()
  await page.getByTestId('otp-remove-confirm').click()
  await expect(rows).toHaveCount(1)

  // The editor of an OpenVPN profile offers the codes for {otp}.
  await page.getByTestId('rail-profiles').click()
  await page.getByTestId('new-profile').click()
  await page.getByTestId('new-openvpn').click()
  const editor = page.getByRole('dialog', { name: 'Новый профиль' })
  await editor.getByRole('combobox', { name: 'Код OTP' }).click()
  await page.getByRole('option', { name: 'GitHub, work · poros-dev' }).click()
  await expect(editor.locator('[data-field="openvpn.otp"]')).toContainText('{otp} в имени пользователя или пароле')
  await shot(page, 'adv-profile-otp')
})

test('QR codes show the link of a profile and of a code, and a scan of the screen adds what it finds', async ({ page }) => {
  await toAdvanced(page)
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.getByTestId('profile-row').first().click({ button: 'right' })
  await page.getByTestId('profile-qr').click()
  const qr = page.getByTestId('qr-dialog')
  await expect(qr.getByTestId('qr-picture')).toBeVisible()
  await expect(qr.getByTestId('qr-link')).toHaveValue(/:\/\//)
  await shot(page, 'adv-profile-qr')
  await page.getByTestId('qr-copy').click()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/:\/\//)
  await page.keyboard.press('Escape')

  // Nothing on the screen: said so, nothing added.
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByTestId('import-scan').click()
  await expect(page.getByTestId('notice')).toContainText('QR-код на экране не найден')

  // A code of OTP and a site on the screen: the code is taken, the site is not.
  await page.evaluate(() => {
    ;(window as { porosScreenQr?: string[] }).porosScreenQr = ['https://example.com/', 'otpauth://totp/GitHub:poros-dev?secret=JBSWY3DPEHPK3PXP&issuer=GitHub']
  })
  await page.getByTestId('rail-tools').click()
  await page.getByTestId('otp-scan').click()
  await expect(page.getByTestId('notice')).toContainText('Добавлен 1 код.')
  await expect(page.getByTestId('otp-row')).toHaveCount(1)
  await page.getByTestId('otp-menu').click()
  await page.getByTestId('otp-qr').click()
  await expect(page.getByRole('dialog', { name: 'QR-код «GitHub»' })).toContainText('По этому QR-коду любой получит ваши коды входа')
  await expect(page.getByTestId('qr-link')).toHaveValue(/^otpauth:\/\/totp\//)
  await shot(page, 'adv-otp-qr')
})

test('the empty list reads a subscription from a QR code on the screen', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Пропустить' }).click()
  await page.getByTestId('link-scan').click()
  await expect(page.getByTestId('link-failure')).toContainText('QR-код на экране не найден')
  await shot(page, 'main-scan-none')
  await page.evaluate(() => {
    ;(window as { porosScreenQr?: string[] }).porosScreenQr = ['https://sub.example.com/u/8f3a2c']
  })
  await page.getByTestId('link-scan').click()
  await expect(page.getByTestId('server')).toHaveCount(3)
  await expect(page.getByTestId('portal-server')).toHaveText('Germany')
})

test('«Tools → Other» measures the speed of the chosen server', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-tools').click()
  await page.getByRole('tab', { name: 'Прочее' }).click()
  await expect(page).toHaveURL(/#\/adv\/tools\/misc$/)
  await expect(page.getByTestId('speed-card')).toContainText('Сервер: Germany')
  await page.getByTestId('speed-start').click()
  await expect(page.getByTestId('speed-down')).toHaveText('84.2 Mbps')
  await expect(page.getByTestId('speed-up')).toHaveText('21.7 Mbps')
  await expect(page.getByTestId('speed-start')).toHaveText('Повторить')
  await shot(page, 'adv-tools-speed')
})
