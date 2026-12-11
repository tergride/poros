import { type Page, expect, test } from '@playwright/test'

// The frame of the advanced mode against the core in memory: the move between the modes, the rail, the connection
// bar and the settings that wait for «Save».

const shot = (page: Page, name: string) =>
  page.screenshot({ path: `test-results/shots/${name}.png`, animations: 'disabled' })

// A click on the shade around the open dialog. reka-ui listens for clicks outside a dialog from a timer it sets again
// after the dialog renders, so a click within a few milliseconds of typing goes unseen; a person's never comes so soon.
async function clickMask(page: Page): Promise<void> {
  await page.waitForTimeout(100)
  await page.mouse.click(4, 4)
}

async function throughWizard(page: Page): Promise<void> {
  await page.goto('/')
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByLabel('Ссылка подписки').fill('https://sub.example.com/u/8f3a2c')
  await page.getByLabel('Ссылка подписки').press('Enter')
  await expect(page.getByTestId('link-found')).toBeVisible()
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByRole('button', { name: 'Готово' }).click()
  await expect(page.getByTestId('portal')).toBeVisible()
}

test('the mode chip moves to the advanced mode on the same screen and back', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await expect(page).toHaveURL(/#\/settings\/conn$/)

  await page.getByTestId('mode-chip').click()
  await expect(page.getByRole('dialog', { name: 'Перейти в расширенный режим?' })).toBeVisible()
  await page.getByTestId('mode-switch').click()
  // The same settings page, in the advanced frame.
  await expect(page).toHaveURL(/#\/adv\/settings\/conn$/)
  await expect(page.getByTestId('connbar')).toBeVisible()
  await expect(page.getByTestId('mode-chip')).toHaveText('Расширенный режим')
  await shot(page, 'adv-settings')

  await page.getByTestId('rail-profiles').click()
  await expect(page.getByTestId('profile-row')).toHaveCount(3)
  await page.getByTestId('rail-tools').click()
  await expect(page.getByTestId('otp-empty')).toBeVisible()
  await page.getByTestId('rail-profiles').click()
  await shot(page, 'adv-profiles')

  // A start from the connection bar, as from the portal.
  await page.getByTestId('start').click()
  // System alone: TUN would ask for rights.
  await page.getByRole('dialog').getByRole('checkbox').first().click()
  await page.getByRole('dialog').getByRole('checkbox').nth(1).click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('connbar')).toHaveAttribute('data-state', 'running')
  await expect(page.getByTestId('connbar-state')).toHaveText('Germany')

  // Back: the profiles stand for the servers, and the connection runs on.
  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  await expect(page).toHaveURL(/#\/main$/)
  await expect(page.getByTestId('portal')).toHaveAttribute('data-state', 'running')
})

test('settings of the advanced mode apply a switch at once, a card of fields on its Apply, and ask before leaving one', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await expect(page).toHaveURL(/#\/adv\/profiles$/)

  // A switch applies at once: leaving asks nothing.
  await page.getByTestId('rail-settings').click()
  await expect(page).toHaveURL(/#\/adv\/settings\/conn$/)
  const lan = page.getByTestId('allow-lan')
  await lan.click()
  await expect(lan).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await page.getByRole('link', { name: 'Подписки' }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/subs$/)
  await page.getByRole('link', { name: 'Подключение' }).click()
  await expect(page.getByTestId('allow-lan')).toHaveAttribute('data-state', 'checked')

  // A typed value waits for the Apply of its card.
  await page.locator('a[href="#/adv/settings/logging"]').click()
  await page.getByTestId('log-lines').fill('900')
  await expect(page.getByTestId('block-bar')).toBeVisible()
  await shot(page, 'adv-settings-dirty')

  // Leaving asks; Escape stays on the page with the change.
  await page.getByRole('link', { name: 'Подписки' }).click()
  await expect(page.getByRole('dialog', { name: 'Применить изменения?' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/#\/adv\/settings\/logging$/)
  await expect(page.getByTestId('log-lines')).toHaveValue('900')

  // Leaving without saving drops the change.
  await page.getByRole('link', { name: 'Подписки' }).click()
  await page.getByTestId('unsaved-leave').click()
  await expect(page).toHaveURL(/#\/adv\/settings\/subs$/)
  await page.locator('a[href="#/adv/settings/logging"]').click()
  await expect(page.getByTestId('log-lines')).toHaveValue('500')

  // Discard brings back what is saved, Apply keeps the change.
  await page.getByTestId('log-lines').fill('900')
  await page.getByTestId('block-discard').click()
  await expect(page.getByTestId('log-lines')).toHaveValue('500')
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await page.getByTestId('log-lines').fill('900')
  await page.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)

  // Apply in the question: a refused value keeps the page with the reason, a good one leaves.
  await page.getByTestId('log-lines').fill('50')
  await page.getByRole('link', { name: 'Подписки' }).click()
  await page.getByTestId('unsaved-apply').click()
  await expect(page.getByTestId('block-problem')).toContainText('Неверное значение')
  await expect(page).toHaveURL(/#\/adv\/settings\/logging$/)
  await page.getByTestId('log-lines').fill('1000')
  await page.getByRole('link', { name: 'Подписки' }).click()
  await page.getByTestId('unsaved-apply').click()
  await expect(page).toHaveURL(/#\/adv\/settings\/subs$/)
  await page.locator('a[href="#/adv/settings/logging"]').click()
  await expect(page.getByTestId('log-lines')).toHaveValue('1000')
})

async function toAdvanced(page: Page): Promise<void> {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await expect(page.getByTestId('profiles-table')).toBeVisible()
}

test('the profiles select as a list of Windows and act on the selection', async ({ page }) => {
  await toAdvanced(page)
  const rows = page.getByTestId('profile-row')
  await expect(rows).toHaveCount(3)
  await rows.nth(0).click()
  await rows.nth(2).click({ modifiers: ['Shift'] })
  await expect(page.getByTestId('bulk-bar')).toContainText('Выбрано: 3')
  await rows.nth(1).click({ modifiers: ['Control'] })
  await expect(page.getByTestId('bulk-bar')).toContainText('Выбрано: 2')
  await shot(page, 'adv-profiles-selected')

  // The right button keeps the selection for its menu.
  await rows.nth(0).click({ button: 'right' })
  await expect(page.getByRole('menu')).toContainText('Выбрано: 2')
  await page.getByRole('menuitem', { name: 'Клонировать' }).click()
  await expect(rows).toHaveCount(5)

  // Outside the selection it takes the row, and Delete removes it after a yes.
  await rows.nth(4).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Удалить' }).click()
  await page.getByTestId('remove-profiles').click()
  await expect(rows).toHaveCount(4)

  await page.getByRole('button', { name: 'Тесты' }).click()
  await page.getByRole('menuitem', { name: 'Проверить задержку группы' }).click()
  await expect(rows.first()).toContainText('42 мс')
  await page.getByRole('button', { name: 'Очистка' }).click()
  await page.getByRole('menuitem', { name: 'Удалить недоступные' }).click()
  await expect(rows).toHaveCount(3)
})

test('profiles come from a pasted text and a link, into a group of the user', async ({ page }) => {
  await toAdvanced(page)
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  await page.getByTestId('import-text').fill('trojan://p@one.example.com:443#One\ntrojan://p@two.example.com:443#Two')
  await page.getByTestId('import-add').click()
  await expect(page.getByTestId('notice')).toContainText('Добавлено: 2 сервера.')
  await expect(page.getByTestId('group-item')).toHaveCount(2)
  await page.getByTestId('group-item').nth(1).click()
  await expect(page.getByTestId('group-title')).toHaveText('Мои серверы')
  await expect(page.getByTestId('profile-row')).toHaveCount(2)

  const encode = (text: string) => Buffer.from(text).toString('base64url')
  const server = { type: 'trojan', name: 'Home', server: 'de.example.com', server_port: 443, trojan: { password: 'p' } }
  await page.evaluate(
    (detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })),
    [`poros://add/${encode(JSON.stringify(server))}`],
  )
  const ask = page.getByRole('dialog', { name: 'Добавить сервер из ссылки?' })
  await expect(ask).toContainText('de.example.com:443')
  await shot(page, 'adv-link-server')
  await page.getByTestId('link-add').click()
  await expect(page.getByTestId('profile-row')).toHaveCount(3)

  // A link to the subscription Poros has: «Show» selects its group.
  await page.evaluate(
    (detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })),
    [`poros://addsub/${encode('https://sub.example.com/u/8f3a2c')}`],
  )
  const known = page.getByRole('dialog', { name: 'Подписка уже добавлена' })
  await expect(known).toContainText('Подписка «sub.example.com» уже есть в Poros.')
  await shot(page, 'adv-link-known')
  await known.getByTestId('known-show').click()
  await expect(known).toBeHidden()
  await expect(page.getByTestId('group-title')).toHaveText('sub.example.com')
})

test('the group editor keeps the address and the updates of a subscription', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('edit-group').click()
  const editor = page.getByRole('dialog', { name: 'Группа' })
  await editor.getByRole('tab', { name: 'Запрос' }).click()
  await editor.getByTestId('group-address').fill('104.16.1.1')
  await editor.getByRole('tab', { name: 'Обновление' }).click()
  await editor.getByTestId('group-test').click()
  await shot(page, 'adv-group-editor')
  await editor.getByTestId('group-save').click()
  await expect(editor).toBeHidden()

  await page.getByTestId('edit-group').click()
  await editor.getByRole('tab', { name: 'Запрос' }).click()
  await expect(editor.getByTestId('group-address')).toHaveValue('104.16.1.1')
})

test('a new profile comes from «New profile», and the editor greys out what does not apply', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('new-profile').click()
  await shot(page, 'adv-new-profile')
  await page.getByTestId('new-vless').click()
  const editor = page.getByRole('dialog', { name: 'Новый профиль' })
  await expect(editor.getByTestId('profile-chip')).toHaveText('VLESS · TLS')
  await editor.getByLabel('Имя', { exact: true }).fill('Мой VLESS')
  await editor.getByLabel('Адрес', { exact: true }).fill('my.example.com')
  await editor.getByLabel('UUID', { exact: true }).fill('8f3a2c1e-0000-4000-8000-0000000071bd')
  await expect(editor.getByTestId('profile-core')).toHaveText('sing-box')

  // Without TLS its settings do not apply; REALITY shows its own.
  await editor.getByRole('tab', { name: 'Безопасность' }).click()
  await editor.getByRole('combobox', { name: 'Безопасность' }).click()
  await page.getByRole('option', { name: 'Нет' }).click()
  await expect(editor.locator('[data-field="vless.tls.server_name"] input')).toBeDisabled()
  await expect(editor.locator('[data-field="vless.tls.server_name"]')).toContainText('Действует только вместе с «TLS»')
  await editor.getByRole('combobox', { name: 'Безопасность' }).click()
  await page.getByRole('option', { name: 'REALITY' }).click()
  await expect(editor.getByLabel('Открытый ключ REALITY')).toBeEnabled()
  await expect(editor.locator('[data-field="vless.tls.ech.enabled"] button')).toBeDisabled()
  await expect(editor.getByTestId('profile-chip')).toHaveText('VLESS · REALITY')
  await shot(page, 'adv-profile-editor')

  // The multiplex follows «Protocols and bypass» unless the profile turns it on or off; off, its settings go.
  await editor.getByRole('tab', { name: 'Мультиплекс' }).click()
  await expect(editor.getByRole('combobox', { name: 'Мультиплекс' })).toHaveText('Как по умолчанию')
  await editor.getByRole('combobox', { name: 'Мультиплекс' }).click()
  await page.getByRole('option', { name: 'Выключен' }).click()
  await expect(editor.locator('[data-field="vless.multiplex.protocol"]')).toBeHidden()

  // The JSON tab shows the profile and points at the line of a mistake.
  await editor.getByRole('tab', { name: 'JSON' }).click()
  await expect(editor.getByTestId('profile-json')).toHaveValue(/"uuid": "8f3a2c1e/)
  await editor.getByTestId('profile-json').fill('{\n  "type": "vless",\n  oops\n}')
  await expect(editor.getByTestId('profile-json-error')).toHaveText('Ошибка JSON в строке 3')
  await expect(editor.getByTestId('profile-save')).toBeDisabled()
  await editor.getByRole('tab', { name: 'Общее' }).click()

  // Closing with changes asks: Escape leaves the question and keeps them, a click on the mask asks again, Save saves.
  await page.keyboard.press('Escape')
  const question = page.getByRole('dialog', { name: 'Сохранить изменения?' })
  await expect(question).toContainText('В окне есть несохранённые изменения.')
  await shot(page, 'adv-profile-unsaved')
  await page.keyboard.press('Escape')
  await expect(question).toBeHidden()
  await expect(editor.getByLabel('Имя', { exact: true })).toHaveValue('Мой VLESS')
  await clickMask(page)
  await expect(question).toBeVisible()
  await question.getByTestId('unsaved-save').click()
  await expect(editor).toBeHidden()

  await page.getByTestId('group-item').nth(1).click()
  await expect(page.getByTestId('group-title')).toHaveText('Мои серверы')
  await expect(page.getByTestId('profile-row')).toHaveCount(1)
  await expect(page.getByTestId('profile-row')).toContainText('Мой VLESS')
})

test('a profile changes in the editor, and a chain goes through other profiles', async ({ page }) => {
  await toAdvanced(page)
  const rows = page.getByTestId('profile-row')
  await rows.nth(0).click({ button: 'right' })
  await page.getByTestId('edit-profile').click()
  const editor = page.getByRole('dialog', { name: 'Профиль' })
  const name = editor.getByLabel('Имя', { exact: true })

  // Cancel with changes asks and can close without them; a name typed and put back is no change.
  const before = await name.inputValue()
  await name.fill('Черновик')
  await editor.getByTestId('profile-cancel').click()
  await page.getByTestId('unsaved-leave').click()
  await expect(editor).toBeHidden()
  await expect(rows.nth(0)).not.toContainText('Черновик')
  await rows.nth(0).click({ button: 'right' })
  await page.getByTestId('edit-profile').click()
  await name.fill('Черновик')
  await name.fill(before)
  await editor.getByTestId('profile-cancel').click()
  await expect(editor).toBeHidden()

  await rows.nth(0).click({ button: 'right' })
  await page.getByTestId('edit-profile').click()
  await name.fill('Переименован')
  await expect(editor.getByTestId('profile-copy-link')).toBeEnabled()
  await editor.getByTestId('profile-save').click()
  await expect(editor).toBeHidden()
  await expect(rows.nth(0)).toContainText('Переименован')

  await page.getByTestId('new-profile').click()
  await page.getByTestId('new-chain').click()
  const chain = page.getByRole('dialog', { name: 'Новый профиль' })
  await expect(chain.getByTestId('profile-problem')).toHaveText('Ядро не запустит профиль: в цепочке нужно хотя бы два сервера')
  for (const name of [/Переименован/, /Netherlands/]) {
    await chain.getByTestId('chain-add').click()
    await page.getByRole('option', { name }).first().click()
  }
  await expect(chain.getByTestId('chain-server')).toHaveCount(2)
  await expect(chain.getByTestId('profile-problem')).toBeHidden()
  await chain.getByTestId('profile-save').click()
  await expect(chain).toBeHidden()
})

test('a link to a server opens in the editor before it is added', async ({ page }) => {
  await toAdvanced(page)
  const encode = (text: string) => Buffer.from(text).toString('base64url')
  const server = { type: 'trojan', name: 'Home', server: 'de.example.com', server_port: 443, trojan: { password: 'p' } }
  await page.evaluate(
    (detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })),
    [`poros://add/${encode(JSON.stringify(server))}`],
  )
  await page.getByTestId('link-edit').click()
  const editor = page.getByRole('dialog', { name: 'Новый профиль' })
  await expect(editor.getByLabel('Имя', { exact: true })).toHaveValue('Home')
  await editor.getByLabel('Имя', { exact: true }).fill('Дом')
  await editor.getByTestId('profile-save').click()
  await expect(editor).toBeHidden()
  await page.getByTestId('group-item').nth(1).click()
  await expect(page.getByTestId('profile-row')).toContainText('Дом')
})

