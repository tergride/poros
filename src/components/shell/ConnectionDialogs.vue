<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { KillSwitchOff, MethodAppAcknowledgeConnectionMode, MethodAppAcknowledgeKillSwitch } from '@/platform/core-types'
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

const migration = computed(() => {
  if (!core.loaded) return undefined
  if (core.info?.connectionModeMigrated) {
    return { key: 'mode', messages: 'modes', flag: 'connectionModeMigrated', method: MethodAppAcknowledgeConnectionMode } as const
  }
  if (core.info?.killSwitchMigrated) {
    return { key: 'kill-switch', messages: 'killSwitch', flag: 'killSwitchMigrated', method: MethodAppAcknowledgeKillSwitch } as const
  }
  return undefined
})

async function acknowledgeMigration() {
  const notice = migration.value
  if (acknowledging.value || !notice || !core.info) return
  const generation = core.generation
  const info = core.info
  acknowledging.value = true
  try {
    await attempt(async () => {
      await core.core().call(notice.method)
      if (core.generation === generation && core.info === info) info[notice.flag] = false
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
    v-if="migration"
    :key="migration.key"
    :open="true"
    :title="t(`${migration.messages}.migratedTitle`)"
    @update:open="acknowledgeMigration"
  >
    <p class="text-t2" :data-testid="`${migration.key}-migration`">{{ t(`${migration.messages}.migratedText`) }}</p>
    <template #footer>
      <Button variant="primary" :data-testid="`${migration.key}-ack`" :disabled="acknowledging" @click="acknowledgeMigration">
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
  <Dialog v-if="connect.pendingTLS && !migration" :open="true" :title="t('tlsConsent.title')" @update:open="connect.pendingTLS = null">
    <p class="text-t2" data-testid="tls-confirmation">{{ t('tlsConsent.body') }}</p>
    <p class="mt-2 text-t3">{{ t('tlsConsent.settings') }}</p>
    <template #footer>
      <Button variant="ghost" class="sp" data-testid="tls-cancel" @click="connect.pendingTLS = null">{{ t('common.cancel') }}</Button>
      <Button variant="primary" data-testid="tls-continue" :disabled="connect.restartBusy" @click="attempt(() => connect.confirmTLS())">
        {{ t('tlsConsent.continue') }}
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
