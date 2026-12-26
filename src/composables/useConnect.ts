import { defineStore } from 'pinia'
import { ref, watch } from 'vue'

import { CodeElevationCancelled, isCoreError } from '@/platform'
import {
  ConnectionIdle,
  ConnectionRunning,
  KillSwitchOff,
  MethodConnectionStart,
  MethodConnectionStop,
  MethodNetworkHelper,
  ReasonKillSwitchNeedsElevation,
  ReasonNeedsElevation,
  ReasonSpoofNeedsElevation,
  ReasonTunUnavailable,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

const modesAskedKey = 'poros.modesAsked'

function modesAsked(): boolean {
  try {
    return localStorage.getItem(modesAskedKey) === '1'
  } catch {
    return false
  }
}

function rememberModesAsked(): void {
  try {
    localStorage.setItem(modesAskedKey, '1')
  } catch {
    // Without storage the question comes again next time; nothing breaks.
  }
}

/** What the core needs administrator rights for. */
export type RightsFor = 'tun' | 'killSwitch' | 'spoof'

/**
 * Start, stop and the two switches, with what goes around them: the question on the first Start, the
 * UAC request for TUN, and the banners when rights are missing. The window keeps no
 * rights of its own: only the core is restarted with them.
 */
export const useConnect = defineStore('connect', () => {
  const core = useCoreStore()
  const modesOpen = ref(false)
  const pendingTun = ref<{ start: boolean; systemProxy?: boolean } | null>(null)
  const helperBusy = ref(false)

  async function manageHelper(action: 'install' | 'remove' | 'check' | 'allowPFReset' | 'denyPFReset'): Promise<boolean> {
    if (helperBusy.value) return false
    helperBusy.value = true
    const ui = useUiStore()
    const previous = ui.notice
    try {
      core.info = await core.core().call(MethodNetworkHelper, { action })
      if (action === 'allowPFReset' || action === 'denyPFReset') return core.info.pfReset === (action === 'allowPFReset' ? 'allowed' : 'required')
      if (core.info.networkHelper === 'ready' && previous?.reason === ReasonTunUnavailable && ui.notice === previous) {
        ui.notice = null
      }
      if (action === 'remove' && core.settings?.tun) await core.updateSettings({ tun: false })
      return core.info.networkHelper === 'ready'
    } finally {
      helperBusy.value = false
    }
  }

  function needsConsent(start: boolean, systemProxy?: boolean): boolean {
    const helper = core.info?.networkHelper
    if (!helper || (helper === 'ready' && (core.info?.helperGuard || core.settings?.killSwitch === KillSwitchOff))) return false
    pendingTun.value = { start, systemProxy }
    return true
  }

  async function confirmTun(): Promise<void> {
    const request = pendingTun.value
    if (!request || helperBusy.value) return
    pendingTun.value = null
    if (!(await manageHelper(core.info?.networkHelper === 'ready' ? 'check' : 'install'))) return
    await core.updateSettings({
      tun: true,
      ...(core.info?.helperGuard ? {} : { killSwitch: KillSwitchOff }),
      ...(request.systemProxy === undefined ? {} : { systemProxy: request.systemProxy }),
    })
    if (request.systemProxy !== undefined) modesChosen.value = true
    if (request.start) await connect()
  }
  const adminOpen = ref(false)
  const tunFailed = ref(false)
  const killSwitchFailed = ref(false)
  // A forged TLS handshake needs rights only for some servers, which the core alone knows: the start tells.
  const spoofFailed = ref(false)
  // The modes were chosen in this run; they count for the next launches once a connection came of them, so that a
  // start that failed does not make the next launch connect on its own.
  const modesChosen = ref(false)

  watch(
    () => core.connection,
    (state) => {
      if (state.error === ReasonNeedsElevation && core.info?.canElevate) tunFailed.value = true
      if (state.error === ReasonSpoofNeedsElevation && core.info?.canElevate) spoofFailed.value = true
      if (state.state === ConnectionRunning) {
        tunFailed.value = false
        spoofFailed.value = false
        if (modesChosen.value) rememberModesAsked()
      }
    },
  )
  watch(
    () => core.killSwitch,
    (block) => {
      if (block.error === ReasonKillSwitchNeedsElevation && core.info?.canElevate) killSwitchFailed.value = true
      else if (block.on && !block.error) killSwitchFailed.value = false
    },
  )
  watch(
    () => core.settings?.killSwitch,
    (mode) => {
      if (mode === KillSwitchOff) killSwitchFailed.value = false
    },
  )

  /** What a start lacks rights for: only TUN, which the kill switch needs them for too. */
  function rightsNeeded(): RightsFor | null {
    const settings = core.settings
    if (!settings || !core.info?.canElevate || core.status.elevated) return null
    return settings.tun ? 'tun' : null
  }

  async function connect(): Promise<void> {
    if (core.settings?.tun && needsConsent(true)) return
    await core.core().call(MethodConnectionStart)
  }

  /** The Start button: asks what to turn on the first time, then for rights when TUN needs them. */
  async function start(): Promise<void> {
    const settings = core.settings
    if (!settings) return
    if (!settings.tun && !settings.systemProxy && !modesChosen.value && !modesAsked()) {
      modesOpen.value = true
      return
    }
    const reason = rightsNeeded()
    if (reason) {
      adminOpen.value = true
      return
    }
    await connect()
  }

  /** Only a clean exit with this server running can request a connection. */
  async function autoStart(): Promise<void> {
    const settings = core.settings
    if (!settings?.onboardingDone) return
    const restore =
      settings.autoConnect &&
      !!settings.server &&
      core.info?.resumeServer === settings.server &&
      core.connection.state === ConnectionIdle
    const reason = restore ? rightsNeeded() : null
    if (reason || (core.info?.canElevate && settings.runAsAdmin && !core.status.elevated)) {
      await elevate(restore, reason)
    } else if (restore) {
      await connect()
    }
  }

  async function stop(): Promise<void> {
    await core.core().call(MethodConnectionStop)
  }

  async function chooseModes(tun: boolean, systemProxy: boolean): Promise<void> {
    if ((tun && !core.info?.tunSupported) || (systemProxy && !core.info?.systemProxySupported)) return
    modesOpen.value = false
    if (tun && needsConsent(true, systemProxy)) return
    if (tun && core.info?.networkHelper && !(await manageHelper('check'))) return
    modesChosen.value = true
    await core.updateSettings({ tun, systemProxy })
    await start()
  }

  /** Restarts the core with rights after the UAC prompt; false when the user declined, and the old core runs on. */
  async function gainRights(): Promise<boolean> {
    if (!core.info?.canElevate) return false
    try {
      await core.restartCore(true)
    } catch (error) {
      if (isCoreError(error) && error.code === CodeElevationCancelled) return false
      throw error
    }
    tunFailed.value = false
    killSwitchFailed.value = false
    spoofFailed.value = false
    return true
  }

  function failedWithout(reason: RightsFor | null): void {
    if (reason === 'tun') tunFailed.value = true
    if (reason === 'killSwitch') killSwitchFailed.value = true
    if (reason === 'spoof') spoofFailed.value = true
  }

  /**
   * Restarts the core with rights after the UAC prompt and connects if asked to. A refusal leaves the banner of
   * what needed them; rights that were only wanted, `reason` null, leave a connection that runs without them.
   */
  async function elevate(thenConnect: boolean, reason: RightsFor | null): Promise<void> {
    adminOpen.value = false
    let gained: boolean
    try {
      gained = await gainRights()
    } catch (error) {
      failedWithout(reason)
      throw error
    }
    if (!gained) {
      failedWithout(reason)
      if (reason) return
    }
    if (thenConnect) await connect()
  }

  /** The admin dialog's restart: the rights it was opened for, then the connection it was waiting for. */
  async function elevateFromDialog(): Promise<void> {
    await elevate(true, 'tun')
  }

  /** The TUN banner's restart: rights, then the connection. */
  async function elevateAndConnect(): Promise<void> {
    await elevate(true, 'tun')
  }

  /** The TLS spoofing banner's restart: rights, then the connection. */
  async function elevateForSpoof(): Promise<void> {
    await elevate(true, 'spoof')
  }

  /** The kill switch banner's restart: the block comes with the new core; a running connection starts again. */
  async function elevateForKillSwitch(): Promise<void> {
    await elevate(core.running, 'killSwitch')
  }

  async function tryWithoutRights(): Promise<void> {
    adminOpen.value = false
    await connect()
  }

  /** System works without rights: TUN goes off and the connection starts again with System. */
  async function useSystemInstead(): Promise<void> {
    adminOpen.value = false
    tunFailed.value = false
    await core.updateSettings({ tun: false, systemProxy: true })
    await connect()
  }

  /** The TUN switch: a running connection restarts with it, asking for rights first when they are missing. */
  async function setTun(on: boolean): Promise<void> {
    if (on && !core.info?.tunSupported) return
    if (on && needsConsent(core.connection.state === ConnectionRunning)) return
    if (on && core.info?.networkHelper && !(await manageHelper('check'))) return
    await core.updateSettings({ tun: on })
    if (core.connection.state !== ConnectionRunning) return
    if (on && core.info?.canElevate && !core.status.elevated) {
      adminOpen.value = true
      return
    }
    await connect()
  }

  /** The System switch: the core applies it to a running connection by itself. */
  async function setSystemProxy(on: boolean): Promise<void> {
    if (on && !core.info?.systemProxySupported) return
    await core.updateSettings({ systemProxy: on })
  }

  const picking = ref('')
  /** A pick moves a running connection. The explicit Start action also connects from idle. */
  async function chooseServer(id: string, startIfIdle = false): Promise<void> {
    if (picking.value === id) return
    picking.value = id
    try {
      if (core.settings?.server !== id) await core.updateSettings({ server: id })
      if (picking.value !== id) return
      if (core.running && core.connection.serverId !== id) await connect()
      else if (startIfIdle && core.connection.state === ConnectionIdle) await start()
    } finally {
      if (picking.value === id) picking.value = ''
    }
  }

  /** Another preset: a running connection takes it at once, as a choice from the tray or the connection bar. */
  async function choosePreset(id: string): Promise<void> {
    if (core.settings?.preset === id) return
    await core.updateSettings({ preset: id })
    if (core.connection.state === ConnectionRunning) await connect()
  }

  return {
    modesOpen,
    pendingTun,
    helperBusy,
    confirmTun,
    manageHelper,
    adminOpen,
    tunFailed,
    killSwitchFailed,
    spoofFailed,
    start,
    autoStart,
    stop,
    chooseModes,
    elevateFromDialog,
    elevateAndConnect,
    elevateForKillSwitch,
    elevateForSpoof,
    tryWithoutRights,
    useSystemInstead,
    setTun,
    setSystemProxy,
    gainRights,
    picking,
    chooseServer,
    choosePreset,
    connect,
  }
})
