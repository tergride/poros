import type { CoreError, CoreEvent, CoreEvents, CoreMethod, CoreMethods } from './core'

export type StubMethods<Names extends CoreMethod = CoreMethod> = {
  [M in Names]: (params: CoreMethods[M]['params']) => CoreMethods[M]['result']
}

export type StubEmit = <E extends CoreEvent>(event: E, params: CoreEvents[E]) => void

export function failed(reason: string, message: string): CoreError {
  return { code: 1, message, data: { reason } }
}

// Each operation owns one pending transition. Replacing the core cancels it.
export function createStubTimer() {
  let timer: ReturnType<typeof setTimeout> | undefined
  function cancel() {
    clearTimeout(timer)
    timer = undefined
  }
  function schedule(run: () => void, delay = 0) {
    cancel()
    timer = setTimeout(() => {
      timer = undefined
      run()
    }, delay)
  }
  return { schedule, cancel }
}
