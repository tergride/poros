<script setup lang="ts">
import { Check, ClipboardPaste, Info, LoaderCircle, QrCode } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Input, vTooltip } from '@/components/ui'
import { useFailure } from '@/composables/useReason'
import { useScanScreen } from '@/composables/useScanScreen'
import type { SubscriptionUpdate } from '@/platform/core-types'
import { MethodServersList, MethodSubscriptionsAdd } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// The empty list accepts a link on paste. The add dialog lets the user name it first.
const props = defineProps<{
  large?: boolean
  name?: string
  manual?: boolean
  scan?: boolean
}>()

const core = useCoreStore()
const describe = useFailure()
const scanScreen = useScanScreen()
const { t } = useI18n()
const link = ref('')
const busy = ref(false)
const added = ref<SubscriptionUpdate | null>(null)
const failure = ref('')
// The link tried last: leaving the field does not try it twice. Enter or Add try a failed one again.
let last = ''
let lastFailed = false

const foundServers = computed(() => (added.value ? t('servers.count', added.value.group.servers) : ''))

async function add(again = true): Promise<void> {
  const text = link.value.trim()
  if (!text || busy.value || (text === last && !(again && lastFailed))) return
  last = text
  lastFailed = false
  busy.value = true
  failure.value = ''
  added.value = null
  try {
    const update = await core.core().call(MethodSubscriptionsAdd, { url: text, name: props.name ?? '' })
    added.value = update
    if (!core.server) {
      const first = (await core.core().call(MethodServersList, { groupId: update.group.id }))[0]
      if (first) await core.updateSettings({ server: first.id })
    }
  } catch (error) {
    lastFailed = true
    failure.value = describe(error)
  } finally {
    busy.value = false
  }
}

async function paste(): Promise<void> {
  if (busy.value) return
  let text: string
  try {
    text = (await navigator.clipboard.readText()).trim()
  } catch {
    failure.value = t('common.pasteFailed')
    return
  }
  if (!text) {
    failure.value = t('profiles.clipboardEmpty')
    return
  }
  failure.value = ''
  link.value = text
  if (!props.manual) await add()
}

// The first link of the QR codes on the screen, as if pasted.
async function fromScreen(): Promise<void> {
  if (busy.value) return
  failure.value = ''
  try {
    const found = (await scanScreen()).find((text) => /^[a-z][\w+.-]*:\/\//i.test(text.trim()))
    if (!found) {
      failure.value = t('qr.notFound')
      return
    }
    link.value = found.trim()
    if (!props.manual) await add()
  } catch (error) {
    failure.value = describe(error)
  }
}

/** Puts a link in from outside, such as a poros:// link. */
function fill(text: string): void {
  link.value = text
}

defineExpose({ add, fill, busy, added })
</script>

<template>
  <div class="grid gap-3">
    <div class="flex gap-2">
      <Input
        v-model="link"
        :disabled="busy"
        mono
        :class="large ? 'h-[46px] text-sm' : ''"
        :aria-label="t('add.label')"
        placeholder="https://…"
        @keydown.enter="add()"
        @blur="manual || add(false)"
      />
      <Button :size="large ? 'lg' : 'default'" :disabled="busy" @mousedown.prevent @click="paste"><ClipboardPaste />{{ t('common.paste') }}</Button>
      <Button
        v-if="scan && core.info?.screenScanSupported"
        :size="large ? 'lg' : 'default'"
        :class="large ? 'w-[46px] px-0' : 'w-9 px-0'"
        :disabled="busy || !core.ready"
        :aria-label="t('qr.scanScreen')"
        v-tooltip="t('qr.scanScreen')"
        data-testid="link-scan"
        @mousedown.prevent
        @click="fromScreen"
      >
        <QrCode />
      </Button>
    </div>
    <div v-if="busy" class="flex items-center gap-2.5 rounded-[10px] border border-line bg-s2 px-3.5 py-3">
      <LoaderCircle class="size-4 animate-spin text-blue" /><span>{{ t('add.checking') }}</span>
    </div>
    <div v-else-if="added" class="flex items-center gap-2.5 rounded-[10px] border border-line bg-s2 px-3.5 py-3" data-testid="link-found">
      <Check class="size-4 text-ok" />
      <span>{{ t('add.found', { servers: foundServers, name: added.group.name }) }}</span>
    </div>
    <div v-else-if="failure" class="flex items-center gap-2.5 rounded-[10px] border border-line bg-s2 px-3.5 py-3" data-testid="link-failure">
      <Info class="size-4 flex-none text-warn" /><span>{{ failure }}</span>
    </div>
  </div>
</template>
