<script setup lang="ts">
import { ChevronRight, Plus } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button, Dialog, Input, Segmented, Select } from '@/components/ui'
import { useProfileRequest } from '@/composables/useAttempt'
import { useOtpPreview } from '@/composables/useOtpInput'
import { useOtpProblem } from '@/composables/useOtpProblem'
import { useFailure } from '@/composables/useReason'
import { isCoreError } from '@/platform'
import {
  MethodOTPGet,
  type OTPEntry,
  MethodOTPSave,
  OTPKindHOTP,
  OTPKindTOTP,
  OTPMaxDigits,
  OTPMinDigits,
  OTPSHA1,
  OTPSHA256,
  OTPSHA512,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// A new code from an otpauth:// link or a bare secret, which the core reads as it is typed; or an entry to change.
// What a link does not say keeps the values most services use, under «More».
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ editId: string }>()

const core = useCoreStore()
const { t } = useI18n()
const problemText = useOtpProblem()
const failure = useFailure()

const link = ref('')
const secret = ref('')
const name = ref('')
const account = ref('')
const kind = ref<string>(OTPKindTOTP)
const algorithm = ref<string>(OTPSHA1)
const digits = ref(6)
const period = ref('30')
const counter = ref('0')
const more = ref(false)
const loaded = ref(false)
const saving = ref(false)
// A name typed by hand stays when the link changes.
let named = false
// The entry as it opened, to tell whether closing loses anything.
const snapshot = () =>
  JSON.stringify([link.value.trim(), secret.value, name.value, account.value, kind.value, algorithm.value, digits.value, period.value, counter.value])
let opened = ''
const changed = () => snapshot() !== opened

const editing = computed(() => props.editId !== '')
const request = useProfileRequest(() => [open.value, props.editId])
const { parsed, error } = useOtpPreview(() => open.value && !editing.value ? link.value : '')
const kinds = computed(() => [
  { value: OTPKindTOTP, label: t('adv.tools.totp') },
  { value: OTPKindHOTP, label: t('adv.tools.hotpChoice') },
])
const algorithms = [OTPSHA1, OTPSHA256, OTPSHA512].map((a) => ({ value: a, label: a.replace('SHA', 'SHA-') }))
const digitChoices = Array.from({ length: OTPMaxDigits - OTPMinDigits + 1 }, (_, i) => ({ value: OTPMinDigits + i, label: String(OTPMinDigits + i) }))

function reset(): void {
  link.value = secret.value = name.value = account.value = error.value = ''
  kind.value = OTPKindTOTP
  algorithm.value = OTPSHA1
  digits.value = 6
  period.value = '30'
  counter.value = '0'
  more.value = false
  named = false
}

function fill(entry: OTPEntry): void {
  secret.value = entry.secret
  if (!named) {
    name.value = entry.name
    account.value = entry.account
  }
  kind.value = entry.kind
  algorithm.value = entry.algorithm
  digits.value = entry.digits
  period.value = String(entry.period || 30)
  counter.value = String(entry.counter)
}

watch([open, () => props.editId], async ([now, id]) => {
  reset()
  saving.value = false
  loaded.value = now && !id
  opened = snapshot()
  if (!now || !id) return
  const current = request()
  if (!current()) return
  try {
    const entry = await core.core().call(MethodOTPGet, { id })
    if (!current()) return
    fill(entry)
    more.value = true
    opened = snapshot()
    loaded.value = true
  } catch (e) {
    if (current()) error.value = failure(e)
  }
}, { immediate: true })

watch(parsed, (result) => {
  if (editing.value) return
  secret.value = ''
  if (!result) return
  if (result.problems.length > 0) {
    // One line here: its number says nothing.
    error.value = problemText({ ...result.problems[0]!, line: 0 })
  } else if (result.entries.length !== 1) {
    error.value = t('adv.tools.many')
  } else {
    fill(result.entries[0]!)
  }
}, { flush: 'sync' })

function typedName(value: string): void {
  name.value = value
  named = true
}

const ready = computed(() => loaded.value && secret.value.trim() !== '' && !saving.value)

