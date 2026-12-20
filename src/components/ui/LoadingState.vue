<script setup lang="ts">
import { LoaderCircle } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

defineProps<{ error?: string }>()
const { t } = useI18n()
</script>

<template>
  <p v-if="error" role="alert" class="p-4 text-warn">{{ error }}</p>
  <div v-else role="status" class="loading-state grid gap-2 p-4 text-t3">
    <span class="flex items-center gap-2"><LoaderCircle class="size-4 animate-spin" />{{ t('common.loading') }}</span>
    <div aria-hidden="true" class="grid animate-pulse gap-2">
      <div class="h-6 rounded-md bg-s3" />
      <div class="h-6 w-4/5 rounded-md bg-s3" />
      <div class="h-6 w-3/5 rounded-md bg-s3" />
    </div>
  </div>
</template>

<style scoped>
.loading-state {
  animation: show 0s 160ms backwards;
}
@keyframes show {
  from { opacity: 0; }
}
</style>
