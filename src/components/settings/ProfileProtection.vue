<script setup lang="ts">
import { LockKeyhole } from '@lucide/vue'
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import OptionRow from '@/components/settings/OptionRow.vue'
import SettingsCard from '@/components/settings/SettingsCard.vue'
import ProfilePassword from '@/components/shell/ProfilePassword.vue'
import { Button, Dialog } from '@/components/ui'
import { reasonOf, useReason } from '@/composables/useReason'
import type { ProtectionMode } from '@/platform'
import {
  ConnectionIdle,
  ReasonKillSwitchReleaseFailed,
  ReasonProfileBusy,
  ReasonStopFailed,
  ReasonStopTimeout,
  ReasonSystemProxyReleaseFailed,
} from '@/platform/core-types'
import { CoreSnapshotError, useCoreStore } from '@/stores/core'

const core = useCoreStore()
const reason = useReason()
const stopFailures = [ReasonProfileBusy, ReasonStopFailed, ReasonStopTimeout, ReasonKillSwitchReleaseFailed, ReasonSystemProxyReleaseFailed]
const { t } = useI18n()
const enabled = computed(() => core.info?.profileProtection === 'password')
const manage = useTemplateRef<InstanceType<typeof Button>>('manage')
const stopRequired = ref(false)
const active = computed(() => core.needsStop || stopRequired.value)
const stopNotice = computed(() => {
  if (core.connection.state !== ConnectionIdle) return t('profile.stop')
  if (core.killSwitch.on || core.killSwitch.activating || core.killSwitch.error === ReasonKillSwitchReleaseFailed) return t('profile.stopHeld')
  return t('profile.finishStop')
})
const mode = ref<ProtectionMode['mode']>()
const password = ref('')
const repeat = ref('')
const error = ref('')
const busy = ref(false)
const available = computed(() => core.ready && core.synchronized)
const hint = computed(() => available.value ? t(enabled.value ? 'profile.on' : 'profile.off') : t('profile.unconfirmed'))
const ready = computed(() => !busy.value && available.value && (
  mode.value === 'plain' || (password.value !== '' && password.value === repeat.value)
))

function close(): void {
  mode.value = undefined
  stopRequired.value = false
  password.value = repeat.value = error.value = ''
}

onBeforeUnmount(close)
watch(() => core.generation, () => {
  if (!busy.value) close()
})

async function apply(stop: boolean): Promise<void> {
  if (!mode.value || !ready.value || active.value !== stop) return
  busy.value = true
  error.value = ''
  try {
    await core.changeProtection(mode.value === 'plain' ? { mode: 'plain' } : { mode: 'password', password: password.value }, stop)
    close()
    // Removing protection also removes the button that opened the dialog.
    if (!enabled.value) {
      await nextTick()
      const target: unknown = manage.value?.$el
      if (target instanceof HTMLButtonElement) target.focus()
    }
  } catch (cause) {
    // The disk write may have succeeded. Refresh the snapshot before offering another change.
    if (cause instanceof CoreSnapshotError) return close()
    const failure = reasonOf(cause)
    if (failure === ReasonProfileBusy && !stop) stopRequired.value = true
    error.value = stopFailures.includes(failure) ? reason(cause) : t('profile.failed')
  } finally {
    password.value = repeat.value = ''
    busy.value = false
  }
}
</script>

<template>
  <SettingsCard>
    <OptionRow :title="t('profile.title')" :hint="hint">
      <Button v-if="enabled && available" size="sm" variant="ghost" data-testid="profile-disable" @click="mode = 'plain'">
        {{ t('profile.disable') }}
      </Button>
      <Button v-show="available" ref="manage" size="sm" :disabled="!available" data-testid="profile-manage" @click="mode = 'password'">
        <LockKeyhole />{{ enabled ? t('profile.change') : t('profile.enable') }}
      </Button>
    </OptionRow>
  </SettingsCard>
  <Dialog
    :open="!!mode"
    :title="mode === 'plain' ? t('profile.remove') : enabled ? t('profile.change') : t('profile.enable')"
    @update:open="(shown) => { if (!shown && !busy) close() }"
  >
    <div class="grid gap-3">
      <p class="text-t2">{{ mode === 'plain' ? t('profile.plainHint') : t('profile.protectedHint') }}</p>
      <ProfilePassword v-if="mode === 'password'" v-model:password="password" v-model:repeat="repeat" :busy="busy" />
      <p class="text-xs text-t3">{{ t('profile.backups') }}</p>
      <p v-if="active" class="text-warn" data-testid="profile-stop">{{ stopNotice }}</p>
      <p v-if="error" class="text-warn" role="alert">{{ error }}</p>
    </div>
    <template #footer>
      <Button variant="ghost" :disabled="busy" data-testid="profile-cancel" @click="close">{{ t('common.cancel') }}</Button>
      <Button v-if="active" variant="primary" :disabled="!ready" data-testid="profile-confirm" @click="apply(true)">
        {{ t('profile.stopAndApply') }}
      </Button>
      <Button v-else variant="primary" :disabled="!ready" data-testid="profile-confirm" @click="apply(false)">
        {{ mode === 'plain' ? t('profile.disable') : t('common.save') }}
      </Button>
    </template>
  </Dialog>
</template>
