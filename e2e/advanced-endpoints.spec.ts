import { type Page, expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'

test('a WireGuard peer can run alongside the server using only explicit rules', async ({ page }) => {
  await toAdvanced(page)
  const peer = {
    type: 'wireguard', name: 'Lab peer', server: 'wg.example.org', server_port: 51820,
    wireguard: {
      private_key: Buffer.alloc(32, 1).toString('base64'),
      peer_public_key: Buffer.alloc(32, 2).toString('base64'),
      address: ['10.0.0.1/32'],
    },
  }
  await page.getByRole('button', { name: 'Импорт' }).click()
  await page.getByRole('menuitem', { name: 'Ввести ссылку…' }).click()
  await page.getByTestId('import-text').fill(`poros://add/${Buffer.from(JSON.stringify(peer)).toString('base64url')}`)
  await page.getByTestId('import-add').click()
  await expect(page.getByTestId('notice')).toContainText('Добавлено: 1 сервер.')
  await page.getByTestId('rail-routing').click()
  await page.getByTestId('routing-tab-endpoints').click()
  await page.getByTestId('endpoint-add').first().click()
  await page.getByTestId('endpoint-add-copy').filter({ hasText: 'Lab peer' }).click()
  await expect(page.getByTestId('endpoint-card-signIn').locator('[data-field="wireguard.private_key"]')).toBeVisible()
  await expect(page.getByTestId('endpoint-card-signIn').locator('[data-field="wireguard.pre_shared_key"]')).toBeVisible()
  await page.getByTestId('endpoint-tab-rules').click()
  await expect(page.getByTestId('rule-networks')).toHaveCount(0)
  await page.getByTestId('rule-new-value').fill('peer.example.org')
  await page.getByTestId('rule-add').click()
  await page.getByTestId('endpoint-on').click()
  await page.getByTestId('endpoint-save').click()
  await expect(page.getByTestId('routing-endpoint')).toContainText('вкл')
  await expect(page.getByTestId('rule-row')).toHaveCount(1)
  await shot(page, 'adv-wireguard-rules')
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

  await page.getByTestId('notice').getByRole('button', { name: 'Закрыть' }).click()
  await page.getByTestId('warp-register').click()
  const terms = page.getByRole('dialog', { name: 'Получить конфигурацию WARP?' })
  await expect(terms).toContainText('условия использования Cloudflare WARP')
  await shot(page, 'adv-routing-warp-terms')
  await terms.getByTestId('warp-accept').click()
  await expect(terms).toBeHidden()
  await expect(page.getByTestId('warp-state')).toContainText('Конфигурация получена')
  await expect(page.getByTestId('warp-endpoint')).toHaveValue('162.159.192.1:2408')
  await expect(page.getByTestId('warp-private-key')).toHaveValue('')
  await page.getByTestId('warp-private-key-show').click()
  await expect(page.getByTestId('warp-private-key')).toHaveValue(/.+/)
  await page.getByTestId('warp-private-key-show').click()
  await expect(page.getByTestId('warp-private-key')).toHaveValue('')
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
