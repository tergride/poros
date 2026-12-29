import { computed, type Ref, ref, watch } from 'vue'

import { CodeElevationCancelled, isCoreError } from '@/platform'
import {
  KillSwitchOff,
  ReasonKillSwitchNeedsElevation,
  ReasonNeedsElevation,
  ReasonSpoofNeedsElevation,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/** What the core needs administrator rights for. */
export type RightsFor = 'tun' | 'killSwitch' | 'spoof'

/** Keep privilege prompts and their failures independent from the command that may resume a connection. */
export function useConnectionRights(resetting: Readonly<Ref<boolean>>) {
  const core = useCoreStore()
  const requesting = ref(false)
  const restartBusy = computed(() => resetting.value || requesting.value)
  const tunFailed = ref(false)
  const killSwitchFailed = ref(false)
  // A forged TLS handshake needs rights only for some servers, which the core alone knows: the start tells.
  const spoofFailed = ref(false)

  function clearFailures(): void {
    tunFailed.value = killSwitchFailed.value = spoofFailed.value = false
  }

  watch(() => core.profileGeneration, () => {
    requesting.value = false
    clearFailures()
  }, { flush: 'sync' })
  watch(
    () => core.connection,
    (state) => {
      tunFailed.value = state.error === ReasonNeedsElevation && !!core.info?.tunRequiresElevation && core.info.canElevate
      spoofFailed.value = state.error === ReasonSpoofNeedsElevation && !!core.info?.canElevate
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

  function wantsRightsAtLaunch(): boolean {
    return !!core.info?.canElevate && !!core.settings?.runAsAdmin && !core.status.elevated
  }

  // A refused switch leaves the proxy running, so there is no connection event.
  function refusedTunSwitch(error: unknown): boolean {
    if (!core.running || core.connection.tun || !core.settings?.tun) return false
    tunFailed.value = rightsNeeded() === 'tun' && isCoreError(error) && error.data?.reason === ReasonNeedsElevation
    return tunFailed.value
  }

  async function gainRights(): Promise<boolean> {
    if (restartBusy.value || !core.info?.canElevate) return false
    const profile = core.profileGeneration
    requesting.value = true
    try {
      await core.restartCore(true)
      if (profile !== core.profileGeneration) return false
      clearFailures()
      return true
    } catch (error) {
      if (profile !== core.profileGeneration) return false
      if (isCoreError(error) && error.code === CodeElevationCancelled) return false
      throw error
    } finally {
      if (profile === core.profileGeneration) requesting.value = false
    }
  }

  function failedWithout(reason: RightsFor | null): void {
    if (reason === 'tun') tunFailed.value = true
    if (reason === 'killSwitch') killSwitchFailed.value = true
    if (reason === 'spoof') spoofFailed.value = true
  }

  return {
    restartBusy, tunFailed, killSwitchFailed, spoofFailed, rightsNeeded,
    wantsRightsAtLaunch, refusedTunSwitch, gainRights, failedWithout,
  }
}
