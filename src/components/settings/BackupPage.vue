<script setup lang="ts">
import { Download, TriangleAlert, Upload, X } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import BackupPassword from '@/components/settings/BackupPassword.vue'
import OptionRow from '@/components/settings/OptionRow.vue'
import ProfileProtection from '@/components/settings/ProfileProtection.vue'
import RestoreDialog from '@/components/settings/RestoreDialog.vue'
import SettingsCard from '@/components/settings/SettingsCard.vue'
import { Banner, Button, Switch } from '@/components/ui'
import { useProfileAttempt } from '@/composables/useAttempt'
import { useBackupExport } from '@/composables/useBackupExport'
import { reasonOf, useFailure } from '@/composables/useReason'
import { useSettingsPage } from '@/composables/useSettingsBlock'
import { appControls } from '@/platform'
import {
  type BackupInfo,
  BackupOTP,
  BackupProfiles,
  BackupRouting,
  BackupSettings,
  MethodBackupInspect,
  ReasonBackupPassword,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

// «Backup»: the data of Poros in one file and back. The simple mode keeps all of it; the advanced one picks the
// parts to keep and to put back. The file holds the keys of the servers as they are, unless a password seals it whole.
const core = useCoreStore()
const ui = useUiStore()
const failure = useFailure()
const { t, locale } = useI18n()
const advanced = useSettingsPage() !== null

const parts = [BackupProfiles, BackupRouting, BackupSettings, BackupOTP]
const chosen = ref<string[]>([...parts])
const toggle = (part: string, on: boolean) => (chosen.value = on ? [...chosen.value, part] : chosen.value.filter((p) => p !== part))

const { secret, create: createBackup } = useBackupExport(() => advanced ? chosen.value : parts)
const encrypt = ref(false)
const password = ref('')
const repeat = ref('')
const sealed = computed(() => secret.value && encrypt.value)
const creating = ref(false)
const ready = computed(() => !creating.value && (!sealed.value || (password.value !== '' && password.value === repeat.value)))
const attempt = useProfileAttempt(() => [chosen.value, encrypt.value, password.value, repeat.value])

async function create(): Promise<void> {
  if (!ready.value) return
  creating.value = true
  try {
    await attempt(async (current) => {
      const file = await createBackup(sealed.value ? password.value : undefined)
      if (!current()) return
      const path = await appControls.saveFile(file.name, t('settings.backup.kind'), file.text)
      if (!path || !current()) return
      ui.notice = { tone: 'info', text: t('settings.backup.saved', { path }) }
      password.value = repeat.value = ''
    })
  } finally {
    creating.value = false
  }
}

// The chosen file: what it holds, then the dialog that restores it.
const fileInput = ref<HTMLInputElement | null>(null)
const reading = ref<{ name: string; text: string; info: BackupInfo | null } | null>(null)
const dialog = ref(false)
let request = 0
function discardFile(): void {
  request++
  dialog.value = false
  reading.value = null
}
watch(() => core.generation, discardFile, { flush: 'sync' })
watch(dialog, (open) => {
  if (!open) reading.value = null
}, { flush: 'sync' })
onBeforeUnmount(discardFile)

async function read(): Promise<void> {
  const file = fileInput.value?.files?.[0]
  if (fileInput.value) fileInput.value.value = ''
  if (!file) return
  discardFile()
  const mine = request
  try {
    const text = await file.text()
    if (mine !== request) return
    // A sealed backup tells what it holds once the dialog has its password.
    const info = await core
      .core()
      .call(MethodBackupInspect, { text })
      .catch((error: unknown) => {
        if (reasonOf(error) === ReasonBackupPassword) return null
        throw error
      })
    if (mine !== request) return
    reading.value = { name: file.name, text, info }
    dialog.value = true
  } catch (error) {
    if (mine === request) ui.notice = { tone: 'warn', text: failure(error) }
  }
}

const restored = ref('')
function done(info: BackupInfo): void {
  restored.value = t('settings.backup.restored', { date: new Date(info.created).toLocaleDateString(locale.value, { day: 'numeric', month: 'long', year: 'numeric' }) })
}
</script>

<template>
  <h2 :class="['font-disp text-[19px] font-normal', advanced ? 'mb-4' : 'mb-1']">{{ t('settings.nav.backup') }}</h2>
  <p v-if="!advanced" class="mb-4 max-w-[640px] text-t2">{{ t('settings.backup.lead') }}</p>
  <Banner v-if="restored" tone="info" class="mb-3" data-testid="backup-restored">
    {{ restored }}
    <template #actions>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="restored = ''"><X /></Button>
    </template>
  </Banner>
  <template v-if="advanced">
    <SettingsCard :title="t('settings.backup.createTitle')">
      <div class="grid grid-cols-[repeat(auto-fit,minmax(max(200px,calc(50%_-_8px)),1fr))] gap-x-4 gap-y-3 pt-2.5 pb-1">
        <label v-for="part in parts" :key="part" class="flex items-start gap-3" :data-testid="`backup-part-${part}`">
          <Switch :model-value="chosen.includes(part)" :aria-label="t(`settings.backup.part.${part}`)" @update:model-value="(v: boolean) => toggle(part, v)" />
          <span>{{ t(`settings.backup.part.${part}`) }}<br /><span class="text-xs text-t3">{{ t(`settings.backup.partHint.${part}`) }}</span></span>
        </label>
      </div>
      <BackupPassword v-if="secret" v-model:on="encrypt" v-model:password="password" v-model:repeat="repeat" />
      <p v-if="secret && !encrypt" class="my-2.5 flex items-center gap-2.5 rounded-[10px] border border-line bg-s1 px-3.5 py-2.5 text-[13px]">
        <TriangleAlert class="size-4 flex-none text-warn" />{{ t('settings.backup.secret') }}
      </p>
      <Button size="sm" :disabled="chosen.length === 0 || !core.ready || !ready" data-testid="backup-create" @click="create()">
        <Upload />{{ t('settings.backup.createMore') }}
      </Button>
    </SettingsCard>
    <SettingsCard :title="t('settings.backup.restoreTitle')">
      <OptionRow :title="t('settings.backup.restore')" :hint="t('settings.backup.restoreChosenHint')">
        <Button size="sm" :disabled="!core.ready" data-testid="backup-choose" @click="fileInput?.click()"><Download />{{ t('settings.backup.chooseMore') }}</Button>
      </OptionRow>
    </SettingsCard>
  </template>
  <SettingsCard v-else>
    <OptionRow :title="t('settings.backup.create')" :hint="t('settings.backup.createHint')">
      <Button :disabled="!core.ready || !ready" data-testid="backup-create" @click="create()"><Upload />{{ t('settings.backup.createButton') }}</Button>
    </OptionRow>
    <BackupPassword v-if="secret" v-model:on="encrypt" v-model:password="password" v-model:repeat="repeat" />
    <OptionRow :title="t('settings.backup.restore')" :hint="t('settings.backup.restoreHint')">
      <Button :disabled="!core.ready" data-testid="backup-choose" @click="fileInput?.click()"><Download />{{ t('settings.backup.choose') }}</Button>
    </OptionRow>
  </SettingsCard>
  <ProfileProtection v-if="core.info?.profileProtection" />
  <input ref="fileInput" type="file" class="hidden" accept=".json" data-testid="backup-file" @change="read" />
  <RestoreDialog
    v-model:open="dialog"
    :file="reading?.name ?? ''"
    :text="reading?.text ?? ''"
    :info="reading?.info ?? null"
    :advanced="advanced"
    @restored="done"
  />
</template>
