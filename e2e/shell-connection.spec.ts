import { type Page, expect, test } from '@playwright/test'

import { shot, toAdvanced } from './desktopHelpers'
import { throughWizard } from './firstStart'

async function savedUnavailableTunnel(page: Page) {
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = {
      ...core.info!, networkHelper: '',
      tunSupported: false, helperGuard: false,
    }
    delete core.info.windowsTunCore
    await core.updateSettings({ tun: true, systemProxy: false })
  })
}

test('both server lists explain a delay measured on the previous route', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await page.getByRole('dialog').getByTestId('modes-system').click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const store = useCoreStore()
    const id = store.connection.serverId
    const { profile } = await store.core().call('servers.get', { id })
    await store.core().call('servers.save', { id, groupId: '', profile: { ...profile, server: 'edited.invalid' } })
  })
  await page.getByRole('button', { name: 'Проверить серверы' }).click()
  await page.getByTestId('server').first().getByText('42 мс', { exact: true }).hover()
  await expect(page.getByTestId('tooltip')).toContainText('Задержка текущего подключения')
  await shot(page, 'main-live-latency')
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByTestId('segment-advanced').click()
  await page.keyboard.press('Escape')
  await page.getByTestId('profile-row').first().getByText('42 мс', { exact: true }).hover()
  await expect(page.getByTestId('tooltip')).toContainText('Профиль изменился')
  await shot(page, 'adv-live-latency')
})

test('TLS spoofing requires consent for one start and preserves the profile on cancel', async ({ page }) => {
  await throughWizard(page)
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    await useCoreStore().updateSettings({ systemProxy: true, tun: false, spoofDefault: true, spoofSni: 'test.example.com' })
  })
  const prompt = page.getByRole('dialog', { name: 'Подключиться без подмены TLS?' })
  await page.getByTestId('start').click()
  await expect(prompt).toContainText('сервер может не ответить')
  await shot(page, 'tls-confirmation')
  await page.getByTestId('tls-cancel').click()
  await expect(prompt).toBeHidden()
  await expect(page.getByTestId('start')).toBeEnabled()
  await page.getByTestId('start').click()
  await page.getByTestId('tls-continue').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('stop').click()
  await page.getByTestId('start').click()
  await expect(prompt).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(prompt).toBeHidden()
  await expect(page.getByTestId('start')).toBeEnabled()
})

test('unsigned Windows explains an unavailable TUN in the advanced connection bar', async ({ page }) => {
  await toAdvanced(page)
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('segment-advanced')).toBeHidden()
  await savedUnavailableTunnel(page)
  await expect(page.getByTestId('connbar-state')).toContainText('TUN недоступен')
  await expect(page.getByTestId('start')).toBeDisabled()
  await shot(page, 'windows-unsigned-advanced')
})

test('unsigned Windows keeps a saved TUN choice visible and allows either portable mode', async ({ page }) => {
  await throughWizard(page)
  await savedUnavailableTunnel(page)
  const tun = page.getByTestId('segment-tun')
  await expect(tun).toBeChecked()
  await expect(tun).toBeDisabled()
  await expect(page.getByTestId('start')).toBeDisabled()
  await expect(page.getByTestId('portal')).toContainText('TUN недоступен')
  await shot(page, 'windows-unsigned-mode')
  await page.getByTestId('segment-system').click()
  await expect(page.getByTestId('segment-system')).toBeChecked()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('segment-proxy').click()
  await expect(page.getByTestId('segment-proxy')).toBeChecked()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.getByTestId('portal-settings').click()
  await expect(page.getByTestId('helper-install')).toHaveCount(0)
})

