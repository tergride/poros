<script setup lang="ts">
import { useI18n } from 'vue-i18n'

import { Input } from '@/components/ui'

defineProps<{ unlock?: boolean; busy: boolean }>()
const password = defineModel<string>('password', { required: true })
const repeat = defineModel<string>('repeat', { required: true })
const { t } = useI18n()
</script>

<template>
  <div class="grid w-full gap-3 text-left">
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
