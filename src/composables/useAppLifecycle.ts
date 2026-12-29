import { onMounted, onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { useLinks } from '@/composables/useLinks'
import { refuseStrayDrops } from '@/composables/usePresetImport'
import { useTray } from '@/composables/useTray'
import { resolveLocale } from '@/i18n/locale'
import { appControls } from '@/platform'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

export function useAppLifecycle() {
  const core = useCoreStore()
  const ui = useUiStore()
  const route = useRoute()
  const router = useRouter()
  const attempt = useAttempt()
  const { locale, t } = useI18n()
  const conflict = ref<Awaited<ReturnType<typeof appControls.dataConflict>>>(null)

  onScopeDispose(refuseStrayDrops())
  onMounted(() => {
    void core.start().catch(() => undefined)
    void attempt(async () => {
      conflict.value = await appControls.dataConflict()
    })
  })
  useTray()
  useLinks()

  watch(() => core.profileGeneration, () => ui.$reset(), { flush: 'sync' })
  // Leave the previous editor after its navigation guards have unmounted.
  watch(() => core.profileGeneration, () => {
    if (route.path !== '/') void router.replace('/')
  }, { flush: 'post' })

  // A notice belongs to the screen it came from.
  watch(
    () => route.path,
    () => (ui.notice = null),
  )

  watch(
    () => core.testIssue,
    (issue) => {
      if (issue) ui.notice = { tone: 'warn', text: t(`reason.${issue.reason}`) }
    },
  )

  // Once per launch: a core restarted later for rights must not connect on its own.
  const connect = useConnect()
  const stopAutoStart = watch(
    () => core.loaded,
    (loaded) => {
      if (!loaded) return
      stopAutoStart()
      void attempt(() => connect.autoStart())
    },
  )

  // The language of the settings, or the system's while none is chosen.
  watch(
    () => core.settings?.language,
    (language) => {
      locale.value = language || resolveLocale(navigator.languages)
      document.documentElement.lang = locale.value
    },
    { immediate: true },
  )

  watch(
    () => core.settings?.textSize,
    (size) => document.documentElement.classList.toggle('text-large', size === 'large'),
    { immediate: true },
  )

  return { conflict }
}
