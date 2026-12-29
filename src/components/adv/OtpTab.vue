<script setup lang="ts">
import { ArrowDown, ArrowUp, Check, Copy, Download, KeyRound, MoreHorizontal, Plus, QrCode, RefreshCw, ScanLine, SquarePen, Trash2 } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import OtpDialog from '@/components/adv/OtpDialog.vue'
import OtpImportDialog from '@/components/adv/OtpImportDialog.vue'
import QrDialog from '@/components/adv/QrDialog.vue'
import { Button, Dialog, Menu, MenuItem, MenuSeparator } from '@/components/ui'
import { useProfileAttempt, useProfileRequest } from '@/composables/useAttempt'
import { useClock } from '@/composables/useClock'
import { useScanScreen } from '@/composables/useScanScreen'
import { groupCode, hiddenCode, secondsLeft } from '@/lib/otp'
import { appControls } from '@/platform'
import { MethodOTPImport, MethodOTPLink, MethodOTPMove, MethodOTPRemove, OTPKindHOTP, type OTPCode } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

// «Tools → OTP»: the codes of the user's sign-ins. A TOTP code counts down and the list asks the core again when one
// runs out; a HOTP code shows on «Next code», since each one moves the counter of the server. A code whose secret was
// saved on another computer has none until the secret is typed in again.
const core = useCoreStore()
const ui = useUiStore()
const attempt = useProfileAttempt()
const request = useProfileRequest()
const scanScreen = useScanScreen()
const { t } = useI18n()
const now = useClock(1000)

const adding = ref(false)
const importing = ref(false)
const editId = ref('')
const editing = ref(false)
const removing = ref<OTPCode | null>(null)
const copied = ref('')
// The code shown as a QR code, for an authenticator on a phone.
const qr = ref<{ title: string; link: string } | null>(null)
const qrOpen = computed({ get: () => qr.value !== null, set: (v: boolean) => !v && (qr.value = null) })
const scanning = ref(false)
// The HOTP codes taken here, until the list is left.
const shown = ref<Record<string, string>>({})

const codes = computed(() => core.otp)
watch(() => core.generation, () => {
  shown.value = {}
  copied.value = ''
  removing.value = null
  qr.value = null
  scanning.value = false
  adding.value = importing.value = editing.value = false
  editId.value = ''
}, { flush: 'sync' })

// Refresh at once too, in case the tab was closed when a code expired.
watch(now, (time) => core.refreshOtp(time, request()), { immediate: true })

const title = (c: OTPCode) => c.name || c.account || t('adv.tools.unnamed')
const subtitle = (c: OTPCode) => [c.name ? c.account : '', c.kind === OTPKindHOTP ? t('adv.tools.hotp') : ''].filter(Boolean).join(' · ')
function codeOf(c: OTPCode): string {
  if (!core.ready || c.lost) return ''
  if (c.kind === OTPKindHOTP) return shown.value[c.id] ?? ''
  return c.until > now.value ? c.code : ''
}

async function next(c: OTPCode): Promise<void> {
  await attempt(async (current) => {
    const code = await core.requestOtp(c.id)
    if (!current() || !codes.value.some((entry) => entry.id === c.id && entry.kind === OTPKindHOTP && !entry.lost)) return
    shown.value = { ...shown.value, [c.id]: code.code }
  })
}

async function copy(c: OTPCode): Promise<void> {
  const code = codeOf(c)
  if (!code) return
  await attempt(async (current) => {
    await appControls.copy(code)
    if (!current()) return
    copied.value = c.id
    setTimeout(() => {
      if (current() && copied.value === c.id) copied.value = ''
    }, 1500)
  })
}

function edit(c: OTPCode): void {
  editId.value = c.id
  editing.value = true
}

function add(): void {
  editId.value = ''
  adding.value = true
}

async function showQr(c: OTPCode): Promise<void> {
  await attempt(async (current) => {
    const { link } = await core.core().call(MethodOTPLink, { id: c.id })
    if (current() && codes.value.includes(c)) qr.value = { title: t('adv.tools.qrTitle', { name: title(c) }), link }
  })
}

