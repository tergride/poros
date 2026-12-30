import { computed, ref } from 'vue'

import { CodeElevationCancelled, isCoreError } from '@/platform'
import { ConnectionIdle, type ConnectionTarget, KillSwitchOff, MethodAppInfo, MethodNetworkHelper, ReasonTunTaken, ReasonTunUnavailable } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import type { useConnectionSettings } from './useConnectionSettings'

type PendingTun = { start: boolean; target?: ConnectionTarget }

/** One helper operation and one pending TUN choice per core. */
export function useNetworkHelper(writes: ReturnType<typeof useConnectionSettings>) {
  const core = useCoreStore()
  const pendingTun = ref<PendingTun | null>(null)
  let checkingTun: PendingTun | undefined
  const helperGeneration = ref<number>()
  const switchingWorker = ref(false)
  const helperBusy = computed(() => switchingWorker.value || helperGeneration.value === core.generation)
  const helperIssue = computed(() => {
    const info = core.info
    if (!info?.windowsTunCore) return undefined
    if (info.networkHelper === 'newer') return 'helper.newer'
    if (info.networkHelper === 'unavailable') return 'helper.unavailable'
    return undefined
  })
  const tunIssue = computed(() => {
    if (helperIssue.value) return helperIssue.value
    if (core.info?.windowsTunCore && !core.info.helperGuard && core.settings?.killSwitch !== KillSwitchOff) {
      return 'helper.windowsGuard'
    }
    return undefined
  })
  const helperInstallHint = computed(() => {
    if (core.info?.windowsTunCore) return 'helper.windowsInstall'
    return core.info?.helperGuard && !core.info.pfReset ? 'helper.linuxInstall' : 'helper.installHint'
  })
  const helperChangeBlocked = computed(() => helperBusy.value || core.connection.tun || core.systemGuardNeedsStop || !!helperIssue.value ||
    (core.info?.windowsTunCore === 'installed' && core.connection.state !== ConnectionIdle))

  async function switchWorker(tun: boolean, beforeReplace?: () => Promise<boolean>): Promise<boolean> {
    const current = core.requestGuard()
    switchingWorker.value = true
    try {
      if (beforeReplace && !(await beforeReplace())) return false
      await core.switchWindowsCore(tun ? 'installed' : 'portable')
      return true
    } catch (error) {
      // A different portable folder can replace or remove the service between checks.
      if (current() && isCoreError(error) && error.data?.reason === ReasonTunUnavailable) {
        const info = await core.core().call(MethodAppInfo).catch(() => undefined)
        if (info && current()) core.info = info
      }
      throw error
    } finally {
      switchingWorker.value = false
    }
  }

  async function manageHelper(action: 'install' | 'remove' | 'check' | 'allowPFReset' | 'denyPFReset'): Promise<boolean> {
    if (action === 'check' ? helperBusy.value : helperChangeBlocked.value) return false
    if (action === 'remove' && core.info?.windowsTunCore === 'installed') {
      const current = core.requestGuard('profile')
      const unchanged = writes.selectionGuard()
      await switchWorker(false)
      if (!current() || !unchanged() || helperChangeBlocked.value || core.connection.state !== ConnectionIdle) return false
    }
    const generation = core.generation
    helperGeneration.value = generation
    const ui = useUiStore()
    const previous = ui.notice
    try {
      const info = await core.core().call(MethodNetworkHelper, { action })
      if (generation !== core.generation) return false
      core.info = info
      if (action === 'allowPFReset' || action === 'denyPFReset') return info.pfReset === (action === 'allowPFReset' ? 'allowed' : 'required')
      const tunWarning = previous?.reason === ReasonTunUnavailable || previous?.reason === ReasonTunTaken
      if (info.networkHelper === 'ready' && tunWarning && ui.notice === previous) {
        ui.notice = null
      }
      if (action === 'remove' && (core.settings?.tun || writes.pending)) await writes.save({ tun: false })
      return generation === core.generation && info.networkHelper === 'ready'
    } catch (error) {
      if (generation !== core.generation) return false
      if (core.info?.windowsTunCore && isCoreError(error) && error.code === CodeElevationCancelled) return false
      throw error
    } finally {
      if (helperGeneration.value === generation) helperGeneration.value = undefined
    }
  }

  function requiresConsent(): boolean {
    const info = core.info
    if (!info?.networkHelper) return false
    return info.networkHelper !== 'ready' || (!info.helperGuard && core.settings?.killSwitch !== KillSwitchOff)
  }

  function needsConsent(request: PendingTun): boolean {
    if (!requiresConsent()) return false
    pendingTun.value = request
    return true
  }

  function clearTun() {
    pendingTun.value = null
    checkingTun = undefined
  }

  // Another Start can request a connection but cannot grant consent.
  function joinTunStart(): boolean {
    const request = pendingTun.value ?? checkingTun
    if (!request) return false
    request.start = true
    return true
  }

  async function checkTun(
    request: PendingTun, current: () => boolean, options: { confirmed?: boolean; requestId?: number } = {},
  ): Promise<(() => boolean) | undefined> {
    checkingTun = request
    let approved = () => true
    const valid = () => current() && approved()
    try {
      if (!options.confirmed) {
        if (writes.pending) await writes.pending.catch(() => undefined)
        if (!current() || !core.settings) return
        const target = writes.switchTarget(options.requestId, core.settings)
        if (target) request.target = { ...target, tun: true, systemProxy: false }
      }
      const unchanged = writes.selectionGuard()
      approved = () => unchanged() && writes.canContinue(request.target)
      if (!valid() || (!options.confirmed && needsConsent(request))) return
      if (tunIssue.value) return
      const acceptedWithoutGuard = options.confirmed && !core.info?.helperGuard && core.settings?.killSwitch !== KillSwitchOff
      const install = options.confirmed && core.info?.networkHelper !== 'ready'
      const ready = await manageHelper(install ? 'install' : 'check')
      if (!valid()) return
      if (!ready || tunIssue.value) {
        if (core.info?.windowsTunCore && (!install || tunIssue.value)) needsConsent(request)
        return
      }
      // An installation can reveal a different protection capability.
      return acceptedWithoutGuard || !needsConsent(request) ? approved : undefined
    } catch (error) {
      if (valid()) throw error
      return
    } finally {
      if (checkingTun === request) checkingTun = undefined
    }
  }

  return { switchingWorker, switchWorker, helperIssue, tunIssue, helperInstallHint, helperBusy, helperChangeBlocked, manageHelper, pendingTun, clearTun, needsConsent, checkTun, joinTunStart }
}
