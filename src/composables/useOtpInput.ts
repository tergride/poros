import { ref, shallowRef, watch, type WatchSource } from 'vue'
import { useI18n } from 'vue-i18n'

import { useProfileRequest } from '@/composables/useAttempt'
import { useFailure } from '@/composables/useReason'
import { MethodOTPImport, MethodOTPParse, type OTPParsed } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

export function useOtpPreview(source: WatchSource<string>) {
  const core = useCoreStore()
  const request = useProfileRequest(source)
  const failure = useFailure()
  const parsed = shallowRef<OTPParsed | null>(null)
  const error = ref('')

  // Invalidate immediately. Only parsing the replacement is delayed.
  watch(source, (text, _, onCleanup) => {
    parsed.value = null
    error.value = ''
    if (!text.trim()) return
    const current = request()
    const timer = setTimeout(() => {
      if (!current()) return
      void core.core().call(MethodOTPParse, { text }).then(
        (result) => { if (current()) parsed.value = result },
        (cause: unknown) => { if (current()) error.value = failure(cause) },
      )
    }, 150)
    onCleanup(() => clearTimeout(timer))
  }, { flush: 'sync' })

  return { parsed, error }
}

export function useOtpImport() {
  const core = useCoreStore()
  const ui = useUiStore()
  const { t } = useI18n()
  return async (text: string, current: () => boolean): Promise<void> => {
    const result = await core.core().call(MethodOTPImport, { text })
    if (!current()) return
    const added = t('adv.tools.added', result.added)
    ui.notice = { tone: 'info', text: result.duplicates ? `${added} ${t('adv.tools.duplicates', result.duplicates)}` : added }
  }
}
