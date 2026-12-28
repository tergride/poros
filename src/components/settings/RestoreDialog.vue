<script setup lang="ts">
import { Download, LockKeyholeOpen } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Checkbox, Dialog, Input } from '@/components/ui'
import { useFailure } from '@/composables/useReason'
import { type BackupInfo, BackupSettings, MethodAppInfo, MethodBackupInspect, MethodBackupRestore } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// What the chosen backup holds, before anything is replaced: the advanced mode picks the parts, the simple one takes
// all. The core checks the file whole before it changes anything. A backup sealed with a password comes without info:
// the dialog asks for the password first.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ file: string; text: string; info: BackupInfo | null; advanced: boolean }>()
const emit = defineEmits<{ restored: [info: BackupInfo] }>()

const core = useCoreStore()
const failure = useFailure()
const { t, locale } = useI18n()
const chosen = ref<string[]>([])
const error = ref('')
const busy = ref(false)
const password = ref('')
const opened = ref<BackupInfo | null>(null)
const shown = computed(() => props.info ?? opened.value)
let session = 0

function clear(): void {
  busy.value = false
  error.value = password.value = ''
  opened.value = null
  chosen.value = [...(props.info?.parts ?? [])]
}
function reset(): void {
  session++
  clear()
}
// The parent drops the file and closes the dialog in one render. Read both changes together.
watch([open, () => props.file, () => props.text, () => props.info], ([now]) => {
  if (now) reset()
  else clear()
}, { immediate: true })
watch(() => core.generation, reset, { flush: 'sync' })
onBeforeUnmount(reset)

function editPassword(value: string): void {
  if (busy.value) reset()
  password.value = value
}

async function unlock(): Promise<void> {
  if (!open.value || !password.value || busy.value) return
  const mine = session
  busy.value = true
  error.value = ''
  try {
    const info = await core.core().call(MethodBackupInspect, { text: props.text, password: password.value })
    if (mine !== session || !open.value) return
    opened.value = info
    chosen.value = [...info.parts]
  } catch (e) {
    if (mine === session && open.value) error.value = failure(e)
  } finally {
    if (mine === session) busy.value = false
  }
}

const date = computed(() =>
  shown.value ? new Date(shown.value.created).toLocaleString(locale.value, { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' }) : '',
)
function amount(part: string): string {
  const i = shown.value
  if (!i) return ''
  switch (part) {
    case 'profiles':
      return t('settings.backup.amount.profiles', { groups: i.groups, servers: i.servers })
    case 'routing':
      return t('settings.backup.amount.routing', { n: i.presets, endpoints: i.endpoints })
    case 'otp':
      return t('settings.backup.amount.otp', { n: i.codes })
    default:
      return t('settings.backup.amount.settings')
  }
}
function toggle(part: string, on: boolean): void {
  chosen.value = on ? [...chosen.value, part] : chosen.value.filter((p) => p !== part)
}

async function restore(): Promise<void> {
  if (!open.value || busy.value) return
  const mine = session
  busy.value = true
  error.value = ''
  try {
    const parts = props.advanced ? chosen.value : []
    const done = await core.core().call(MethodBackupRestore, opened.value ? { text: props.text, parts, password: password.value } : { text: props.text, parts })
    if (mine !== session || !open.value) return
    open.value = false
    emit('restored', done)
    // The migration notice can arrive after this dialog closes, but belongs to this restore only.
    if (done.parts.includes(BackupSettings)) {
      const previous = core.info
      const info = await core.core().call(MethodAppInfo)
      if (mine === session && core.info === previous) core.info = info
    }
  } catch (e) {
    if (mine === session && open.value) error.value = failure(e)
  } finally {
    if (mine === session) busy.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('settings.backup.dialogTitle')" class="w-[560px]">
    <template #icon><Download /></template>
    <div v-if="!shown" class="grid gap-3" data-testid="restore-locked">
      <p class="text-t2">{{ t('settings.backup.locked', { file }) }}</p>
      <label class="grid gap-[5px]">
        <span class="text-[12.5px] text-t2">{{ t('settings.backup.password') }}</span>
        <Input :model-value="password" type="password" autocomplete="off" data-testid="restore-password" @update:model-value="editPassword" @keydown.enter="unlock()" />
      </label>
      <p v-if="error" class="rounded-[10px] border border-line bg-s1 px-3.5 py-2.5 text-[13px] text-warn" data-testid="restore-error">{{ error }}</p>
    </div>
    <div v-else class="grid gap-3" data-testid="restore-dialog">
      <p class="text-t2">{{ t('settings.backup.from', { file, date, version: shown.version || '—' }) }}</p>
      <div v-if="advanced" class="grid gap-2">
        <label
          v-for="part in shown.parts"
          :key="part"
          class="flex cursor-pointer items-start gap-3.5 rounded-xl border border-line bg-s2 px-3.5 py-3 hover:border-line2"
          :data-testid="`restore-part-${part}`"
        >
          <Checkbox :model-value="chosen.includes(part)" @update:model-value="(v: boolean) => toggle(part, v)" />
          <span class="grid gap-0.5">
            <strong class="font-medium">{{ t(`settings.backup.part.${part}`) }}</strong>
            <span class="text-xs text-t3">{{ amount(part) }}</span>
          </span>
        </label>
      </div>
      <div v-else class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 rounded-[10px] border border-line bg-s2 px-3.5 py-3">
        <template v-for="part in shown.parts" :key="part">
          <span class="text-t3">{{ t(`settings.backup.part.${part}`) }}</span><span>{{ amount(part) }}</span>
        </template>
      </div>
      <p class="text-xs text-t3">
        {{ t(advanced ? 'settings.backup.replaceChosen' : 'settings.backup.replaceAll') }}{{ core.running ? ` ${t('settings.backup.stops')}` : '' }}
      </p>
      <p v-if="error" class="rounded-[10px] border border-line bg-s1 px-3.5 py-2.5 text-[13px] text-warn" data-testid="restore-error">{{ error }}</p>
    </div>
    <template #footer>
      <Button variant="ghost" class="sp" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button v-if="!shown" variant="primary" :disabled="busy || !password" data-testid="restore-unlock" @click="unlock()">
        <LockKeyholeOpen />{{ t('settings.backup.unlock') }}
      </Button>
      <Button v-else variant="primary" :disabled="busy || (advanced && chosen.length === 0)" data-testid="restore-confirm" @click="restore()">
        <Download />{{ t('settings.backup.restoreButton') }}
      </Button>
    </template>
  </Dialog>
</template>
