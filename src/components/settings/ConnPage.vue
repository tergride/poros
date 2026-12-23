<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import AdminDialog from '@/components/main/AdminDialog.vue'
import OptionRow from '@/components/settings/OptionRow.vue'
import SettingsCard from '@/components/settings/SettingsCard.vue'
import { Button, Dialog, Segmented, Switch } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { useSetting, useSettingAction } from '@/composables/useSetting'
import { useSettingsPage } from '@/composables/useSettingsBlock'
import { localProxyHost } from '@/platform/core'
import { KillSwitchAlways, KillSwitchConnected, KillSwitchOff } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

const core = useCoreStore()
const ui = useUiStore()
const connect = useConnect()
const attempt = useAttempt()
const { t } = useI18n()
const allowLan = useSetting('allowLan')
const checkIp = useSetting('checkIp')
const ipv6 = useSetting('ipv6')
// The advanced mode keeps the dialog of rights in its shell, for every section.
const inShell = useSettingsPage() !== null
const reality = useSetting('realityOnXray')

const confirmReset = ref(false)

function changeReset(enabled: boolean): void {
  if (enabled) confirmReset.value = true
  else void attempt(() => connect.manageHelper('denyPFReset'))
}

function allowReset(): void {
  confirmReset.value = false
  void attempt(() => connect.manageHelper('allowPFReset'))
}

const modes = computed(() => [
  { value: KillSwitchOff, label: t('settings.conn.killSwitchOff') },
  { value: KillSwitchConnected, label: t('settings.conn.killSwitchConnected') },
  { value: KillSwitchAlways, label: t('settings.conn.killSwitchAlways') },
])
// Turning it on may ask for rights.
const killSwitch = useSettingAction('killSwitch', (mode) => connect.setKillSwitch(mode))
const protectionHint = computed(() => {
  if (core.killSwitch.activating) return t('helper.pfActivating')
  if (core.info?.canElevate) return t(`settings.conn.killSwitchHint.${killSwitch.value}`)
  if (!core.info?.networkHelper || !core.settings?.tun) return t('modes.proxyOnly')
  if (core.info.pfReset === 'required') return t('helper.pfRequired')
  if (!core.info.helperGuard) return t('helper.noGuard')
  return t(core.connection.tun ? 'helper.stopFirst' : 'helper.guardHint')
})
</script>

<template>
  <h2 class="mb-1 font-disp text-[19px] font-normal">{{ t('settings.nav.conn') }}</h2>
  <p class="mb-4 max-w-[640px] text-t2">{{ t('settings.conn.lead') }}</p>
  <SettingsCard>
    <OptionRow v-if="core.info?.networkHelper" :title="t('helper.title')" :hint="t(`helper.${core.info.networkHelper}`)" :note="t(core.info.helperGuard && !core.info.pfReset ? 'helper.linuxInstall' : 'helper.installHint')">
      <Button v-if="core.info.networkHelper !== 'ready'" size="sm" :disabled="connect.helperBusy || core.killSwitch.activating" data-testid="helper-install" @click="attempt(() => connect.manageHelper('install'))">
        {{ t(core.info.networkHelper === 'missing' ? 'helper.install' : 'helper.update') }}
      </Button>
      <Button v-if="core.info.networkHelper !== 'missing'" size="sm" :disabled="connect.helperBusy || core.connection.tun || core.killSwitch.full || core.killSwitch.activating" data-testid="helper-remove" @click="attempt(() => connect.manageHelper('remove'))">
        {{ t('helper.remove') }}
      </Button>
    </OptionRow>
    <OptionRow v-if="core.info?.pfReset" :title="t('helper.pfTitle')" :hint="t('helper.pfHint')" :note="t('helper.pfExceptions')">
      <Switch
        :model-value="core.info.pfReset === 'allowed'"
        :disabled="connect.helperBusy || core.connection.tun || core.killSwitch.full || core.killSwitch.activating"
        data-testid="pf-reset"
        @update:model-value="changeReset"
      />
    </OptionRow>
    <OptionRow
      :title="t('settings.conn.killSwitch')"
      :hint="protectionHint"
      :note="core.info?.canElevate ? t('settings.conn.killSwitchNote') : core.info?.helperGuard && core.settings?.tun ? t('helper.guardNote') : undefined"
      :shield="core.info?.canElevate && !core.status.elevated && !!core.settings?.tun"
      data-testid="kill-switch"
    >
      <Segmented v-if="!core.info?.networkHelper || !core.settings?.tun || core.info.helperGuard" v-model="killSwitch" :disabled="core.killSwitch.activating || (core.info?.helperGuard && core.connection.tun)" :options="modes" :aria-label="t('settings.conn.killSwitch')" />
    </OptionRow>
    <OptionRow :title="t('settings.conn.proxy')" :hint="t('settings.conn.proxyHint', { address: `${localProxyHost}:${core.proxyPort}` })">
      <Button size="sm" data-testid="conn-proxy" @click="ui.proxy = true">{{ t('settings.conn.proxyShow') }}</Button>
    </OptionRow>
    <OptionRow :title="t('settings.conn.allowLan')" :hint="t(core.info?.canElevate ? 'settings.conn.allowLanHint' : 'settings.conn.desktopAllowLanHint')"><Switch v-model="allowLan" data-testid="allow-lan" /></OptionRow>
    <OptionRow :title="t('settings.conn.checkIp')" :hint="t('settings.conn.checkIpHint')"><Switch v-model="checkIp" /></OptionRow>
    <OptionRow :title="t('settings.conn.ipv6')" :hint="t('settings.conn.ipv6Hint')"><Switch v-model="ipv6" /></OptionRow>
    <OptionRow :title="t('settings.conn.reality')" :hint="t('settings.conn.realityHint')"><Switch v-model="reality" /></OptionRow>
  </SettingsCard>
  <Dialog v-if="confirmReset" v-model:open="confirmReset" :title="t('helper.pfTitle')">
    <p class="mb-2.5 text-warn">{{ t('helper.pfWarning') }}</p>
    <p class="text-t2">{{ t('helper.pfExceptions') }}</p>
    <template #footer>
      <Button variant="ghost" class="sp" @click="confirmReset = false">{{ t('common.cancel') }}</Button>
      <Button variant="primary" data-testid="confirm-pf-reset" @click="allowReset">{{ t('helper.pfConfirm') }}</Button>
    </template>
  </Dialog>
  <AdminDialog v-if="!inShell" />
</template>
