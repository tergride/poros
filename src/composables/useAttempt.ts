import { onScopeDispose, watch, type WatchSource } from 'vue'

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

/** Keep actions and failures local to the same core, view and optional selection. */
export function useProfileAttempt(selection?: WatchSource) {
  const core = useCoreStore()
  const attempt = useAttempt()
  let disposed = false
  let revision = 0
  if (selection) watch(selection, () => { revision++ }, { flush: 'sync' })
  onScopeDispose(() => { disposed = true })
  return async (action: (current: () => boolean) => Promise<unknown>): Promise<void> => {
    const active = core.requestGuard()
    const before = revision
    const current = () => !disposed && before === revision && active()
    if (current()) await attempt(() => action(current), current)
  }
}
