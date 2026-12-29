import { computed, onScopeDispose, ref, type Ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { protocolName, serverTitle } from '@/lib/format'
import { MethodServersLinks, type Server } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { useAttempt } from './useAttempt'

export function useProfileQr(selected: Readonly<Ref<Server | null>>) {
  const core = useCoreStore()
  const { t } = useI18n()
  const attempt = useAttempt()
  const qr = ref<{ title: string; link: string; chip: string } | null>(null)
  let request = 0

  function clear(): void {
    request++
    qr.value = null
  }
  watch([selected, () => core.generation, () => core.profileBlocked], clear, { flush: 'sync' })
  onScopeDispose(clear)
  const qrOpen = computed({ get: () => qr.value !== null, set: (open: boolean) => { if (!open) clear() } })

  async function showQr(): Promise<void> {
    const server = selected.value
    const active = core.requestGuard()
    if (!server || !active()) return
    const mine = ++request
    const current = () => mine === request && active()
    await attempt(async () => {
      const [link] = (await core.core().call(MethodServersLinks, { ids: [server.id] })).links
      if (!current()) return
      qr.value = { title: serverTitle(server.name, server.country), link: link ?? '', chip: protocolName(server.protocol, t) }
    }, current)
  }
  return { qr, qrOpen, showQr }
}
