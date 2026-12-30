<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { KillSwitchOff, MethodAppAcknowledgeKillSwitch } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

const core = useCoreStore()
const connect = useConnect()
const { t } = useI18n()
const attempt = useAttempt()
const answering = ref(false)
const acknowledging = ref(false)

const tunConfirmation = computed(() => {
  const info = core.info
  if (info?.windowsTunCore) {
    if (info.networkHelper === 'repair') return 'helper.repairTun'
    if (info.networkHelper === 'outdated') return 'helper.updateTun'
  }
  if (info?.helperGuard || info?.windowsTunCore) return 'helper.installTun'
  return info?.networkHelper === 'ready' ? 'helper.allow' : 'helper.installAndAllow'
})

async function acknowledgeKillSwitch() {
  if (acknowledging.value || !core.info?.killSwitchMigrated) return
  const generation = core.generation
  const info = core.info
  acknowledging.value = true
  try {
    await attempt(async () => {
      await core.core().call(MethodAppAcknowledgeKillSwitch)
      if (core.generation === generation && core.info === info) info.killSwitchMigrated = false
    })
  } finally {
    acknowledging.value = false
  }
}

async function browserLogin(allow: boolean) {
  const login = core.connection.login
  if (!login || login.opened || answering.value) return
  answering.value = true
  try {
    await attempt(() => core.core().browserLogin(login.id, allow))
  } finally {
    answering.value = false
  }
}
</script>

<template>
  <Dialog
    v-if="core.loaded && core.info?.killSwitchMigrated"
    :open="true"
    :title="t('killSwitch.migratedTitle')"
    @update:open="acknowledgeKillSwitch"
  >
    <p class="text-t2" data-testid="kill-switch-migration">{{ t('killSwitch.migratedText') }}</p>
    <template #footer>
      <Button variant="primary" data-testid="kill-switch-ack" :disabled="acknowledging" @click="acknowledgeKillSwitch">
        {{ t('killSwitch.acknowledge') }}
      </Button>
    </template>
  </Dialog>
  <Dialog
    v-if="core.connection.login && !core.connection.login.opened"
    :key="core.connection.login.id"
    :open="true"
    :title="t('browserLogin.title')"
    @update:open="browserLogin(false)"
  >
    <div class="grid gap-2 text-t2">
      <p>{{ t('browserLogin.gateway') }}</p>
      <code dir="ltr" class="select-text break-all text-t1">{{ core.connection.login.gateway }}</code>
      <p>{{ t('browserLogin.hint') }}</p>
      <p v-if="core.connection.login.beforeBlock" class="text-warn" data-testid="browser-login-warning">{{ t('browserLogin.beforeBlock') }}</p>
      <p v-else-if="core.pendingProtection === 'system'" class="text-warn" data-testid="system-unconfirmed">{{ t('modes.systemUnconfirmed') }}</p>
    </div>
    <template #footer>
      <Button variant="ghost" class="sp" :disabled="answering" @click="browserLogin(false)">{{ t('common.cancel') }}</Button>
      <Button variant="primary" data-testid="browser-login-allow" :disabled="answering" @click="browserLogin(true)">
        {{ t('browserLogin.allow') }}
      </Button>
    </template>
  </Dialog>
  <Dialog v-if="connect.pendingTun" :open="true" :title="t(core.info?.windowsTunCore ? 'helper.windowsTitle' : 'helper.title')" @update:open="connect.pendingTun = null">
    <p v-if="connect.tunIssue" class="text-warn" data-testid="helper-issue">{{ t(connect.tunIssue) }}</p>
    <p v-else-if="core.info?.networkHelper !== 'ready'" class="mb-2.5 text-t2">
      {{ t(core.info?.networkHelper === 'repair' ? 'helper.repair' : connect.helperInstallHint) }}
    </p>
    <p v-if="!connect.tunIssue && core.info?.windowsTunCore" class="text-t2">
      {{ t(!core.info.helperGuard ? 'helper.noGuard' : core.settings?.killSwitch === KillSwitchOff ? 'helper.windowsGuardOff' : 'helper.windowsGuardNote') }}
    </p>
    <p v-else-if="!connect.tunIssue" class="text-warn">{{ t(core.info?.pfReset === 'required' ? 'helper.pfPending' : core.info?.helperGuard ? 'helper.guardNote' : 'helper.warning') }}</p>
    <template #footer>
      <Button variant="ghost" class="sp" @click="connect.pendingTun = null">{{ t(connect.tunIssue ? 'common.close' : 'common.cancel') }}</Button>
      <Button v-if="!connect.tunIssue" variant="primary" data-testid="confirm-network-helper" @click="attempt(() => connect.confirmTun())">
        {{ t(tunConfirmation) }}
      </Button>
    </template>
  </Dialog>
</template>
