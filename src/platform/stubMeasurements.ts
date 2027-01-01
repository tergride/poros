import {
  EventServersIPTested,
  EventServersSpeedTested,
  EventServersTested,
  MethodServersClearResults,
  MethodServersIPTest,
  MethodServersResolve,
  MethodServersSpeedTest,
  MethodServersStopTests,
  MethodServersTest,
  ReasonTestIncomplete,
  ReasonTestNetworkChanged,
  type Server,
  type ServersQuery,
} from './core-types'
import { stubServers } from './stubExamples'
import type { StubEmit, StubMethods } from './stubRpc'

type Test = typeof MethodServersTest | typeof MethodServersSpeedTest | typeof MethodServersIPTest

export function createStubMeasurements(
  selected: (query: ServersQuery) => Server[], changed: (...ids: string[]) => void, emit: StubEmit,
  measureLive: (id: string, clear: boolean) => boolean,
) {
  const pending = new Map<Test, { timer: ReturnType<typeof setTimeout>; targets: Set<Server> }>()

  function start(kind: Test, query: ServersQuery, finish: (servers: Server[], incomplete: boolean) => void) {
    clearTimeout(pending.get(kind)?.timer)
    const rows = selected(query)
    const byId = new Map(rows.map((s) => [s.id, s]))
    const targets = new Set(query.ids?.length ? query.ids.map((id) => byId.get(id)).filter((s) => s !== undefined) : rows)
    const count = targets.size
    const timer = setTimeout(() => {
      pending.delete(kind)
      // Editing a profile replaces its row. Other tests only update their own fields.
      const remaining = new Set(selected({ groupId: '' }))
      const current = [...targets].filter((s) => remaining.has(s))
      finish(current, current.length !== count)
    }, 0)
    pending.set(kind, { timer, targets })
    return null
  }

  function stop() {
    for (const { timer } of pending.values()) clearTimeout(timer)
    pending.clear()
  }

  const methods = {
    [MethodServersTest]: (query) =>
      start(MethodServersTest, query, (servers, incomplete) => {
        const offline = globalThis.navigator?.onLine === false
        const results = servers.filter((s) => !measureLive(s.id, offline)).map((s) => {
          s.latency = offline ? 0 : (stubServers.find((item) => item.host === s.host)?.measured ?? -1)
          return { serverId: s.id, latency: s.latency }
        })
        const reason = offline ? ReasonTestNetworkChanged : incomplete ? ReasonTestIncomplete : undefined
        emit(EventServersTested, { results, done: true, ...(reason && { reason }) })
      }),
    [MethodServersSpeedTest]: (query) =>
      start(MethodServersSpeedTest, query, (servers) => {
        const results = servers.map((s) => {
          s.speedDown = '84.2 Mbps'
          s.speedUp = '21.7 Mbps'
          return { serverId: s.id, download: s.speedDown, upload: s.speedUp, country: s.country, error: '' }
        })
        emit(EventServersSpeedTested, { results, done: true })
      }),
    [MethodServersIPTest]: (query) =>
      start(MethodServersIPTest, query, (servers) => {
        const results = servers.map((s) => {
          s.exitIp = '203.0.113.' + (Number(s.id) % 250)
          s.exitCountry = s.country
          return { serverId: s.id, ip: s.exitIp, country: s.exitCountry, error: '' }
        })
        emit(EventServersIPTested, { results, done: true })
      }),
    [MethodServersResolve]: () => ({ resolved: 0 }),
    [MethodServersClearResults]: (query) => {
      const servers = selected(query)
      for (const s of servers) {
        for (const { targets } of pending.values()) targets.delete(s)
        measureLive(s.id, true)
        Object.assign(s, { latency: 0, speedDown: '', speedUp: '', exitIp: '', exitCountry: '' })
      }
      changed(...new Set(servers.map((s) => s.groupId)))
      return null
    },
    [MethodServersStopTests]: () => {
      stop()
      return null
    },
  } satisfies StubMethods<Test | typeof MethodServersResolve | typeof MethodServersClearResults | typeof MethodServersStopTests>

  return { methods, stop }
}
