<script setup lang="ts">
import { LockKeyhole, LockKeyholeOpen, LogOut } from '@lucide/vue'
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import ProfilePassword from '@/components/shell/ProfilePassword.vue'
import { Button } from '@/components/ui'
import type { ProfileIssue, ProtectionMode } from '@/platform'
import { useCoreStore } from '@/stores/core'

const props = defineProps<{ issue: ProfileIssue }>()
const emit = defineEmits<{ quit: [] }>()
const core = useCoreStore()
const { t } = useI18n()
const busy = ref(false)
const failed = ref(false)
const mode = ref<ProtectionMode['mode']>()
const password = ref('')
const repeat = ref('')
const choice = computed(() => props.issue === 'profile_choice')
const unlock = computed(() => props.issue === 'profile_locked' || props.issue === 'profile_password')
const ready = computed(() => {
  if (busy.value) return false
  if (unlock.value) return password.value !== ''
  if (!choice.value) return true
  return mode.value === 'plain' || (mode.value === 'password' && password.value !== '' && password.value === repeat.value)
})

function clear(): void {
  password.value = repeat.value = ''
}

function choose(next: ProtectionMode['mode']): void {
  clear()
  failed.value = false
  mode.value = next
}

onBeforeUnmount(clear)

async function submit(): Promise<void> {
  if (!ready.value) return
  busy.value = true
  failed.value = false
  try {
    if (unlock.value) await core.core().profileAccess({ action: 'unlock', password: password.value })
    else if (!choice.value) await core.core().restart()
    else if (mode.value === 'plain') await core.core().profileAccess({ action: 'migrate', mode: 'plain' })
    else await core.core().profileAccess({ action: 'migrate', mode: 'password', password: password.value })
  } catch {
    failed.value = true
  } finally {
    clear()
    busy.value = false
  }
}
</script>

<template>
  <div class="grid w-full max-w-[440px] justify-items-center gap-4" data-testid="profile-prompt">
    <h1 class="text-lg font-semibold">{{ choice ? t('profile.choose') : unlock ? t('profile.unlock') : t('profile.unavailable') }}</h1>
    <template v-if="choice">
      <p class="text-sm text-t2">{{ t('profile.migration') }}</p>
      <div class="flex flex-wrap justify-center gap-2">
        <Button :disabled="busy" :aria-pressed="mode === 'plain'" :variant="mode === 'plain' ? 'primary' : 'default'" data-testid="profile-plain" @click="choose('plain')">
          <LockKeyholeOpen />{{ t('profile.plain') }}
        </Button>
        <Button :disabled="busy" :aria-pressed="mode === 'password'" :variant="mode === 'password' ? 'primary' : 'default'" data-testid="profile-protected" @click="choose('password')">
          <LockKeyhole />{{ t('profile.protected') }}
        </Button>
      </div>
      <p v-if="mode" class="text-sm text-t2">{{ mode === 'plain' ? t('profile.plainHint') : t('profile.protectedHint') }}</p>
    </template>
    <p v-else-if="!unlock" class="text-sm text-t2" role="alert">{{ t(`profile.${issue}`) }}</p>
    <ProfilePassword
      v-if="unlock || mode === 'password'"
      v-model:password="password"
      v-model:repeat="repeat"
      :busy="busy"
      :unlock="unlock"
      initial-focus
      @keydown.enter.prevent="submit"
    />
    <p v-if="issue === 'profile_password' || failed" class="text-sm text-warn" role="alert">{{ failed ? t('profile.failed') : t('profile.wrong') }}</p>
    <div class="flex flex-wrap justify-center gap-2">
      <Button variant="primary" :disabled="!ready" data-testid="profile-submit" @click="submit">
        {{ unlock ? t('profile.open') : choice ? t('profile.convert') : t('boot.retry') }}
      </Button>
      <Button variant="ghost" :disabled="busy" @click="emit('quit')"><LogOut />{{ t('boot.exit') }}</Button>
    </div>
  </div>
</template>
