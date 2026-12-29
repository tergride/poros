import { computed, ref } from 'vue'

import { KillSwitchOff, MethodNetworkHelper, ReasonTunUnavailable } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

import type { useConnectionSettings } from './useConnectionSettings'

/** One elevated helper operation per core. The caller owns any pending connection. */
export function useNetworkHelper(writes: ReturnType<typeof useConnectionSettings>) {
  const core = useCoreStore()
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

  return { helperBusy, helperChangeBlocked, manageHelper, requiresConsent }
}
