import { shallowRef, watch, type WatchSource } from 'vue'

import type { ServerForms } from '@/platform/core-types'
import { MethodServersForms } from '@/platform/core-types'
import type { ProfileForm } from '@/platform/profile-types'
import { useCoreStore } from '@/stores/core'

// The form definitions are static for this build. Only an in-flight read belongs to a process.
const forms = shallowRef<ServerForms | null>(null)
let pending: { current: () => boolean; request: Promise<ServerForms> } | undefined

export function useProfileForms(visible?: WatchSource) {
  const core = useCoreStore()
  const error = shallowRef<unknown>()

  function load(): Promise<ServerForms> {
    if (forms.value) return Promise.resolve(forms.value)
    if (pending?.current()) return pending.request
    const current = core.requestGuard()
    const request = core.core().call(MethodServersForms).then((result) => {
      if (current()) forms.value = result
      return result
    }).finally(() => {
      if (pending?.request === request) pending = undefined
    })
    pending = { current, request }
    return request
  }

  if (visible) {
    watch([visible, () => core.ready, () => core.generation], ([shown, ready], _, cleanup) => {
      error.value = undefined
      if (!shown || !ready || forms.value) return
      let stale = false
      cleanup(() => { stale = true })
      void load().catch((failed: unknown) => {
        if (!stale) error.value = failed
      })
    }, { immediate: true })
  }

  const formOf = (type: string): ProfileForm | undefined => forms.value?.forms.find((f) => f.type === type)
  return { forms, error, load, formOf }
}