test('the routing of the advanced mode edits presets beside their list and waits for Save', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-routing').click()
  await expect(page).toHaveURL(/#\/adv\/routing\/rules$/)
  // The preset in use, built-in: shown under a lock, with a copy to make.
  await expect(page.getByText('Встроенный пресет не меняется.')).toBeVisible()
  await expect(page.getByTestId('rule-row')).toHaveCount(0)
  await shot(page, 'adv-routing-builtin')
  await page.getByTestId('preset-copy').click()
  await page.getByTestId('new-preset-advanced').click()
  await page.getByTestId('new-preset-create').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Весь трафик — копия')
  await expect(page.getByTestId('preset-advanced')).toBeVisible()
  await expect(page.getByTestId('savebar')).toBeHidden()

  // A rule of a kind only an advanced preset has, in a row.
  await page.getByTestId('rule-new-kind').click()
  await page.getByRole('option', { name: 'Порт или диапазон' }).click()
  await page.getByTestId('rule-new-value').fill('8000:9000')
  await page.getByTestId('rule-add').click()
  await expect(page.getByTestId('rule-value')).toHaveValue('8000-9000')
  await expect(page.getByTestId('savebar')).toBeVisible()

  // A rule of several conditions: the core names the condition and the line of a wrong value.
  await page.getByTestId('rule-new').click()
  const dialog = page.getByRole('dialog', { name: 'Правило' })
  await dialog.getByTestId('rule-name').fill('Игры по UDP')
  await dialog.getByTestId('rule-condition').first().getByRole('combobox').click()
  await page.getByRole('option', { name: 'Программа', exact: true }).click()
  await dialog.getByTestId('rule-values').first().fill('game.exe\nlauncher')
  // A running program comes as one more line, once.
  const running = page.getByRole('dialog', { name: 'Запущенные программы' })
  for (let i = 0; i < 2; i++) {
    await dialog.getByTestId('rule-program').click()
    await running.getByTestId('program').filter({ hasText: 'steam.exe' }).click()
    await expect(running).toBeHidden()
  }
  await expect(dialog.getByTestId('rule-values').first()).toHaveValue('game.exe\nlauncher\nsteam.exe')
  await dialog.getByTestId('rule-add-condition').click()
  await page.getByRole('menuitem', { name: 'Сеть', exact: true }).click()
  await dialog.getByTestId('rule-add-condition').click()
  await page.getByRole('menuitem', { name: 'IP или подсеть', exact: true }).click()
  await dialog.getByTestId('rule-values').nth(1).fill('203.0.113.0/24\n10.8.0.0/33')
  await expect(dialog.getByTestId('rule-problem')).toHaveText('IP или подсеть, строка 2: «10.8.0.0/33» — не адрес и не подсеть.')
  await expect(dialog.getByTestId('rule-done')).toBeDisabled()
  await shot(page, 'adv-routing-rule-problem')
  await dialog.getByTestId('rule-condition').nth(2).getByRole('button', { name: 'Убрать условие' }).click()
  await expect(dialog.getByTestId('rule-problem')).toBeHidden()
  await shot(page, 'adv-routing-rule')
  await dialog.getByTestId('rule-done').click()
  await expect(dialog).toBeHidden()
  await expect(page.getByTestId('rule-row').nth(1)).toContainText('Несколько условий')
  await expect(page.getByTestId('rule-row').nth(1)).toContainText('Игры по UDP: программа game.exe, launcher.exe, steam.exe · сеть UDP')
  await expect(page.getByTestId('rule-rest')).toContainText('Через сервер')
  await shot(page, 'adv-routing-rules')

  // Leaving with changes asks; saving keeps them.
  await page.getByTestId('rail-profiles').click()
  await expect(page.getByRole('dialog', { name: 'Сохранить изменения?' })).toBeVisible()
  await page.getByTestId('unsaved-save').click()
  await expect(page).toHaveURL(/#\/adv\/profiles$/)
  await page.getByTestId('rail-routing').click()
  await page.getByTestId('routing-preset').filter({ hasText: 'Весь трафик — копия' }).click()
  await expect(page.getByTestId('rule-row')).toHaveCount(2)
  await expect(page.getByTestId('routing-preset').filter({ hasText: 'Весь трафик — копия' })).toContainText('2')

  // The DNS of the preset: the remote one and, in an advanced preset, the direct one.
  await page.getByTestId('preset-tab-dns').click()
  await page.getByRole('combobox', { name: 'Для прямого трафика' }).click()
  await page.getByRole('option', { name: 'Системный' }).click()
  await expect(page.getByTestId('savebar')).toBeVisible()
  await shot(page, 'adv-routing-dns')
  await page.getByTestId('preset-save').click()
  await expect(page.getByTestId('savebar')).toBeHidden()

  // A copy of the user's preset takes it as saved: a change is saved or dropped first. An advanced one copies as advanced.
  await page.getByTestId('preset-name').fill('Другое')
  await page.getByTestId('preset-menu').click()
  await shot(page, 'adv-routing-menu')
  await page.getByRole('menuitem', { name: 'Создать копию' }).click()
  await expect(page.getByRole('dialog', { name: 'Сохранить изменения?' })).toBeVisible()
  await page.getByTestId('unsaved-leave').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Весь трафик — копия')
  const copying = page.getByRole('dialog', { name: 'Копия пресета «Весь трафик — копия»' })
  await expect(copying.getByTestId('new-preset-simple')).toBeDisabled()
  await expect(copying.getByTestId('new-preset-advanced')).toBeChecked()
  await copying.getByTestId('new-preset-create').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Весь трафик — копия — копия')
  await expect(page.getByTestId('preset-advanced')).toBeVisible()
  await expect(page.getByTestId('savebar')).toBeHidden()
  await page.getByTestId('preset-tab-dns').click()
  await expect(page.getByRole('combobox', { name: 'Для прямого трафика' })).toContainText('Системный')
  await page.getByTestId('preset-tab-list').click()
  await expect(page.getByTestId('rule-row')).toHaveCount(2)
  await shot(page, 'adv-routing-copy')

  // The same preset in the simple mode opens in its editor, with the same tabs.
  await page.getByTestId('mode-chip').click()
  await page.getByTestId('mode-switch').click()
  await expect(page).toHaveURL(/#\/preset\//)
  await expect(page.getByTestId('preset-tab-list')).toBeVisible()
  await expect(page.getByTestId('rule-row')).toHaveCount(2)
})

test('a replaced preset takes the place of its draft in «Routing»', async ({ page }) => {
  await toAdvanced(page)
  const linkTo = (advanced: boolean, sites: string[]) =>
    `poros://route/${Buffer.from(
      JSON.stringify({
        kind: 'poros-preset',
        v: 1,
        name: 'Games',
        advanced,
        rules: sites.map((site) => ({ conditions: [{ kind: 'suffix', values: [site] }], action: 'proxy' })),
      }),
    ).toString('base64url')}`
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  const asking = page.getByRole('dialog', { name: 'Пресет с таким названием уже есть' })

  await send(linkTo(true, ['old.example']))
  await page.getByTestId('link-preset-add').click()
  await page.getByTestId('rail-routing').click()
  await page.getByTestId('routing-preset').filter({ hasText: 'Games' }).click()
  await page.getByTestId('rule-new-value').fill('edited.example')
  await page.getByTestId('rule-new-value').press('Enter')
  await expect(page.getByTestId('savebar')).toBeVisible()

  await send(linkTo(false, ['one.example', 'two.example', 'three.example']))
  await expect(asking.getByTestId('same-preset-stays-advanced')).toBeVisible()
  await shot(page, 'adv-same-preset')
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await expect(page.getByTestId('savebar')).toBeHidden()
  await expect(page.getByTestId('rule-value')).toHaveCount(3)
  await expect(page.getByTestId('preset-advanced')).toBeVisible()

  // Imported from «Routing», it is shown at once, with no question of unsaved changes.
  await page.getByTestId('rule-new-value').fill('edited.example')
  await page.getByTestId('rule-new-value').press('Enter')
  await expect(page.getByTestId('savebar')).toBeVisible()
  await page.getByTestId('preset-import').click()
  await page.getByTestId('import-link').fill(linkTo(true, ['four.example', 'five.example']))
  await page.getByTestId('import-add').click()
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await expect(page.getByRole('dialog', { name: 'Сохранить изменения?' })).toBeHidden()
  await expect(page.getByTestId('savebar')).toBeHidden()
  await expect(page.getByTestId('rule-value')).toHaveCount(2)
  await expect(page.getByTestId('rule-value').first()).toHaveValue('four.example')
  await expect(page.getByTestId('routing-preset')).toHaveCount(3)
})

test('an import into «Routing» says what it did, and takes a paste only on top', async ({ page }) => {
  await toAdvanced(page)
  const linkTo = (name: string) => `poros://route/${Buffer.from(JSON.stringify({ kind: 'poros-preset', v: 1, name })).toString('base64url')}`
  const paste = (text: string) =>
    page.evaluate((value) => {
      const data = new DataTransfer()
      data.setData('text/plain', value)
      ;(document.activeElement ?? document.body).dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }))
    }, text)
  const bring = async (name: string) => {
    await page.getByTestId('preset-import').click()
    await page.getByTestId('import-link').fill(linkTo(name))
    await page.getByTestId('import-add').click()
  }
  const notice = page.getByTestId('notice')
  const presets = page.getByTestId('routing-preset')
  const asking = page.getByTestId('same-preset')

  await page.getByTestId('rail-routing').click()
  await bring('Games')
  await expect(notice).toContainText('Пресет «Games» добавлен.')
  await presets.filter({ hasText: 'Весь трафик' }).click()
  await expect(notice).toBeHidden()
  await bring('Games')
  await page.getByTestId('same-preset-replace').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Games')
  await expect(notice).toContainText('Пресет «Games» заменён.')

  // A link brings its question over «Import a preset»: what is pasted is not for the dialog under it.
  await page.getByTestId('preset-import').click()
  await page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [linkTo('Games')])
  await expect(asking).toBeVisible()
  await paste(linkTo('Pasted'))
  await paste(linkTo('Games'))
  await page.waitForTimeout(300)
  await expect(asking).toHaveCount(1)
  await expect(presets).toHaveCount(3)
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()
  await paste(linkTo('Pasted'))
  await expect(page.getByTestId('import-preset')).toBeHidden()
  await expect(presets).toHaveCount(4)
})

