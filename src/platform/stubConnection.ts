import {
  ConnectionIdle,
  ConnectionRunning,
  ConnectionStarting,
  ConnectionStopping,
  EventConnectionChanged,
  EventConnectionTraffic,
  EventKillSwitchChanged,
  EventNetworkChanged,
  LeakNone,
  MethodConnectionNeedsTLSConsent,
  MethodConnectionStart,
  MethodConnectionState,
  MethodConnectionStop,
  MethodKillSwitchState,
  MethodNetworkCheck,
  MethodNetworkState,
  ReasonCheckOff,
  KillSwitchConnected,
  KillSwitchOff,
  ReasonKillSwitchFailed,
  ReasonLoginBlocked,
  ReasonLoginCancelled,
  ReasonTunUnavailable,
  ReasonSpoofUnavailable,
  ReasonNoServer,
  ReasonSecretsLost,
  type ConnectionState,
  type KillSwitchState,
  type NetworkState,
  type Server,
  type GroupSettings,
  type Settings,
} from './core-types'
import type { Profile } from './profile-types'
import { stubServers } from './stubExamples'
import { lostSecrets } from './stubProfiles'
import { createStubTimer, failed, type StubEmit, type StubMethods } from './stubRpc'

type SessionMethods =
  | typeof MethodConnectionNeedsTLSConsent
  | typeof MethodConnectionStart
  | typeof MethodConnectionStop
  | typeof MethodConnectionState
  | typeof MethodNetworkCheck
  | typeof MethodNetworkState
  | typeof MethodKillSwitchState

interface Source {
  readonly settings: Settings
  readonly worker: boolean
  readonly servers: readonly Server[]
  readonly profiles: ReadonlyMap<string, Profile>
  readonly group: GroupSettings | undefined
  readonly endpointIds: string[]
}

const idle: ConnectionState = {
  state: ConnectionIdle,
  serverId: '',
  tun: false,
  systemProxy: false,
  since: 0,
  error: '',
  errorText: '',
}

const noAddress = { ip: '', ipv6: '', countryCode: '', city: '', isp: '', asn: 0 }

const noBlock: KillSwitchState = { on: false, full: false, error: '', errorText: '' }

const noCheck: NetworkState = {
  checking: false,
  direct: noAddress,
  proxy: noAddress,
  dns: [],
  leak: '',
  checkedAt: 0,
  error: '',
  errorText: '',
}

