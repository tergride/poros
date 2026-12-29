import { onScopeDispose } from 'vue'

import { reasonOf, useFailure } from '@/composables/useReason'
import { logError } from '@/lib/logError'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

/**
 * Runs what the user asked for and tells its failure in the notice line instead of dropping it: a button, a switch
 * or a tray item whose call fails must not look as if it did nothing.
 */
export function useAttempt() {
  const ui = useUiStore()
  const failure = useFailure()
  return async (action: () => Promise<unknown>, current?: () => boolean): Promise<void> => {
    try {
      await action()
    } catch (error) {
      if (current && !current()) return
      logError('action failed', error)
      ui.notice = { tone: 'warn', text: failure(error), reason: reasonOf(error) }
    }
  }
}

/** Keep profile actions and their failures local to the current view and core. */
export function useProfileAttempt() {
  const core = useCoreStore()
  const attempt = useAttempt()
  let disposed = false
  onScopeDispose(() => { disposed = true })
  return async (action: (current: () => boolean) => Promise<unknown>): Promise<void> => {
    const active = core.requestGuard()
    const current = () => !disposed && active()
    if (current()) await attempt(() => action(current), current)
  }
}
