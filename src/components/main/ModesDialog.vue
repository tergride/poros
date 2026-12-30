<script setup lang="ts">
import { Play, ShieldAlert } from '@lucide/vue'
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog, RadioGroup, RadioItem } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import type { ConnectionMode } from '@/lib/connectionMode'
import { useCoreStore } from '@/stores/core'

const core = useCoreStore()
const connect = useConnect()
const attempt = useAttempt()
const { t } = useI18n()
const mode = ref<ConnectionMode>('proxy')

watch(
  () => connect.modesOpen,
  (shown) => {
    if (shown) {
      const info = core.info
      const tunReady = info?.tunSupported && (!info.networkHelper || info.networkHelper === 'ready')
      mode.value = tunReady ? 'tun' : info?.systemProxySupported ? 'system' : 'proxy'
    }
  },
)
</script>

<template>
  <Dialog v-model:open="connect.modesOpen" :title="t('modes.title')">
    <RadioGroup v-model="mode" class="grid gap-2.5" :aria-label="t('modes.title')">
      <label class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2">
        <RadioItem value="proxy" data-testid="modes-proxy" />
        <span>
          <strong class="mb-0.5 block font-medium">{{ t('modes.proxy') }}</strong>
          <span class="text-xs text-t3">{{ t('modes.localNote') }}</span>
        </span>
      </label>
      <label class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2">
        <RadioItem value="system" data-testid="modes-system" :disabled="!core.info?.systemProxySupported" />
        <span>
          <strong class="mb-0.5 block font-medium">System</strong>
          <span class="text-xs text-t3">{{ t(!core.info?.systemProxySupported ? 'modes.systemUnavailable' : core.info.systemProxyWinInet ? 'modes.system' : 'modes.desktopSystem') }}</span>
        </span>
      </label>
      <label class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2">
        <RadioItem value="tun" data-testid="modes-tun" :disabled="!core.info?.tunSupported" />
        <span>
          <strong class="mb-0.5 flex items-center gap-1.5 font-medium">
            TUN<ShieldAlert v-if="core.info?.tunRequiresElevation && !core.status.elevated" class="size-3.5 text-warn" />
          </strong>
          <span class="text-xs text-t3">{{ t(core.info?.networkHelper ? 'helper.mode' : core.info?.tunSupported ? 'modes.tun' : 'modes.tunUnavailable') }}</span>
        </span>
      </label>
      <p class="text-xs text-t3">{{ t('modes.note') }}</p>
    </RadioGroup>
    <template #footer>
      <Button variant="ghost" class="sp" @click="connect.modesOpen = false">{{ t('common.cancel') }}</Button>
      <Button variant="primary" data-testid="modes-connect" @click="attempt(() => connect.setMode(mode, true))">
        <Play class="size-4 fill-current" />{{ t('modes.connect') }}
      </Button>
    </template>
  </Dialog>
</template>