test('Windows service consent keeps proxy mode and never offers to downgrade the shared core', async ({ page }) => {
  await throughWizard(page)
  const showService = (networkHelper: string) => page.evaluate(async (networkHelper) => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = {
      ...core.info!, windowsTunCore: 'portable', networkHelper,
      helperGuard: false,
    }
    core.settings = { ...core.settings!, systemProxy: true, tun: false, killSwitch: 'off' }
  }, networkHelper)
  await showService('missing')
  await page.getByTestId('segment-tun').click()
  const consent = page.getByRole('dialog', { name: 'Служба Poros' })
  await expect(consent).toContainText('профили остаются в папке Poros')
  await expect(consent).not.toContainText('Mac')
  await expect(page.getByTestId('confirm-network-helper')).toHaveText('Установить и включить TUN')
  await shot(page, 'windows-service-consent')
  await page.keyboard.press('Escape')
  await expect(consent).toBeHidden()
  await expect(page.getByTestId('segment-system')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'unchecked')

  await showService('repair')
  await page.getByTestId('segment-tun').click()
  await expect(consent).toContainText('Изменение службы Poros прервалось')
  await expect(page.getByTestId('confirm-network-helper')).toHaveText('Восстановить и включить TUN')
  await shot(page, 'windows-service-repair')
  await page.keyboard.press('Escape')
  await expect(consent).toBeHidden()
  await expect(page.getByTestId('segment-system')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'unchecked')

  await showService('newer')
  await page.getByTestId('segment-tun').click()
  await expect(page.getByTestId('helper-issue')).toContainText('Обновите эту копию Poros')
  await expect(page.getByTestId('confirm-network-helper')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByTestId('portal-settings').click()
  await expect(page.getByTestId('helper-install')).toHaveCount(0)
  await expect(page.getByTestId('helper-remove')).toHaveCount(0)
  await expect(page.getByTestId('helper-check')).toBeEnabled()
  await shot(page, 'windows-service-newer')
  await showService('repair')
  await expect(page.getByTestId('helper-install')).toHaveText('Восстановить')
  await expect(page.getByTestId('helper-remove')).toBeEnabled()
})

test('Windows service activation returns to the portable proxy when TUN is turned off', async ({ page }) => {
  await throughWizard(page)
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    const client = core.core() as import('../src/platform/stubProcess').StubCore
    client.windowsService(false)
    await core.updateSettings({ systemProxy: true, tun: false, killSwitch: 'connected' })
    await core.load()
  })
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('segment-tun').click()
  await expect(page.getByRole('dialog', { name: 'Служба Poros' })).toContainText('отключите TUN или выйдите из Poros')
  await page.getByTestId('confirm-network-helper').click()
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('segment-system')).toHaveAttribute('data-state', 'unchecked')
  await page.getByTestId('segment-system').click()
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'unchecked')
  await expect(page.getByTestId('segment-system')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('portal-settings').click()
  await page.getByTestId('helper-remove').click()
  await expect(page.getByTestId('helper-install')).toBeVisible()
})

test('macOS requires explicit PF consent and marks the pending block', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = {
      ...core.info!, networkHelper: 'ready', pfReset: 'required',
      tunStrictRouteSupported: false, windowsTunCore: undefined,
      windowsFirewallPrompt: false, systemProxyWinInet: false,
    }
  })
  const toggle = page.getByTestId('pf-reset')
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect(page.getByTestId('confirm-pf-reset')).toBeVisible()
  await expect(page.getByRole('dialog')).toContainText('для всех программ и пользователей')
  await shot(page, 'mac-pf-consent')
  await page.keyboard.press('Escape')
  await expect(toggle).not.toBeChecked()
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = { ...core.info!, helperGuard: true, pfReset: 'allowed' }
    core.settings = { ...core.settings!, tun: true, systemProxy: false }
    core.killSwitch = { ...core.killSwitch, activating: true }
  })
  await expect(toggle).toBeChecked()
  await expect(toggle).toBeDisabled()
  await expect(page.getByTestId('helper-remove')).toBeDisabled()
  await expect(page.getByTestId('guard-activating')).toContainText('Включение защиты')
  await shot(page, 'mac-pf-activating')
  await page.evaluate(async () => {
    const path = '/src/platform/index.ts'
    const { useCore } = (await import(path)) as typeof import('../src/platform')
    const client = (await useCore()) as import('../src/platform/stubProcess').StubCore
    client.loseGuard()
  })
  await expect(page.getByTestId('guard-activating')).toBeHidden()
  await expect(toggle).toBeDisabled()
  await expect(page.getByTestId('helper-remove')).toBeDisabled()
  await expect(page.getByText('нажмите «Стоп» на главном экране.', { exact: false })).toBeVisible()
  await expect(page.getByTestId('kill-switch')).toContainText('Фильтры могут оставаться активными')
  await shot(page, 'mac-pf-detached')
  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('kill-switch-broken').getByRole('button', { name: 'Стоп' }).click()
  await expect(page.getByTestId('kill-switch-broken')).toBeHidden()
  await page.getByTestId('portal-settings').click()
  await expect(toggle).toBeEnabled()
  await expect(page.getByTestId('helper-remove')).toBeEnabled()
})

