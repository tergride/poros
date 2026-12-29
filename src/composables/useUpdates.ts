import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'

import { appControls } from '@/platform'
import { MethodUpdatesCheck, UpdateReady } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/**
 * The updates of Poros as the screens show them: the core checks and downloads, nothing installs until the user
 * presses "Restart and update". "Later" puts off the offer of that version for this run.
 */
export const useUpdates = defineStore('updates', () => {
  const core = useCoreStore()
  const later = ref('')
  const failureClosed = ref(false)
  // A check the user asked for, so that the help page can say the latest version is installed.
  const checkedByHand = ref(false)
  const notesOpen = ref(false)
  const disconnectOpen = ref(false)
  const mustDisconnect = computed(() => core.needsStop)
  const installing = ref(false)
  const available = computed(() => core.ready && core.synchronized && core.updates.available)
  const ready = computed(() => available.value && core.updates.state === UpdateReady && !!core.updates.version)
  const offer = computed(() => ready.value && later.value !== core.updates.version)
  const failure = computed(() => core.synchronized && !!core.updates.installError && !failureClosed.value)

  watch(() => core.generation, () => {
    checkedByHand.value = disconnectOpen.value = false
  }, { flush: 'sync' })
  watch(() => core.profileGeneration, () => {
    notesOpen.value = failureClosed.value = false
    later.value = ''
  }, { flush: 'sync' })

  async function check(): Promise<void> {
    if (!available.value || installing.value) return
    const current = core.requestGuard()
    try {
      await core.core().call(MethodUpdatesCheck)
      if (current()) checkedByHand.value = true
    } catch (error) {
      if (current()) throw error
    }
  }

  async function install(): Promise<void> {
    const generation = core.status.generation
    if (generation === undefined || !ready.value || installing.value) return
    if (mustDisconnect.value) {
      disconnectOpen.value = true
      return
    }
    const current = core.requestGuard()
    const version = core.updates.version
    installing.value = true
    try {
      await appControls.update(generation, version)
    } catch (error) {
      if (current() && (!core.updates.version || core.updates.version === version)) throw error
    } finally {
      installing.value = false
    }
  }

  function putOff(): void {
    if (ready.value) later.value = core.updates.version
  }

  return {
    later, failureClosed, checkedByHand, notesOpen, mustDisconnect, disconnectOpen,
    available, ready, installing, offer, failure, check, install, putOff,
  }
})
