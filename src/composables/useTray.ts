import { onScopeDispose, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import { type TrayActions, type TrayState, type TrayWords, presetMenu, statusText, trayFallback, trayMenu } from '@/lib/trayMenu'
import { useAttempt } from '@/composables/useAttempt'
import { appControls, hotkeys, onTrayMenu, popupMenu, setTrayTooltip } from '@/platform'
import { ConnectionIdle, MethodOTPCode, type OTPCode, type Preset } from '@/platform/core-types'
import { useConnect } from '@/composables/useConnect'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

/**
 * Keeps the tray menu in step with the core; actions that need a question show the window first. Until the core has
 * given its data, and when it never does, the menu still shows the window and quits. The shortcuts of Windows act as
 * its items: the shell shows the window itself, the rest comes here.
 */
export function useTray(): void {
  const core = useCoreStore()
  const ui = useUiStore()
  const connect = useConnect()
  const router = useRouter()
  const attempt = useAttempt()
  const { t, te } = useI18n()

  const presetName = (preset: Preset) =>
    preset.builtin && te(`presets.name.${preset.id}`) ? t(`presets.name.${preset.id}`) : preset.name

  const words: TrayWords = {
    connected: (server) => t('tray.connected', { server: server || t('portal.removedServer') }),
    connecting: () => t('tray.connecting'),
    disconnected: () => t('tray.disconnected'),
    blocked: (full) => t(full ? 'tray.blockedFull' : 'tray.blocked'),
    coreDown: () => t('tray.coreDown'),
    starting: () => t('boot.starting'),
    connect: () => t('tray.connect'),
    disconnect: () => t('tray.disconnect'),
    stop: () => t('tray.stop'),
    route: (preset) => t('tray.route', { preset }),
    presets: () => t('tray.presets'),
    otp: () => t('tray.otp'),
    otpHint: () => t('tray.otpHint'),
    otpName: (code: OTPCode) => [code.name, code.account].filter(Boolean).join(' · ') || t('adv.tools.unnamed'),
    show: () => t('tray.show'),
    exit: () => t('tray.exit'),
    presetName,
  }

  // The helper prompt can also come from a restored connection while the window starts hidden.
  watch(() => connect.pendingTun, (request) => {
    if (request) void attempt(appControls.show)
  })

  // A dialog that opens in a hidden window would wait unseen; so would a failure told only in the window.
  async function withWindow(action: () => Promise<void>, current?: () => boolean): Promise<void> {
    const previous = ui.notice
    await attempt(action, current)
    if (current && !current()) return
    if (connect.modesOpen || connect.adminOpen || !core.ready || (ui.notice?.tone === 'warn' && ui.notice !== previous)) await appControls.show()
  }

  async function showAt(path: string): Promise<void> {
    await router.push(path)
    await appControls.show()
  }

  function menuActions(): TrayActions {
    const current = core.requestGuard()
    const run = (action: () => Promise<void>) => {
      if (current()) void withWindow(action)
    }
    return {
      connect: () => run(connect.start),
      disconnect: () => run(connect.stop),
      choosePreset: (id) => run(() => connect.choosePreset(id)),
      showPresets: () => void showAt('/settings/presets'),
      // Requesting a HOTP advances the counter, so even the first call needs a current menu.
      copyOtp: (id) => {
        if (!current()) return
        void withWindow(async () => {
          const code = await core.core().call(MethodOTPCode, { id })
          if (current()) await appControls.copy(code.code)
        }, current)
      },
      setTun: (on) => run(() => connect.setTun(on)),
      setSystemProxy: (on) => run(() => connect.setSystemProxy(on)),
      show: () => void appControls.show(),
      exit: () => void appControls.exit(),
    }
  }

  const trayState = (): TrayState | null =>
    core.loaded && core.settings
      ? {
          connection: core.connection,
          settings: core.settings,
          tunSupported: !!core.info?.tunSupported,
          systemProxySupported: !!core.info?.systemProxySupported,
          servers: core.servers,
          presets: core.presets,
          otp: core.otp,
          blocked: core.protectionActive,
          full: core.killSwitch.full,
          coreDown: !core.ready,
        }
      : null

  onScopeDispose(hotkeys.onAction((action) => {
    const state = trayState()
    if (!state || state.coreDown) return
    const actions = menuActions()
    const { settings, connection } = state
    switch (action) {
      case 'presets':
        void popupMenu(presetMenu(state, actions, words)).catch(() => undefined)
        break
      case 'system':
        actions.setSystemProxy(!settings.systemProxy)
        break
      case 'tun':
        actions.setTun(!settings.tun)
        break
      case 'start': {
        // As the first item of the tray: Stop while a connection runs or the kill switch holds after a lost one.
        const held = !!state.blocked && connection.state === ConnectionIdle
        if (held || connection.state !== ConnectionIdle) actions.disconnect()
        else if (settings.server) actions.connect()
        break
      }
    }
  }))

  onScopeDispose(onTrayMenu(() => {
    const state = trayState()
    const actions = menuActions()
    const items = state ? trayMenu(state, actions, words) : trayFallback(core.status.state === 'down', actions, words)
    void popupMenu(items).catch(() => undefined)
  }))

  watch(
    () => {
      const state = trayState()
      return state ? `Poros · ${statusText(state, words)}` : 'Poros'
    },
    (tooltip, _, onCleanup) => {
      const timer = setTimeout(() => void setTrayTooltip(tooltip).catch(() => undefined), 150)
      onCleanup(() => clearTimeout(timer))
    },
    { immediate: true },
  )
}