test('a legacy backup keeps only TUN and explains both migrations once', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('portal-settings').click()
  await page.getByRole('link', { name: 'Резервная копия', exact: true }).click()
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const file = JSON.parse((await import('node:fs')).readFileSync(await (await saving).path(), 'utf8')) as {
    settings: { killSwitch: string; onboardingDone?: boolean; tun: boolean; systemProxy: boolean }
  }
  delete file.settings.onboardingDone
  file.settings.killSwitch = 'always'
  file.settings.tun = file.settings.systemProxy = true
  await page.getByTestId('backup-file').setInputFiles({ name: 'backup.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)) })
  await expect(page.getByTestId('kill-switch-migration')).toHaveCount(0)
  await expect(page.getByTestId('mode-migration')).toHaveCount(0)
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('mode-migration')).toContainText('Poros оставил TUN')
  await shot(page, 'settings-mode-migration')
  await page.getByTestId('mode-ack').click()
  await expect(page.getByTestId('kill-switch-migration')).toContainText('До подключения')
  await shot(page, 'settings-kill-switch-migration')
  await page.getByTestId('kill-switch-ack').click()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  await expect(page.getByTestId('segment-connected')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('kill-switch-migration')).toHaveCount(0)
  await page.evaluate(() => { location.hash = '/' })
  await expect(page.getByTestId('portal')).toBeVisible()
  await expect(page.getByTestId('wizard-mode-simple')).toHaveCount(0)
  await expect(page.getByTestId('segment-tun')).toBeChecked()
  await expect(page.getByTestId('segment-system')).not.toBeChecked()
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    await useCoreStore().load()
  })
  await expect(page.getByTestId('mode-migration')).toHaveCount(0)
  await expect(page.getByTestId('kill-switch-migration')).toHaveCount(0)
})

test('the first Start asks what to turn on, and TUN offers to install the service', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await expect(page.getByRole('dialog', { name: 'Как пускать трафик через сервер' })).toBeVisible()
  await shot(page, 'main-modes')
  await page.getByRole('dialog').getByTestId('modes-system').click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('portal')).toContainText('Загрузка')
  await expect(page.getByTestId('segment-system')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'unchecked')
  await shot(page, 'main-on')

  await page.getByTestId('portal-ip').click()
  await expect(page.getByTestId('leak-verdict')).toContainText('Утечки DNS нет')
  await shot(page, 'main-ip')
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.network = {
      ...core.network,
      direct: { ...core.network.direct, ip: '', ipv6: '' },
      dns: [],
      leak: '',
      errorText: 'without the VPN: dial tcp: i/o timeout',
    }
  })
  await expect(page.getByRole('dialog')).toContainText('Не удалось узнать адрес')
  await expect(page.getByTestId('ip-address').first()).toBeVisible()
  await expect(page.getByTestId('leak-verdict')).toContainText('Проверка не определила серверы DNS')
  await expect(page.getByRole('dialog')).not.toContainText('dial tcp')
  await shot(page, 'main-ip-partial')
  await page.keyboard.press('Escape')

  await page.getByTestId('segment-tun').click()
  await expect(page.getByRole('dialog', { name: 'Служба Poros' })).toBeVisible()
  await expect(page.getByTestId('segment-system')).toHaveAttribute('data-state', 'checked')
  await shot(page, 'main-service-install')
  await page.getByTestId('confirm-network-helper').click()
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'checked')
  await expect(page.getByTestId('admin-chip')).toHaveCount(0)
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByTestId('stop').click()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
})

test('the first Start can connect without TUN and System', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('start').click()
  await page.getByTestId('modes-proxy').click()
  await page.getByTestId('modes-connect').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('portal')).toContainText('настроенные на прокси 127.0.0.1:2090')
  await page.getByTestId('stop').click()
  await page.getByTestId('start').click()
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
})

test('settings of a running connection offer a restart', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('segment-system').click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Настройки' }).click()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  await page.getByRole('switch').first().click()
  // The setting is saved, and the connection keeps running until the user restarts it from the chip.
  const chip = page.getByTestId('restart-chip')
  await expect(chip).toBeVisible()
  await expect(chip).toHaveAttribute('data-tooltip', /не применены/)
  await chip.click()
  const dialog = page.getByRole('dialog', { name: 'Настройки не применены' })
  await expect(dialog).toContainText('подключение нужно перезапустить')
  await shot(page, 'settings-restart')
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toBeHidden()
  await expect(chip).toBeVisible()
  await chip.click()
  await dialog.getByTestId('restart-apply').click()
  await expect(chip).toBeHidden()
  await expect(page.getByTestId('restart-text')).toBeHidden()
})

