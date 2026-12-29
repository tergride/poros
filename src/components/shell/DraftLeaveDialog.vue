<script setup lang="ts">
import { Check } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog } from '@/components/ui'
import type { DraftAnswer } from '@/composables/useDraftLeave'

defineProps<{ open: boolean; apply?: boolean }>()
const emit = defineEmits<{ answer: [choice: DraftAnswer] }>()
const { t } = useI18n()
</script>

<template>
  <Dialog :open="open" :title="t(apply ? 'adv.unapplied.title' : 'adv.unsaved.title')" @update:open="(o) => !o && emit('answer', 'stay')">
    <p class="text-t2">{{ t(apply ? 'adv.unapplied.text' : 'adv.unsaved.text') }}</p>
    <template #footer>
      <Button variant="ghost" class="sp" data-testid="unsaved-leave" @click="emit('answer', 'leave')">{{ t('adv.unsaved.leave') }}</Button>
      <Button variant="primary" :data-testid="apply ? 'unsaved-apply' : 'unsaved-save'" @click="emit('answer', 'save')">
        <Check />{{ t(apply ? 'settings.block.apply' : 'common.save') }}
      </Button>
    </template>
  </Dialog>
</template>
