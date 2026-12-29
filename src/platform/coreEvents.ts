import type { CoreClient, CoreEvent, CoreEvents, CoreStatus } from './core'

export interface ShellStatus extends CoreStatus {
  generation: number
  revision: number
}

export type ShellEvent = {
  [M in CoreEvent]: { generation: number; method: M; params: CoreEvents[M] }
}[CoreEvent]

export function createCoreEvents() {
  const handlers = new Map<CoreEvent, Set<(params: never) => void>>()
  const statusHandlers = new Set<(status: CoreStatus) => void>()
  let latest: ShellStatus | undefined

  const subscriptions: Pick<CoreClient, 'on' | 'onStatus'> = {
    on(event, handler) {
      const set = handlers.get(event) ?? new Set()
      set.add(handler)
      handlers.set(event, set)
      return () => set.delete(handler)
    },
    onStatus(handler) {
      statusHandlers.add(handler)
      return () => statusHandlers.delete(handler)
    },
  }

  // The initial status reply can trail events from an already running replacement.
  function observe(next: ShellStatus, notify: boolean): ShellStatus {
    if (latest && next.revision <= latest.revision) return latest
    latest = next
    if (notify) statusHandlers.forEach((handler) => handler({ ...next }))
    return next
  }

  function emit<E extends CoreEvent>(generation: number, event: E, params: CoreEvents[E]): void {
    if (latest?.state !== 'ready' || generation !== latest.generation) return
    handlers.get(event)?.forEach((handler) => handler(params as never))
  }

  return { subscriptions, observe, emit, get status() { return latest } }
}