test('System warns before OS confirmation and preserves an existing block on restart', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('segment-system').click()
  const pending = page.getByTestId('system-unconfirmed')
  const showStart = (guard: 'off' | 'proxy' | 'full' | 'tunnel', tun = false) => page.evaluate(async ({ guard, tun }) => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.settings = { ...core.settings!, systemProxy: !tun, tun }
    core.connection = { ...core.connection, state: 'starting' }
    core.killSwitch = { ...core.killSwitch, on: guard !== 'off', full: guard === 'full', tunnel: guard === 'tunnel' }
  }, { guard, tun })
  await showStart('off')
  await expect(pending).toContainText('трафик может идти напрямую')
  await expect(page.getByTestId('portal')).toContainText('После включения прокси')
  await expect(page.getByTestId('kill-switch-chip')).toBeHidden()
  await shot(page, 'main-system-before-proxy')
  await showStart('proxy')
  await expect(pending).toBeHidden()
  await expect(page.getByTestId('kill-switch-chip')).toBeVisible()
  await showStart('proxy', true)
  await expect(page.getByTestId('guard-activating')).toBeVisible()
  await expect(page.getByTestId('kill-switch-chip')).toBeHidden()
  await showStart('off', true)
  await expect(page.getByTestId('guard-activating')).toContainText('До подтверждения')
  const portal = page.getByTestId('portal')
  const state = page.getByTestId('portal-state')
  await expect(state).toHaveText('Подключение…')
  await expect(portal).toContainText('ждёт подтверждения защиты TUN')
  await expect(pending).toBeHidden()
  await shot(page, 'main-tun-before-protection')
  await showStart('full', true)
  await expect(page.getByTestId('guard-activating')).toBeHidden()
  await expect(page.getByTestId('kill-switch-chip')).toBeVisible()
  await showStart('tunnel', true)
  await expect(page.getByTestId('guard-activating')).toBeHidden()
  await expect(page.getByTestId('kill-switch-chip')).toBeVisible()
  await expect(state).toHaveText('Подключение…')
  await expect(portal).toContainText('TUN запускается')
  await expect(portal).not.toContainText('TUN направляет трафик')
  await shot(page, 'main-tun-before-ready')
})

test('the kill switch guards System without rights and releases on Stop', async ({ page }) => {
  await throughWizard(page)
  await page.getByTestId('segment-system').click()
  await page.getByRole('button', { name: 'Меню' }).click()
  await page.getByRole('menuitem', { name: 'Настройки' }).click()
  await page.getByRole('link', { name: 'Подключение', exact: true }).click()
  // On connection is the mode a new Poros starts with.
  await expect(page.getByTestId('segment-connected')).toHaveAttribute('data-state', 'checked')
  await shot(page, 'settings-conn')

  await expect(page.getByTestId('kill-switch')).toContainText('Системной блокировки нет')
  await expect(page.getByTestId('kill-switch-chip')).toBeHidden()

  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('stop').getByTestId('kill-switch-lock')).toBeVisible()
  // The chip of the title bar shows the mode, guarding and not blocking yet.
  const chip = page.getByTestId('kill-switch-chip')
  await expect(chip).toHaveAttribute('data-tooltip', /^Kill switch при подключении/)
  await expect(chip).not.toHaveAttribute('data-blocking')
  await chip.hover()
  await expect(page.getByTestId('tooltip')).toContainText('Kill switch при подключении')
  await shot(page, 'main-ks-on')
  await chip.click()
  await expect(page.getByTestId('kill-switch')).toBeVisible()
  await expect(page.getByTestId('segment-always')).toHaveCount(0)
  await page.getByRole('link', { name: 'К серверам' }).click()
  await page.getByTestId('stop').click()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
  await expect(chip).toBeHidden()
  await expect(page.getByTestId('kill-switch-lock')).toBeHidden()
})

test('TUN protection follows the surviving block and reports connection errors separately', async ({ page }) => {
  await throughWizard(page)
  const show = (on: boolean, error = '', connectionError = '') => page.evaluate(async ({ on, error, connectionError }) => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.connection = {
      ...core.connection, state: 'running', tun: true, since: core.connection.since || Date.now(), error: connectionError,
    }
    core.killSwitch = { ...core.killSwitch, on, tunnel: on, full: false, error }
  }, { on, error, connectionError })
  const lock = page.getByTestId('kill-switch-lock')
  const chip = page.getByTestId('kill-switch-chip')
  const degraded = page.getByTestId('kill-switch-degraded')
  const broken = page.getByTestId('kill-switch-broken')
  const connection = page.getByTestId('connection-error')

  await show(true)
  await expect(lock).toBeVisible()
  await expect(chip).toBeVisible()
  await expect(degraded).toBeHidden()
  await show(true, 'kill_switch_failed')
  await expect(degraded).toBeVisible()
  await expect(lock).toBeVisible()
  await expect(broken).toBeHidden()
  await show(false, 'kill_switch_failed')
  await expect(broken).toBeVisible()
  await expect(degraded).toBeHidden()
  await expect(lock).toBeHidden()
  await expect(chip).toBeHidden()
  await expect(connection).toBeHidden()

  await show(false, 'kill_switch_failed', 'no_server')
  await expect(connection).toBeVisible()
  await expect(connection).toContainText(/сервер не выбран/i)
  await expect(broken).toBeVisible()
  await show(false, '', 'kill_switch_failed')
  await expect(broken).toBeHidden()
  await expect(connection).toBeVisible()
  await expect(connection).toContainText('Kill switch')
})

