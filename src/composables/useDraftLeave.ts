import { onScopeDispose, ref, watch } from 'vue'

import { useAttempt } from '@/composables/useAttempt'
import { useCoreStore } from '@/stores/core'

export type DraftAnswer = 'save' | 'leave' | 'stay'

interface DraftActions {
  dirty(): boolean
  busy?(): boolean
  save(): Promise<boolean>
  discard(): void
}

export function useDraftLeave(actions: DraftActions) {
  const core = useCoreStore()
  const attempt = useAttempt()
  const asking = ref(false)
  let pending: ((go: boolean) => void) | undefined

  function finish(go: boolean): void {
    const resolve = pending
    pending = undefined
    asking.value = false
    resolve?.(go)
  }

  function ask(): boolean | Promise<boolean> {
    // A newer destination replaces an unanswered question, never a save in progress.
    if ((pending && !asking.value) || actions.busy?.()) return false
    finish(false)
    if (!actions.dirty()) return true
    return new Promise((resolve) => {
      pending = resolve
      asking.value = true
    })
  }

  async function answer(choice: DraftAnswer): Promise<void> {
    if (!pending || !asking.value) return
    asking.value = false
    if (choice === 'stay') return finish(false)
    const question = pending
    const current = () => pending === question
    let go = false
    await attempt(async () => {
      if (choice === 'leave') {
        actions.discard()
        go = true
      } else {
        go = await actions.save() && !actions.dirty()
      }
    }, current)
    if (current()) finish(go)
  }

  watch(() => core.generation, () => finish(false), { flush: 'sync' })
  onScopeDispose(() => finish(false))
  return { ask, asking, answer }
}
