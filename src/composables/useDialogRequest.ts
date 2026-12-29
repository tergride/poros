import { ref, watch, type WatchSource } from 'vue'

import { useProfileRequest } from '@/composables/useAttempt'
import { useFailure } from '@/composables/useReason'
import { useCoreStore } from '@/stores/core'

/** One pending operation per dialog, with errors shown beside the input that caused them. */
export function useDialogRequest(selection: WatchSource) {
  const core = useCoreStore()
  const failure = useFailure()
  const busy = ref(false)
  const error = ref('')
  const revision = ref(0)
  const guard = useProfileRequest(revision)

  watch([selection, () => core.generation], () => {
    revision.value++
    busy.value = false
    error.value = ''
  }, { flush: 'sync' })

  async function run(
    action: (current: () => boolean) => Promise<void>,
    describe?: (error: unknown) => string | undefined,
  ): Promise<void> {
    if (busy.value) return
    revision.value++
    const current = guard()
    if (!current()) return
    busy.value = true
    error.value = ''
    try {
      await action(current)
    } catch (failed) {
      if (current()) error.value = describe?.(failed) ?? failure(failed)
    } finally {
      if (current()) busy.value = false
    }
  }

  return { busy, error, guard, run }
}
