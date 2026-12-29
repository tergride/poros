<script setup lang="ts">
import { Download, FileUp } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog, Textarea } from '@/components/ui'
import { useProfileAttempt } from '@/composables/useAttempt'
import { useOtpImport, useOtpPreview } from '@/composables/useOtpInput'
import { useOtpProblem } from '@/composables/useOtpProblem'

// Codes pasted or read from a file, one per line: the core reads them as they come and names a line it cannot take,
// and «Import» adds the rest.
const open = defineModel<boolean>('open', { default: false })
const importCodes = useOtpImport()
const problemText = useOtpProblem()
const { t } = useI18n()

const text = ref('')
const { parsed, error } = useOtpPreview(() => open.value ? text.value : '')
const fileInput = ref<HTMLInputElement | null>(null)
const fileRequest = ref(0)
const reading = ref(false)
const importing = ref(false)
const attempt = useProfileAttempt(() => [open.value, text.value, fileRequest.value])
const ready = computed(() => !!parsed.value?.entries.length && !reading.value && !importing.value)
watch(open, () => {
  text.value = ''
  importing.value = false
})
watch([text, open], () => { reading.value = false }, { flush: 'sync' })

const state = computed(() => {
  const p = parsed.value
  if (!p) return error.value
  const found = t('adv.tools.found', p.entries.length)
  if (p.problems.length === 0) return found
  const lines = p.problems.slice(0, 3).map(problemText).join(' ')
  return `${found} ${lines}${p.problems.length > 3 ? ` ${t('adv.tools.moreProblems', p.problems.length - 3)}` : ''}`
})

async function fromFile(): Promise<void> {
  const input = fileInput.value
  const file = input?.files?.[0]
  if (!input || !file || importing.value) return
  input.value = ''
  fileRequest.value++
  await attempt(async (current) => {
    reading.value = true
    try {
      const content = await file.text()
      if (current()) text.value = content
    } finally {
      if (current()) reading.value = false
    }
  })
}

async function importAll(): Promise<void> {
  if (!ready.value) return
  await attempt(async (current) => {
    importing.value = true
    try {
      await importCodes(text.value, current)
      if (current()) open.value = false
    } finally {
      if (current()) importing.value = false
    }
  })
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('adv.tools.importTitle')" class="w-[720px]">
    <template #icon><Download /></template>
    <div class="grid gap-2.5">
      <Textarea
        v-model="text"
        :disabled="importing"
        mono
        class="h-[180px] resize-none"
        spellcheck="false"
        :placeholder="t('adv.tools.importPlaceholder')"
        :aria-label="t('adv.tools.importTitle')"
        data-testid="otp-import-text"
      />
      <p
        v-if="state"
        :class="['rounded-[10px] border border-line bg-s1 px-3.5 py-2.5 text-[13px]', error || parsed?.problems.length ? 'text-warn' : 'text-t1']"
        data-testid="otp-import-state"
      >
        {{ state }}
      </p>
      <p class="text-xs text-t3">{{ t('adv.tools.importHint') }}</p>
      <input ref="fileInput" type="file" class="hidden" accept=".txt,.json" @change="fromFile" />
    </div>
    <template #footer>
      <Button variant="ghost" class="sp" :disabled="importing" @click="fileInput?.click()"><FileUp />{{ t('adv.tools.fromFile') }}</Button>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button variant="primary" :disabled="!ready" data-testid="otp-import" @click="importAll()">{{ t('adv.tools.importButton') }}</Button>
    </template>
  </Dialog>
</template>
