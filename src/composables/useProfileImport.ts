import { ref, type Ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { useProfileAttempt, useProfileRequest } from '@/composables/useAttempt'
import type { useProfileActions } from '@/composables/useProfileActions'
import { useScanScreen } from '@/composables/useScanScreen'
import type { Group } from '@/platform/core-types'
import { useUiStore } from '@/stores/ui'

export function useProfileImport(group: Readonly<Ref<Group | null>>, addText: ReturnType<typeof useProfileActions>['addText']) {
  const ui = useUiStore()
  const { t } = useI18n()
  const groupId = () => group.value?.id
  const runProfileAction = useProfileAttempt(groupId)
  const request = useProfileRequest(groupId)
  const scanScreen = useScanScreen()
  const importOpen = ref(false)
  const importText = ref('')
  watch(groupId, () => { importOpen.value = false }, { flush: 'sync' })
  watch(importOpen, (open) => {
    if (!open) importText.value = ''
  }, { flush: 'sync' })

  function fromClipboard(): Promise<void> {
    return runProfileAction(async (current) => {
      let text: string
      try {
        text = await navigator.clipboard.readText()
      } catch {
        if (current()) ui.notice = { tone: 'warn', text: t('common.pasteFailed') }
        return
      }
      if (!current()) return
      if (!text.trim()) {
        ui.notice = { tone: 'warn', text: t('profiles.clipboardEmpty') }
        return
      }
      await addFrom(text)
    })
  }

  const scanning = ref(false)
  async function fromScreen(): Promise<void> {
    if (scanning.value) return
    scanning.value = true
    try {
      await runProfileAction(async (current) => {
        const texts = await scanScreen(current)
        if (!current()) return
        if (texts.length === 0) ui.notice = { tone: 'warn', text: t('qr.notFound') }
        else await addFrom(texts.join('\n'))
      })
    } finally {
      scanning.value = false
    }
  }

  // A subscription's link goes to the dialog of subscriptions, anything else to the servers of a group.
  async function addFrom(text: string): Promise<void> {
    const trimmed = text.trim()
    if (/^https?:\/\/\S+$/i.test(trimmed) && !trimmed.includes('\n')) {
      ui.addPrefill = { url: trimmed, name: '', check: true }
      ui.addSubscription = true
      return
    }
    await addText(trimmed, group.value)
  }

  // Bind the picker when it opens. The change event can arrive in a different core or group.
  let pickedFor: (() => boolean) | undefined
  function pickFiles(input: HTMLInputElement | null) {
    if (!input) return
    pickedFor = request()
    if (pickedFor()) input.click()
  }

  async function fromFiles(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement
    const files = pickedFor?.() ? Array.from(input.files ?? []) : []
    pickedFor = undefined
    input.value = ''
    if (!files.length) return
    await runProfileAction(async (current) => {
      for (const file of files) {
        const text = await file.text()
        if (!current()) return
        await addText(text, group.value)
        if (!current()) return
      }
    })
  }

  async function importEntered(): Promise<void> {
    const text = importText.value
    importOpen.value = false
    if (text.trim()) await addFrom(text)
  }

  return { importOpen, importText, pickFiles, fromFiles, scanning, fromScreen, fromClipboard, importEntered }
}
