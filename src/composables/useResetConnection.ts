import { ref } from 'vue'

import { useConnect } from '@/composables/useConnect'
import { ConnectionIdle } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/** «Reset the connection»: a new core with the same rights, and the connection back if there was one. */
export function useResetConnection() {
  const core = useCoreStore()
  const connect = useConnect()
  const resetting = ref(false)

  async function reset(): Promise<void> {
    if (resetting.value) return
    const wasRunning = core.running
    resetting.value = true
    try {
      await core.restartCore(core.status.elevated)
      if (wasRunning && core.connection.state === ConnectionIdle) {
        // A local-only session already chose its modes. TUN may still require rights.
        if (core.settings?.tun) await connect.start()
        else await connect.connect()
      }
    } finally {
      resetting.value = false
    }
  }

  return { reset, resetting }
}
