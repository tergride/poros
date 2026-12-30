import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'

import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  type ConnectionTarget,
  KillSwitchOff,
  MethodConnectionStart,
  MethodConnectionStop,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { type RightsFor, useConnectionRights } from './useConnectionRights'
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

export type { RightsFor } from './useConnectionRights'

/** All desktop entry points share the same pending command, including tray actions and resets. */
export const useConnect = defineStore('connect', () => {
  const core = useCoreStore()
  const writes = useConnectionSettings()
  const { sameRoute, canContinue, switchTarget } = writes
  const {
    switchingWorker, switchWorker, helperIssue, tunIssue, helperInstallHint, helperBusy, helperChangeBlocked, manageHelper,
    pendingTun, clearTun, needsConsent, checkTun, joinTunStart,
  } = useNetworkHelper(writes)
  const modesOpen = ref(false)
  const resetting = ref(false)
  const {
    restartBusy, tunFailed, killSwitchFailed, spoofFailed, rightsNeeded,
    wantsRightsAtLaunch, refusedTunSwitch, gainRights, failedWithout,
  } = useConnectionRights(computed(() => resetting.value || switchingWorker.value))
  let adminTarget: ConnectionTarget | undefined
  // The home screen can take commands before the remaining startup reads and automatic restore finish.
  let command = 0
  let selection = 0
  let switching: number | undefined
  const picking = ref('')
  const active = () => core.running || core.connection.state === ConnectionStarting
  const adminOpen = ref(false)
  // The modes were chosen in this run; they count for the next launches once a connection came of them, so that a
  // start that failed does not make the next launch connect on its own.
  const modesChosen = ref(false)

  function clearPending(): void {
    switching = undefined
    adminTarget = undefined
    clearTun()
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
  watch(writes.selectionRevision, () => {
    adminOpen.value = false
    adminTarget = undefined
    pendingTun.value = null
  }, { flush: 'sync' })

  watch(() => core.profileGeneration, () => {
    // An initial unlock must still allow auto-start when there has been no command.
    if (command) command++
    resetting.value = modesChosen.value = false
  }, { flush: 'sync' })

  watch(
    () => core.connection,
    (state) => {
      if (state.state === ConnectionRunning && modesChosen.value) rememberModesAsked()
    },
  )

  async function confirmTun(): Promise<void> {
    const request = pendingTun.value
    if (!request || helperBusy.value || tunIssue.value) return
    const { current, selected } = nextCommand()
    const approved = await checkTun(request, current, { confirmed: true })
    if (!approved) return
    const saved = await writes.save({
      tun: true,
      ...(core.info?.helperGuard || core.info?.windowsTunCore ? {} : { killSwitch: KillSwitchOff }),
      ...writes.systemPatch(request),
    }, selected, approved)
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
      if (refusedTunSwitch(error)) return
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
    const role = core.info?.windowsTunCore
    if (role && (role === 'installed') !== settings.tun) {
      if (restartBusy.value) return
      const owner = command
      const unchanged = writes.selectionGuard()
      const valid = () => owner === command && unchanged() && sameRoute(target) && core.settings?.tun === settings.tun
      try {
        await switchWorker(settings.tun)
      } catch (error) {
        if (!valid() || (settings.tun && needsConsent({ start: true, target }))) return
        throw error
      }
      if (!valid() || core.connection.state !== ConnectionIdle) return
      // A new process has no request ID from the previous connection.
      if (settings.tun && needsConsent({ start: true })) return
      return requestStart()
    }
    await requestStart(target)
  }

  async function begin(source: 'manual' | 'resume'): Promise<void> {
    if (switchingWorker.value || joinTunStart()) return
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
    if (reason || wantsRightsAtLaunch()) {
      await elevate(restore, reason)
    } else if (restore) {
      await connect()
    }
  }

  async function stop(): Promise<void> {
    nextCommand()
    if (switchingWorker.value && !core.ready) return
    await core.core().call(MethodConnectionStop)
  }

  async function resetConnection(): Promise<void> {
    if (restartBusy.value) return
    const { owns } = nextCommand()
    const profile = core.profileGeneration
    const unchanged = writes.selectionGuard()
    const wasRunning = core.running
    resetting.value = true
    try {
      await core.restartCore(core.status.elevated)
      if (owns() && unchanged() && wasRunning && core.connection.state === ConnectionIdle) await launch('switch')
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
    let approved: (() => boolean) | undefined
    if (tun && core.info?.networkHelper) {
      approved = await checkTun(request, current)
      if (!approved) return
    }
    const saved = await writes.save({ tun, ...writes.systemPatch(request) }, selected, approved)
    if (!saved || !current()) return
    modesChosen.value = true
    await launch('manual')
  }

  /**
   * Restarts the core with rights after the UAC prompt and connects if asked to. A refusal leaves the banner of
   * what needed them; rights that were only wanted, `reason` null, leave a connection that runs without them.
   */
  async function elevate(thenConnect: boolean, reason: RightsFor | null, target?: ConnectionTarget): Promise<void> {
    if (restartBusy.value) return
    const { owns } = nextCommand()
    if (!canContinue(target)) return
    const unchanged = writes.selectionGuard()
    let gained: boolean
    try {
      gained = await gainRights()
    } catch (error) {
      if (!owns() || !unchanged()) return
      failedWithout(reason)
      throw error
    }
    if (!owns() || !unchanged()) return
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
  async function useSystemInstead(source: 'dialog' | 'banner' = 'banner'): Promise<void> {
    if (source === 'dialog' && !adminOpen.value) return
    const { current, selected } = nextCommand()
    tunFailed.value = false
    const saved = await writes.save({ tun: false, systemProxy: true }, selected, writes.selectionGuard())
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
      let approved: (() => boolean) | undefined
      if ('tun' in choice && choice.tun && core.info?.networkHelper) {
        const request = { start: startIfIdle || requestId !== undefined }
        approved = await checkTun(request, current, { requestId })
        if (!approved) return
        startIfIdle = request.start
      }
      const settings = await writes.select(choice, selected, approved)
      if (!settings || !current()) return
      if ('tun' in choice && !choice.tun) tunFailed.value = false
      if (requestId === undefined) {
        if (startIfIdle && core.connection.state === ConnectionIdle) await launch('manual')
        else if ('tun' in choice && !choice.tun && core.info?.windowsTunCore === 'installed' &&
          core.connection.state === ConnectionIdle && !restartBusy.value) await switchWorker(false)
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
    helperIssue,
    tunIssue,
    helperInstallHint,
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
    restartBusy,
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