test('the dialog opened last is the one on top, with the focus and the clicks', async ({ page }) => {
  await toAdvanced(page)
  const linkTo = (name: string, sites: string[]) => {
    const rules = sites.map((site) => ({ conditions: [{ kind: 'suffix', values: [site] }], action: 'proxy' }))
    return `poros://route/${Buffer.from(JSON.stringify({ kind: 'poros-preset', v: 1, name, advanced: true, rules })).toString('base64url')}`
  }
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  // The dialog or list painted at a point. A dialog under another takes no clicks and elementFromPoint passes over
  // it, so everything takes them for the look.
  const paintedAt = (x: number, y: number) =>
    page.evaluate(
      ([left, top]) => {
        const style = document.createElement('style')
        style.textContent = '* { pointer-events: auto !important }'
        document.head.append(style)
        const layer = document.elementFromPoint(left!, top!)?.closest('[role="dialog"], [role="listbox"]')
        style.remove()
        return { text: layer?.textContent ?? '', focused: !!layer?.contains(document.activeElement) }
      },
      [x, y],
    )
  const middle = () => paintedAt(590, 380)

  for (const name of ['Games', 'Work']) {
    await send(linkTo(name, ['old.example']))
    await page.getByTestId('link-preset-add').click()
    await expect(page.getByTestId('link-preset-add')).toBeHidden()
  }
  await page.getByTestId('rail-routing').click()
  const row = (name: string) => page.getByTestId('routing-preset').filter({ hasText: name })

  // A link over «Import a preset»: what the user sees on top takes the clicks, and what is pasted is not for the
  // dialog under it.
  await page.getByTestId('preset-import').click()
  await send(linkTo('Fresh', ['fresh.example']))
  await expect.poll(middle).toEqual({ text: expect.stringContaining('«Fresh»'), focused: true })
  await page.evaluate((text) => {
    const data = new DataTransfer()
    data.setData('text/plain', text)
    ;(document.activeElement ?? document.body).dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }))
  }, linkTo('Pasted', ['pasted.example']))
  await page.waitForTimeout(300)
  await expect(row('Pasted')).toHaveCount(0)
  await page.getByRole('dialog').getByTestId('link-preset-add').click()
  await expect(row('Fresh')).toBeVisible()
  await expect.poll(middle).toEqual({ text: expect.stringContaining('Импорт пресета'), focused: true })
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)

  // Two questions: the button the user sees is the one that is clicked.
  await page.getByTestId('preset-import').click()
  await page.getByTestId('import-link').fill(linkTo('Games', ['one.example', 'two.example']))
  await page.getByTestId('import-add').click()
  await expect(page.getByTestId('same-preset')).toContainText('«Games»')
  await send(linkTo('Work', ['one.example', 'two.example', 'three.example']))
  await expect(page.getByTestId('same-preset')).toHaveCount(2)
  await expect.poll(middle).toEqual({ text: expect.stringContaining('«Work»'), focused: true })
  await page.getByRole('dialog').getByTestId('same-preset-replace').click()
  await expect(row('Work')).toContainText('3')
  await expect(row('Games')).toContainText('1')
  await expect.poll(middle).toEqual({ text: expect.stringContaining('«Games»'), focused: true })
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)

  // A larger dialog stays under the shade of a smaller one, and so does a list open in it until that one closes.
  await row('Games').click()
  await page.getByTestId('rule-new').click()
  const ruleDialog = page.getByRole('dialog', { name: 'Правило', exact: true })
  const under = (await ruleDialog.boundingBox())!
  await ruleDialog.getByRole('combobox').first().click()
  const list = page.locator('[role="listbox"]')
  const first = list.getByRole('option').first()
  await expect(first).toBeFocused()
  const option = (await first.boundingBox())!
  await send(linkTo('Music', ['music.example']))
  await expect.poll(middle).toEqual({ text: expect.stringContaining('«Music»'), focused: true })
  const overList = await paintedAt(option.x + option.width / 2, option.y + option.height / 2)
  expect(overList.text, 'an open list does not show over the dialog').not.toContain('Домен и поддомены')
  expect((await paintedAt(under.x + 12, under.y + 12)).text, 'the shade covers the dialog under it').toBe('')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('link-preset-add')).toBeHidden()
  await expect(first).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(list).toBeHidden()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)

  // The search is a dialog too.
  await page.keyboard.press('Control+K')
  await expect(page.getByTestId('palette')).toBeVisible()
  await send(linkTo('Films', ['films.example']))
  await expect.poll(middle).toEqual({ text: expect.stringContaining('«Films»'), focused: true })
})

