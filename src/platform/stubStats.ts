import {
  ConnectionRunning,
  MethodConnectionsClose,
  MethodConnectionsList,
  MethodLogsGet,
  MethodStatsNow,
  MethodStatsTraffic,
  ReasonInvalidValue,
  ReasonNotFound,
  type ConnectionState,
  type Server,
} from './core-types'
import { stubConnections, stubLog } from './stubExamples'
import { failed, type StubMethods } from './stubRpc'

type StatsMethods =
  | typeof MethodConnectionsList
  | typeof MethodConnectionsClose
  | typeof MethodStatsNow
  | typeof MethodStatsTraffic
  | typeof MethodLogsGet

export function createStubStats(
  session: () => ConnectionState,
  tracking: () => boolean,
  catalog: () => Server[],
): StubMethods<StatsMethods> {
  const closedConnections = new Set<string>()
  const startedAt = Date.now()
  return {
    // Sample connections, their bytes growing with the time since the start.
    [MethodConnectionsList]: () => {
      const connection = session()
      if (connection.state !== ConnectionRunning || !tracking()) return { connections: [], tracked: false }
      const seconds = (Date.now() - connection.since) / 1000
      return {
        tracked: true,
        connections: stubConnections
          .filter((c) => !closedConnections.has(c.id))
          .map((c) => ({ ...c, start: connection.since + c.start, upload: Math.round(c.upload * (1 + seconds)), download: Math.round(c.download * (1 + seconds)) })),
      }
    },
    [MethodStatsNow]: () => {
      const connection = session()
      const running = connection.state === ConnectionRunning
      const open = running && tracking() ? stubConnections.filter((c) => !closedConnections.has(c.id)) : []
      return {
        core: running ? 'sing-box stub' : '',
        memory: 88 << 20,
        uptime: Date.now() - startedAt,
        databases: 2_200_000,
        online: true,
        network: 'Ethernet',
        throughServer: open.filter((c) => c.outbound === 'proxy').length,
        direct: open.filter((c) => c.outbound === 'direct').length,
        other: 0,
        nextSubscriptionUpdate: startedAt + (3 * 60 + 40) * 60_000,
      }
    },
    // A sample history, its days for the hours asked.
    [MethodStatsTraffic]: ({ hours }) => {
      if (!Number.isInteger(hours) || hours < 1 || hours > 2160) throw failed(ReasonInvalidValue, `hours must be from 1 to 2160, not ${hours}`)
      const days = Math.max(1, hours / 24)
      const of = (key: string, download: number, upload: number) => ({ key, download: download * days, upload: upload * days })
      return {
        profiles: catalog().slice(0, 3).map((s, i) => of(s.id, [11_200, 5_100, 1_900][i]! * 2 ** 20, [1_200, 480, 210][i]! * 2 ** 20)),
        apps: [of('chrome.exe', 9_400 * 2 ** 20, 820 * 2 ** 20), of('steam.exe', 6_700 * 2 ** 20, 90 * 2 ** 20), of('telegram.exe', 1_100 * 2 ** 20, 300 * 2 ** 20)],
      }
    },
    [MethodConnectionsClose]: ({ id }) => {
      if (id && (!stubConnections.some((c) => c.id === id) || closedConnections.has(id))) throw failed(ReasonNotFound, `there is no connection "${id}"`)
      for (const c of stubConnections) if (!id || c.id === id) closedConnections.add(c.id)
      return null
    },
    // The stub's byte of the log is the number of its lines.
    [MethodLogsGet]: ({ after }) => {
      const reset = after > stubLog.length
      return { lines: stubLog.slice(reset || after === 0 ? 0 : after), next: stubLog.length, reset }
    },
  }
}
