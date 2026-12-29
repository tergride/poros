<script setup lang="ts">
import { onMounted, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Input } from '@/components/ui'

const props = defineProps<{ unlock?: boolean; busy: boolean; initialFocus?: boolean }>()
const password = defineModel<string>('password', { required: true })
const repeat = defineModel<string>('repeat', { required: true })
const fields = useTemplateRef<HTMLDivElement>('fields')
const { t } = useI18n()

function focusPassword(): void {
  fields.value?.querySelector('input')?.focus()
}

onMounted(() => {
  if (props.initialFocus) focusPassword()
})
watch(() => props.busy, (busy) => {
  if (!busy) focusPassword()
}, { flush: 'post' })
</script>

<template>
  <div ref="fields" class="grid w-full gap-3 text-left">
    <label class="grid gap-1">
      <span class="text-[12.5px] text-t2">{{ unlock ? t('profile.password') : t('profile.newPassword') }}</span>
      <Input v-model="password" type="password" :disabled="busy" :autocomplete="unlock ? 'off' : 'new-password'" data-testid="profile-password" />
    </label>
    <label v-if="!unlock" class="grid gap-1">
      <span class="text-[12.5px] text-t2">{{ t('settings.backup.repeat') }}</span>
      <Input v-model="repeat" type="password" :disabled="busy" autocomplete="new-password" data-testid="profile-repeat" />
    </label>
    <p v-if="!unlock && repeat && password !== repeat" class="text-xs text-warn" role="alert">{{ t('settings.backup.mismatch') }}</p>
  </div>
</template>