test('a question under another reads its presets again after the answer', async ({ page }) => {
  await toAdvanced(page)
  const linkTo = (count: number) => {
    const rules = Array.from({ length: count }, (_, i) => ({ conditions: [{ kind: 'suffix', values: [`s${i}.example`] }], action: 'proxy' }))
    return `poros://route/${Buffer.from(JSON.stringify({ kind: 'poros-preset', v: 1, name: 'Games', rules })).toString('base64url')}`
  }
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  const questions = page.getByTestId('same-preset')
  const top = page.getByRole('dialog')
  const twoQuestions = async () => {
    await page.getByTestId('preset-import').click()
    await page.getByTestId('import-link').fill(linkTo(2))
    await page.getByTestId('import-add').click()
    await expect(questions).toHaveCount(1)
    await send(linkTo(5))
    await expect(questions).toHaveCount(2)
  }

  await send(linkTo(1))
  await page.getByTestId('link-preset-add').click()
  await page.getByTestId('rail-routing').click()

  await twoQuestions()
  await top.getByTestId('same-preset-create').click()
  await expect(questions).toHaveCount(1)
  await expect(questions).toContainText('появится «Games 3»')
  await top.getByTestId('same-preset-create').click()
  await expect(page.getByTestId('routing-preset').filter({ hasText: 'Games 3' })).toBeVisible()

  await twoQuestions()
  await top.getByTestId('same-preset-replace').click()
  await expect(questions).toHaveCount(1)
  await expect(page.getByTestId('same-preset-current')).toContainText('5 правил')
  await expect(page.getByTestId('same-preset-incoming')).toContainText('2 правила')
})

