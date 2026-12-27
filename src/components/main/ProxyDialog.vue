<script setup lang="ts">
import { Check, Copy, Eye, EyeOff, Plug, X } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { appControls } from '@/platform'
import { localProxyHost } from '@/platform/core'
import { MethodSettingsReveal, SecretProxyPassword } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// What the local proxy is and how to use it, from the portal's hint, the app menu or «Connection»: the address for a
// program's settings and the links to paste, each copied by a click. HTTP and SOCKS5 share the port.
const open = defineModel<boolean>('open', { default: false })
const core = useCoreStore()
const attempt = useAttempt()
const { t } = useI18n()

const address = computed(() => `${localProxyHost}:${core.proxyPort}`)
const lan = computed(() => core.settings?.allowLan ?? false)
const protocols = ['HTTP', 'SOCKS5'] as const
type Protocol = (typeof protocols)[number]
const password = ref<string | null>(null)
const copied = ref<Protocol | null>(null)
const missing = computed(() => core.settings?.proxyAuth && !core.settings.hasProxyPassword)
let action = 0
let timer: ReturnType<typeof setTimeout> | undefined

function link(kind: Protocol, secret: string | null): string {
  const s = core.settings
  const user = s?.proxyAuth ? `${encodeURIComponent(s.proxyUsername)}:${secret === null ? '••••' : encodeURIComponent(secret)}@` : ''
  return `${kind.toLowerCase()}://${user}${address.value}`
}

function reset(): void {
  action++
  password.value = null
  copied.value = null
  clearTimeout(timer)
}

function usePassword(kind?: Protocol): Promise<void> {
  const current = ++action
  return attempt(async () => {
    if (!open.value || !core.ready || missing.value) return
    if (!kind && password.value !== null) {
      password.value = null
      return
    }
    const secret = core.settings?.proxyAuth
      ? password.value ?? (await core.core().call(MethodSettingsReveal, { field: SecretProxyPassword })).value
      : null
    if (current !== action) return
    if (!kind) {
      password.value = secret
      return
    }
    await appControls.copy(link(kind, secret))
    if (current !== action) return
    copied.value = kind
    clearTimeout(timer)
    timer = setTimeout(() => (copied.value = null), 2000)
  })
}

watch([open, () => core.settings, () => core.generation, () => core.ready], reset, { flush: 'sync' })
onBeforeUnmount(reset)
</script>

<template>
  <Dialog v-model:open="open" :title="t('proxy.title')" class="w-[540px]">
    <template #icon><Plug /></template>
    <template #actions>
      <Button v-if="core.settings?.proxyAuth" variant="ghost" size="icon-sm" :disabled="missing || !core.ready" data-testid="proxy-password-toggle"
        :aria-label="t(password === null ? 'proxy.showPassword' : 'proxy.hidePassword')" @click="usePassword()">
        <Eye v-if="password === null" /><EyeOff v-else />
      </Button>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="open = false"><X /></Button>
    </template>
    <div class="grid gap-3" data-testid="proxy-dialog">
      <p class="text-t2">{{ t('proxy.lead', { address }) }}</p>
      <p class="text-t2">{{ t('proxy.how', { host: localProxyHost, port: core.proxyPort }) }}</p>
      <div class="overflow-hidden rounded-[10px] border border-line">
        <button
          v-for="kind in protocols"
          :key="kind"
          :disabled="missing || !core.ready"
          type="button"
          class="grid w-full cursor-pointer grid-cols-[64px_minmax(0,1fr)_auto] items-center gap-3 border-t border-line bg-s3 px-3.5 py-2.5 text-left first:border-t-0 hover:bg-s4"
          :aria-label="t('proxy.copy', { kind })"
          :data-testid="`proxy-${kind.toLowerCase()}`"
          @click="usePassword(kind)"
        >
          <span class="text-xs font-medium text-t3">{{ kind }}</span>
          <span class="truncate font-mono text-[13px]">{{ link(kind, password) }}</span>
          <span v-if="copied === kind" class="flex items-center gap-1.5 text-xs text-ok"><Check class="size-4" />{{ t('proxy.copied') }}</span>
          <Copy v-else class="size-4 text-t3" />
        </button>
      </div>
      <p class="text-xs text-t3">{{ t(core.info?.tunSupported ? 'proxy.modes' : core.info?.systemProxySupported ? 'modes.desktopSystem' : 'modes.localNote') }}</p>
      <p class="text-xs text-t3" data-testid="proxy-lan">{{ lan ? t('proxy.lan', { port: core.proxyPort }) : t('proxy.lanOff') }}</p>
    </div>
  </Dialog>
</template>
