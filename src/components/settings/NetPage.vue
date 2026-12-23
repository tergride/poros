<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import NoteText from '@/components/settings/NoteText.vue'
import SettingsCard from '@/components/settings/SettingsCard.vue'
import { Input, Select, Switch } from '@/components/ui'
import { useSetting } from '@/composables/useSetting'
import { useSettingsBlock } from '@/composables/useSettingsBlock'

// «Network» of the advanced mode: the certificate check of Poros's own requests, applied at once, and a clock of the
// core's own from an NTP server for when the system's is wrong, applied with its server on «Apply».
const { t } = useI18n()
const unixDesktop = Boolean(import.meta.env.VITE_POROS_UNIX_VERSION)
const ignoreTls = useSetting('ignoreTlsErrors')
const clock = useSettingsBlock()
const ntp = clock.setting('ntp')
const server = clock.setting('ntpServer')
const port = clock.setting('ntpPort')
const interval = clock.setting('ntpInterval')
const outbound = clock.setting('ntpOutbound')

// A number as typed; the core refuses what is out of range at «Apply».
function whole(model: { value: number }) {
  return computed({
    get: () => (model.value ? String(model.value) : ''),
    set: (text: string) => {
      const value = Number(text.trim())
      if (Number.isInteger(value)) model.value = value
    },
  })
}
const portText = whole(port)
const intervalText = whole(interval)

const outbounds = computed(() => [
  { value: 'direct', label: t('settings.net.direct') },
  { value: 'proxy', label: t('settings.net.proxy') },
])
</script>

<template>
  <h2 class="mb-4 font-disp text-[19px] font-normal">{{ t('settings.nav.net') }}</h2>
  <SettingsCard :title="t('settings.net.general')">
    <label class="flex items-start gap-3 pt-2.5 pb-1">
      <Switch v-model="ignoreTls" :aria-label="t('settings.net.ignoreTls')" data-testid="ignore-tls" />
      <span>{{ t('settings.net.ignoreTls') }}<br /><span class="text-xs text-t3">{{ t('settings.net.ignoreTlsHint') }}</span></span>
    </label>
  </SettingsCard>
  <SettingsCard title="NTP" :block="clock">
    <label class="flex items-start gap-3 pt-2.5">
      <Switch v-model="ntp" :aria-label="t('settings.net.ntpOn')" data-testid="ntp" />
      <NoteText :title="t('settings.net.ntpOn')" :hint="t(unixDesktop ? 'settings.net.desktopNtpHint' : 'settings.net.ntpHint')" :note="t(unixDesktop ? 'settings.net.desktopNtpNote' : 'settings.net.ntpNote')" />
    </label>
    <div class="grid grid-cols-2 gap-x-4 gap-y-3 pt-3 pb-1">
      <label class="grid gap-[5px]">
        <span class="text-[12.5px] text-t2">{{ t('settings.net.server') }}</span>
        <Input v-model="server" mono :disabled="!ntp" spellcheck="false" data-testid="ntp-server" />
      </label>
      <label class="grid gap-[5px]">
        <span class="text-[12.5px] text-t2">{{ t('settings.net.port') }}</span>
        <Input v-model="portText" mono inputmode="numeric" :disabled="!ntp" data-testid="ntp-port" />
      </label>
      <label class="grid gap-[5px]">
        <span class="text-[12.5px] text-t2">{{ t('settings.net.interval') }}</span>
        <Input v-model="intervalText" mono inputmode="numeric" :disabled="!ntp" data-testid="ntp-interval" />
      </label>
      <div class="grid gap-[5px]">
        <span class="text-[12.5px] text-t2">{{ t('settings.net.outbound') }}</span>
        <Select v-model="outbound" :options="outbounds" class="w-full" :disabled="!ntp" :aria-label="t('settings.net.outbound')" />
      </div>
    </div>
  </SettingsCard>
</template>
