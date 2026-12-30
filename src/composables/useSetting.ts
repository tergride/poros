import { type WritableComputedRef, computed } from 'vue'

import { useAttempt } from '@/composables/useAttempt'
import type { SettingsFields } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

/**
 * One setting as a v-model that the core applies at once: the control shows the new value right away and takes no
 * other until the core answers. A refusal is told in the notice line, and the control goes back to the core's value.
 */
export function useSetting<K extends keyof SettingsFields>(key: K): WritableComputedRef<SettingsFields[K]> {
  const core = useCoreStore()
  const ui = useUiStore()
  const attempt = useAttempt()
  return computed({
    get: () => (key in ui.applying ? ui.applying[key] : core.settings![key]) as SettingsFields[K],
    set: (value) => {
      const applying = ui.applying
      if (key in applying) return
      applying[key] = value
      void attempt(() => core.updateSettings({ [key]: value }), () => ui.applying === applying).finally(() => {
        delete applying[key]
      })
    },
  })
}

/**
 * A typed setting saved at once, such as an address taken on Enter: it shows the core's value only, so that a field
 * keeps what was typed after a refusal, to be fixed.
 */
export function useTypedSetting<K extends keyof SettingsFields>(key: K): WritableComputedRef<SettingsFields[K]> {
  const core = useCoreStore()
  const attempt = useAttempt()
  return computed({
    get: () => core.settings![key],
    set: (value) => void attempt(() => core.updateSettings({ [key]: value })),
  })
}
