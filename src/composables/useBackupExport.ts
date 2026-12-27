import { computed, ref, watch } from 'vue'

import { reasonOf } from '@/composables/useReason'
import {
  type BackupFile,
  type BackupParts,
  MethodBackupCreate,
  MethodBackupSensitiveParts,
  ReasonBackupChanged,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

export function useBackupExport(selected: () => string[]) {
  const core = useCoreStore()
  const refresh = ref(0)
  const sensitive = ref<string[] | null>(null)
  // Until a current answer is available, keep the warning and the password option.
  const secret = computed(() => selected().some((part) => sensitive.value === null || sensitive.value.includes(part)))

  watch(
    [
      () => core.ready,
      () => core.generation,
      () => core.settings,
      // Quota counters and rotating OTP values do not change which parts may hold secrets.
      () => JSON.stringify(core.groups.map(({ id, kind, servers, need }) => [id, kind, servers, need])),
      () => core.endpoints,
      () => JSON.stringify(core.otp.map(({ id, lost }) => [id, lost])),
      refresh,
    ],
    async ([ready], _, onCleanup) => {
      sensitive.value = null
      if (!ready) return
      let current = true
      onCleanup(() => {
        current = false
      })
      const parts = await core.core().call(MethodBackupSensitiveParts).catch(() => null)
      if (current) sensitive.value = parts
    },
    { immediate: true },
  )

  async function create(password?: string): Promise<BackupFile> {
    const request: BackupParts = { parts: selected() }
    if (password) request.password = password
    else if (!secret.value) request.requireNoSecrets = true
    try {
      return await core.core().call(MethodBackupCreate, request)
    } catch (error) {
      if (request.requireNoSecrets && reasonOf(error) === ReasonBackupChanged) refresh.value++
      throw error
    }
  }

  return { secret, create }
}
