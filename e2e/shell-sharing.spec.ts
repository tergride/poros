import { expect, test } from '@playwright/test'

import { shot } from './desktopHelpers'
import { throughWizard } from './firstStart'

test('a preset is shared as a QR code, a link and a file, and imported from each', async ({ page }) => {
  await throughWizard(page)
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await page.getByTestId('preset-copy').first().click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('preset-name').fill('Канал')
  await page.getByTestId('rule-new-value').fill('example.org')
  await page.getByTestId('rule-new-value').press('Enter')
  await page.getByTestId('preset-save').click()
  const mine = page.getByTestId('preset').filter({ hasText: 'Канал' })
  await expect(mine).toBeVisible()

  // «Share»: the code, the link to copy, the picture of the code and the file.
  await mine.getByRole('button', { name: 'Ещё' }).click()
  await page.getByTestId('preset-share').click()
  const share = page.getByRole('dialog', { name: 'Поделиться «Канал»' })
  await expect(share.getByTestId('share-qr')).toBeVisible()
  await shot(page, 'preset-share')
  const link = await share.getByTestId('share-link').inputValue()
  expect(link).toMatch(/^poros:\/\/route\//)
  await share.getByTestId('share-copy-link').click()
  await expect(share.getByTestId('share-copy-link')).toHaveText('Скопировано')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link)
  await share.getByTestId('share-copy-qr').click()
  await expect(share.getByTestId('share-copy-qr')).toHaveText('QR-код скопирован')
  await expect.poll(() => page.evaluate(async () => (await navigator.clipboard.read()).flatMap((item) => item.types))).toContain('image/png')
  const saving = page.waitForEvent('download')
  await share.getByTestId('share-export').click()
  const download = await saving
  expect(download.suggestedFilename()).toBe('Канал.json')
  const file = (await import('node:fs')).readFileSync(await download.path())
  expect(JSON.parse(file.toString('utf8'))).toMatchObject({ kind: 'poros-preset', v: 1, name: 'Канал' })
  await expect(share.getByTestId('share-saved')).toHaveText('Сохранено: Канал.json')
  await shot(page, 'preset-share-done')
  await page.keyboard.press('Escape')
  await expect(share).toBeHidden()

  // «Import a preset»: a pasted picture, a picked picture and file, a dropped picture and a link. The stub reads
  // every picture as what the page puts into window.porosPictureQr.
  await page.evaluate((text) => {
    ;(window as { porosPictureQr?: string[] }).porosPictureQr = [text]
  }, link)
  const dialog = page.getByRole('dialog', { name: 'Импорт пресета' })
  const importing = async () => {
    await page.getByTestId('preset-import').click()
    await expect(dialog).toBeVisible()
  }
  // Each brings the name of a preset there is: Poros asks, and here it adds a new one.
  const added = async (name: string) => {
    await page.getByTestId('same-preset-create').click()
    await expect(dialog, `the dialog closes on «${name}» added`).toBeHidden()
    await expect(page.getByText(`Пресет «${name}» добавлен.`)).toBeVisible()
  }
  const send = (type: 'dragover' | 'drop', target: string) =>
    page.evaluate(
      ([kind, testid]) => {
        const zone = document.querySelector(`[data-testid="${testid}"]`)
        if (!zone) throw new Error(`no ${testid}`)
        const data = new DataTransfer()
        data.items.add(new File(['png'], 'preset.png', { type: 'image/png' }))
        const init = { bubbles: true, cancelable: true }
        zone.dispatchEvent(new DragEvent(kind, { ...init, dataTransfer: data }))
      },
      [type, target] as const,
    )
  const picture = { name: 'preset.png', mimeType: 'image/png', buffer: Buffer.from('png') }

  // The picture of the code copied in «Share» is still in the clipboard.
  await importing()
  await shot(page, 'preset-import')
  await page.keyboard.press('Control+V')
  await added('Канал 2')

  await importing()
  await dialog.getByTestId('import-file').setInputFiles(picture)
  await added('Канал 3')

  await importing()
  await dialog.getByTestId('import-file').setInputFiles({ name: 'Канал.json', mimeType: 'application/json', buffer: file })
  await added('Канал 4')

  await importing()
  await send('dragover', 'import-drop')
  await expect(dialog.getByTestId('import-drop')).toHaveClass(/border-act/)
  await send('drop', 'import-drop')
  await added('Канал 5')

  await importing()
  await dialog.getByTestId('import-link').fill(link)
  await dialog.getByTestId('import-link').press('Enter')
  await added('Канал 6')

  // What fails is said in the dialog, which stays open.
  await importing()
  await page.evaluate(() => {
    ;(window as { porosPictureQr?: string[] }).porosPictureQr = ['https://example.com/']
  })
  await dialog.getByTestId('import-file').setInputFiles(picture)
  await expect(dialog.getByTestId('import-error')).toHaveText('На картинке нет QR-кода пресета Poros.')
  await dialog.getByTestId('import-file').setInputFiles({ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('x') })
  await expect(dialog.getByTestId('import-error')).toHaveText('Подходит картинка PNG, JPEG или GIF с QR-кодом или файл пресета .json.')
  await dialog.getByTestId('import-file').setInputFiles({ name: 'other.json', mimeType: 'application/json', buffer: Buffer.from('{"kind":"other"}') })
  await expect(dialog.getByTestId('import-error')).toHaveText('В файле нет пресета Poros.')
  await dialog.getByTestId('import-link').fill('https://example.com/')
  await dialog.getByTestId('import-add').click()
  await expect(dialog.getByTestId('import-error')).toContainText('Это не ссылка на пресет Poros')
  await shot(page, 'preset-import-error')
  await page.keyboard.press('Escape')
  // Two built-in presets and six of the user's.
  await expect(page.getByTestId('preset')).toHaveCount(8)
})

