<script setup lang="ts">
import { Eye, EyeOff, X } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Input } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { MethodSettingsReveal, type SettingsReveal } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

const props = defineProps<{ field: SettingsReveal['field']; label: string; testId: string; disabled?: boolean; mono?: boolean }>()
const draft = defineModel<string>()
const core = useCoreStore()
const attempt = useAttempt()
const { t } = useI18n()
const stored = computed(() => props.field === 'proxyPassword' ? core.settings?.hasProxyPassword : core.settings?.[props.field].hasPrivateKey)
const present = computed(() => draft.value === undefined ? stored.value : draft.value !== '')
const shown = ref(false)
const loading = ref(false)
const revealed = ref('')
let request = 0

// Revealing a saved value must never put it in the patch sent by Apply.
function hide(): void {
  request++
  shown.value = loading.value = false
  revealed.value = ''
}
watch([() => props.field, () => props.disabled, () => core.settings, () => core.generation], hide, { flush: 'sync' })
watch(draft, (value) => {
  if (value === undefined) hide()
}, { flush: 'sync' })
onBeforeUnmount(hide)

function edit(value: string): void {
  if (loading.value || !value) hide()
  revealed.value = ''
  draft.value = value
}

async function toggle(): Promise<void> {
  if (shown.value) return hide()
  if (draft.value !== undefined) {
    shown.value = true
    return
  }
  const before = ++request
  loading.value = true
  await attempt(async () => {
    try {
      const { value } = await core.core().call(MethodSettingsReveal, { field: props.field })
      if (before !== request) return
      revealed.value = value
      shown.value = true
    } catch (error) {
      if (before === request) throw error
    } finally {
      if (before === request) loading.value = false
    }
  })
}
</script>

<template>
  <div class="grid min-w-0 gap-[5px]">
    <label :for="testId" class="text-[12.5px] text-t2">{{ label }}</label>
    <div class="relative">
      <Input
        :id="testId"
        :model-value="draft ?? revealed"
        :type="shown ? 'text' : 'password'"
        :class="present ? 'pr-16' : ''"
        :placeholder="draft === undefined && stored ? t('settings.secret.saved') : ''"
        :disabled="disabled"
        :mono="mono"
        autocomplete="new-password"
        spellcheck="false"
        :data-testid="testId"
        @update:model-value="edit"
      />
      <div v-if="present" class="absolute inset-y-0 right-[3px] flex items-center">
        <Button type="button" variant="ghost" size="icon-sm" :disabled="disabled || loading" :aria-label="t(shown ? 'profileEditor.hide' : 'profileEditor.show')" :data-testid="`${testId}-show`" @click="toggle">
          <EyeOff v-if="shown" /><Eye v-else />
        </Button>
        <Button type="button" variant="ghost" size="icon-sm" :disabled="disabled" :aria-label="t('settings.secret.clear')" :data-testid="`${testId}-clear`" @click="edit('')">
          <X />
        </Button>
      </div>
    </div>
  </div>
</template>