test('endpoints run beside the server with any preset, with their own rules, files and data for signing in', async ({ page }) => {
  await toAdvanced(page)
  const encode = (text: string) => Buffer.from(text).toString('base64url')
  const office = { type: 'openvpn', name: 'Офис', server: 'vpn.example.com', server_port: 1194, openvpn: { username: 'u', password: 'pw', ca: 'CA' } }
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  await page.getByTestId('import-text').fill(`poros://add/${encode(JSON.stringify(office))}`)
  await page.getByTestId('import-add').click()
  await expect(page.getByTestId('notice')).toContainText('Добавлено: 1 сервер.')

  await page.getByTestId('rail-routing').click()
  await page.getByTestId('routing-tab-endpoints').click()
  await expect(page).toHaveURL(/#\/adv\/routing\/endpoints$/)
  await expect(page.getByTestId('endpoints-empty')).toContainText('Конечных точек нет')
  await shot(page, 'adv-routing-endpoints-empty')

  // A copy of a profile is a draft until it is saved, off.
  await page.getByTestId('endpoint-add').first().click()
  await expect(page.getByTestId('endpoint-add-copy')).toContainText('OpenVPN · Мои серверы')
  await shot(page, 'adv-routing-endpoint-add')
  await page.getByTestId('endpoint-add-copy').click()
  await expect(page.getByTestId('endpoint-name')).toHaveValue('Офис')
  await expect(page.getByTestId('endpoint-card-signIn')).toBeVisible()
  await shot(page, 'adv-routing-endpoint-connection')
  await page.getByTestId('endpoint-save').click()
  await expect(page.getByTestId('savebar')).toBeHidden()
  await expect(page.getByTestId('routing-endpoint')).toHaveCount(1)
  await expect(page.getByTestId('routing-endpoint')).toContainText('выкл')

  // Its rules go through it, without «Where»; the networks of its server come first under a lock.
  await page.getByTestId('endpoint-tab-rules').click()
  await expect(page.getByTestId('rule-networks')).toContainText('Сети сервера')
  await expect(page.getByTestId('rule-new-action')).toHaveCount(0)
  await page.getByTestId('rule-new-kind').click()
  await page.getByRole('option', { name: 'IP или подсеть' }).click()
  await page.getByTestId('rule-new-value').fill('10.8.0.0/16')
  await page.getByTestId('rule-add').click()
  await expect(page.getByTestId('rule-row')).toHaveCount(1)
  await page.getByTestId('rule-new').click()
  const dialog = page.getByRole('dialog', { name: 'Правило' })
  await expect(dialog.getByTestId('rule-through')).toHaveText('Что подойдёт, пойдёт через «Офис».')
  await expect(dialog.getByTestId('rule-target')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await page.getByTestId('endpoint-on').click()
  await shot(page, 'adv-routing-endpoint-rules')
  await page.getByTestId('endpoint-save').click()
  await expect(page.getByTestId('savebar')).toBeHidden()
  await expect(page.getByTestId('routing-endpoint')).toContainText('вкл')

  // Every preset shows the endpoints that are on before its own rules.
  await page.getByRole('tab', { name: 'Пресеты и правила' }).click()
  await page.getByTestId('preset-copy').click()
  await page.getByTestId('new-preset-advanced').click()
  await page.getByTestId('new-preset-create').click()
  await expect(page.getByTestId('rule-endpoints')).toContainText('Офис')
  await expect(page.getByTestId('preset-tab-endpoints')).toHaveCount(0)

  // The file without the data for signing in is the one a colleague gets: its import asks for that data.
  await page.getByTestId('routing-tab-endpoints').click()
  await page.getByTestId('endpoint-export').click()
  const exporting = page.getByRole('dialog', { name: 'Экспортировать «Офис»' })
  await expect(exporting.getByTestId('export-warning')).toHaveCount(0)
  await exporting.getByTestId('export-with').click()
  await expect(exporting.getByTestId('export-warning')).toBeVisible()
  await shot(page, 'adv-routing-endpoint-export')
  await page.keyboard.press('Escape')

  const file = { kind: 'poros-endpoint', v: 1, profile: { type: 'openvpn', name: 'Склад', server: 'gw.example.com', server_port: 443, openvpn: { ca: 'CA' } }, rules: [], need: ['username', 'password'] }
  await page.getByTestId('endpoint-import').click()
  await page.getByTestId('endpoint-import-file').setInputFiles({ name: 'Склад.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)) })
  const fill = page.getByRole('dialog', { name: 'Данные для входа в «Склад»' })
  await expect(fill).toBeVisible()
  await shot(page, 'adv-routing-endpoint-fill')
  await fill.getByLabel('Имя пользователя').fill('petrov')
  await fill.getByLabel('Пароль', { exact: true }).fill('secret')
  await fill.getByTestId('endpoint-fill-done').click()
  await expect(fill).toBeHidden()
  await expect(page.getByTestId('endpoint-need')).toHaveCount(0)
  await expect(page.getByTestId('routing-endpoint')).toHaveCount(2)

  // An endpoint goes after asking.
  await page.getByTestId('endpoint-menu').click()
  await page.getByTestId('endpoint-remove').click()
  await page.getByTestId('endpoint-remove-confirm').click()
  await expect(page.getByTestId('routing-endpoint')).toHaveCount(1)
  await expect(page.getByTestId('endpoint-name')).toHaveValue('Офис')

  // A new draft left for the endpoint shown before it brings that endpoint back.
  await page.getByTestId('endpoint-add').first().click()
  await page.getByTestId('endpoint-add-openvpn').click()
  await expect(page.getByTestId('endpoint-name')).toHaveValue('OpenVPN')
  await page.getByTestId('routing-endpoint').click()
  await page.getByTestId('unsaved-leave').click()
  await expect(page.getByTestId('endpoint-name')).toHaveValue('Офис')
})

test('OpenVPN|BY comes from «New profile» and from an .ovpn whose keys are files, which «From file…» reads', async ({ page }) => {
  await toAdvanced(page)
  const pem = (kind: string, name: string) => ({ name, mimeType: 'application/x-pem-file', buffer: Buffer.from(`-----BEGIN ${kind}-----\nAAAA\n-----END ${kind}-----\n`) })
  const fromFile = (dialog: ReturnType<Page['getByRole']>, path: string, file: ReturnType<typeof pem>) =>
    dialog.locator(`[data-field="${path}"] [data-testid="field-file"]`).setInputFiles(file)

  // «New profile» starts it as the client of OpenVPN|BY does: TCP, the BTLS suites, belt and bash.
  await page.getByTestId('new-profile').click()
  await page.getByTestId('new-openvpn-by').click()
  const editor = page.getByRole('dialog', { name: 'Новый профиль' })
  await expect(editor.getByTestId('profile-chip')).toHaveText('OpenVPN|BY')
  await editor.getByRole('tab', { name: 'Безопасность' }).click()
  await expect(editor.getByLabel('tls-cipher')).toHaveValue(/^DHE-BIGN-WITH-BELT-DWP-HBELT, DHT-BIGN-WITH-BELT-DWP-HBELT/)
  await expect(editor.locator('[data-field="openvpn.key_password"] input')).toBeDisabled()
  await shot(page, 'adv-profile-openvpn-by')
  await editor.getByRole('button', { name: 'Отмена' }).click()
  await expect(editor).toBeHidden()

  // An .ovpn that keeps its keys in files opens in the editor, where «From file…» puts each file into its field.
  const ovpn = 'client\ndev tun\nproto tcp\nremote by.example.com 443\nca CA_crt.pem\ncert client_crt.pem\nkey client_pr.pem\n' +
    'tls-cipher DHE-BIGN-WITH-BELT-DWP-HBELT\ndata-ciphers belt-cfb256\nauth bash512\n'
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  await page.getByTestId('import-text').fill(ovpn)
  await page.getByTestId('import-add').click()
  await expect(page.getByTestId('notice')).toContainText('в отдельных файлах')
  await expect(editor.getByTestId('profile-chip')).toHaveText('OpenVPN|BY')
  await editor.getByRole('tab', { name: 'Безопасность' }).click()
  await fromFile(editor, 'openvpn.ca', pem('CERTIFICATE', 'CA_crt.pem'))
  await expect(editor.getByLabel('Сертификат центра (CA)')).toHaveValue('-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----')
  await fromFile(editor, 'openvpn.cert', pem('CERTIFICATE', 'client_crt.pem'))
  await fromFile(editor, 'openvpn.key', pem('ENCRYPTED PRIVATE KEY', 'client_pr.pem'))
  await editor.getByLabel('Пароль ключа').fill('secret')
  await shot(page, 'adv-profile-openvpn-by-files')
  await editor.getByTestId('profile-save').click()
  await expect(editor).toBeHidden()
  await page.getByTestId('group-item').nth(1).click()
  await expect(page.getByTestId('profile-row')).toContainText('by.example.com')

  // As an endpoint it needs the files and the password of the key, and «From file…» reads them there too.
  await page.getByTestId('rail-routing').click()
  await page.getByTestId('routing-tab-endpoints').click()
  await page.getByTestId('endpoint-import').click()
  await page.getByTestId('endpoint-import-file').setInputFiles({ name: 'office.ovpn', mimeType: 'text/plain', buffer: Buffer.from(ovpn) })
  const fill = page.getByRole('dialog', { name: 'Данные для входа в «by.example.com»' })
  await expect(fill.locator('[data-field]')).toHaveCount(4)
  await fromFile(fill, 'openvpn.ca', pem('CERTIFICATE', 'CA_crt.pem'))
  await fromFile(fill, 'openvpn.cert', pem('CERTIFICATE', 'client_crt.pem'))
  await fromFile(fill, 'openvpn.key', pem('ENCRYPTED PRIVATE KEY', 'client_pr.pem'))
  await fill.getByLabel('Пароль ключа').fill('secret')
  await shot(page, 'adv-routing-endpoint-fill-openvpn-by')
  await fill.getByTestId('endpoint-fill-done').click()
  await expect(fill).toBeHidden()
  await expect(page.getByTestId('endpoint-need')).toHaveCount(0)
  await expect(page.getByTestId('routing-endpoint')).toContainText('by.example.com')
})

test('the DNS settings of the advanced mode take answers on Apply, and the cache and an own dns object on Done', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/dns$/)
  await page.getByTestId('dns-answers').fill('nas.home 192.168.1.20\nprinter.lan 192.168.1.30')
  const answers = page.locator('section', { has: page.getByTestId('dns-answers') })
  await answers.getByTestId('block-apply').click()
  await expect(answers.getByTestId('block-bar')).toHaveCount(0)

  // The cache: what needs it is inactive without it, an optimistic cache not with lifetimes ignored.
  await page.getByTestId('dns-cache').click()
  const cache = page.getByRole('dialog', { name: 'Кэш и таймауты' })
  await cache.getByRole('switch', { name: 'Не учитывать срок жизни ответов' }).click()
  await expect(cache.getByTestId('dns-optimistic')).toBeDisabled()
  await cache.getByTestId('dns-timeout').fill('0')
  await expect(cache.getByTestId('dns-cache-problem')).toHaveText('Таймаут — целое число секунд от 1 до 60.')
  await cache.getByTestId('dns-timeout').fill('5')
  await shot(page, 'adv-settings-dns-cache')
  await cache.getByTestId('dns-cache-done').click()
  await expect(cache).toBeHidden()
  await page.getByTestId('dns-cache').click()
  await expect(cache.getByTestId('dns-timeout')).toHaveValue('5')
  await cache.getByRole('button', { name: 'Отмена' }).click()

  // An own dns object: the core reads it as it is typed, and it replaces the rest of the page.
  await page.getByTestId('dns-object').click()
  const object = page.getByRole('dialog', { name: 'Свой объект DNS' })
  const text = object.getByTestId('dns-object-text')
  await expect(text).toHaveValue(/"detour": "proxy"/)
  await text.fill('{\n  "servers": [{ "type": "https", "tag": "remote", "server": "1.1.1.1", "detour": "proxi" }],\n  "final": "remote"\n}')
  await expect(object.getByTestId('dns-object-problem')).toContainText('unknown outbound "proxi"')
  await expect(object.getByTestId('dns-object-done')).toBeDisabled()
  await shot(page, 'adv-settings-dns-object-problem')
  await text.fill('{\n  "servers": [{ "type": "https", "tag": "remote", "server": "1.1.1.1", "detour": "proxy" }],\n  oops\n}')
  await expect(object.getByTestId('dns-object-problem')).toHaveText('Ошибка JSON в строке 3')
  await text.fill('{\n  "servers": [{ "type": "https", "tag": "remote", "server": "1.1.1.1", "detour": "proxy" }],\n  "final": "remote"\n}')
  await expect(object.getByTestId('dns-object-problem')).toBeHidden()
  await object.getByTestId('dns-object-done').click()
  await expect(page.getByTestId('dns-object-set')).toContainText('Задан свой объект DNS')
  await expect(page.getByRole('combobox', { name: 'Для трафика через сервер' })).toBeDisabled()
  await shot(page, 'adv-settings-dns')

  // The DNS of presets does not apply under it.
  await page.getByTestId('rail-routing').click()
  await page.getByTestId('preset-copy').click()
  await page.getByTestId('new-preset-advanced').click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('preset-tab-dns').click()
  await expect(page.getByTestId('preset-dns-object')).toBeVisible()
  await expect(page.getByRole('combobox', { name: 'Для прямого трафика' })).toBeDisabled()
})

test('«General» of the routing puts a family of addresses first and picks the preset, both at once', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-routing').click()
  await page.getByRole('tab', { name: 'Общее' }).click()
  await expect(page).toHaveURL(/#\/adv\/routing\/common$/)
  // IPv6 is off until it is turned on, and then there is one family alone.
  await expect(page.getByTestId('address-first')).toBeDisabled()
  await page.getByTestId('rail-settings').click()
  await page.getByRole('switch', { name: 'IPv6', exact: true }).click()
  await expect(page.getByRole('switch', { name: 'IPv6', exact: true })).toHaveAttribute('data-state', 'checked')
  await page.getByTestId('rail-routing').click()
  await page.getByRole('tab', { name: 'Общее' }).click()
  await page.getByTestId('address-first').click()
  await page.getByRole('option', { name: 'IPv6' }).click()
  await page.getByTestId('common-preset').click()
  await page.getByRole('option', { name: 'Усиленный обход' }).click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await shot(page, 'adv-routing-common')

  // Leaving asks nothing: both are applied.
  await page.getByRole('tab', { name: 'Пресеты и правила' }).click()
  await expect(page).toHaveURL(/#\/adv\/routing\/rules$/)
  await expect(page.getByRole('combobox', { name: 'Пресет:' })).toHaveText('Усиленный обход')
  await page.getByRole('tab', { name: 'Общее' }).click()
  await expect(page.getByTestId('address-first')).toHaveText('IPv6')
})

test('WARP takes a device from Cloudflare after its terms, and rules send traffic through it', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-routing').click()
  // A rule to WARP while it is off: the editor says the traffic goes through the server, and the lists have its tab.
  await page.getByTestId('preset-copy').click()
  await page.getByTestId('new-preset-advanced').click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('rule-new-value').fill('chatgpt.com')
  await page.getByTestId('rule-new-action').click()
  await page.getByRole('option', { name: 'Через WARP' }).click()
  await page.getByTestId('rule-add').click()
  await expect(page.getByTestId('rule-action').first()).toHaveText('Через WARP')
  await expect(page.getByTestId('warp-off')).toContainText('WARP выключен')
  await page.getByTestId('preset-lists').click()
  const lists = page.getByRole('dialog', { name: /Списки пресета/ })
  await expect(lists.getByTestId('lists-tab-warp')).toHaveText('Через WARP · 1')
  await lists.getByRole('button', { name: 'Отмена' }).click()
  await page.getByTestId('preset-save').click()

  await page.getByRole('tab', { name: 'WARP' }).click()
  await expect(page).toHaveURL(/#\/adv\/routing\/warp$/)
  await expect(page.getByTestId('warp-state')).toHaveText('Конфигурации нет: получите её у Cloudflare или впишите свою.')
  await shot(page, 'adv-routing-warp-empty')
  // On without a device is refused, and the switch goes back.
  await page.getByTestId('warp-on').click()
  await expect(page.getByTestId('notice')).toContainText('Неверное значение')
  await expect(page.getByTestId('warp-on')).toHaveAttribute('data-state', 'unchecked')

  await page.getByTestId('warp-register').click()
  const terms = page.getByRole('dialog', { name: 'Получить конфигурацию WARP?' })
  await expect(terms).toContainText('условия использования Cloudflare WARP')
  await shot(page, 'adv-routing-warp-terms')
  await terms.getByTestId('warp-accept').click()
  await expect(terms).toBeHidden()
  await expect(page.getByTestId('warp-state')).toContainText('Конфигурация получена')
  await expect(page.getByTestId('warp-endpoint')).toHaveValue('162.159.192.1:2408')
  // The core keeps the device at once; with it, the switch stays on.
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await page.getByTestId('warp-on').click()
  await expect(page.getByTestId('warp-on')).toHaveAttribute('data-state', 'checked')
  await shot(page, 'adv-routing-warp')

  // MASQUE keeps a device of its own; the registration domains wait for Apply as the rest of the configuration.
  await page.getByTestId('warp-mode').getByTestId('segment-masque').click()
  await expect(page.getByTestId('warp-endpoint')).toHaveValue('')
  await expect(page.getByRole('combobox', { name: 'Версия HTTP' })).toHaveText('HTTP/3, запасной HTTP/2')
  await page.getByTestId('warp-hosts').click()
  await page.getByTestId('warp-hosts-text').fill('api.cloudflareclient.com\nzero-trust-client.cloudflareclient.com')
  await page.getByTestId('warp-hosts-done').click()
  await expect(page.getByTestId('block-bar')).toBeVisible()
  await shot(page, 'adv-routing-warp-masque')
  await page.getByRole('tab', { name: 'Общее' }).click()
  await page.getByTestId('unsaved-leave').click()
  await page.getByRole('tab', { name: 'WARP' }).click()
  await expect(page.getByTestId('warp-mode').getByTestId('segment-wireguard')).toHaveAttribute('data-state', 'checked')

  // On, the editor no longer warns.
  await page.getByRole('tab', { name: 'Пресеты и правила' }).click()
  await page.getByTestId('routing-preset').filter({ hasText: 'Весь трафик — копия' }).click()
  await expect(page.getByTestId('rule-action').first()).toHaveText('Через WARP')
  await expect(page.getByTestId('warp-off')).toHaveCount(0)
})

test('«Inbound» sets the port and a password of the local proxy, «Tests» the delay test, each card on its Apply', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'Входящие', exact: true }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/inbound$/)
  await expect(page.getByTestId('proxy-port')).toHaveAttribute('placeholder', '2090')
  await expect(page.getByTestId('proxy-username')).toBeDisabled()
  await page.getByTestId('proxy-port').fill('2095')
  const port = page.locator('section', { has: page.getByTestId('proxy-port') })
  await port.getByTestId('block-apply').click()
  await expect(port.getByTestId('block-bar')).toHaveCount(0)
  await page.getByTestId('proxy-auth').click()
  await page.getByTestId('proxy-username').fill('me')
  // Without a password the core refuses it, and the card keeps what was typed.
  const auth = page.locator('section', { has: page.getByTestId('proxy-auth') })
  await auth.getByTestId('block-apply').click()
  await expect(auth.getByTestId('block-problem')).toContainText('Неверное значение')
  await expect(page.getByTestId('proxy-auth')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('proxy-username')).toHaveValue('me')
  await shot(page, 'adv-settings-inbound-refused')
  await page.getByTestId('proxy-password').fill('secret')
  await expect(auth.getByTestId('block-problem')).toHaveCount(0)
  await shot(page, 'adv-settings-inbound')
  await auth.getByTestId('block-apply').click()
  await expect(auth.getByTestId('block-bar')).toHaveCount(0)

  await page.getByRole('link', { name: 'Тесты', exact: true }).click()
  await expect(page.getByTestId('latency-url')).toHaveAttribute('placeholder', 'http://cp.cloudflare.com/')
  await expect(page.getByTestId('latency-timeout')).toHaveValue('3000')
  await expect(page.getByTestId('speed-url')).toBeDisabled()
  await page.getByTestId('speed-mode').click()
  await page.getByRole('option', { name: 'Простая загрузка' }).click()
  await expect(page.getByTestId('speed-url')).toBeEnabled()
  await page.getByTestId('latency-timeout').fill('5000')
  await shot(page, 'adv-settings-tests')
  await page.locator('section', { has: page.getByTestId('speed-mode') }).getByTestId('block-apply').click()
  await page.locator('section', { has: page.getByTestId('latency-timeout') }).getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)

  // The local proxy, from the app menu, is shown with its port and the password in its links.
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('menu-proxy').click()
  const proxy = page.getByRole('dialog', { name: 'Локальный прокси' })
  await expect(proxy).toContainText('127.0.0.1:2095')
  await expect(proxy).toContainText('socks5://me:secret@127.0.0.1:2095')
})

