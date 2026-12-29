<script setup lang="ts">
import { computed, defineAsyncComponent } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import AddSubscriptionDialog from '@/components/main/AddSubscriptionDialog.vue'
import AdminDialog from '@/components/main/AdminDialog.vue'
import KnownSubscriptionDialog from '@/components/main/KnownSubscriptionDialog.vue'
import LinkAgainDialog from '@/components/main/LinkAgainDialog.vue'
import LinkPresetDialog from '@/components/main/LinkPresetDialog.vue'
import ModesDialog from '@/components/main/ModesDialog.vue'
import ProxyDialog from '@/components/main/ProxyDialog.vue'
import ConnectionDialogs from '@/components/shell/ConnectionDialogs.vue'
import LogsDialog from '@/components/shell/LogsDialog.vue'
import ModeDialog from '@/components/shell/ModeDialog.vue'
import RestartDialog from '@/components/shell/RestartDialog.vue'
import UpdateDialog from '@/components/shell/UpdateDialog.vue'
import TitleBar from '@/components/shell/TitleBar.vue'
import { Button, Dialog, TooltipHost } from '@/components/ui'
import { useAppLifecycle } from '@/composables/useAppLifecycle'
import { useAttempt } from '@/composables/useAttempt'
import { useRestartNeeded } from '@/composables/useRestartNeeded'
import { useUiMode } from '@/composables/useUiMode'
import { useUpdates } from '@/composables/useUpdates'
import { ConnectionIdle } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

const BootView = defineAsyncComponent(() => import('@/views/BootView.vue'))
const ReleaseNotesDialog = defineAsyncComponent(() => import('@/components/shell/ReleaseNotesDialog.vue'))
const core = useCoreStore()
const ui = useUiStore()
const restart = useRestartNeeded()
const killSwitchBlocking = computed(() => core.protectionActive && core.connection.state === ConnectionIdle)
const route = useRoute()
const router = useRouter()
const attempt = useAttempt()
const { t } = useI18n()
const { conflict } = useAppLifecycle()

const withMenu = computed(() => !core.profileBlocked && ['/main', '/settings', '/preset', '/adv'].some((prefix) => route.path.startsWith(prefix)))
const showKillSwitch = computed(() => {
  if (!core.ready || !withMenu.value) return false
  if (core.helperBlocking || killSwitchBlocking.value) return true
  const standby = core.connection.state === ConnectionIdle && !core.pendingProtection && !core.killSwitch.error
  return core.info?.nativeGuard && (standby || core.protectionActive)
})
const uiMode = useUiMode()

// The menu's check: on the help page, where its result shows.
const updates = useUpdates()
async function checkUpdates(): Promise<void> {
  const current = core.requestGuard()
  await router.push('/settings/help')
  if (current()) await attempt(() => updates.check())
}

async function addSubscription(): Promise<void> {
  if (!route.path.startsWith('/main')) await router.push('/main')
  ui.addSubscription = true
}
</script>

<template>
  <div class="flex h-full flex-col">
    <TitleBar
      :menu="withMenu"
      :can-update="updates.available"
      :elevated="core.status.elevated"
      :kill-switch="showKillSwitch ? core.settings?.killSwitch : undefined"
      :kill-switch-helper="core.helperBlocking"
      :kill-switch-blocking="killSwitchBlocking"
      :kill-switch-full="core.killSwitch.full"
      :kill-switch-compatible="core.killSwitch.compatible"
      :restart-needed="!core.profileBlocked && restart.needed"
      :mode="uiMode.mode.value"
      @mode-chip="ui.modeDialog = true"
      @switch-mode="(next) => attempt(() => uiMode.switchTo(next))"
      @restart="restart.dialogOpen = true"
      @kill-switch="router.push('/settings/conn')"
      @add-subscription="addSubscription"
      @logs="ui.logs = true"
      @proxy="ui.proxy = true"
      @check-updates="checkUpdates"
    />
    <div v-if="core.profileBlocked" class="flex min-h-0 flex-1">
      <BootView />
    </div>
    <template v-else>
      <div
        v-if="core.pendingProtection && (!core.connection.login || core.connection.login.opened)"
        role="status"
        class="bg-s2 px-4 py-2 text-center text-sm text-warn"
        :data-testid="core.pendingProtection === 'system' ? 'system-unconfirmed' : 'guard-activating'"
      >
        <template v-if="core.pendingProtection === 'system'">{{ t('modes.systemUnconfirmed') }}</template>
        <template v-else-if="core.connection.login?.beforeBlock">{{ t('browserLogin.beforeBlock') }}</template>
        <template v-else>{{ t('helper.pfActivating') }}</template>
      </div>
      <div class="flex min-h-0 flex-1">
        <RouterView />
      </div>
      <ModesDialog />
      <AdminDialog />
      <LogsDialog v-model:open="ui.logs" />
      <ProxyDialog v-model:open="ui.proxy" />
      <AddSubscriptionDialog v-model:open="ui.addSubscription" />
      <KnownSubscriptionDialog />
      <LinkAgainDialog />
      <LinkPresetDialog />
      <RestartDialog />
      <ModeDialog />
      <UpdateDialog />
      <ConnectionDialogs />
      <Dialog v-if="conflict" :open="true" :title="t('dataConflict.title')" @update:open="conflict = null">
        <div class="grid gap-2 text-t2">
          <p>{{ t('dataConflict.current') }}</p>
          <code class="select-text break-all text-t1">{{ conflict.current }}</code>
          <p>{{ t('dataConflict.previous') }}</p>
          <code class="select-text break-all text-t1">{{ conflict.previous }}</code>
        </div>
        <template #footer>
          <Button variant="primary" @click="conflict = null">{{ t('common.close') }}</Button>
        </template>
      </Dialog>
      <ReleaseNotesDialog v-if="updates.notesOpen" v-model:open="updates.notesOpen" />
      <TooltipHost />
    </template>
  </div>
</template>
