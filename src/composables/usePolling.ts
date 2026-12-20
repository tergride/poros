import { useEventListener } from '@vueuse/core'
import { onMounted, onScopeDispose, ref } from 'vue'

import { useFailure } from '@/composables/useReason'
import { logError } from '@/lib/logError'

/** Skip ticks while a read is pending. A refresh after a user action still needs a fresh read. */
export function usePolling(read: () => Promise<void>, interval: number) {
  const failure = useFailure()
  const initial = ref(true)
  const error = ref('')
  let active = true
  let pending = false
  let again = false
  let timer: ReturnType<typeof setInterval> | undefined

  async function refresh(): Promise<void> {
    if (!active || document.hidden) return
    if (pending) {
      again = true
      return
    }
    pending = true
    try {
      await read()
      error.value = ''
    } catch (issue) {
      if (!error.value && active) logError('refresh failed', issue)
      error.value = failure(issue)
    } finally {
      initial.value = false
      pending = false
      if (again) {
        again = false
        void refresh()
      }
    }
  }

  onMounted(() => {
    void refresh()
    timer = setInterval(() => {
      if (!pending) void refresh()
    }, interval)
  })
  useEventListener(document, 'visibilitychange', () => void refresh())
  onScopeDispose(() => {
    active = false
    clearInterval(timer)
  })
  return { initial, refresh, error }
}
