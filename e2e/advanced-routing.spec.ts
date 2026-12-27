import { expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'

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