test('Windows service loss combines only the related tunnel and guard messages', async ({ page }) => {
  await throughWizard(page)
  const show = (error: string, detached: boolean) => page.evaluate(async ({ error, detached }) => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.info = { ...core.info!, windowsTunCore: 'installed', helperGuard: true }
    core.connection = { ...core.connection, state: 'idle', error }
    core.killSwitch = { ...core.killSwitch, on: false, guardUnknown: detached, error: detached ? 'kill_switch_failed' : '' }
  }, { error, detached })
  const broken = page.getByTestId('kill-switch-broken')
  const connection = page.getByTestId('connection-error')
  await show('tun_unavailable', true)
  await expect(broken).toContainText('TUN отключён')
  await expect(broken.getByRole('button', { name: 'Стоп' })).toBeEnabled()
  await expect(connection).toBeHidden()
  await expect(page.getByTestId('kill-switch-lock')).toBeHidden()
  await show('no_server', true)
  await expect(broken).toContainText('Фильтры могут оставаться активными')
  await expect(connection).toContainText(/сервер не выбран/i)
  await show('tun_unavailable', false)
  await expect(broken).toBeHidden()
  await expect(connection).toContainText('службу Poros')
})

test('a detached guard can be checked with Stop without claiming protection', async ({ page }) => {
  await throughWizard(page)
  await page.evaluate(async () => {
    const path = '/src/platform/index.ts'
    const { useCore } = (await import(path)) as typeof import('../src/platform')
    const client = (await useCore()) as import('../src/platform/stubProcess').StubCore
    client.loseGuard()
  })
  const broken = page.getByTestId('kill-switch-broken')
  await expect(broken).toBeVisible()
  await expect(page.getByTestId('kill-switch-lock')).toBeHidden()
  const stop = broken.getByRole('button', { name: 'Стоп' })
  await expect(stop).toBeEnabled()
  await shot(page, 'guard-disconnected')
  await stop.click()
  await expect(broken).toBeHidden()
})

test('one Stop retries proxy and guard recovery without hiding the connection error', async ({ page }) => {
  await throughWizard(page)
  await page.evaluate(async () => {
    const path = '/src/stores/core.ts'
    const { useCoreStore } = (await import(path)) as typeof import('../src/stores/core')
    const core = useCoreStore()
    core.connection = { ...core.connection, error: 'no_server', proxyReleaseFailed: true }
    core.killSwitch = { ...core.killSwitch, error: 'kill_switch_release_failed' }
  })
  const warning = page.getByTestId('proxy-release-failed')
  await expect(warning).toContainText('системного прокси')
  await expect(warning).toContainText('Kill switch')
  await expect(page.getByTestId('connection-error')).toContainText(/сервер не выбран/i)
  const retry = warning.getByRole('button', { name: 'Стоп' })
  await expect(retry).toHaveCount(1)
  await retry.click()
  await expect(warning).toBeHidden()
})

test('installing the service while idle leaves protection inactive until TUN starts', async ({ page }) => {
  await throughWizard(page)
  const chip = page.getByTestId('kill-switch-chip')
  await page.getByTestId('segment-tun').click()
  await page.getByTestId('confirm-network-helper').click()
  await expect(page.getByTestId('segment-tun')).toHaveAttribute('data-state', 'checked')
  await expect(chip).toBeHidden()
  await expect(page.getByTestId('portal-state')).toHaveText('Не подключено')
  await page.getByTestId('start').click()
  await expect(page.getByTestId('portal-state')).toContainText('Подключено')
  await expect(page.getByTestId('admin-chip')).toHaveCount(0)
  await expect(chip).toBeVisible()
  await expect(chip).not.toHaveAttribute('data-blocking')
  await shot(page, 'main-ks-service')
  await chip.click()
  await expect(page.getByTestId('kill-switch')).toBeVisible()
  await expect(page.getByTestId('segment-off')).toBeDisabled()
})
