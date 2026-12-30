<script setup lang="ts">
import { Download, KeyRound, RefreshCw, ScrollText, SquarePen, X } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'

import CoreBanner from '@/components/main/CoreBanner.vue'
import { Banner, Button } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { useProfileActions } from '@/composables/useProfileActions'
import { sentence, useFailure, useReason } from '@/composables/useReason'
import { useUpdates } from '@/composables/useUpdates'
import {
  ConnectionIdle,
  ConnectionStarting,
  GroupManual,
  ReasonKillSwitchFailed,
  ReasonKillSwitchNeedsElevation,
  ReasonKillSwitchReleaseFailed,
  ReasonKillSwitchTaken,
  ReasonSecretsLost,
  ReasonSystemProxyReleaseFailed,
  ReasonTunUnavailable,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

// The lines over the servers of the simple mode and under the connection bar of the advanced one: the core, a failed
// TUN, TLS spoofing or kill switch, the connection's failure, an update, and what the last action did.
const core = useCoreStore()
const ui = useUiStore()
const router = useRouter()
const connect = useConnect()
const profiles = useProfileActions()
const updates = useUpdates()
const reason = useReason()
const failure = useFailure()
const attempt = useAttempt()
const { t } = useI18n()

// The connection's failure stays until the next start, or until the user closes it.
const errorClosed = ref('')
watch(
  () => core.connection.state,
  (state) => {
    if (state === ConnectionStarting) errorClosed.value = ''
  },
  { flush: 'sync' },
)

const updateText = computed(() => {
  const ready = t('updates.ready', { version: core.updates.version })
  return updates.mustDisconnect ? `${ready} ${t('updates.disconnectHint')}` : ready
})

async function installUpdate(): Promise<void> {
  try {
    await updates.install()
  } catch (error) {
    ui.notice = { tone: 'warn', text: t('updates.installFailed', { reason: reason(error) }) }
  }
}

// A failed start can release its guard before the connection error arrives.
const guardBanner = computed(() => core.connection.error === ReasonKillSwitchNeedsElevation
  ? connect.killSwitchFailed
  : core.connection.error === core.killSwitch.error &&
    [ReasonKillSwitchFailed, ReasonKillSwitchTaken, ReasonKillSwitchReleaseFailed].includes(core.connection.error))
const killSwitchBroken = computed(() => core.killSwitch.error === ReasonKillSwitchFailed)
const guardDetached = computed(() => core.killSwitch.guardUnknown && !core.protectionActive && core.connection.state === ConnectionIdle)
const windowsTunFailed = computed(() => !!core.info?.windowsTunCore && core.connection.error === ReasonTunUnavailable)
const windowsGuardLost = computed(() => windowsTunFailed.value && killSwitchBroken.value && guardDetached.value)
// Another Poros on the computer holds the block of Windows: rights would not help, only its own Stop.
const killSwitchTaken = computed(() => core.killSwitch.error === ReasonKillSwitchTaken)
const connectionError = computed(
  () =>
    !!core.connection.error &&
    core.connection.error !== ReasonSystemProxyReleaseFailed &&
    !connect.tunFailed &&
    !connect.spoofFailed &&
    !guardBanner.value &&
    !windowsGuardLost.value &&
    errorClosed.value !== `${core.connection.error}:${core.connection.since}:${core.connection.errorText}`,
)
const connectionErrorText = computed(() =>
  windowsTunFailed.value
    ? t('helper.windowsTunFailed')
    : failure({ code: 1, message: core.connection.errorText, data: { reason: core.connection.error } }),
)
function closeConnectionError(): void {
  errorClosed.value = `${core.connection.error}:${core.connection.since}:${core.connection.errorText}`
}

// A start refused for secrets saved on another computer leads to where they are typed in again: the link of the
// chosen server's subscription, the editor of the advanced mode, and a backup for the rest.
const advanced = computed(() => core.settings?.uiMode === 'advanced')
const secretsLost = computed(() => core.connection.error === ReasonSecretsLost)
const lostServer = computed(() => {
  const server = core.servers.find((s) => s.id === core.settings?.server)
  return server?.need?.length ? server : null
})
const lostGroup = computed(() => {
  const group = core.groups.find((g) => g.id === lostServer.value?.groupId)
  return group && group.kind !== GroupManual && group.need?.length ? group : null
})
</script>

<template>
  <CoreBanner />
  <Banner v-if="ui.subscriptionBatch" tone="info" data-testid="subscription-progress">
    <template #icon><RefreshCw class="size-4 animate-spin" /></template>
    {{ t('list.updating', ui.subscriptionBatch) }}
  </Banner>
  <Banner v-if="connect.tunFailed" data-testid="tun-failed">
    {{ t('admin.failed') }}
    <template #actions>
      <Button size="sm" :disabled="connect.restartBusy" @click="attempt(() => connect.elevateAndConnect())">{{ t('admin.restart') }}</Button>
      <Button size="sm" @click="attempt(() => connect.useSystemInstead())">{{ t('admin.useSystemShort') }}</Button>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="connect.tunFailed = false"><X /></Button>
    </template>
  </Banner>
  <Banner v-if="connect.spoofFailed && !connect.tunFailed" data-testid="spoof-failed">
    {{ t('admin.spoofFailed') }}
    <template #actions>
      <Button size="sm" :disabled="connect.restartBusy" @click="attempt(() => connect.elevateForSpoof())">{{ t('admin.restart') }}</Button>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="connect.spoofFailed = false"><X /></Button>
    </template>
  </Banner>
  <Banner v-if="connect.killSwitchFailed && !connect.tunFailed" data-testid="kill-switch-failed">
    {{ t('admin.killSwitchFailed') }}
    <template #actions>
      <Button size="sm" :disabled="connect.restartBusy" @click="attempt(() => connect.elevateForKillSwitch())">{{ t('admin.restart') }}</Button>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="connect.killSwitchFailed = false"><X /></Button>
    </template>
  </Banner>
  <Banner v-if="core.proxyRecoveryPending || core.killSwitch.error === ReasonKillSwitchReleaseFailed"
    :data-testid="core.proxyRecoveryPending ? 'proxy-release-failed' : 'kill-switch-release-failed'">
    <p v-if="core.proxyRecoveryPending">{{ sentence(t('reason.system_proxy_release_failed')) }}</p>
    <p v-if="core.killSwitch.error === ReasonKillSwitchReleaseFailed">{{ sentence(t('reason.kill_switch_release_failed')) }}</p>
    <template #actions>
      <Button v-if="core.connection.state === ConnectionIdle" size="sm" :disabled="!core.ready" @click="attempt(() => connect.stop())">
        {{ t('portal.stop') }}
      </Button>
    </template>
  </Banner>
  <Banner v-if="killSwitchBroken" :data-testid="core.protectionActive ? 'kill-switch-degraded' : 'kill-switch-broken'">
    <template v-if="guardDetached">{{ t(windowsGuardLost ? 'helper.windowsGuardLost' : 'killSwitch.disconnected') }}</template>
    <template v-else>{{ t(core.protectionActive ? 'killSwitch.degraded' : core.info?.helperGuard ? 'helper.guardFailed' : 'killSwitch.broken') }}</template>
    <template #actions>
      <Button v-if="guardDetached && !core.proxyRecoveryPending" size="sm" :disabled="!core.ready" @click="attempt(() => connect.stop())">
        {{ t('portal.stop') }}
      </Button>
      <Button size="sm" @click="ui.logs = true">{{ t('menu.logs') }}</Button>
    </template>
  </Banner>
  <Banner v-if="killSwitchTaken" data-testid="kill-switch-taken">
    {{ sentence(t('reason.kill_switch_taken')) }}
  </Banner>
  <Banner v-if="connectionError" data-testid="connection-error">
    {{ connectionErrorText }}
    <template #actions>
      <template v-if="secretsLost">
        <Button v-if="lostGroup" size="sm" data-testid="lost-link-again" @click="ui.linkAgain = lostGroup.id"><KeyRound />{{ t('list.linkAgain') }}</Button>
        <Button v-else-if="lostServer && advanced" size="sm" data-testid="lost-edit" @click="profiles.edit(lostServer.id)">
          <SquarePen />{{ t('profiles.editLost') }}
        </Button>
        <Button size="sm" data-testid="lost-backup" @click="router.push(advanced ? '/adv/settings/backup' : '/settings/backup')">
          <Download />{{ t('settings.backup.restore') }}
        </Button>
      </template>
      <Button v-else size="sm" @click="ui.logs = true"><ScrollText />{{ t('menu.logs') }}</Button>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="closeConnectionError()"><X /></Button>
    </template>
  </Banner>
  <Banner v-if="updates.offer" tone="info" data-testid="update-ready">
    <template #icon><Download class="size-4 flex-none text-blue" /></template>
    {{ updateText }}
    <button v-if="core.updates.notes" type="button" class="ml-1 cursor-pointer whitespace-nowrap text-blue hover:underline" @click="updates.notesOpen = true">
      {{ t('updates.whatsNew') }}
    </button>
    <template #actions>
      <Button size="sm" :disabled="updates.installing" variant="primary" @click="installUpdate()"><RefreshCw />{{ t('updates.install') }}</Button>
      <Button size="sm" :disabled="updates.installing" variant="ghost" @click="updates.putOff()">{{ t('common.later') }}</Button>
    </template>
  </Banner>
  <Banner v-if="updates.failure" data-testid="update-failed">
    {{ t(`updates.failed.${core.updates.installError}`, { version: core.updates.installVersion || '?' }) }}
    <template #actions>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="updates.failureClosed = true"><X /></Button>
    </template>
  </Banner>
  <Banner v-if="ui.notice" :tone="ui.notice.tone" data-testid="notice">
    {{ ui.notice.text }}
    <template #actions>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="ui.notice = null"><X /></Button>
    </template>
  </Banner>
</template>