async function save(): Promise<void> {
  const current = request()
  if (!current() || !ready.value) return
  saving.value = true
  error.value = ''
  try {
    await core.core().call(MethodOTPSave, {
      id: props.editId,
      name: name.value,
      account: account.value,
      secret: secret.value,
      kind: kind.value,
      algorithm: algorithm.value,
      digits: digits.value,
      period: kind.value === OTPKindTOTP ? Number(period.value) : 0,
      counter: kind.value === OTPKindHOTP ? Number(counter.value) : 0,
    })
    if (current()) open.value = false
  } catch (e) {
    if (current()) error.value = isCoreError(e) && e.data?.problem ? problemText(e.data.problem) : failure(e)
  } finally {
    if (current()) saving.value = false
  }
}
</script>

<template>
  <Dialog
    v-model:open="open"
    :title="t(editing ? 'adv.tools.editTitle' : 'adv.tools.newTitle')"
    class="w-[620px]"
    :changed="changed"
    :can-save="ready"
    @save="save()"
  >
    <fieldset :disabled="saving || !loaded" class="grid min-w-0 gap-3" data-testid="otp-dialog">
      <div class="grid grid-cols-2 gap-x-4 gap-y-3">
        <label v-if="editing" class="col-span-2 grid gap-1.5">
          <span class="text-xs text-t3">{{ t('adv.tools.secret') }}</span>
          <Input v-model="secret" type="password" mono autocomplete="off" spellcheck="false" data-testid="otp-secret" />
          <span class="text-xs text-t3">{{ t('adv.tools.secretHint') }}</span>
        </label>
        <label v-else class="col-span-2 grid gap-1.5">
          <span class="text-xs text-t3">{{ t('adv.tools.linkOrSecret') }}</span>
          <Input v-model="link" mono autocomplete="off" spellcheck="false" :placeholder="t('adv.tools.linkPlaceholder')" data-testid="otp-link" />
          <span class="text-xs text-t3">{{ t('adv.tools.linkHint') }}</span>
        </label>
        <label class="grid gap-1.5">
          <span class="text-xs text-t3">{{ t('adv.tools.name') }}</span>
          <Input :model-value="name" :placeholder="t('adv.tools.namePlaceholder')" data-testid="otp-name" @update:model-value="typedName" />
        </label>
        <label class="grid gap-1.5">
          <span class="text-xs text-t3">{{ t('adv.tools.account') }}</span>
          <Input v-model="account" :placeholder="t('adv.tools.optional')" data-testid="otp-account" />
        </label>
      </div>
      <div class="border-t border-line pt-1.5">
        <button
          type="button"
          class="flex min-h-[34px] cursor-pointer items-center gap-1.5 text-[13px] text-t2 hover:text-t1"
          :aria-expanded="more"
          data-testid="otp-more"
          @click="more = !more"
        >
          <ChevronRight :class="['size-3.5 transition-transform', more && 'rotate-90']" />{{ t('adv.tools.more') }}
        </button>
        <div v-if="more" class="grid gap-3 pt-1.5">
          <div class="grid gap-1.5">
            <span class="text-xs text-t3">{{ t('adv.tools.kind') }}</span>
            <Segmented v-model="kind" :options="kinds" :aria-label="t('adv.tools.kind')" class="justify-self-start" />
          </div>
          <div class="grid grid-cols-3 gap-4">
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('adv.tools.algorithm') }}</span>
              <Select v-model="algorithm" :options="algorithms" :aria-label="t('adv.tools.algorithm')" class="w-full" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('adv.tools.digits') }}</span>
              <Select v-model="digits" :options="digitChoices" :aria-label="t('adv.tools.digits')" class="w-full" />
            </label>
            <label v-if="kind === OTPKindHOTP" class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('adv.tools.counter') }}</span>
              <Input v-model="counter" mono inputmode="numeric" data-testid="otp-counter" />
            </label>
            <label v-else class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('adv.tools.period') }}</span>
              <Input v-model="period" mono inputmode="numeric" data-testid="otp-period" />
            </label>
          </div>
          <span class="text-xs text-t3">{{ t('adv.tools.moreHint') }}</span>
        </div>
      </div>
      <p v-if="error" class="rounded-[10px] border border-line bg-s1 px-3.5 py-2.5 text-[13px] text-warn" data-testid="otp-error">{{ error }}</p>
    </fieldset>
    <template #footer="{ close }">
      <Button variant="ghost" class="sp" data-testid="otp-cancel" @click="close()">{{ t('common.cancel') }}</Button>
      <Button variant="primary" :disabled="!ready" data-testid="otp-save" @click="save()">
        <template v-if="editing">{{ t('common.save') }}</template>
        <template v-else><Plus />{{ t('common.add') }}</template>
      </Button>
    </template>
  </Dialog>
</template>
