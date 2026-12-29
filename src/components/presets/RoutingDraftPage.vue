<script setup lang="ts">
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'

import DraftLeaveDialog from '@/components/shell/DraftLeaveDialog.vue'
import { useDraftLeave } from '@/composables/useDraftLeave'
import { provideSettingsPage } from '@/composables/useSettingsBlock'

// A tab of the routing made of settings, «General» and WARP: as on the settings pages, a switch or a list applies at
// once, a card of typed values on its «Apply», and leaving with one not applied asks first.
const settingsPage = provideSettingsPage()

const { ask, asking, answer } = useDraftLeave({
  dirty: () => settingsPage.dirty,
  save: settingsPage.apply,
  discard: settingsPage.discard,
})
onBeforeRouteLeave(ask)
onBeforeRouteUpdate(ask)
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div class="min-h-0 flex-1 overflow-auto px-7 pt-4 pb-7"><slot /></div>
    <DraftLeaveDialog :open="asking" apply @answer="answer" />
  </div>
</template>