export function createStubConnection(source: Source, emit: StubEmit) {
  let connection = { ...idle }
  let afterLogin: ConnectionState | undefined
  let network = { ...noCheck }
  // The block outlives a core, as the guard process does: a new core of the stub keeps it.
  let block = { ...noBlock }
  let traffic: ReturnType<typeof setInterval> | undefined
  const networkCheck = createStubTimer()
  const transition = createStubTimer()
  const guard = createStubTimer()

  // Only the settings exercised by the UI tests. The engine owns the full comparison.
  const startInputs = () => {
    const { server, preset, tun, systemProxy, killSwitch, tunMtu, allowLan, debugLog } = source.settings
    const { group, profiles } = source
    return {
      active: {
        serverId: server,
        preset,
        tun,
        servers: [server, ...(profiles.get(server)?.chain?.servers ?? []), group?.frontProxy ?? '', group?.landingProxy ?? ''].filter(Boolean),
        endpoints: source.endpointIds,
      },
      systemProxy,
      killSwitch,
      tunMtu,
      allowLan,
      debugLog,
      serverHost: source.servers.find((s) => s.id === server)?.host,
      routeEdited: false,
      edited: false,
    }
  }
  let applied = startInputs()
  const sameSelection = () => {
    const { serverId, preset, tun } = applied.active
    return serverId === source.settings.server && preset === source.settings.preset && tun === source.settings.tun
  }
  const runningState = (state: ConnectionState): ConnectionState => {
    const { active, tunMtu, allowLan, debugLog, edited } = applied
    const required =
      edited || active.preset !== source.settings.preset || active.tun !== source.settings.tun ||
      tunMtu !== source.settings.tunMtu || allowLan !== source.settings.allowLan || debugLog !== source.settings.debugLog
    return { ...state, restartRequired: required || undefined, systemProxy: state.tun === source.settings.tun ? source.settings.systemProxy : state.systemProxy }
  }
  // Canceling a login invalidates pending callbacks without consuming a Start or Stop request ID.
  let requestId = 0
  let lastStart: number | undefined
  let serial = 0
  const setConnection = (next: ConnectionState, announce = true) => {
    transition.cancel()
    const mine = ++serial
    if (!next.login) afterLogin = undefined
    connection = { ...(next.state === ConnectionRunning ? runningState(next) : next), requestId: requestId || undefined }
    clearInterval(traffic)
    traffic = undefined
    if (next.state === ConnectionRunning) {
      let total = 0
      let tick = 0
      traffic = setInterval(() => {
        const download = Math.round(1_300_000 * (1 + 0.4 * Math.sin(tick++ / 2)))
        total += download
        emit(EventConnectionTraffic, { upload: Math.round(download / 11), download, totalUpload: total / 10, totalDownload: total })
      }, 1000)
    }
    if (announce) emit(EventConnectionChanged, { ...connection })
    return mine
  }
  const refreshConnection = (edited = false) => {
    if (connection.state !== ConnectionStarting && connection.state !== ConnectionRunning) return
    applied.edited ||= edited
    if (connection.state === ConnectionStarting) {
      const login = connection.login || source.profiles.get(applied.active.serverId)?.openconnect?.saml
      if (login && (!sameSelection() || applied.systemProxy !== source.settings.systemProxy || applied.killSwitch !== source.settings.killSwitch)) {
        setConnection({ ...idle, error: ReasonLoginCancelled })
      }
      return
    }
    const next = runningState(connection)
    if (connection.restartRequired === next.restartRequired && connection.systemProxy === next.systemProxy) return
    connection = next
    emit(EventConnectionChanged, { ...connection })
  }
  // Like the engine: a check after each start and stop while the user keeps it on.
  const checkNetwork = (): NetworkState => {
    network = { ...network, checking: true }
    networkCheck.schedule(() => {
      const connected = connection.state === ConnectionRunning
      // Documentation addresses: the stub asks no outside service.
      network = {
        ...noCheck,
        direct: { ip: '203.0.113.5', ipv6: '', countryCode: 'RU', city: 'Moscow', isp: 'Home Telecom', asn: 64500 },
        proxy: connected
          ? {
              ip: '198.51.100.24',
              ipv6: source.settings.ipv6 ? '2001:db8:4000:5f:580:44c1:19ff:fe43' : '',
              countryCode: 'DE',
              city: 'Frankfurt am Main',
              isp: 'Example Hosting',
              asn: 64501,
            }
          : noAddress,
        dns: connected ? [{ ip: '192.0.2.53', countryCode: 'DE', city: '', isp: 'Example DNS', asn: 64510, home: false }] : [],
        leak: connected ? LeakNone : '',
        checkedAt: Date.now(),
      }
      emit(EventNetworkChanged, { ...network })
    })
    emit(EventNetworkChanged, { ...network })
    return { ...network }
  }
  function clearNetwork() {
    networkCheck.cancel()
    network = { ...noCheck }
  }

  const setBlock = (next: KillSwitchState) => {
    if (
      next.on === block.on &&
      next.activating === block.activating &&
      next.guardUnknown === block.guardUnknown &&
      next.full === block.full &&
      next.tunnel === block.tunnel &&
      next.error === block.error &&
      next.errorText === block.errorText
    ) {
      return
    }
    block = { ...next }
    emit(EventKillSwitchChanged, { ...block })
  }
  const arm = (tun: boolean): boolean => {
    if (tun && !source.worker) {
      setBlock({ ...noBlock, error: ReasonKillSwitchFailed, errorText: 'no active network worker' })
      return false
    }
    setBlock({ ...noBlock, on: true, tunnel: tun || undefined })
    return true
  }
  const disarm = () => setBlock({ ...noBlock })
  const syncBlock = () => {
    if (source.settings.killSwitch === KillSwitchOff) disarm()
    else if (connection.state === ConnectionIdle && block.on && source.worker && source.settings.tun) {
      setBlock({ ...noBlock, on: true, full: true })
    } else if (connection.state === ConnectionRunning || block.on) arm(connection.tun)
  }

  // Like the engine, a start or stop answers at once and settles a moment later; the latest request wins.
  const requestConnection = (initial: ConnectionState, next: () => ConnectionState) => {
    requestId++
    if (initial.state === ConnectionStarting) lastStart = requestId
    const mine = setConnection(initial, initial.state !== ConnectionIdle)
    if (mine !== serial) return { ...connection }
    transition.schedule(() => {
      if (mine !== serial) return
      const state = next()
      if (mine !== serial) return
      const current = setConnection(state)
      if (current === serial && source.settings.checkIp) checkNetwork()
    })
    return { ...connection }
  }
  const methods: StubMethods<SessionMethods> = {
    [MethodConnectionNeedsTLSConsent]: () => !!source.settings.server && source.settings.spoofDefault,
    [MethodConnectionStart]: (params) => {
      const target = params?.target
      if (target) {
        if (target.requestId !== requestId || lastStart !== requestId) return { ...connection }
        if (target.server !== source.settings.server || target.preset !== source.settings.preset ||
          target.tun !== source.settings.tun || target.systemProxy !== source.settings.systemProxy) return { ...connection }
        if ((connection.state === ConnectionStarting || connection.state === ConnectionRunning) && sameSelection()) return { ...connection }
      }
      if (connection.state === ConnectionRunning && !connection.tun && source.settings.tun && !source.worker) {
        throw failed(ReasonTunUnavailable, 'TUN requires the network worker')
      }
      const approval = params?.withoutSpoof
      if (approval && (approval.requestId !== requestId || approval.server !== source.settings.server ||
        approval.preset !== source.settings.preset || approval.tun !== source.settings.tun ||
        approval.systemProxy !== source.settings.systemProxy)) return { ...connection }
      if (!approval && source.settings.server && source.settings.spoofDefault) {
        throw failed(ReasonSpoofUnavailable, 'confirmation required to connect without TLS spoofing')
      }
      applied = startInputs()
      const { active } = applied
      const { serverId, preset, tun } = active
      return requestConnection({ ...idle, state: ConnectionStarting, preset }, () => {
        const chosen = source.servers.find((s) => s.id === serverId)
        if (!chosen) return { ...idle, error: ReasonNoServer, errorText: 'no server is chosen' }
        if (chosen.need?.length) return { ...idle, error: ReasonSecretsLost, errorText: lostSecrets(chosen).message }
        if (tun && !source.worker) {
          return { ...idle, error: ReasonTunUnavailable, errorText: 'TUN requires the network worker' }
        }
        const running: ConnectionState = {
          ...idle,
          ...active,
          state: ConnectionRunning,
          since: Date.now(),
        }
        const profile = source.profiles.get(serverId)
        if (profile?.openconnect?.saml) {
          if (block.guardUnknown || (tun && block.on)) {
            return { ...idle, error: ReasonLoginBlocked }
          }
          afterLogin = running
          const host = profile.server.includes(':') ? `[${profile.server}]` : profile.server
          const beforeBlock = tun && source.settings.killSwitch === KillSwitchConnected
          const login = { id: String(serial), gateway: `${host}:${profile.server_port}`, opened: false, beforeBlock }
          return { ...idle, state: ConnectionStarting, preset, login }
        }
        if (source.settings.killSwitch !== KillSwitchOff) arm(tun)
        return running
      })
    },
    [MethodConnectionStop]: () => {
      const initial = connection.state === ConnectionIdle
        ? connection
        : { ...connection, state: ConnectionStopping, login: undefined, restartRequired: undefined, liveLatency: undefined }
      return requestConnection(initial, () => {
        disarm()
        return idle
      })
    },
    [MethodConnectionState]: () => ({ ...connection }),
    [MethodNetworkCheck]: () => {
      if (!source.settings.checkIp) throw failed(ReasonCheckOff, 'the IP and DNS check is turned off')
      return checkNetwork()
    },
    [MethodNetworkState]: () => ({ ...network }),
    [MethodKillSwitchState]: () => ({ ...block }),
  }

  return {
    methods,
    get connection() { return connection },
    get active() { return applied.active },
    serversEdited(ids: string[]) {
      if (!ids.some((id) => applied.active.servers.includes(id))) return
      applied.routeEdited = true
      refreshConnection(true)
    },
    measureLive(id: string, clear: boolean): boolean {
      if (connection.state !== ConnectionRunning || !applied.routeEdited || connection.serverId !== id) return false
      connection.liveLatency = clear ? undefined : (stubServers.find((s) => s.host === applied.serverHost)?.measured ?? -1)
      emit(EventConnectionChanged, { ...connection })
      return true
    },
    get guardUnknown() { return !!block.guardUnknown },
    get needsStop() { return connection.state !== ConnectionIdle || block.on || !!block.activating || !!block.guardUnknown },
    loseGuard() { setBlock({ ...noBlock, guardUnknown: true, error: ReasonKillSwitchFailed }) },
    refresh: refreshConnection,
    settingsChanged(previous: Settings) {
      refreshConnection()
      const { settings } = source
      if (previous.killSwitch !== settings.killSwitch) guard.schedule(syncBlock)
      if (previous.checkIp === settings.checkIp) return
      if (settings.checkIp) checkNetwork()
      else {
        clearNetwork()
        emit(EventNetworkChanged, { ...network })
      }
    },
    restart() {
      guard.cancel()
      clearNetwork()
      requestId = 0
      lastStart = undefined
      setConnection(idle)
    },
    syncBlock,
    disarm,
    stop() {
      requestId++
      setConnection(idle)
      disarm()
    },
    browserLogin(id: string, allow: boolean) {
      if (!afterLogin || connection.login?.id !== id) return
      const mine = serial
      if (allow && source.settings.killSwitch !== KillSwitchOff && !arm(afterLogin.tun)) return
      if (mine !== serial) return
      setConnection(allow ? { ...afterLogin, since: Date.now() } : { ...idle, error: ReasonLoginCancelled })
    },
  }
}
