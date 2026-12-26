<script setup lang="ts">
import { RefreshCw } from '@lucide/vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog } from '@/components/ui'
import { useUpdates } from '@/composables/useUpdates'
const updates = useUpdates()
const { t } = useI18n()
</script>

<template>
  <Dialog v-model:open="updates.disconnectOpen" :title="t('updates.disconnectTitle')">
    <template #icon><RefreshCw class="text-blue" /></template>
    <p class="text-t2" data-testid="update-disconnect">{{ t('updates.disconnectText') }}</p>
    <template #footer>
      <Button variant="primary" data-testid="update-dismiss" @click="updates.disconnectOpen = false">
        {{ t('common.close') }}
      </Button>
    </template>
  </Dialog>
</template>
