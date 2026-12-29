import {
  EventUpdatesChanged,
  MethodUpdatesCheck,
  MethodUpdatesState,
  ReasonUpdateUnavailable,
  UpdateChecking,
  UpdateDownloading,
  UpdateIdle,
  UpdateReady,
  type UpdateState,
} from './core-types'
import { createStubTimer, failed, type StubEmit, type StubMethods } from './stubRpc'

/** A release build of 0.1.0, with 0.1.1 out: a check finds it and downloads it. */
const idle: UpdateState = {
  available: true,
  current: '0.1.0',
  state: UpdateIdle,
  version: '',
  checkedAt: 0,
  error: '',
  errorText: '',
  installError: '',
  installVersion: '',
}
const stubRelease = '0.1.1'
const stubNotes = '- **sing-box** `1.14.0` → `1.14.1`'

export function createStubUpdates(emit: StubEmit) {
  let updates = { ...idle }
  const task = createStubTimer()
  const publish = (next: UpdateState) => {
    updates = next
    emit(EventUpdatesChanged, { ...updates })
  }
  const methods: StubMethods<typeof MethodUpdatesState | typeof MethodUpdatesCheck> = {
    [MethodUpdatesState]: () => ({ ...updates }),
    [MethodUpdatesCheck]: () => {
      if (!updates.available) throw failed(ReasonUpdateUnavailable, 'this build does not update itself')
      if (updates.state === UpdateIdle) {
        task.schedule(() => {
          task.schedule(() => {
            const notes = { ru: stubNotes, en: stubNotes }
            publish({ ...updates, state: UpdateReady, version: stubRelease, notes, checkedAt: Date.now() })
          }, 50)
          publish({ ...updates, state: UpdateDownloading, version: stubRelease })
        })
        publish({ ...updates, state: UpdateChecking, error: '', errorText: '' })
      }
      return { ...updates }
    },
  }

  return {
    methods,
    changeChannel() {
      task.cancel()
      publish({ ...idle })
    },
    restart() {
      task.cancel()
      if (updates.state !== UpdateReady) updates = { ...idle }
    },
  }
}
