<script setup lang="ts">
import { ref, watch } from 'vue'

import AdminDialog from '@/components/main/AdminDialog.vue'
import IpDialog from '@/components/main/IpDialog.vue'
import ModesDialog from '@/components/main/ModesDialog.vue'
import Portal from '@/components/main/Portal.vue'
import ServerList from '@/components/main/ServerList.vue'
import { MethodNetworkCheck } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

const core = useCoreStore()
const ui = useUiStore()
const ipOpen = ref(false)

// The core checks after connecting and disconnecting; the first look at the address is the window's to ask for.
// Behind the kill switch's block the services are out of reach, and without a core there is no one to ask.
watch(() => core.loaded, (loaded) => {
  if (loaded && core.settings?.checkIp && core.network.checkedAt === 0 && !core.network.checking && !core.killSwitch.on && core.ready) {
    void core.core().call(MethodNetworkCheck).catch(() => undefined)
  }
}, { immediate: true })
</script>

<template>
  <!-- min-w-0: the truncated names inside would otherwise widen the view past a narrow window. -->
  <div class="flex min-h-0 min-w-0 flex-1">
    <Portal @ip="ipOpen = true" @proxy="ui.proxy = true" />
    <ServerList />
    <ModesDialog />
    <AdminDialog />
    <IpDialog v-model:open="ipOpen" />
  </div>
</template>
