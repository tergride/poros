import { computed, ref } from 'vue'

import { type ConnectionTarget, KillSwitchOff, MethodNetworkHelper, ReasonTunUnavailable } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import type { useConnectionSettings } from './useConnectionSettings'

type PendingTun = { start: boolean; systemProxy?: boolean; systemRevision?: number; target?: ConnectionTarget }

/** One helper operation and one pending TUN choice per core. */
export function useNetworkHelper(writes: ReturnType<typeof useConnectionSettings>) {
  const core = useCoreStore()
  const pendingTun = ref<PendingTun | null>(null)
  let checkingTun: PendingTun | undefined
  const helperGeneration = ref<number>()
  const helperBusy = computed(() => helperGeneration.value === core.generation)
  const helperChangeBlocked = computed(() => helperBusy.value || core.connection.tun || core.systemGuardNeedsStop)

  async function manageHelper(action: 'install' | 'remove' | 'check' | 'allowPFReset' | 'denyPFReset'): Promise<boolean> {
    if (action === 'check' ? helperBusy.value : helperChangeBlocked.value) return false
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
      if (action === 'remove' && (core.settings?.tun || writes.pending)) await writes.save({ tun: false })
      return generation === core.generation && info.networkHelper === 'ready'
    } catch (error) {
      if (generation !== core.generation) return false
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
        if (target) request.target = { ...target, tun: true }
      }
      const unchanged = writes.selectionGuard()
      approved = () => unchanged() && writes.canContinue(request.target)
      if (!valid() || (!options.confirmed && needsConsent(request))) return
      const acceptedWithoutGuard = options.confirmed && !core.info?.helperGuard && core.settings?.killSwitch !== KillSwitchOff
      const install = options.confirmed && core.info?.networkHelper !== 'ready'
      if (!(await manageHelper(install ? 'install' : 'check')) || !valid()) return
      // An installation can reveal a different protection capability.
      return acceptedWithoutGuard || !needsConsent(request) ? approved : undefined
    } catch (error) {
      if (valid()) throw error
      return
    } finally {
      if (checkingTun === request) checkingTun = undefined
    }
  }

  return { helperBusy, helperChangeBlocked, manageHelper, pendingTun, clearTun, needsConsent, checkTun, joinTunStart }
}
