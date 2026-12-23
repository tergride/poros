<script setup lang="ts">
import { Info } from '@lucide/vue'
import { computed, ref } from 'vue'
import { I18nT, useI18n } from 'vue-i18n'

import DnsChoice from '@/components/presets/DnsChoice.vue'
import DnsCacheDialog from '@/components/settings/DnsCacheDialog.vue'
import DnsObjectDialog from '@/components/settings/DnsObjectDialog.vue'
import OptionRow from '@/components/settings/OptionRow.vue'
import SettingsCard from '@/components/settings/SettingsCard.vue'
import { Button, Segmented, Switch, Textarea } from '@/components/ui'
import { useSetting, useTypedSetting } from '@/composables/useSetting'
import { useSettingsBlock, useSettingsPage } from '@/composables/useSettingsBlock'
import { isCoreError } from '@/platform'
import { DNSRoutingAuto, DNSRoutingDirect, DNSRoutingProxy } from '@/platform/core-types'

// The DNS of every preset with «By default», and which way names go: as their traffic, all through the server or all
// past it. The advanced mode adds the hosts file, ready answers, the cache and an own dns object of sing-box, which
// replaces the rest of the page and the DNS of presets. Long explanations show on hover. An own server is taken on
// Enter, and a refused address stays in its field.
const { t } = useI18n()
const unixDesktop = Boolean(import.meta.env.VITE_POROS_UNIX_VERSION)
const advanced = useSettingsPage() !== null
const remote = useTypedSetting('dnsRemote')
const direct = useTypedSetting('dnsDirect')
const routing = useSetting('dnsRouting')
const fakeIp = useSetting('fakeIp')
const tun = useSetting('tun')
const exceptionFields = ref<HTMLFieldSetElement>()
const invalidField = ref('')
const exceptionsBlock = useSettingsBlock((error) => {
  invalidField.value = ''
  if (!isCoreError(error) || !error.data) return
  const { field, line, duplicate } = error.data
  if (field !== 'fakeIpExceptions' && field !== 'fakeIpDnsServers') return
  invalidField.value = field
  exceptionFields.value?.querySelector<HTMLTextAreaElement>(`[name="${field}"]`)?.focus({ preventScroll: true })
  if (field === 'fakeIpExceptions') return t(duplicate ? 'settings.dns.repeatedName' : 'settings.dns.invalidName', { line })
  if (!line) return t('settings.dns.serversRequiredError')
  return t(duplicate ? 'settings.dns.repeatedServer' : 'settings.dns.invalidServer', { line })
})
const exceptions = exceptionsBlock.setting('fakeIpExceptions')
const customDns = exceptionsBlock.setting('fakeIpCustomDns')
const servers = exceptionsBlock.setting('fakeIpDnsServers')
const hosts = useSetting('dnsHosts')
const answersBlock = useSettingsBlock()
const answers = answersBlock.setting('dnsAnswers')
const object = useSetting('dnsObject')
const cacheOpen = ref(false)
const objectOpen = ref(false)

const exceptionsDisabled = computed(() => !!object.value || !fakeIp.value || !tun.value)
const exceptionsHint = computed(() => {
  if (object.value) return t('settings.dns.exceptionsObjectHint')
  if (!fakeIp.value) return t('settings.dns.exceptionsOffHint')
  if (!tun.value) return t('settings.dns.exceptionsTunHint')
  return t('settings.dns.exceptionsHint')
})
const exceptionMode = computed({
  get: () => (customDns.value ? 'custom' : 'direct'),
  set: (mode: string) => (customDns.value = mode === 'custom'),
})
const exceptionModes = computed(() => [
  { value: 'direct', label: t('settings.dns.exceptionDirect') },
  { value: 'custom', label: t('settings.dns.exceptionCustom') },
])

const remoteChoices = [
  { value: '', label: 'Google' },
  { value: 'https://1.1.1.1/dns-query', label: 'Cloudflare' },
  { value: 'https://9.9.9.9/dns-query', label: 'Quad9' },
]
const directChoices = computed(() => [{ value: '', label: t('presetEdit.dnsSystem') }])
const ways = computed(() => [
  { value: DNSRoutingAuto, label: t('settings.dns.routingAuto') },
  { value: DNSRoutingProxy, label: t('settings.dns.routingProxy') },
  { value: DNSRoutingDirect, label: t('settings.dns.routingDirect') },
])
</script>

