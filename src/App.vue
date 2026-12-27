<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import AddSubscriptionDialog from '@/components/main/AddSubscriptionDialog.vue'
import AdminDialog from '@/components/main/AdminDialog.vue'
import KnownSubscriptionDialog from '@/components/main/KnownSubscriptionDialog.vue'
import LinkAgainDialog from '@/components/main/LinkAgainDialog.vue'
import LinkPresetDialog from '@/components/main/LinkPresetDialog.vue'
import ModesDialog from '@/components/main/ModesDialog.vue'
import ProxyDialog from '@/components/main/ProxyDialog.vue'
import LogsDialog from '@/components/shell/LogsDialog.vue'
import ModeDialog from '@/components/shell/ModeDialog.vue'
import RestartDialog from '@/components/shell/RestartDialog.vue'
import UpdateDialog from '@/components/shell/UpdateDialog.vue'
import TitleBar from '@/components/shell/TitleBar.vue'
import { Button, Dialog, TooltipHost } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { useLinks } from '@/composables/useLinks'
import { refuseStrayDrops } from '@/composables/usePresetImport'
import { useRestartNeeded } from '@/composables/useRestartNeeded'
import { useTray } from '@/composables/useTray'
import { useUiMode } from '@/composables/useUiMode'
import { useUpdates } from '@/composables/useUpdates'
import { resolveLocale } from '@/i18n/locale'
import { appControls } from '@/platform'
import { ConnectionIdle, MethodAppAcknowledgeKillSwitch } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

const ReleaseNotesDialog = defineAsyncComponent(() => import('@/components/shell/ReleaseNotesDialog.vue'))
const core = useCoreStore()
const ui = useUiStore()
const restart = useRestartNeeded()
const killSwitchBlocking = computed(() => core.killSwitch.on && core.connection.state === ConnectionIdle)
const route = useRoute()
const router = useRouter()
const attempt = useAttempt()
const { locale, t } = useI18n()
const conflict = ref<Awaited<ReturnType<typeof appControls.dataConflict>>>(null)
const answering = ref(false)
const acknowledging = ref(false)

async function acknowledgeKillSwitch() {
  if (acknowledging.value || !core.info?.killSwitchMigrated) return
  acknowledging.value = true
  try {
    await attempt(async () => {
      await core.core().call(MethodAppAcknowledgeKillSwitch)
      if (core.info) core.info.killSwitchMigrated = false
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

onMounted(() => {
  refuseStrayDrops()
  void core.start().catch(() => undefined)
  void attempt(async () => {
    conflict.value = await appControls.dataConflict()
  })
})
useTray()
useLinks()

// A notice belongs to the screen it came from.
watch(
  () => route.path,
  () => (ui.notice = null),
)

watch(
  () => core.testIssue,
  (issue) => {
    if (issue) ui.notice = { tone: 'warn', text: t(`reason.${issue.reason}`) }
  },
)

// Once per launch: a core restarted later for rights must not connect on its own.
const connect = useConnect()
const stopAutoStart = watch(
  () => core.loaded,
  (loaded) => {
    if (!loaded) return
    stopAutoStart()
    void attempt(() => connect.autoStart())
  },
)

// The language of the settings, or the system's while none is chosen.
watch(
  () => core.settings?.language,
  (language) => {
    locale.value = language || resolveLocale(navigator.languages)
    document.documentElement.lang = locale.value
  },
  { immediate: true },
)

watch(
  () => core.settings?.textSize,
  (size) => document.documentElement.classList.toggle('text-large', size === 'large'),
  { immediate: true },
)

const withMenu = computed(() => ['/main', '/settings', '/preset', '/adv'].some((prefix) => route.path.startsWith(prefix)))
const uiMode = useUiMode()

// The menu's check: on the help page, where its result shows.
const updates = useUpdates()
async function checkUpdates(): Promise<void> {
  await router.push('/settings/help')
  if (core.updates.available) await attempt(() => updates.check())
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
      :can-update="core.updates.available"
      :elevated="core.status.elevated"
      :kill-switch="(withMenu && core.info?.nativeGuard && !core.pendingProtection) || core.helperBlocking || killSwitchBlocking ? core.settings?.killSwitch : undefined"
      :kill-switch-helper="core.helperBlocking"
      :kill-switch-blocking="killSwitchBlocking"
      :kill-switch-full="core.killSwitch.full"
      :kill-switch-compatible="core.killSwitch.compatible"
      :restart-needed="restart.needed"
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
    <Dialog v-if="connect.pendingTun" :open="true" :title="t('helper.title')" @update:open="connect.pendingTun = null">
      <p v-if="core.info?.networkHelper !== 'ready'" class="mb-2.5 text-t2">{{ t(core.info?.helperGuard && !core.info.pfReset ? 'helper.linuxInstall' : 'helper.installHint') }}</p>
      <p class="text-warn">{{ t(core.info?.pfReset === 'required' ? 'helper.pfPending' : core.info?.helperGuard ? 'helper.guardNote' : 'helper.warning') }}</p>
      <template #footer>
        <Button variant="ghost" class="sp" @click="connect.pendingTun = null">{{ t('common.cancel') }}</Button>
        <Button variant="primary" data-testid="confirm-network-helper" @click="attempt(() => connect.confirmTun())">
          {{ t(core.info?.helperGuard ? 'helper.installTun' : core.info?.networkHelper === 'ready' ? 'helper.allow' : 'helper.installAndAllow') }}
        </Button>
      </template>
    </Dialog>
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
  </div>
</template>
