<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import { Segmented } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { connectionMode, connectionModes } from '@/lib/connectionMode'
import { useCoreStore } from '@/stores/core'

const core = useCoreStore()
const connect = useConnect()
const attempt = useAttempt()
const { t } = useI18n()
const options = computed(() => [
  { value: 'proxy', label: t('modes.short') },
  { value: 'system', label: 'System', disabled: !core.info?.systemProxySupported },
  { value: 'tun', label: 'TUN', disabled: !core.info?.tunSupported },
])

function choose(value: string) {
  const mode = connectionModes.find((item) => item === value)
  if (mode) void attempt(() => connect.setMode(mode))
}
</script>

<template>
  <Segmented
    :model-value="core.settings ? connectionMode(core.settings) : 'proxy'"
    :options="options"
    :aria-label="t('modes.title')"
    :disabled="!core.ready || connect.restartBusy"
    @update:model-value="choose"
  />
</template>
