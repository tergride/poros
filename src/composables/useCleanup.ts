import { ref } from 'vue'

import { useConnect } from '@/composables/useConnect'
import { appControls, shellCleanup } from '@/platform'
import { type CleanupItem, CleanupProfile, MethodCleanupRun, MethodCleanupScan } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/**
 * «Remove Poros traces»: what this copy of Poros left outside its folder, from the core and the shell, and its removal.
 * A trace that takes administrator rights waits for them, so the run asks for them once while one stays. A core with
 * the rights of another account does not see the user's profile: a core without rights then looks there once more.
 * The shell goes last, after the core turned the start with Windows off. With nothing left Poros exits.
 */
export function useCleanup() {
  const core = useCoreStore()
  const connect = useConnect()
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

  const runCore = async () => (await core.core().call(MethodCleanupRun)).items
  const waitsForProfile = (items: CleanupItem[]) => items.some((item) => item.kind === CleanupProfile)

  /** Removes the traces; Poros exits when none stays, otherwise `left` tells which. */
  async function run(): Promise<void> {
    const current = core.requestGuard('profile')
    if (!current() || busy.value) return
    busy.value = true
    try {
      let items = await runCore()
      if (!current()) return
      const profileSeen = !waitsForProfile(items)
      if (items.some((item) => item.rights && !item.error) && !core.status.elevated) {
        const gained = await connect.gainRights()
        if (!current()) return
        if (gained) {
          items = await runCore()
          if (!current()) return
        }
      }
      if (!profileSeen && waitsForProfile(items)) {
        await core.restartCore(false)
        if (!current()) return
        items = await runCore()
        if (!current()) return
      }
      // A core of another account after the rights does not see the profile a core of the user has cleaned already.
      if (profileSeen) items = items.filter((item) => item.kind !== CleanupProfile)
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