test('poros:// links open a dialog and add only after a yes', async ({ page }) => {
  await throughWizard(page)
  const encode = (text: string) => Buffer.from(text).toString('base64url')
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])

  await send(`poros://addsub/${encode('https://vpn.example.org/s/71bd#Work')}`)
  const add = page.getByRole('dialog', { name: 'Добавить подписку' })
  await expect(add.getByLabel('Ссылка подписки')).toHaveValue('https://vpn.example.org/s/71bd')
  await expect(add.getByPlaceholder('Возьмём из подписки')).toHaveValue('Work')
  await shot(page, 'link-subscription')
  await add.getByTestId('add-subscription').click()
  await expect(add).toBeHidden()
  await expect(page.getByTestId('server-group')).toHaveCount(2)

  // The same subscription again, and as the plain URL: nothing to add, it is updated or shown, from any screen.
  await send(`poros://addsub/${encode('https://vpn.example.org/s/71bd#Другое название')}`)
  const known = page.getByRole('dialog', { name: 'Подписка уже добавлена' })
  await expect(known).toContainText('Подписка «Work» уже есть в Poros.')
  await expect(known.getByTestId('known-summary')).toContainText('3 сервера · обновлена')
  await shot(page, 'link-known')
  await known.getByTestId('known-update').click()
  await expect(known).toBeHidden()
  await expect(page.getByTestId('server-group')).toHaveCount(2)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Настройки' }).click()
  await send('poros://addsub/https://vpn.example.org/s/71bd')
  await known.getByTestId('known-show').click()
  await expect(known).toBeHidden()
  await expect(page).toHaveURL(/#\/main$/)
  await expect(page.getByTestId('server-group').filter({ hasText: 'Work' }).getByTestId('server')).toHaveCount(3)

  const preset = encode(
    JSON.stringify({
      kind: 'poros-preset',
      v: 1,
      based_on: 'all',
      name: 'Дом',
      rules: [{ name: '', conditions: [{ kind: 'suffix', values: ['example.org'] }], invert: false, off: false, action: 'block' }],
      dns: 'tls://1.1.1.1',
    }),
  )
  await send(`poros://route/${preset}`)
  const ask = page.getByRole('dialog', { name: 'Добавить пресет из ссылки?' })
  await expect(ask).toContainText('Пресет «Дом» появится в «Моих пресетах»')
  await expect(ask.getByTestId('link-preset-summary')).toHaveText(
    'На основе «Весь трафик»: 1 правило. Свой DNS.',
  )
  await shot(page, 'link-preset')
  await ask.getByTestId('link-preset-add').click()
  await expect(ask).toBeHidden()

  const server = { type: 'trojan', name: 'Home', server: 'de.example.com', server_port: 443, trojan: { password: 'p' } }
  await send(`poros://add/${encode(JSON.stringify(server))}`)
  await expect(add.getByTestId('link-failure')).toContainText('Это ссылка на один сервер')
  await page.keyboard.press('Escape')
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await expect(page.getByText('Дом', { exact: true })).toBeVisible()
})

