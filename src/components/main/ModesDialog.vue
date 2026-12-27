<script setup lang="ts">
import { Play, ShieldAlert } from '@lucide/vue'
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Checkbox, Dialog } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { useCoreStore } from '@/stores/core'

// The first Start with both switches off: what should go through the server.
const core = useCoreStore()
const connect = useConnect()
const attempt = useAttempt()
const { t } = useI18n()
const tun = ref(true)
const system = ref(false)

watch(
  () => connect.modesOpen,
  (shown) => {
    if (shown) {
      tun.value = !!core.info?.tunSupported
      system.value = !tun.value && !!core.info?.systemProxySupported
    }
  },
)
</script>

<template>
  <Dialog v-model:open="connect.modesOpen" :title="t('modes.title')">
    <div class="grid gap-2.5">
      <label class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2">
        <Checkbox v-model="tun" :disabled="!core.info?.tunSupported" />
        <span>
          <strong class="mb-0.5 flex items-center gap-1.5 font-medium">
            TUN<ShieldAlert v-if="core.info?.tunRequiresElevation && !core.status.elevated" class="size-3.5 text-warn" />
          </strong>
          <span class="text-xs text-t3">{{ t(core.info?.networkHelper ? 'helper.mode' : core.info?.tunSupported ? 'modes.tun' : 'modes.tunUnavailable') }}</span>
        </span>
      </label>
      <label class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2">
        <Checkbox v-model="system" :disabled="!core.info?.systemProxySupported" />
        <span>
          <strong class="mb-0.5 block font-medium">System</strong>
          <span class="text-xs text-t3">{{ t(!core.info?.systemProxySupported ? 'modes.systemUnavailable' : core.info.systemProxyWinInet ? 'modes.system' : 'modes.desktopSystem') }}</span>
        </span>
      </label>
      <p class="text-xs text-t3">{{ t(core.info?.tunSupported ? 'modes.note' : 'modes.localNote') }}</p>
    </div>
    <template #footer>
      <Button variant="ghost" class="sp" @click="connect.modesOpen = false">{{ t('common.cancel') }}</Button>
      <Button variant="ghost" data-testid="modes-none" @click="attempt(() => connect.chooseModes(false, false))">{{ t('modes.none') }}</Button>
      <Button v-if="core.info?.tunSupported || core.info?.systemProxySupported" variant="primary" data-testid="modes-connect" @click="attempt(() => connect.chooseModes(tun, system))">
        <Play class="size-4 fill-current" />{{ t('modes.connect') }}
      </Button>
    </template>
  </Dialog>
</template>
