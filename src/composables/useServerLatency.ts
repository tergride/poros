import { useI18n } from 'vue-i18n'

import type { Server } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// Keep catalog values unchanged for sorting, filters and cleanup.
export function useServerLatency() {
  const core = useCoreStore()
  const { t } = useI18n()
  const live = (server: Server) => core.running && core.connection.serverId === server.id && core.connection.liveLatency
  const latencyOf = (server: Server) => live(server) || server.latency
  const latencyHint = (server: Server) => live(server) ? t('ping.live') : server.latency ? t('ping.hint') : undefined
  return { latencyOf, latencyHint }
}