test('an import under a taken name asks to replace the preset or to add a new one', async ({ page }) => {
  await throughWizard(page)
  const linkTo = (name: string, sites: string[]) =>
    `poros://route/${Buffer.from(
      JSON.stringify({
        kind: 'poros-preset',
        v: 1,
        name,
        rules: sites.map((site) => ({ conditions: [{ kind: 'suffix', values: [site] }], action: 'proxy' })),
        default: 'direct',
      }),
    ).toString('base64url')}`
  const send = (link: string) =>
    page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  const asking = page.getByRole('dialog', { name: 'Пресет с таким названием уже есть' })
  const presets = page.getByTestId('preset')

  await send(linkTo('Игры', ['old.example']))
  await page.getByTestId('link-preset-add').click()
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await presets.filter({ hasText: 'Игры' }).getByRole('radio').click()
  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('segment-system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')

  // A link from the browser: what there is and what comes, and nothing changes without an answer.
  await send(linkTo('игры', ['new.example', 'more.example']))
  await expect(asking).toContainText('В «Моих пресетах» уже есть «Игры»')
  await expect(asking.getByTestId('same-preset-current')).toContainText('1 правило')
  await expect(asking.getByTestId('same-preset-incoming')).toContainText('2 правила')
  await expect(asking.getByTestId('same-preset-incoming')).toContainText('По умолчанию трафик идёт напрямую.')
  await expect(asking).toContainText('появится «игры 2»')
  await expect(asking.getByTestId('same-preset-in-use')).toBeVisible()
  await expect(asking.getByRole('button', { name: 'Отмена' }), 'Enter at once replaces nothing').toBeFocused()
  await shot(page, 'same-preset')
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await expect(presets).toHaveCount(3)
  await expect(presets.nth(2)).toContainText('1 правило')
  await expect(page.getByTestId('restart-chip')).toBeHidden()

  await send(linkTo('игры', ['new.example', 'more.example']))
  await asking.getByTestId('same-preset-create').click()
  await expect(asking).toBeHidden()
  await expect(presets).toHaveCount(4)
  await expect(presets.nth(3)).toContainText('игры 2')
  await expect(page.getByTestId('restart-chip')).toBeHidden()

  // The editor has changes of its own: replaced, it shows the new preset and cannot save the old one back.
  await presets.nth(2).getByRole('button', { name: 'Изменить' }).click()
  await page.getByTestId('rule-new-value').fill('edited.example')
  await page.getByTestId('rule-new-value').press('Enter')
  await expect(page.getByTestId('rule-value')).toHaveCount(2)
  await send(linkTo('Игры', ['new.example', 'more.example', 'third.example']))
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await expect(page.getByTestId('rule-value')).toHaveCount(3)
  await expect(page.getByTestId('rule-value').first()).toHaveValue('new.example')
  await expect(page.getByTestId('restart-chip'), 'the running connection has the old preset').toBeVisible()
  await page.getByTestId('preset-save').click()
  await expect(presets).toHaveCount(4)
  await expect(presets.nth(2)).toContainText('3 правила')
  await expect(presets.nth(2).getByRole('radio')).toBeChecked()

  // «Import a preset»: Cancel goes back to it with the link still there, Replace closes both.
  await page.getByTestId('preset-import').click()
  const importing = page.getByRole('dialog', { name: 'Импорт пресета' })
  const last = linkTo('Игры', ['last.example'])
  await importing.getByTestId('import-link').fill(last)
  await importing.getByTestId('import-link').press('Enter')
  await expect(asking).toBeVisible()
  await expect(importing).toBeHidden()
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()
  await expect(importing.getByTestId('import-link')).toHaveValue(last)
  await importing.getByTestId('import-add').click()
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await expect(importing).toBeHidden()
  await expect(page.getByText('Пресет «Игры» заменён.')).toBeVisible()
  await expect(presets).toHaveCount(4)
  await expect(presets.nth(2)).toContainText('1 правило')
  await expect(presets.nth(2).getByRole('radio')).toBeChecked()
})

test('a replaced preset of the connection waits for a restart, chosen or not', async ({ page }) => {
  await throughWizard(page)
  const send = (name: string, site: string) => {
    const rules = [{ conditions: [{ kind: 'suffix', values: [site] }], action: 'proxy' }]
    const link = `poros://route/${Buffer.from(JSON.stringify({ kind: 'poros-preset', v: 1, name, rules })).toString('base64url')}`
    return page.evaluate((detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })), [link])
  }
  const asking = page.getByRole('dialog', { name: 'Пресет с таким названием уже есть' })
  const presets = page.getByTestId('preset')
  const choose = (name: string) => presets.filter({ hasText: name }).getByRole('radio').click()

  for (const name of ['Работа', 'Музыка']) {
    await send(name, 'old.example')
    await page.getByTestId('link-preset-add').click()
    await expect(page.getByTestId('link-preset-add')).toBeHidden()
  }
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await choose('Работа')
  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('segment-system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await choose('Музыка')

  await send('Музыка', 'music.example')
  await expect(asking).toBeVisible()
  await expect(asking.getByTestId('same-preset-in-use'), 'the chosen one is not the one of the connection').toBeHidden()
  await page.keyboard.press('Escape')
  await expect(asking).toBeHidden()

  await send('Работа', 'work.example')
  await expect(asking.getByTestId('same-preset-in-use')).toBeVisible()
  await asking.getByTestId('same-preset-replace').click()
  await expect(asking).toBeHidden()
  await choose('Работа')
  await expect(page.getByTestId('restart-chip'), 'the connection has the old rules').toBeVisible()
})
