import { ref } from 'vue'

import { appControls, shellCleanup } from '@/platform'
import { type CleanupItem, MethodCleanupRun, MethodCleanupScan } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/** Clean up this user's entries and report any traces outside their control. */
export function useCleanup() {
  const core = useCoreStore()
  /** What the scan found, null while it looks. */
  const found = ref<CleanupItem[] | null>(null)
  /** What a run left, null before one. */
  const left = ref<CleanupItem[] | null>(null)
  const busy = ref(false)
  let scanId = 0

  async function scan(): Promise<void> {
    const id = ++scanId
    const current = core.requestGuard()
    found.value = left.value = null
    if (!current()) return
    try {
      const [ours, shell] = await Promise.all([core.core().call(MethodCleanupScan), shellCleanup.scan()])
      if (id === scanId && current()) found.value = [...shell, ...ours.items]
    } catch (error) {
      if (id === scanId && current()) throw error
    }
  }

  /** Removes the traces; Poros exits when none stays, otherwise `left` tells which. */
  async function run(): Promise<void> {
    const current = core.requestGuard()
    if (!current() || busy.value) return
    busy.value = true
    try {
      const { items } = await core.core().call(MethodCleanupRun)
      if (!current()) return
      const stays = [...(await shellCleanup.run()), ...items]
      if (!current()) return
      if (stays.length === 0) {
        await appControls.exit()
        return
      }
      left.value = stays
    } finally {
      busy.value = false
    }
  }

  return { found, left, busy, scan, run }
}
