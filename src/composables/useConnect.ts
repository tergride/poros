import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'

import { CodeElevationCancelled, isCoreError } from '@/platform'
import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  type ConnectionTarget,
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
  const helperGeneration = ref<number>()
  const helperBusy = computed(() => helperGeneration.value === core.generation)
  // The home screen can take commands before the remaining startup reads and automatic restore finish.
  let command = 0
  let switching: number | undefined
  const picking = ref('')
  const active = () => core.running || core.connection.state === ConnectionStarting

  function nextCommand(): number {
    switching = undefined
    pendingTun.value = null
    adminOpen.value = modesOpen.value = false
    picking.value = ''
    return ++command
  }

  async function manageHelper(action: 'install' | 'remove' | 'check' | 'allowPFReset' | 'denyPFReset'): Promise<boolean> {
    if (helperBusy.value) return false
    const generation = core.generation
    helperGeneration.value = generation
    const ui = useUiStore()
    const previous = ui.notice
    try {
      const info = await core.core().call(MethodNetworkHelper, { action })
      if (generation !== core.generation) return false
      core.info = info
      if (action === 'allowPFReset' || action === 'denyPFReset') return info.pfReset === (action === 'allowPFReset' ? 'allowed' : 'required')
      if (info.networkHelper === 'ready' && previous?.reason === ReasonTunUnavailable && ui.notice === previous) {
        ui.notice = null
      }
      if (action === 'remove' && core.settings?.tun) await core.updateSettings({ tun: false })
      return generation === core.generation && info.networkHelper === 'ready'
    } catch (error) {
      if (generation !== core.generation) return false
      throw error
    } finally {
      if (helperGeneration.value === generation) helperGeneration.value = undefined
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
    const before = nextCommand()
    const generation = core.generation
    if (!(await manageHelper(core.info?.networkHelper === 'ready' ? 'check' : 'install'))) return
    if (before !== command || generation !== core.generation) return
    await core.updateSettings({
      tun: true,
      ...(core.info?.helperGuard ? {} : { killSwitch: KillSwitchOff }),
      ...(request.systemProxy === undefined ? {} : { systemProxy: request.systemProxy }),
    })
    if (before !== command || generation !== core.generation) return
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
      tunFailed.value = state.error === ReasonNeedsElevation && !!core.info?.tunRequiresElevation && core.info.canElevate
      spoofFailed.value = state.error === ReasonSpoofNeedsElevation && !!core.info?.canElevate
      if (state.state === ConnectionRunning && modesChosen.value) rememberModesAsked()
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
    if (!settings || !core.info?.tunRequiresElevation || !core.info.canElevate || core.status.elevated) return null
    return settings.tun ? 'tun' : null
  }

  async function requestStart(target?: ConnectionTarget): Promise<void> {
    const before = command
    const generation = core.generation
    try {
      if (target) await core.core().call(MethodConnectionStart, { target })
      else await core.core().call(MethodConnectionStart)
    } catch (error) {
      if (before !== command || generation !== core.generation) return
      // A refused switch to TUN leaves the proxy running, so no connection event carries the failure.
      if (core.running && !core.connection.tun && core.settings?.tun) {
        tunFailed.value = rightsNeeded() === 'tun' && isCoreError(error) && error.data?.reason === ReasonNeedsElevation
        if (tunFailed.value) return
      }
      throw error
    }
  }

  async function connect(): Promise<void> {
    nextCommand()
    if (core.settings?.tun && needsConsent(true)) return
    await requestStart()
  }

  /** The Start button: asks what to turn on the first time, then for rights when TUN needs them. */
  async function start(): Promise<void> {
    const settings = core.settings
    if (!settings) return
    nextCommand()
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
    if (!settings?.onboardingDone || command || core.connection.state !== ConnectionIdle) return
    const restore = settings.autoConnect && !!settings.server && core.info?.resumeServer === settings.server
    const reason = restore ? rightsNeeded() : null
    if (reason || (core.info?.canElevate && settings.runAsAdmin && !core.status.elevated)) {
      await elevate(restore, reason)
    } else if (restore) {
      await connect()
    }
  }

  async function stop(): Promise<void> {
    nextCommand()
    await core.core().call(MethodConnectionStop)
  }

  async function chooseModes(tun: boolean, systemProxy: boolean): Promise<void> {
    if ((tun && !core.info?.tunSupported) || (systemProxy && !core.info?.systemProxySupported)) return
    const before = nextCommand()
    const generation = core.generation
    if (tun && needsConsent(true, systemProxy)) return
    if (tun && core.info?.networkHelper && !(await manageHelper('check'))) return
    if (before !== command || generation !== core.generation) return
    await core.updateSettings({ tun, systemProxy })
    if (before !== command || generation !== core.generation) return
    modesChosen.value = true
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
    const before = nextCommand()
    let gained: boolean
    try {
      gained = await gainRights()
    } catch (error) {
      if (before === command) failedWithout(reason)
      throw error
    }
    if (before !== command) return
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
    const before = nextCommand()
    const generation = core.generation
    tunFailed.value = false
    await core.updateSettings({ tun: false, systemProxy: true })
    if (before === command && generation === core.generation) await connect()
  }

  type Choice = { server: string } | { preset: string } | { tun: boolean }
  let saving: ReturnType<typeof core.updateSettings> | undefined

  // Saving a choice can cancel a browser login and deliver idle before the save replies.
  // Keep the original request through that transition. The engine validates it against Stop.
  async function select(choice: Choice, startIfIdle = false): Promise<void> {
    const requestId = active() ? core.connection.requestId ?? 0 : switching
    const generation = core.generation
    const request = nextCommand()
    const current = () => request === command && generation === core.generation
    switching = requestId
    if ('server' in choice) picking.value = choice.server
    try {
      if ('tun' in choice && choice.tun) {
        if (needsConsent(requestId !== undefined)) return
        if (core.info?.networkHelper && !(await manageHelper('check'))) return
      }
      // Wait for a previous write even if the UI still displays the value just reselected.
      if (saving) await saving.catch(() => undefined)
      if (!current() || !core.settings) return
      let settings = core.settings
      const changed = 'server' in choice ? settings.server !== choice.server
        : 'preset' in choice ? settings.preset !== choice.preset : settings.tun !== choice.tun
      if (changed) {
        const save = core.updateSettings(choice)
        saving = save
        try {
          settings = await save
        } finally {
          if (saving === save) saving = undefined
        }
      }
      if (!current()) return
      if ('tun' in choice && !choice.tun) tunFailed.value = false
      if (requestId === undefined) {
        if (startIfIdle && core.connection.state === ConnectionIdle) await start()
        return
      }
      if (settings.tun && needsConsent(true)) return
      if (settings.tun && rightsNeeded()) {
        adminOpen.value = true
        return
      }
      const { server, preset, tun } = settings
      await requestStart({ requestId, server, preset, tun })
    } finally {
      if (request === command) {
        picking.value = ''
        switching = undefined
      }
    }
  }

  async function setTun(on: boolean): Promise<void> {
    if (on && !core.info?.tunSupported) return
    await select({ tun: on })
  }

  /** The System switch applies in the current session. */
  async function setSystemProxy(on: boolean): Promise<void> {
    if (on && !core.info?.systemProxySupported) return
    await core.updateSettings({ systemProxy: on })
  }

  async function chooseServer(id: string, startIfIdle = false): Promise<void> {
    if (picking.value !== id) await select({ server: id }, startIfIdle)
  }

  async function choosePreset(id: string): Promise<void> {
    await select({ preset: id })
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
