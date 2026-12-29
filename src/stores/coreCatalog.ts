import { computed, ref, type Ref } from 'vue'

import type { CoreClient } from '@/platform'
import type { Endpoint, Group, OTPCode, Preset, Server, SettingsView } from '@/platform/core-types'
import { MethodServersList } from '@/platform/core-types'

export function createCoreCatalog(settings: Ref<SettingsView | null>) {
  const groups = ref<Group[]>([])
  const servers = ref<Server[]>([])
  const byId = computed(() => new Map(servers.value.map((s) => [s.id, s])))
  const byGroup = computed(() => {
    const groups = new Map<string, Server[]>()
    for (const server of servers.value) {
      const group = groups.get(server.groupId)
      if (group) group.push(server)
      else groups.set(server.groupId, [server])
    }
    return groups
  })
  const presets = ref<Preset[]>([])
  // The codes of «Tools → OTP», without their secrets.
  const otp = ref<OTPCode[]>([])
  const endpoints = ref<Endpoint[]>([])
  const server = computed(() => byId.value.get(settings.value?.server ?? '') ?? null)
  const preset = computed(() => presets.value.find((p) => p.id === settings.value?.preset) ?? null)

  type Measurements = Partial<Pick<Server, 'latency' | 'speedDown' | 'speedUp' | 'exitIp' | 'exitCountry'>>
  // Results may arrive while a subscription refresh is reading an older snapshot.
  let duringRead: Map<string, Measurements> | undefined
  function measure(id: string, patch: Measurements): void {
    const row = byId.value.get(id)
    if (row) Object.assign(row, patch)
    if (duringRead) duringRead.set(id, { ...duringRead.get(id), ...patch })
  }

  async function loadServers(client: CoreClient, keepLatency: boolean): Promise<void> {
    const changes = new Map<string, Measurements>()
    duringRead = changes
    try {
      const list = await client.call(MethodServersList, { groupId: '' })
      if (duringRead !== changes) return
      for (const row of list) {
        if (keepLatency && row.latency === 0) {
          const previous = byId.value.get(row.id)
          if (previous && previous.latency > 0) row.latency = previous.latency
        }
        Object.assign(row, changes.get(row.id))
      }
      servers.value = list
    } finally {
      if (duringRead === changes) duringRead = undefined
    }
  }

  function cancelRead(): void {
    duringRead = undefined
  }

  function clear(): void {
    cancelRead()
    groups.value = []
    servers.value = []
    presets.value = []
    otp.value = []
    endpoints.value = []
  }

  return {
    state: { groups, servers, byGroup, byId, presets, otp, endpoints, server, preset },
    measure,
    loadServers,
    cancelRead,
    clear,
  }
}
