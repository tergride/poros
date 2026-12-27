import { type Page, expect, test } from '@playwright/test'

import { throughWizard } from './firstStart'

async function delayCall(page: Page, target: string) {
  await page.evaluate(async (target) => {
    const path = '/src/platform/index.ts'
    const { useCore } = (await import(path)) as typeof import('../src/platform')
    const core = await useCore()
    const call = core.call.bind(core)
    core.call = async (method, ...params) => {
      if (method === target) {
        core.call = call
        await new Promise<void>((resolve) => window.addEventListener('finish-request', () => resolve(), { once: true }))
      }
      return call(method, ...params)
    }
  }, target)
  return () => page.evaluate(() => window.dispatchEvent(new Event('finish-request')))
}

test('a late preset export cannot replace the link or QR of the next share dialog', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('link', { name: /Пресет:/ }).click()
  for (const name of ['Маршрут А', 'Маршрут Б']) {
    await page.getByTestId('preset-copy').first().click()
    await page.getByTestId('new-preset-create').click()
    await page.getByTestId('preset-name').fill(name)
    await page.getByTestId('preset-save').click()
    await expect(page.getByTestId('preset').filter({ hasText: name })).toBeVisible()
  }
  const share = async (name: string) => {
    await page.getByTestId('preset').filter({ hasText: name }).getByRole('button', { name: 'Ещё' }).click()
    await page.getByTestId('preset-share').click()
    await expect(page.getByRole('dialog', { name: `Поделиться «${name}»` })).toBeVisible()
  }
  const link = page.getByTestId('share-link')
  const picture = page.getByTestId('share-qr').locator('path')
  for (const method of ['presets.export', 'qr.encode']) {
    const finish = await delayCall(page, method)
    await share('Маршрут А')
    if (method === 'qr.encode') await expect(link).toHaveValue(/^poros:\/\/route\//)
    await page.keyboard.press('Escape')
    await share('Маршрут Б')
    await expect(picture).toBeVisible()
    const expected = await link.inputValue()
    const path = await picture.getAttribute('d')
    await finish()
    expect(await link.inputValue() === expected).toBe(true)
    expect(await picture.getAttribute('d') === path).toBe(true)
    await page.keyboard.press('Escape')
  }
})

test('an earlier profile cannot replace the current QR code or open over it', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  const show = async (row: number) => {
    await page.getByTestId('profile-row').nth(row).click({ button: 'right' })
    await page.getByTestId('profile-qr').click()
  }
  const link = page.getByTestId('qr-link')
  const picture = page.getByTestId('qr-picture').locator('path')
  for (const method of ['qr.encode', 'servers.links']) {
    const finish = await delayCall(page, method)
    await show(0)
    if (method === 'qr.encode') {
      await expect(link).toBeVisible()
      await page.keyboard.press('Escape')
    }
    await show(1)
    await expect(picture).toBeVisible()
    const expected = await link.inputValue()
    const path = await picture.getAttribute('d')
    await finish()
    expect(await link.inputValue() === expected).toBe(true)
    expect(await picture.getAttribute('d') === path).toBe(true)
    await page.keyboard.press('Escape')
  }
})

test('a rule keeps blank line numbers and a change of preset asks before dropping it', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await page.getByTestId('preset-copy').first().click()
  await page.getByTestId('new-preset-advanced').click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('rule-new').click()
  const values = page.getByTestId('rule-values')
  await values.fill('example.org\n\nnot a site')
  await expect(page.getByTestId('rule-problem')).toContainText('строка 3')
  await values.fill('example.org\n\n')
  await page.getByTestId('rule-done').click()
  await expect(page.getByTestId('rule-value')).toHaveValue('example.org')
  await page.evaluate(() => {
    location.hash = '/preset/all'
  })
  await page.getByTestId('unsaved-leave').click()
  await expect(page.getByTestId('preset-name')).toHaveValue('Весь трафик')
  await expect(page.getByTestId('rule-value')).toHaveCount(0)
})

test('a change made while applying a list remains in the dialog', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('link', { name: /Пресет:/ }).click()
  await page.getByTestId('preset-copy').first().click()
  await page.getByTestId('new-preset-create').click()
  await page.getByTestId('preset-lists').click()
  const apply = page.getByTestId('lists-apply')
  await expect(apply).toBeEnabled()
  const finish = await delayCall(page, 'presets.readLists')
  await apply.click()
  await page.getByTestId('lists-text').fill('suffix:later.example')
  await finish()
  await expect(page.getByTestId('lists-text')).toHaveValue('suffix:later.example')
  await apply.click()
  await expect(page.getByTestId('rule-value')).toHaveValue('later.example')
})

test('a refused DNS object stays open with its text and can be saved again', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await page.getByTestId('rail-settings').click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  await page.getByTestId('dns-object').click()
  const object = '{"servers":[{"type":"local","tag":"lan"}],"final":"lan"}'
  await page.getByTestId('dns-object-text').fill(object)
  await page.evaluate(async () => {
    const path = '/src/platform/index.ts'
    const { useCore } = (await import(path)) as typeof import('../src/platform')
    const core = await useCore()
    const call = core.call.bind(core)
    core.call = async (method, ...params) => {
      if (method === 'settings.set') {
        core.call = call
        throw new Error('Write failed')
      }
      return call(method, ...params)
    }
  })
  await page.getByTestId('dns-object-done').click()
  await expect(page.getByTestId('dns-object-problem')).toContainText('Write failed')
  await expect(page.getByTestId('dns-object-text')).toHaveValue(object)
  await page.getByTestId('dns-object-done').click()
  await expect(page.getByTestId('dns-object-set')).toBeVisible()
})

test('opening a blank custom address keeps the previous DNS server', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  const server = page.getByRole('combobox', { name: 'Для трафика через сервер' })
  await server.click()
  await page.getByRole('option', { name: 'Cloudflare' }).click()
  await server.click()
  await page.getByRole('option', { name: 'Свой…' }).click()
  await expect(page.getByRole('textbox', { name: 'Для трафика через сервер: свой сервер' })).toBeVisible()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  await page.getByRole('link', { name: 'DNS', exact: true }).click()
  await expect(server).toHaveText('Cloudflare')
})

test('a delayed WARP registration leaves edits to the other device intact', async ({ page }) => {
  await throughWizard(page)
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await page.getByTestId('rail-routing').click()
  await page.getByRole('tab', { name: 'WARP' }).click()
  const finish = await delayCall(page, 'warp.register')
  await page.getByTestId('warp-register').click()
  await page.getByTestId('warp-accept').click()
  await page.keyboard.press('Escape')
  const mode = page.getByTestId('warp-mode')
  await mode.getByTestId('segment-masque').click()
  await page.getByTestId('warp-endpoint').fill('192.0.2.1:443')
  await finish()
  await expect(page.getByTestId('warp-register')).toBeEnabled()
  await expect(page.getByTestId('warp-endpoint')).toHaveValue('192.0.2.1:443')
  await mode.getByTestId('segment-wireguard').click()
  await expect(page.getByTestId('warp-endpoint')).toHaveValue('162.159.192.1:2408')
})