<template>
  <h2 class="mb-1 font-disp text-[19px] font-normal">{{ t('settings.nav.dns') }}</h2>
  <p class="mb-4 max-w-[640px] text-t2">{{ t('settings.dns.lead') }}</p>
  <div v-if="object" class="mb-3 flex items-center gap-2.5 rounded-[10px] border border-line bg-s2 px-3.5 py-2.5" role="status" data-testid="dns-object-set">
    <Info class="size-4 flex-none text-warn" />
    <span class="flex-1">{{ t(advanced ? 'settings.dns.objectSet' : 'settings.dns.objectSetSimple') }}</span>
    <Button v-if="advanced" size="sm" @click="objectOpen = true">{{ t('settings.dns.change') }}</Button>
  </div>
  <fieldset :disabled="!!object" :class="['m-0 min-w-0 border-0 p-0', object && 'opacity-55']">
    <SettingsCard :title="t('settings.dns.servers')">
      <p class="mt-1.5 mb-0.5 text-xs text-t3">{{ t('settings.dns.serversHint') }}</p>
      <DnsChoice v-model="remote" lazy :title="t('presetEdit.dnsRemote')" :hint="t('settings.dns.remoteHint')" :choices="remoteChoices" />
      <DnsChoice v-model="direct" lazy :title="t('presetEdit.dnsDirect')" :hint="t('settings.dns.directHint')" :choices="directChoices" />
    </SettingsCard>
    <SettingsCard :title="t('settings.dns.how')">
      <OptionRow :title="t('settings.dns.routing')" :hint="t('settings.dns.routingHint')" :note="t('settings.dns.routingNote')">
        <Segmented v-model="routing" :options="ways" :disabled="!!object" :aria-label="t('settings.dns.routing')" data-testid="dns-routing" />
      </OptionRow>
      <OptionRow :title="t('settings.dns.fakeIp')" :hint="t('settings.dns.fakeIpHint')" :note="t('settings.dns.fakeIpNote')">
        <Switch v-model="fakeIp" data-testid="fake-ip" />
      </OptionRow>
    </SettingsCard>
  </fieldset>
  <template v-if="advanced">
    <SettingsCard
      :title="t('settings.dns.exceptions')"
      :note="t('settings.dns.exceptionsNote')"
      :block="exceptionsBlock"
      :apply-disabled="exceptionsDisabled"
      problem-id="fake-ip-problem"
    >
      <p class="text-xs text-t3">{{ exceptionsHint }}</p>
      <fieldset ref="exceptionFields" :disabled="exceptionsDisabled" :class="['m-0 min-w-0 border-0 p-0', exceptionsDisabled && 'opacity-55']">
        <div class="grid gap-1.5 pt-2.5 pb-3">
          <Textarea
            v-model="exceptions"
            mono
            class="h-[98px] resize-y"
            spellcheck="false"
            autocapitalize="off"
            :aria-label="t('settings.dns.exceptionDomainsLabel')"
            name="fakeIpExceptions"
            aria-describedby="fake-ip-format"
            :aria-invalid="!!exceptionsBlock.problem && invalidField === 'fakeIpExceptions'"
            aria-errormessage="fake-ip-problem"
            :placeholder="t('settings.dns.domainPlaceholder')"
            data-testid="fake-ip-exceptions"
          />
          <I18nT id="fake-ip-format" keypath="settings.dns.exceptionFormat" tag="p" scope="global" class="text-xs text-t3">
            <template #exact><code class="font-mono whitespace-nowrap text-t2">example.com</code></template>
            <template #suffix><code class="font-mono whitespace-nowrap text-t2">*.example.com</code></template>
          </I18nT>
        </div>
        <OptionRow :title="t('settings.dns.exceptionDns')" :hint="t(customDns ? 'settings.dns.customHint' : 'settings.dns.exceptionDirectHint')">
          <Segmented
            v-model="exceptionMode"
            :options="exceptionModes"
            :disabled="exceptionsDisabled"
            :aria-label="t('settings.dns.exceptionDns')"
            data-testid="fake-ip-dns"
          />
        </OptionRow>
        <label v-if="customDns" class="grid gap-1.5 text-[13px] font-medium">
          {{ t('settings.dns.exceptionServers') }}
          <Textarea
            v-model="servers"
            mono
            class="h-[60px] min-h-[60px] resize-y font-normal"
            name="fakeIpDnsServers"
            :aria-invalid="!!exceptionsBlock.problem && invalidField === 'fakeIpDnsServers'"
            aria-errormessage="fake-ip-problem"
            spellcheck="false"
            :placeholder="t('settings.dns.ipPlaceholder')"
            data-testid="fake-ip-servers"
          />
        </label>
      </fieldset>
    </SettingsCard>
    <SettingsCard :title="t('settings.dns.hostsTitle')">
      <OptionRow :title="t('settings.dns.hosts')" :hint="t(unixDesktop ? 'settings.dns.desktopHostsHint' : 'settings.dns.hostsHint')"><Switch v-model="hosts" /></OptionRow>
    </SettingsCard>
    <SettingsCard :title="t('settings.dns.answers')" :block="answersBlock">
      <div class="grid gap-1 pt-2 pb-2.5">
        <Textarea v-model="answers" mono class="h-[84px] resize-y" placeholder="nas.home 192.168.1.20" :aria-label="t('settings.dns.answers')" data-testid="dns-answers" />
        <span class="text-xs text-t3">{{ t('settings.dns.answersHint') }}</span>
      </div>
    </SettingsCard>
    <SettingsCard :title="t('settings.dns.more')">
      <OptionRow :title="t('settings.dns.cache')" :hint="t('settings.dns.cacheHint')">
        <Button size="sm" data-testid="dns-cache" @click="cacheOpen = true">{{ t('settings.dns.change') }}</Button>
      </OptionRow>
      <OptionRow :title="t('settings.dns.object')" :hint="t('settings.dns.objectHint')">
        <Button size="sm" data-testid="dns-object" @click="objectOpen = true">{{ t(object ? 'settings.dns.change' : 'settings.dns.set') }}</Button>
      </OptionRow>
    </SettingsCard>
    <DnsCacheDialog v-model:open="cacheOpen" />
    <DnsObjectDialog v-model:open="objectOpen" />
  </template>
</template>
