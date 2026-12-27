<script setup lang="ts">
import { Trash2, TriangleAlert, X } from '@lucide/vue'
import { useDebounceFn } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog, Textarea } from '@/components/ui'
import { useFailure } from '@/composables/useReason'
import { jsonErrorLine } from '@/lib/profileForm'
import { MethodDNSCheck } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// The dns object of sing-box as a whole, for what the page has not. A JSON mistake is named by its line; the core
// reads the object in a connection as it is typed, and Done waits for it to agree.
const open = defineModel<boolean>('open', { default: false })
const core = useCoreStore()
const failure = useFailure()
const { t } = useI18n()
const object = computed(() => core.settings?.dnsObject)

const example = `{
  "servers": [
    { "type": "https", "tag": "remote", "server": "1.1.1.1", "detour": "proxy" },
    { "type": "local", "tag": "local" }
  ],
  "rules": [
    { "domain_suffix": ["lan"], "server": "local" }
  ],
  "final": "remote"
}`
const text = ref('')
const problem = ref('')
const saveError = ref('')
const checking = ref(false)
const saving = ref(false)
let serial = 0
let opened = ''
watch(open, (shown) => {
  serial++
  checkSoon.cancel()
  checking.value = false
  if (!shown) return
  text.value = opened = object.value || example
  problem.value = ''
  saveError.value = ''
})

async function check(): Promise<boolean> {
  const mine = ++serial
  const value = text.value
  try {
    JSON.parse(value)
  } catch (error) {
    const line = jsonErrorLine(value, error)
    problem.value = line ? t('profileEditor.jsonLine', { line }) : t('profileEditor.notJson')
    return false
  }
  checking.value = true
  try {
    await core.core().call(MethodDNSCheck, { object: value })
    if (mine !== serial || !open.value || value !== text.value) return false
    problem.value = ''
    return true
  } catch (error) {
    if (mine === serial) problem.value = failure(error)
    return false
  } finally {
    if (mine === serial) checking.value = false
  }
}
const checkSoon = useDebounceFn(() => (open.value ? check() : null), 400)
watch(text, () => {
  serial++
  checking.value = false
  problem.value = ''
  saveError.value = ''
  if (open.value) void checkSoon()
})

async function save(value: string): Promise<void> {
  if (saving.value) return
  checkSoon.cancel()
  const mine = ++serial
  checking.value = false
  saving.value = true
  saveError.value = ''
  try {
    await core.updateSettings({ dnsObject: value })
    if (mine === serial && open.value) open.value = false
  } catch (error) {
    if (mine === serial) saveError.value = failure(error)
  } finally {
    saving.value = false
  }
}

async function done(): Promise<void> {
  checkSoon.cancel()
  if (!saving.value && (await check())) await save(text.value)
}

const canDone = computed(() => !saving.value && !checking.value && !problem.value)
const changed = () => text.value !== opened
</script>

<template>
  <Dialog v-model:open="open" :title="t('dnsObject.title')" class="w-[720px]" :changed="changed" :can-save="canDone" @save="done">
    <template #actions="{ close }">
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="close()"><X /></Button>
    </template>
    <div class="grid gap-2.5">
      <p class="text-xs text-t3">{{ t('dnsObject.hint') }}</p>
      <Textarea v-model="text" :disabled="saving" mono class="h-[280px] resize-none" spellcheck="false" :aria-label="t('dnsObject.label')" data-testid="dns-object-text" />
      <div v-if="problem || saveError" class="flex items-center gap-2.5 rounded-[10px] border border-line bg-s2 px-3.5 py-2.5" role="alert" data-testid="dns-object-problem">
        <TriangleAlert class="size-4 flex-none text-warn" /><span>{{ problem || saveError }}</span>
      </div>
    </div>
    <template #footer="{ close }">
      <Button v-if="object" variant="ghost" :disabled="saving" class="sp text-bad" data-testid="dns-object-remove" @click="save('')"><Trash2 />{{ t('dnsObject.remove') }}</Button>
      <Button variant="ghost" :class="!object && 'sp'" data-testid="dns-object-cancel" @click="close()">{{ t('common.cancel') }}</Button>
      <Button variant="primary" :disabled="!canDone" data-testid="dns-object-done" @click="done">{{ t('common.done') }}</Button>
    </template>
  </Dialog>
</template>