test('«TUN» sets the adapter, its addresses and the ranges it keeps out, with defaults to come back to', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'TUN', exact: true }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/tun$/)
  await expect(page.getByTestId('tun-mtu')).toHaveText('1500')
  await expect(page.getByTestId('tun-bypass')).toHaveValue(/^10\.0\.0\.0\/8\n172\.16\.0\.0\/12/)
  // The adapter applies at once.
  await page.getByTestId('tun-mtu').click()
  await page.getByRole('option', { name: '9000' }).click()
  await page.getByTestId('tun-routing').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await page.getByTestId('tun-ipv4').fill('172.20.1.1/24')
  await page.getByTestId('tun-bypass').fill('10.0.0.0/8\n0.0.0.0/0')
  // A range of every address would leave the TUN with nothing: the core refuses it.
  const ranges = page.locator('section', { has: page.getByTestId('tun-bypass') })
  await ranges.getByTestId('block-apply').click()
  await expect(ranges.getByTestId('block-problem')).toContainText('Неверное значение')
  // The default is what is saved: no change is left.
  await page.getByTestId('tun-bypass-default').click()
  await expect(ranges.getByTestId('block-bar')).toHaveCount(0)
  await shot(page, 'adv-settings-tun')
  const addresses = page.locator('section', { has: page.getByTestId('tun-ipv4') })
  await addresses.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await page.getByTestId('tun-addresses-default').click()
  await expect(page.getByTestId('tun-ipv4')).toHaveValue('172.19.1.1/24')
  await expect(addresses.getByTestId('block-bar')).toBeVisible()
})

test('«Protocols and bypass» sets what profiles «as by default» take', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'Протоколы и обход', exact: true }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/protocols$/)
  await expect(page.getByTestId('mux-concurrency')).toHaveValue('8')
  await page.getByTestId('mux-default').click()
  await page.getByTestId('fragment-default').click()
  await page.getByTestId('fingerprint-default').click()
  await page.getByRole('option', { name: 'chrome', exact: true }).click()
  // A forged handshake by default needs the name it forges: the core refuses it without one.
  await page.getByTestId('spoof-default').click()
  const spoof = page.locator('section', { has: page.getByTestId('spoof-default') })
  await spoof.getByTestId('block-apply').click()
  await expect(spoof.getByTestId('block-problem')).toContainText('Неверное значение')
  await page.getByTestId('spoof-sni').fill('www.example.com')
  await shot(page, 'adv-settings-protocols')
  await spoof.getByTestId('block-apply').click()
  await page.locator('section', { has: page.getByTestId('mux-default') }).getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await expect(page.getByTestId('fragment-default')).toHaveAttribute('data-state', 'checked')
})

test('«Network» sets the clock of the core on Apply and «Security» the certificate checks at once', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'Сеть', exact: true }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/net$/)
  await expect(page.getByTestId('ntp-server')).toBeDisabled()
  await page.getByTestId('ntp').click()
  // A clock without a server to ask: the core refuses it.
  await page.getByTestId('ntp-server').fill('')
  const clock = page.locator('section', { has: page.getByTestId('ntp') })
  await clock.getByTestId('block-apply').click()
  await expect(clock.getByTestId('block-problem')).toContainText('Неверное значение')
  await page.getByTestId('ntp-server').fill('time.example.com')
  await page.getByTestId('ntp-interval').fill('15')
  await page.getByTestId('ignore-tls').click()
  await shot(page, 'adv-settings-net')
  await clock.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)

  await page.getByRole('link', { name: 'Безопасность', exact: true }).click()
  await expect(page).toHaveURL(/#\/adv\/settings\/security$/)
  await page.getByTestId('xray-system-certs').click()
  await page.getByTestId('insecure-default').click()
  await shot(page, 'adv-settings-security')
  await page.getByRole('link', { name: 'Сеть', exact: true }).click()
  await page.getByRole('link', { name: 'Безопасность', exact: true }).click()
  await expect(page.getByTestId('insecure-default')).toHaveAttribute('data-state', 'checked')
})

test('«Subscriptions» asks with a request of its own, «Help» copies the debug information, «Log» keeps more lines', async ({ page }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.locator('a[href="#/adv/settings/subs"]').click()
  // The device data take hwid, os, osVersion and model alone.
  await page.getByTestId('sub-device-data').fill('serial=1')
  const request = page.locator('section', { has: page.getByTestId('sub-device-data') })
  await request.getByTestId('block-apply').click()
  await expect(request.getByTestId('block-problem')).toContainText('Неверное значение')
  await page.getByTestId('sub-device-data').fill('hwid=abc, model=Pixel 8')
  await page.getByTestId('sub-user-agent').fill('v2rayN/7.0')
  await shot(page, 'adv-settings-subs')
  await request.getByTestId('block-apply').click()
  await expect(request.getByTestId('block-bar')).toHaveCount(0)

  await page.locator('a[href="#/adv/settings/help"]').click()
  await page.getByTestId('debug-info').click()
  await expect(page.getByTestId('debug-info')).toContainText('Скопировано')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('Poros stub')
  await page.getByTestId('update-beta').click()
  await expect(page.getByTestId('update-beta')).toHaveAttribute('data-state', 'checked')
  await shot(page, 'adv-settings-help')

  await page.locator('a[href="#/adv/settings/logging"]').click()
  await expect(page.getByTestId('log-lines')).toHaveValue('500')
  await page.getByTestId('log-lines').fill('50')
  await page.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-problem')).toContainText('Неверное значение')
  await page.getByTestId('log-lines').fill('5000')
  await shot(page, 'adv-settings-logging')
  await page.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
})

test('«Log» shows the end of the log and filters it by text, case, a regular expression and level', async ({ page }) => {
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await toAdvanced(page)
  await page.getByTestId('rail-logs').click()
  await expect(page).toHaveURL(/#\/adv\/logs$/)
  const lines = page.getByTestId('log-lines')
  await expect(lines).toContainText('connection: running')
  await page.getByTestId('log-level').click()
  await page.getByRole('option', { name: 'Предупреждения' }).click()
  await expect(lines).not.toContainText('connection: running')
  await expect(lines).toContainText('stream reset')
  await page.getByTestId('log-level').click()
  await page.getByRole('option', { name: 'Все уровни' }).click()
  await page.getByTestId('log-filter').fill('STREAM')
  await expect(lines).toContainText('stream reset')
  await page.getByTestId('log-case').click()
  await expect(lines).toContainText('Под фильтр ничего не подходит')
  await page.getByTestId('log-case').click()
  await page.getByTestId('log-regex').click()
  await page.getByTestId('log-filter').fill(String.raw`sing-box \d+`)
  await expect(lines).toContainText('sing-box 1.15.0')
  await expect(lines).not.toContainText('stream reset')
  await page.getByTestId('log-filter').fill('(')
  await expect(page.getByText('Регулярное выражение с ошибкой')).toBeVisible()
  await page.getByTestId('log-filter').fill('')
  await shot(page, 'adv-logs')
  await page.getByTestId('log-copy').click()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('stream reset')
  await page.getByTestId('log-clear').click()
  await expect(lines).toContainText('Журнал пуст')
})

test('«Connections» lists the connections by process or in a list, filters and closes them', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-connections').click()
  await expect(page.getByTestId('conn-idle')).toBeVisible()
  await page.getByTestId('start').click()
  await page.getByRole('dialog').getByRole('checkbox').first().click()
  await page.getByRole('dialog').getByRole('checkbox').nth(1).click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('conn-active')).toHaveText('Активно: 5')
  await expect(page.getByTestId('conn-process')).toHaveCount(4)
  await expect(page.getByTestId('conn-process').first()).toContainText('steam.exe')
  await expect(page.getByTestId('conn-process').last()).toContainText('Система')
  // The server's connections by its name.
  await page.getByTestId('conn-filter').fill('germany')
  await expect(page.getByTestId('conn-row')).toHaveCount(3)
  await page.getByTestId('conn-filter').fill('')
  await page.getByTestId('segment-list').click()
  await expect(page.getByTestId('conn-row')).toHaveCount(5)
  // A few seconds of speed for the chart.
  await page.waitForTimeout(2500)
  await shot(page, 'adv-connections')
  // The legend names the lines; the pointer or the arrow keys show both speeds of one second.
  await expect(page.getByTestId('speed-legend-download')).toContainText(/Загрузка.*\/с/)
  await expect(page.getByTestId('speed-legend-upload')).toContainText(/Отдача.*\/с/)
  const plot = page.getByTestId('speed-plot')
  const box = (await plot.boundingBox())!
  await page.mouse.move(box.x + box.width - 2, box.y + box.height / 2)
  const tip = page.getByTestId('speed-tip')
  await expect(tip).toContainText(/^Сейчас.*\/с.*Загрузка.*\/с.*Отдача$/)
  await shot(page, 'adv-connections-chart')
  await page.mouse.move(box.x - 40, box.y - 40)
  await expect(tip).toBeHidden()
  await plot.focus()
  await page.keyboard.press('ArrowLeft')
  await expect(tip).toContainText(/^1 с назад/)
  await plot.blur()
  await expect(tip).toBeHidden()
  await page.getByTestId('conn-row').filter({ hasText: 'www.example.com' }).click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Закрыть соединение' }).click()
  await expect(page.getByTestId('conn-active')).toHaveText('Активно: 4')
  await page.getByTestId('conn-row').first().click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Закрыть все соединения' }).click()
  await expect(page.getByTestId('conn-active')).toHaveText('Активно: 0')
})

