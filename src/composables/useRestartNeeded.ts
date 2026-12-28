import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'

import { useConnect } from '@/composables/useConnect'
import { ConnectionStarting } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

export const useRestartNeeded = defineStore('restartNeeded', () => {
  const core = useCoreStore()
  const connect = useConnect()
  const needed = computed(() => core.connection.restartRequired === true)
  const dialogOpen = ref(false)

  // A new restart request in the same tick must not inherit the previous dialog.
  watch(
    needed,
    (now) => {
      if (!now) dialogOpen.value = false
    },
    { flush: 'sync' },
  )

  async function apply(): Promise<void> {
    if (!dialogOpen.value || !needed.value || !core.running) return
    dialogOpen.value = false
    await connect.connect()
  }

  /** Tells whether a connection, up or coming up, is built of the preset. */
  function presetInUse(id: string): boolean {
    return (core.running || core.connection.state === ConnectionStarting) && core.connection.preset === id
  }

  return { needed, dialogOpen, apply, presetInUse }
})
