import { expect, test } from '@playwright/test'

import { clickMask, shot, toAdvanced } from './desktopHelpers'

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
