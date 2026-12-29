import { onScopeDispose, ref, shallowRef } from 'vue'

import type { CoreClient } from '@/platform'
import {
  MethodServersIPTest,
  MethodServersSpeedTest,
  MethodServersStopTests,
  MethodServersTest,
  type ServersIPTested,
  type ServersSpeedTested,
  type ServersTested,
} from '@/platform/core-types'

import type { createCoreCatalog } from './coreCatalog'

type Catalog = ReturnType<typeof createCoreCatalog>

// A late rejection or stop reply must not finish a newer test of the same kind.
function testRun() {
  const active = ref(false)
  let current = 0

  function start(): number {
    active.value = true
    return ++current
  }

  function finish(id = current): boolean {
    if (id !== current) return false
    active.value = false
    return true
  }

  return { active, start, finish, id: () => current }
}

export function createCoreTests(core: () => CoreClient, catalog: Catalog) {
  const { servers, byGroup } = catalog.state
  const { measure } = catalog
  const delay = testRun()
  const speed = testRun()
  const ip = testRun()
  const speedReport = shallowRef<ServersSpeedTested | null>(null)
  const testTotal = ref(0)
  const testCompleted = ref(0)
  const remaining = new Set<string>()
  const testIssue = ref<{ reason: string } | null>(null)

  const latencies = new Map<string, number>()
  let flushTimer: ReturnType<typeof setTimeout> | undefined
  function flush(): void {
    clearTimeout(flushTimer)
    flushTimer = undefined
    for (const [id, latency] of latencies) {
      measure(id, { latency })
      if (remaining.delete(id)) testCompleted.value++
    }
    latencies.clear()
  }
  onScopeDispose(() => clearTimeout(flushTimer))

  function onLatency(report: ServersTested): void {
    for (const result of report.results) latencies.set(result.serverId, result.latency)
    if (report.done || !delay.active.value) flush()
    else flushTimer ??= setTimeout(flush, 40)
    if (report.done) {
      remaining.clear()
      delay.finish()
      testIssue.value = report.reason ? { reason: report.reason } : null
    }
  }

  function onSpeed(report: ServersSpeedTested): void {
    for (const r of report.results) measure(r.serverId, { speedDown: r.download, speedUp: r.upload })
    speedReport.value = report
    if (report.done) speed.finish()
  }

  function onIP(report: ServersIPTested): void {
    for (const r of report.results) measure(r.serverId, { exitIp: r.ip, exitCountry: r.country })
    if (report.done) ip.finish()
  }

  async function testServers(groupId = '', ids?: string[]): Promise<void> {
    flush()
    remaining.clear()
    const targets = groupId ? byGroup.value.get(groupId) ?? [] : servers.value
    for (const id of ids?.length ? ids : targets.map((s) => s.id)) remaining.add(id)
    testTotal.value = remaining.size
    testCompleted.value = 0
    const run = delay.start()
    try {
      await core().call(MethodServersTest, { groupId, ids })
    } catch (error) {
      if (delay.finish(run)) remaining.clear()
      throw error
    }
  }

  async function speedTestServers(groupId = '', ids?: string[]): Promise<void> {
    speedReport.value = null
    const run = speed.start()
    try {
      await core().call(MethodServersSpeedTest, { groupId, ids })
    } catch (error) {
      speed.finish(run)
      throw error
    }
  }

  async function ipTestServers(groupId = '', ids?: string[]): Promise<void> {
    const run = ip.start()
    try {
      await core().call(MethodServersIPTest, { groupId, ids })
    } catch (error) {
      ip.finish(run)
      throw error
    }
  }

  async function stopTests(): Promise<void> {
    const latencyId = delay.id()
    const speedId = speed.id()
    const ipId = ip.id()
    await core().call(MethodServersStopTests)
    if (delay.finish(latencyId)) {
      flush()
      remaining.clear()
    }
    speed.finish(speedId)
    ip.finish(ipId)
  }

  function disconnected(): void {
    flush()
    remaining.clear()
    delay.finish()
    speed.finish()
    ip.finish()
    speedReport.value = null
  }

  function clearProgress(): void {
    testTotal.value = testCompleted.value = 0
    testIssue.value = null
  }

  return {
    state: {
      testing: delay.active,
      testTotal,
      testCompleted,
      testIssue,
      speedTesting: speed.active,
      ipTesting: ip.active,
      speedReport,
      testServers,
      speedTestServers,
      ipTestServers,
      stopTests,
    },
    onLatency,
    onSpeed,
    onIP,
    flush,
    disconnected,
    clearProgress,
  }
}
