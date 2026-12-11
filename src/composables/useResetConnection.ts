import { ref } from 'vue'

import { useConnect } from '@/composables/useConnect'
import { useCoreStore } from '@/stores/core'

/** «Reset the connection»: a new core with the same rights, and the connection back if there was one. */
export function useResetConnection() {
  const core = useCoreStore()
  const connect = useConnect()
  const resetting = ref(false)

  async function reset(): Promise<void> {
    const wasRunning = core.running
    resetting.value = true
    try {
      await core.restartCore(core.status.elevated)
      if (wasRunning) await connect.start()
    } finally {
      resetting.value = false
    }
  }

  return { reset, resetting }
}