test('«Statistics → Now» shows the core, the connection, the network and the next update of subscriptions', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-stats').click()
  await expect(page).toHaveURL(/#\/adv\/stats\/now$/)
  await expect(page.getByTestId('stats-process')).toContainText('88 МБ')
  await expect(page.getByTestId('stats-network')).toContainText('Ethernet')
  await expect(page.getByTestId('stats-next-update')).toContainText('через 4 часа')
  await page.getByTestId('start').click()
  await page.getByRole('dialog').getByRole('checkbox').first().click()
  await page.getByRole('dialog').getByRole('checkbox').nth(1).click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('stats-process')).toContainText('sing-box stub')
  await expect(page.getByTestId('stats-config')).toContainText('Germany')
  await expect(page.getByTestId('stats-network')).toContainText('Соединений через сервер3')
  await page.waitForTimeout(2500)
  await shot(page, 'adv-stats-now')
})

test('«Statistics → Traffic» sums the history by profile and by application for a period', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-stats').click()
  await page.getByRole('tab', { name: 'Трафик' }).click()
  await expect(page).toHaveURL(/#\/adv\/stats\/traffic$/)
  await expect(page.getByTestId('traffic-profiles').locator('tbody tr')).toHaveCount(3)
  await expect(page.getByTestId('traffic-profiles')).toContainText('Germany')
  await expect(page.getByTestId('traffic-apps').locator('tbody tr').first()).toContainText('chrome.exe')
  await expect(page.getByTestId('traffic-apps')).toContainText('10 ГБ')
  await page.getByTestId('traffic-period').click()
  await page.getByRole('option', { name: 'Последние 7 дней' }).click()
  await expect(page.getByTestId('traffic-apps')).toContainText('69,9 ГБ')
  await shot(page, 'adv-stats-traffic')

  // The history needs the statistics of connections.
  await page.getByTestId('rail-settings').click()
  await page.locator('a[href="#/adv/settings/logging"]').click()
  await page.getByTestId('stats').click()
  await expect(page.getByTestId('traffic-history')).toBeDisabled()
  await page.getByTestId('rail-stats').click()
  await page.getByRole('tab', { name: 'Трафик' }).click()
  await expect(page.getByTestId('traffic-off')).toBeVisible()
})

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

test('the wizard in the advanced mode adds a link to one server as a profile and ends on the profiles', async ({ page }) => {
  await page.goto('/')
  await page.getByTestId('wizard-mode-advanced').click()
  await expect(page.getByTestId('wizard-mode-advanced').getByRole('radio')).toBeChecked()
  await shot(page, 'wizard-mode-advanced')
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByLabel('Ссылка подписки').fill('trojan://p@tr.example.com:443#Home')
  await page.getByLabel('Ссылка подписки').press('Enter')
  await expect(page.getByTestId('link-server')).toHaveText('Это ссылка на один сервер. Poros добавил её как профиль в «Мои серверы».')
  await shot(page, 'wizard-server')
  // Another link replaces the server the wizard added, rather than leaving it behind.
  await page.getByLabel('Ссылка подписки').fill('trojan://p@nl.example.com:443#Office')
  await page.getByLabel('Ссылка подписки').press('Enter')
  await expect(page.getByTestId('link-server')).toBeVisible()
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByRole('button', { name: 'Готово' }).click()
  await expect(page.getByTestId('profiles-table')).toBeVisible()
  await expect(page.getByTestId('profile-row')).toHaveCount(1)
  await expect(page.getByTestId('profile-row')).toContainText('Office')
  await expect(page.getByTestId('mode-chip')).toHaveText('Расширенный режим')
})

test('the wizard reads the link of a subscription from a QR code on the screen', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Далее' }).click()
  await page.getByTestId('link-scan').click()
  await expect(page.getByTestId('link-failure')).toContainText('QR-код на экране не найден')
  await shot(page, 'wizard-scan-none')
  await page.evaluate(() => {
    ;(window as { porosScreenQr?: string[] }).porosScreenQr = ['https://sub.example.com/u/8f3a2c']
  })
  await page.getByTestId('link-scan').click()
  await expect(page.getByLabel('Ссылка подписки')).toHaveValue('https://sub.example.com/u/8f3a2c')
  await expect(page.getByTestId('link-found')).toBeVisible()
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

test('the search, Ctrl+K, opens settings, profiles and presets', async ({ page }) => {
  await toAdvanced(page)
  await page.keyboard.press('Control+KeyK')
  const palette = page.getByTestId('palette')
  await expect(palette).toBeVisible()
  await expect(palette.getByTestId('palette-item').first()).toHaveText('Новый профиль')
  await page.getByTestId('palette-input').fill('strict')
  await expect(palette.getByTestId('palette-item').first()).toContainText('Strict Route')
  await shot(page, 'adv-palette')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/settings\/tun$/)
  await expect(palette).toBeHidden()

  // A setting low on its page: the page scrolls to it.
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('path mtu')
  await expect(palette.getByTestId('palette-item').first()).toContainText('Disable Path MTU Discovery')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/settings\/protocols$/)
  await expect(page.getByText('Disable Path MTU Discovery', { exact: true })).toBeInViewport()

  // A profile by its address: its row is selected in «Profiles».
  await page.getByTestId('rail-search').click()
  await page.getByTestId('palette-input').fill('nl.example')
  await expect(palette.getByTestId('palette-item')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#\/adv\/profiles$/)
  await expect(page.locator('[data-testid="profile-row"][aria-selected="true"]')).toContainText('Netherlands')

  // A preset by a word of its name, a click on it.
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('весь трафик')
  await palette.getByTestId('palette-item').filter({ hasText: 'Весь трафик' }).click()
  await expect(page).toHaveURL(/#\/adv\/routing\/rules\/all$/)
  await page.keyboard.press('Control+KeyK')
  await page.getByTestId('palette-input').fill('zzzz')
  await expect(palette.getByTestId('palette-empty')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(palette).toBeHidden()
})

test('«Hotkeys» records shortcuts, names the wrong ones, and the window and Windows act on them', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.locator('a[href="#/adv/settings/hotkeys"]').click()
  const system = page.getByTestId('hotkey-system')
  await system.getByTestId('key-recorder').click()
  await expect(system.getByTestId('key-recorder')).toHaveText('Нажмите сочетание…')
  await page.keyboard.press('Control+Alt+KeyY')
  await expect(system.getByTestId('key-recorder')).toHaveText('Ctrl+Alt+Y')
  // No modifier, and the keys of another action, are named.
  const show = page.getByTestId('hotkey-show')
  await show.getByTestId('key-recorder').click()
  await page.keyboard.press('KeyP')
  await expect(show.getByTestId('hotkey-problem')).toHaveText('Нужен Ctrl, Alt, Shift или Win.')
  await show.getByTestId('key-recorder').click()
  await page.keyboard.press('Control+Alt+KeyY')
  await expect(show.getByTestId('hotkey-problem')).toHaveText('Это сочетание уже у «System вкл/выкл».')
  await show.getByTestId('key-clear').click()
  await expect(show.getByTestId('hotkey-problem')).toHaveCount(0)

  // The window's own: F7 for the log, Ctrl+K twice is refused.
  await page.getByTestId('menu-keys-open').click()
  const logs = page.getByTestId('menu-key-logs')
  await logs.getByTestId('key-recorder').click()
  await page.keyboard.press('F7')
  const startStop = page.getByTestId('menu-key-startStop')
  await startStop.getByTestId('key-recorder').click()
  await page.keyboard.press('Control+KeyK')
  await expect(startStop.getByTestId('menu-key-problem')).toHaveText('Это сочетание уже у «Поиск».')
  await expect(page.getByTestId('menu-keys-done')).toBeDisabled()
  await shot(page, 'adv-menu-keys')
  await startStop.getByTestId('key-clear').click()
  await page.getByTestId('menu-keys-done').click()
  await shot(page, 'adv-hotkeys')
  // The window's own apply on Done, the shortcuts of Windows on Apply of their card.
  await page.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)

  await page.getByTestId('rail-profiles').click()
  await page.getByTestId('profiles-table').click()
  await page.keyboard.press('F7')
  await expect(page).toHaveURL(/#\/adv\/logs$/)
  await page.getByTestId('rail-profiles').click()
  await page.getByRole('button', { name: 'Импорт' }).click()
  await expect(page.getByRole('menuitem', { name: 'Из буфера обмена' })).toContainText('Ctrl+V')
  await page.keyboard.press('Escape')

  // A shortcut of Windows: System comes on as from the tray.
  await expect(page.getByTestId('system')).toHaveAttribute('aria-checked', 'false')
  await page.evaluate(() => window.dispatchEvent(new CustomEvent('poros-hotkey', { detail: 'system' })))
  await expect(page.getByTestId('system')).toHaveAttribute('aria-checked', 'true')
})

test('«Backup» saves the chosen parts in a file and restores them after showing what it holds', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.locator('a[href="#/adv/settings/backup"]').click()
  await page.getByTestId('backup-part-otp').getByRole('switch').click()
  await shot(page, 'adv-backup')
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const download = await saving
  expect(download.suggestedFilename()).toMatch(/^poros-backup-\d{4}-\d{2}-\d{2}\.json$/)
  const file = await download.path()
  const text = (await import('node:fs')).readFileSync(file, 'utf8')
  expect((JSON.parse(text) as { parts: string[] }).parts).toEqual(['profiles', 'routing', 'settings'])

  // A setting changed since, put back by the backup.
  await page.locator('a[href="#/adv/settings/logging"]').click()
  await page.getByTestId('log-lines').fill('900')
  await page.getByTestId('block-apply').click()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)
  await page.locator('a[href="#/adv/settings/backup"]').click()
  await page.getByTestId('backup-file').setInputFiles(file)
  const dialog = page.getByTestId('restore-dialog')
  await expect(dialog).toContainText('серверов: 3')
  await expect(dialog.getByTestId('restore-part-otp')).toHaveCount(0)
  await dialog.getByTestId('restore-part-profiles').click()
  await shot(page, 'adv-backup-restore')
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('backup-restored')).toContainText('Восстановлено из копии от')
  await page.locator('a[href="#/adv/settings/logging"]').click()
  await expect(page.getByTestId('log-lines')).toHaveValue('500')

  // A file of something else is refused, nothing changes.
  await page.locator('a[href="#/adv/settings/backup"]').click()
  await page.getByTestId('backup-file').setInputFiles({ name: 'other.json', mimeType: 'application/json', buffer: Buffer.from('{"kind":"poros-route"}') })
  await expect(page.getByTestId('notice')).toContainText('Это не резервная копия Poros')
})

