<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import AdminDialog from '@/components/main/AdminDialog.vue'
import OptionRow from '@/components/settings/OptionRow.vue'
import SettingsCard from '@/components/settings/SettingsCard.vue'
import { Button, Segmented, Switch } from '@/components/ui'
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
const { t } = useI18n()
const allowLan = useSetting('allowLan')
const checkIp = useSetting('checkIp')
const ipv6 = useSetting('ipv6')
// The advanced mode keeps the dialog of rights in its shell, for every section.
const inShell = useSettingsPage() !== null
const reality = useSetting('realityOnXray')

const modes = computed(() => [
  { value: KillSwitchOff, label: t('settings.conn.killSwitchOff') },
  { value: KillSwitchConnected, label: t('settings.conn.killSwitchConnected') },
  { value: KillSwitchAlways, label: t('settings.conn.killSwitchAlways') },
])
// Turning it on may ask for rights.
const killSwitch = useSettingAction('killSwitch', (mode) => connect.setKillSwitch(mode))
</script>

<template>
  <h2 class="mb-1 font-disp text-[19px] font-normal">{{ t('settings.nav.conn') }}</h2>
  <p class="mb-4 max-w-[640px] text-t2">{{ t('settings.conn.lead') }}</p>
  <SettingsCard>
    <OptionRow
      :title="t('settings.conn.killSwitch')"
      :hint="core.info?.tunSupported ? t(`settings.conn.killSwitchHint.${killSwitch}`) : t('modes.proxyOnly')"
      :note="core.info?.tunSupported ? t('settings.conn.killSwitchNote') : undefined"
      :shield="core.info?.canElevate && !core.status.elevated && !!core.settings?.tun"
      data-testid="kill-switch"
    >
      <Segmented v-model="killSwitch" :options="modes" :aria-label="t('settings.conn.killSwitch')" />
    </OptionRow>
    <OptionRow :title="t('settings.conn.proxy')" :hint="t('settings.conn.proxyHint', { address: `${localProxyHost}:${core.proxyPort}` })">
      <Button size="sm" data-testid="conn-proxy" @click="ui.proxy = true">{{ t('settings.conn.proxyShow') }}</Button>
    </OptionRow>
    <OptionRow :title="t('settings.conn.allowLan')" :hint="t('settings.conn.allowLanHint')"><Switch v-model="allowLan" data-testid="allow-lan" /></OptionRow>
    <OptionRow :title="t('settings.conn.checkIp')" :hint="t('settings.conn.checkIpHint')"><Switch v-model="checkIp" /></OptionRow>
    <OptionRow :title="t('settings.conn.ipv6')" :hint="t('settings.conn.ipv6Hint')"><Switch v-model="ipv6" /></OptionRow>
    <OptionRow :title="t('settings.conn.reality')" :hint="t('settings.conn.realityHint')"><Switch v-model="reality" /></OptionRow>
  </SettingsCard>
  <AdminDialog v-if="!inShell" />
</template>
