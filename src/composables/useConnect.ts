import { defineStore } from 'pinia'
import { ref, watch } from 'vue'

import { CodeElevationCancelled, isCoreError } from '@/platform'
import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  type ConnectionTarget,
  KillSwitchOff,
  MethodConnectionStart,
  MethodConnectionStop,
  ReasonKillSwitchNeedsElevation,
  ReasonNeedsElevation,
  ReasonSpoofNeedsElevation,
  type SettingsView,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { type ConnectionChoice, useConnectionSettings } from './useConnectionSettings'
import { useNetworkHelper } from './useNetworkHelper'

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

type PendingTun = { start: boolean; systemProxy?: boolean; systemRevision?: number; target?: ConnectionTarget }

function switchTarget(requestId: number | undefined, settings: SettingsView): ConnectionTarget | undefined {
  if (requestId === undefined) return
  const { server, preset, tun } = settings
  return { requestId, server, preset, tun }
}

/** All desktop entry points share the same pending command, including tray actions and resets. */
export const useConnect = defineStore('connect', () => {
  const core = useCoreStore()
  const writes = useConnectionSettings()
  const { helperBusy, helperChangeBlocked, manageHelper, requiresConsent } = useNetworkHelper(writes)
  const modesOpen = ref(false)
  const pendingTun = ref<PendingTun | null>(null)
  const resetting = ref(false)
  let adminTarget: ConnectionTarget | undefined
  // The home screen can take commands before the remaining startup reads and automatic restore finish.
  let command = 0
  let selection = 0
  let switching: number | undefined
  const picking = ref('')
  const active = () => core.running || core.connection.state === ConnectionStarting
  const adminOpen = ref(false)
  const tunFailed = ref(false)
  const killSwitchFailed = ref(false)
  // A forged TLS handshake needs rights only for some servers, which the core alone knows: the start tells.
  const spoofFailed = ref(false)
  // The modes were chosen in this run; they count for the next launches once a connection came of them, so that a
  // start that failed does not make the next launch connect on its own.
  const modesChosen = ref(false)

  function clearPending(): void {
    switching = undefined
    adminTarget = undefined
    pendingTun.value = null
    adminOpen.value = modesOpen.value = false
    picking.value = ''
  }

  // A reset or elevation may itself replace the core. Only that command may continue
  // across the new generation, and only until the next action (including Stop).
  function nextCommand(intent: 'change' | 'start' = 'change') {
    clearPending()
    const id = ++command
    // A new Start replaces the previous launch, but still needs its queued selection.
    if (intent !== 'start') selection = id
    const choice = selection
    const generation = core.generation
    const owns = () => command === id
    const current = () => owns() && generation === core.generation
    const selected = () => selection === choice && generation === core.generation
    return { owns, current, selected }
  }

  watch(() => core.generation, clearPending, { flush: 'sync' })

  watch(() => core.profileGeneration, () => {
    // An initial unlock must still allow auto-start when there has been no command.
    if (command) command++
    resetting.value = modesChosen.value = false
    tunFailed.value = killSwitchFailed.value = spoofFailed.value = false
  }, { flush: 'sync' })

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

  function needsConsent(request: PendingTun): boolean {
    if (!requiresConsent()) return false
    pendingTun.value = request
    return true
  }

  function sameRoute(target?: ConnectionTarget): boolean {
    return !target || (target.server === core.settings?.server && target.preset === core.settings?.preset)
  }

  function canContinue(target?: ConnectionTarget): boolean {
    return sameRoute(target) && (!target || target.requestId === (core.connection.requestId ?? 0))
  }

  async function confirmTun(): Promise<void> {
    const request = pendingTun.value
    if (!request || helperBusy.value) return
    const { current, selected } = nextCommand()
    if (!canContinue(request.target)) return
    const acceptedWithoutGuard = !core.info?.helperGuard && core.settings?.killSwitch !== KillSwitchOff
    if (!(await manageHelper(core.info?.networkHelper === 'ready' ? 'check' : 'install'))) return
    if (!current() || !canContinue(request.target)) return
    // A changed guard capability can require a different warning.
    if (!acceptedWithoutGuard && needsConsent(request)) return
    const saved = await writes.save({
      tun: true,
      ...(core.info?.helperGuard ? {} : { killSwitch: KillSwitchOff }),
      ...writes.systemPatch(request),
    }, () => selected() && canContinue(request.target))
    if (!saved || !current()) return
    if (request.systemProxy !== undefined) modesChosen.value = true
    if (request.start) await launch('switch', request.target)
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

  async function launch(source: 'manual' | 'switch' | 'resume', target?: ConnectionTarget): Promise<void> {
    const settings = core.settings
    if (!settings || !canContinue(target)) return
    if (source === 'manual' && !settings.tun && !settings.systemProxy && !modesChosen.value && !modesAsked()) {
      modesOpen.value = true
      return
    }
    if (settings.tun && needsConsent({ start: true, target })) return
    if (source !== 'resume' && rightsNeeded()) {
      adminTarget = target
      adminOpen.value = true
      return
    }
    await requestStart(target)
  }

  async function begin(source: 'manual' | 'resume'): Promise<void> {
    const { current } = nextCommand('start')
    if (writes.pending) {
      try {
        if (!(await writes.pending)) return
      } catch (error) {
        if (current()) throw error
        return
      }
    }
    if (current()) await launch(source)
  }

  function start(): Promise<void> {
    return begin('manual')
  }

  function connect(): Promise<void> {
    return begin('resume')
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

  async function resetConnection(): Promise<void> {
    if (resetting.value) return
    const { owns } = nextCommand()
    const profile = core.profileGeneration
    const wasRunning = core.running
    resetting.value = true
    try {
      await core.restartCore(core.status.elevated)
      if (owns() && wasRunning && core.connection.state === ConnectionIdle) await launch('switch')
    } catch (error) {
      if (profile === core.profileGeneration) throw error
    } finally {
      if (profile === core.profileGeneration) resetting.value = false
    }
  }

  async function chooseModes(tun: boolean, systemProxy: boolean): Promise<void> {
    if ((tun && !core.info?.tunSupported) || (systemProxy && !core.info?.systemProxySupported)) return
    const { current, selected } = nextCommand()
    const request = { start: true, ...writes.modes(systemProxy) }
    if (tun && needsConsent(request)) return
    if (tun && core.info?.networkHelper && !(await manageHelper('check'))) return
    if (!current() || (tun && needsConsent(request))) return
    const saved = await writes.save({ tun, ...writes.systemPatch(request) }, selected)
    if (!saved || !current()) return
    modesChosen.value = true
    await launch('manual')
  }

  /** Restarts the core with rights after the UAC prompt; false when the user declined, and the old core runs on. */
  async function gainRights(): Promise<boolean> {
    if (!core.info?.canElevate) return false
    const profile = core.profileGeneration
    try {
      await core.restartCore(true)
    } catch (error) {
      if (profile !== core.profileGeneration) return false
      if (isCoreError(error) && error.code === CodeElevationCancelled) return false
      throw error
    }
    if (profile !== core.profileGeneration) return false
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
  async function elevate(thenConnect: boolean, reason: RightsFor | null, target?: ConnectionTarget): Promise<void> {
    const { owns } = nextCommand()
    if (!canContinue(target)) return
    let gained: boolean
    try {
      gained = await gainRights()
    } catch (error) {
      if (!owns()) return
      failedWithout(reason)
      throw error
    }
    if (!owns()) return
    if (!gained) {
      failedWithout(reason)
      if (reason) return
    }
    // A replacement process has its own request IDs.
    if (thenConnect && sameRoute(target) && (!target || target.tun === core.settings?.tun)) await launch('resume')
  }

  async function elevateFromDialog(): Promise<void> {
    if (adminOpen.value) await elevate(true, 'tun', adminTarget)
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
    if (!adminOpen.value) return
    const target = adminTarget
    nextCommand()
    await launch('resume', target)
  }

  /** System works without rights: TUN goes off and the connection starts again with System. */
  async function useSystemInstead(): Promise<void> {
    const { current, selected } = nextCommand()
    tunFailed.value = false
    const saved = await writes.save({ tun: false, systemProxy: true }, selected)
    if (saved && current()) await launch('resume')
  }

  // Saving a choice can cancel a browser login and deliver idle before the save replies.
  // Keep the original request through that transition. The engine validates it against Stop.
  async function select(choice: ConnectionChoice, startIfIdle = false): Promise<void> {
    const requestId = active() ? core.connection.requestId ?? 0 : switching
    const { current, owns, selected } = nextCommand()
    switching = requestId
    if ('server' in choice) picking.value = choice.server
    try {
      if (!core.settings) return
      if ('tun' in choice && choice.tun && core.info?.networkHelper) {
        if (writes.pending) await writes.pending.catch(() => undefined)
        if (!current() || !core.settings) return
        const target = switchTarget(requestId, core.settings)
        if (target) target.tun = true
        const request = { start: !!target, target }
        if (needsConsent(request) || !(await manageHelper('check'))) return
        if (!current() || !canContinue(target) || needsConsent(request)) return
      }
      const settings = await writes.select(choice, selected)
      if (!settings || !current()) return
      if ('tun' in choice && !choice.tun) tunFailed.value = false
      if (requestId === undefined) {
        if (startIfIdle && core.connection.state === ConnectionIdle) await launch('manual')
        return
      }
      await launch('switch', switchTarget(requestId, settings))
    } finally {
      if (owns()) {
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
    await writes.setSystemProxy(on)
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
    helperChangeBlocked,
    confirmTun,
    manageHelper,
    adminOpen,
    tunFailed,
    killSwitchFailed,
    spoofFailed,
    start,
    autoStart,
    stop,
    resetConnection,
    resetting,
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