test('a backup with a password shows nothing of what it holds and opens only with its password', async ({ page }) => {
  await toAdvanced(page)
  await page.getByTestId('rail-settings').click()
  await page.locator('a[href="#/adv/settings/backup"]').click()
  await page.getByTestId('backup-encrypt').click()
  await page.getByTestId('backup-password').fill('correct horse')
  await page.getByTestId('backup-repeat').fill('correct hors')
  await expect(page.getByTestId('backup-mismatch')).toContainText('Пароли не совпадают')
  await expect(page.getByTestId('backup-create')).toBeDisabled()
  await page.getByTestId('backup-repeat').fill('correct horse')
  await expect(page.getByTestId('backup-mismatch')).toHaveCount(0)
  await shot(page, 'adv-backup-password')
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const download = await saving
  const buffer = (await import('node:fs')).readFileSync(await download.path())
  expect(Object.keys(JSON.parse(buffer.toString('utf8')) as object)).toEqual(['kind', 'v', 'sealed'])
  await expect(page.getByTestId('backup-password')).toHaveValue('')

  // The file under its own name, which the dialog shows.
  await page.getByTestId('backup-file').setInputFiles({ name: download.suggestedFilename(), mimeType: 'application/json', buffer })
  await expect(page.getByTestId('restore-locked')).toContainText('зашифрован паролем')
  await page.getByTestId('restore-password').fill('correct horse ')
  await page.getByTestId('restore-unlock').click()
  await expect(page.getByTestId('restore-error')).toContainText('Пароль не подходит к этой копии')
  await shot(page, 'adv-backup-locked')
  await page.getByTestId('restore-password').fill('correct horse')
  await page.getByTestId('restore-password').press('Enter')
  await expect(page.getByTestId('restore-dialog')).toContainText('серверов: 3')
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('backup-restored')).toContainText('Восстановлено из копии от')
})

test('the simple mode keeps all of its data in one backup and puts all of it back', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.locator('a[href="#/settings/backup"]').click()
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const file = await (await saving).path()
  await page.getByTestId('backup-file').setInputFiles(file)
  const dialog = page.getByTestId('restore-dialog')
  await expect(dialog).toContainText('Профили')
  await expect(dialog).toContainText('Текущие данные заменятся данными из файла.')
  await expect(dialog.getByRole('checkbox')).toHaveCount(0)
  await shot(page, 'simple-backup-restore')
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('backup-restored')).toBeVisible()
})

test('every editor asks before it closes with changes, and closes at once without them', async ({ page }) => {
  await toAdvanced(page)
  const question = page.getByRole('dialog', { name: 'Сохранить изменения?' })

  // The group: Cancel without changes closes; with them it asks, and Save of the question saves.
  await page.getByTestId('edit-group').click()
  const group = page.getByRole('dialog', { name: 'Группа' })
  await group.getByTestId('group-cancel').click()
  await expect(group).toBeHidden()
  await page.getByTestId('edit-group').click()
  await group.getByTestId('group-name').fill('Подписка')
  await group.getByTestId('group-cancel').click()
  await expect(question).toContainText('В окне есть несохранённые изменения.')
  await question.getByTestId('unsaved-save').click()
  await expect(group).toBeHidden()
  await expect(page.getByTestId('group-title')).toHaveText('Подписка')

  // A rule: its cross asks too; «Close without saving» puts nothing into the preset.
  await page.getByTestId('rail-routing').click()
  await page.getByTestId('preset-copy').click()
  await page.getByTestId('new-preset-advanced').click()
  await page.getByTestId('new-preset-create').click()
  const rows = await page.getByTestId('rule-value').count()
  await page.getByTestId('rule-new').click()
  const rule = page.getByRole('dialog', { name: 'Правило' })
  await rule.getByTestId('rule-cancel').click()
  await expect(rule).toBeHidden()
  await page.getByTestId('rule-new').click()
  await rule.getByTestId('rule-values').first().fill('example.com')
  await rule.getByRole('button', { name: 'Закрыть', exact: true }).click()
  await question.getByTestId('unsaved-leave').click()
  await expect(rule).toBeHidden()
  await expect(page.getByTestId('rule-value')).toHaveCount(rows)

  // The lists of the preset: Escape asks, and Escape on the question keeps what is typed.
  await page.getByTestId('preset-lists').click()
  const lists = page.getByRole('dialog', { name: /Списки пресета/ })
  const text = lists.getByTestId('lists-text')
  await text.fill('suffix:example.org')
  await page.keyboard.press('Escape')
  await expect(question).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(question).toBeHidden()
  await expect(text).toHaveValue('suffix:example.org')
  await lists.getByTestId('lists-cancel').click()
  await question.getByTestId('unsaved-leave').click()
  await expect(lists).toBeHidden()

  // The registration domains of WARP: a click on the mask asks.
  await page.getByRole('tab', { name: 'WARP' }).click()
  await page.getByTestId('warp-hosts').click()
  await page.getByTestId('warp-hosts-text').fill('api.cloudflareclient.com')
  await clickMask(page)
  await question.getByTestId('unsaved-leave').click()
  await expect(page.getByTestId('warp-hosts-text')).toBeHidden()
  await expect(page.getByTestId('block-bar')).toHaveCount(0)

  // The DNS cache: Save of the question applies it.
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  await page.getByTestId('dns-cache').click()
  const cache = page.getByRole('dialog', { name: 'Кэш и таймауты' })
  await cache.getByTestId('dns-timeout').fill('7')
  await cache.getByTestId('dns-cache-cancel').click()
  await question.getByTestId('unsaved-save').click()
  await expect(cache).toBeHidden()
  await page.getByTestId('dns-cache').click()
  await expect(cache.getByTestId('dns-timeout')).toHaveValue('7')
  await cache.getByTestId('dns-cache-cancel').click()
  await expect(cache).toBeHidden()

  // An own dns object that does not read: the question cannot save it, only close without it.
  await page.getByTestId('dns-object').click()
  const object = page.getByRole('dialog', { name: 'Свой объект DNS' })
  await object.getByTestId('dns-object-text').fill('{ oops')
  await expect(object.getByTestId('dns-object-problem')).toBeVisible()
  await object.getByTestId('dns-object-cancel').click()
  await expect(question.getByTestId('unsaved-save')).toBeDisabled()
  await shot(page, 'adv-unsaved-cannot-save')
  await question.getByTestId('unsaved-leave').click()
  await expect(object).toBeHidden()
  await expect(page.getByTestId('dns-object-set')).toHaveCount(0)

  // The shortcuts of the menu.
  await page.locator('a[href="#/adv/settings/hotkeys"]').click()
  await page.getByTestId('menu-keys-open').click()
  const keys = page.getByRole('dialog', { name: 'Сочетания меню' })
  await page.getByTestId('menu-key-logs').getByTestId('key-recorder').click()
  await page.keyboard.press('F7')
  await keys.getByTestId('menu-keys-cancel').click()
  await question.getByTestId('unsaved-leave').click()
  await expect(keys).toBeHidden()
  await page.getByTestId('menu-keys-open').click()
  await expect(page.getByTestId('menu-key-logs').getByTestId('key-recorder')).not.toContainText('F7')
  await keys.getByTestId('menu-keys-cancel').click()
  await expect(keys).toBeHidden()

  // A code of OTP from a link: the question saves it.
  await page.getByTestId('rail-tools').click()
  await page.getByTestId('otp-add').click()
  const otp = page.getByTestId('otp-dialog')
  await page.getByTestId('otp-cancel').click()
  await expect(otp).toBeHidden()
  await page.getByTestId('otp-add').click()
  await otp.getByTestId('otp-link').fill('otpauth://totp/GitHub:poros-dev?secret=JBSWY3DPEHPK3PXP&issuer=GitHub')
  await expect(otp.getByTestId('otp-name')).toHaveValue('GitHub')
  await page.keyboard.press('Escape')
  await question.getByTestId('unsaved-save').click()
  await expect(otp).toBeHidden()
  await expect(page.getByTestId('otp-row')).toHaveCount(1)
})
