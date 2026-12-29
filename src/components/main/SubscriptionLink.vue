<script setup lang="ts">
import { Check, ClipboardPaste, Info, LoaderCircle, QrCode } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Input, vTooltip } from '@/components/ui'
import { useProfileRequest } from '@/composables/useAttempt'
import { useFailure } from '@/composables/useReason'
import { useScanScreen } from '@/composables/useScanScreen'
import type { SubscriptionUpdate } from '@/platform/core-types'
import { MethodSubscriptionsAdd } from '@/platform/core-types'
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
const request = useProfileRequest()
let operation = 0
let tried = false

watch([link, () => core.generation], () => {
  operation++
  busy.value = tried = false
  added.value = null
  failure.value = ''
}, { flush: 'sync' })
watch(() => core.profileGeneration, () => { link.value = '' }, { flush: 'sync' })

function beginInput() {
  const current = request()
  const id = ++operation
  return () => current() && operation === id
}

const foundServers = computed(() => (added.value ? t('servers.count', added.value.group.servers) : ''))

async function add(again = true): Promise<void> {
  const text = link.value.trim()
  // Blur submits once. Enter and Add can retry a failure.
  if (!text || busy.value || (tried && (!again || added.value))) return
  const current = beginInput()
  if (!current()) return
  busy.value = tried = true
  failure.value = ''
  try {
    const result = await core.core().call(MethodSubscriptionsAdd, {
      url: text, name: props.name ?? '', selectIfEmpty: true,
    })
    if (current()) added.value = result
  } catch (error) {
    if (current()) failure.value = describe(error)
  } finally {
    if (current()) busy.value = false
  }
}

async function readLink(source: 'clipboard' | 'screen'): Promise<void> {
  if (busy.value) return
  const current = beginInput()
  if (!current()) return
  failure.value = ''
  try {
    const text = source === 'clipboard'
      ? await navigator.clipboard.readText()
      : (await scanScreen(current)).find((value) => /^[a-z][\w+.-]*:\/\//i.test(value.trim()))
    if (!current()) return
    if (!text?.trim()) {
      failure.value = t(source === 'clipboard' ? 'profiles.clipboardEmpty' : 'qr.notFound')
      return
    }
    link.value = text.trim()
    if (!props.manual) await add()
  } catch (error) {
    if (current()) failure.value = source === 'clipboard' ? t('common.pasteFailed') : describe(error)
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
      <Button :size="large ? 'lg' : 'default'" :disabled="busy" @mousedown.prevent @click="readLink('clipboard')"><ClipboardPaste />{{ t('common.paste') }}</Button>
      <Button
        v-if="scan && core.info?.screenScanSupported"
        :size="large ? 'lg' : 'default'"
        :class="large ? 'w-[46px] px-0' : 'w-9 px-0'"
        :disabled="busy || !core.ready"
        :aria-label="t('qr.scanScreen')"
        v-tooltip="t('qr.scanScreen')"
        data-testid="link-scan"
        @mousedown.prevent
        @click="readLink('screen')"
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