// The otpauth links of the QR codes on the screen; whatever else is there is not a code.
async function scan(): Promise<void> {
  if (scanning.value) return
  await attempt(async (current) => {
    scanning.value = true
    try {
      const links = (await scanScreen(current)).filter((text) => /^otpauth(-migration)?:\/\//i.test(text))
      if (!current()) return
      if (links.length === 0) {
        ui.notice = { tone: 'warn', text: t('qr.notFound') }
        return
      }
      const result = await core.core().call(MethodOTPImport, { text: links.join('\n') })
      if (!current()) return
      const added = t('adv.tools.added', result.added)
      ui.notice = { tone: 'info', text: result.duplicates ? `${added} ${t('adv.tools.duplicates', result.duplicates)}` : added }
    } finally {
      if (current()) scanning.value = false
    }
  })
}

const move = (c: OTPCode, offset: number) => attempt(() => core.core().call(MethodOTPMove, { id: c.id, offset }))

async function remove(): Promise<void> {
  const c = removing.value
  removing.value = null
  if (c) await attempt(() => core.core().call(MethodOTPRemove, { id: c.id }))
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div class="flex flex-none items-center gap-2 border-b border-line px-3.5 py-2.5">
      <Button variant="primary" size="sm" data-testid="otp-add" @click="add()"><Plus />{{ t('common.add') }}</Button>
      <Button size="sm" data-testid="otp-import-open" @click="importing = true"><Download />{{ t('adv.tools.import') }}</Button>
      <Button v-if="core.info?.screenScanSupported" size="sm" :disabled="scanning || !core.ready" data-testid="otp-scan" @click="scan()">
        <ScanLine />{{ t('qr.scan') }}
      </Button>
    </div>
    <div class="min-h-0 flex-1 overflow-auto px-3.5 py-3.5">
      <section class="rounded-xl border border-line bg-s2 px-4" data-testid="otp-list">
        <div v-if="codes.length === 0" class="grid gap-1 py-4" data-testid="otp-empty">
          <strong class="font-medium">{{ t('adv.tools.emptyTitle') }}</strong>
          <span class="text-xs text-t3">{{ t('adv.tools.emptyText') }}</span>
        </div>
        <div
          v-for="(c, i) in codes"
          :key="c.id"
          class="grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-3 border-t border-line py-2.5 first:border-t-0"
          data-testid="otp-row"
        >
          <div class="min-w-0">
            <div class="truncate">{{ title(c) }}</div>
            <span v-if="subtitle(c)" class="block truncate text-xs text-t3">{{ subtitle(c) }}</span>
            <span v-if="c.lost" class="block truncate text-xs text-warn" data-testid="otp-lost">{{ t('adv.tools.lost') }}</span>
          </div>
          <b :class="['font-mono text-[19px] font-medium tracking-[.08em]', !codeOf(c) && 'text-t3']" data-testid="otp-code">
            {{ codeOf(c) ? groupCode(codeOf(c)) : hiddenCode(c.digits) }}
          </b>
          <div class="flex items-center gap-1.5">
            <Button v-if="c.lost" size="sm" data-testid="otp-secret-again" @click="edit(c)"><KeyRound />{{ t('adv.tools.secretAgain') }}</Button>
            <Button v-else-if="c.kind === OTPKindHOTP" size="sm" :disabled="core.otpPending(c.id) || !core.ready" data-testid="otp-next" @click="next(c)"><RefreshCw />{{ t('adv.tools.next') }}</Button>
            <span v-else class="inline-flex h-[22px] min-w-[44px] items-center justify-center rounded-md bg-s4 px-2 text-[11.5px] text-t2" data-testid="otp-left">
              {{ t('adv.tools.seconds', { n: secondsLeft(c.until, now) }) }}
            </span>
            <Button variant="ghost" size="icon-sm" :disabled="!codeOf(c)" :aria-label="t('adv.tools.copy')" data-testid="otp-copy" @click="copy(c)">
              <Check v-if="copied === c.id" class="text-ok" /><Copy v-else />
            </Button>
            <Menu align="end" min-width="220px">
              <template #trigger>
                <Button variant="ghost" size="icon-sm" :aria-label="t('adv.tools.actions')" data-testid="otp-menu"><MoreHorizontal /></Button>
              </template>
              <MenuItem :disabled="!codeOf(c)" @select="copy(c)"><Copy />{{ t('adv.tools.copy') }}</MenuItem>
              <MenuItem :disabled="c.lost" data-testid="otp-qr" @select="showQr(c)"><QrCode />{{ t('qr.menu') }}</MenuItem>
              <MenuItem data-testid="otp-edit" @select="edit(c)"><SquarePen />{{ t('adv.tools.edit') }}</MenuItem>
              <MenuSeparator />
              <MenuItem :disabled="i === 0" data-testid="otp-up" @select="move(c, -1)"><ArrowUp />{{ t('adv.tools.up') }}</MenuItem>
              <MenuItem :disabled="i === codes.length - 1" @select="move(c, 1)"><ArrowDown />{{ t('adv.tools.down') }}</MenuItem>
              <MenuSeparator />
              <MenuItem danger data-testid="otp-remove" @select="removing = c"><Trash2 />{{ t('common.remove') }}</MenuItem>
            </Menu>
          </div>
        </div>
      </section>
      <p class="mt-2.5 text-xs leading-relaxed text-t3">{{ t('adv.tools.note') }}</p>
    </div>

    <OtpDialog v-model:open="adding" edit-id="" />
    <OtpDialog v-model:open="editing" :edit-id="editId" />
    <OtpImportDialog v-model:open="importing" />
    <QrDialog v-model:open="qrOpen" :title="qr?.title ?? ''" :link="qr?.link ?? ''" secret />
    <Dialog :open="removing !== null" :title="t('adv.tools.removeTitle')" @update:open="(v: boolean) => !v && (removing = null)">
      <p class="text-t2">{{ t('adv.tools.removeText', { name: removing ? title(removing) : '' }) }}</p>
      <template #footer>
        <Button variant="ghost" class="sp" @click="removing = null">{{ t('common.cancel') }}</Button>
        <Button variant="danger" data-testid="otp-remove-confirm" @click="remove()">{{ t('common.remove') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
