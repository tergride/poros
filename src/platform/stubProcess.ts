import {
  CodeNotRunning,
  CodeStartFailed,
  StatusDataDamaged,
  StatusKeyUnavailable,
  type CoreClient,
  type CoreMethods,
  type ProfileAccess,
  type ProfileIssue,
  type ProtectionMode,
} from './core'
import { ReasonProfileBusy, ReasonTunUnavailable } from './core-types'
import { createCoreEvents, type ShellStatus } from './coreEvents'
import { createStubTimer, failed, type StubEmit, type StubMethods } from './stubRpc'

type Protection = ProtectionMode['mode']
type Prompt = ProfileIssue | typeof StatusDataDamaged | typeof StatusKeyUnavailable

export interface StubCore extends CoreClient {
  /** Simulate a failed open without storing an actual password in the browser. */
  failNextOpen(reason: Prompt): void
  loseGuard(): void
  windowsService(ready: boolean): void
}

export interface StubHost {
  readonly elevated: boolean
  service?: { ready: boolean; worker: boolean }
  readonly profileProtection: Protection
  emit: StubEmit
}

export interface StubEngine {
  methods: StubMethods
  readonly needsStop: boolean
  restart(stop: boolean): void
  syncBlock(): void
  loseGuard(): void
  browserLogin(id: string, allow: boolean): void
}

function unavailable() {
  return { code: CodeNotRunning, message: 'the core is not running' }
}

function rejected() {
  return { code: CodeStartFailed, message: 'unexpected core replacement' }
}

// Keep the browser's data separate from the shell that owns each launch.
export function createStubProcess(create: (host: StubHost) => StubEngine): StubCore {
  const events = createCoreEvents()
  let status = events.observe({ state: 'ready', elevated: false, generation: 1, revision: 1 }, false)
  let protection: Protection = 'plain'
  let failure: Prompt | undefined
  let required: 'profile_choice' | 'profile_locked' | typeof StatusDataDamaged | undefined
  const ready = createStubTimer()
  const host: StubHost = {
    get elevated() { return status.elevated },
    get profileProtection() { return protection },
    emit: (event, params) => events.emit(status.generation, event, params),
  }
  let engine = create(host)

  function report(next: Omit<ShellStatus, 'generation' | 'revision'>): void {
    status = { ...next, generation: status.generation + Number(next.state === 'starting'), revision: status.revision + 1 }
    events.observe(status, true)
  }

  function replace(options: { elevated?: boolean; mode?: Protection; stop?: boolean; reset?: boolean } = {}): void {
    const { elevated = false, mode, stop = false, reset = false } = options
    if (status.state === 'starting') throw rejected()
    if (host.service) host.service.worker = false
    const prompt = failure ?? (mode ? undefined : required)
    failure = undefined
    report({ state: 'starting', elevated })
    engine.restart(stop)
    ready.schedule(() => {
      if (prompt) {
        if (prompt === 'profile_choice' || prompt === StatusDataDamaged) required = prompt
        if (prompt === 'profile_locked' || prompt === 'profile_password') required = 'profile_locked'
        return report({ state: 'down', elevated: false, reason: prompt })
      }
      required = undefined
      if (reset) engine = create(host)
      if (mode) protection = mode
      engine.syncBlock()
      report({ state: 'ready', elevated })
    })
  }

  function access(request: ProfileAccess): void {
    if (request.action === 'unlock') {
      if (!request.password || (status.reason !== 'profile_locked' && status.reason !== 'profile_password')) throw rejected()
      return replace({ mode: 'password' })
    }
    const hasPassword = 'password' in request && !!request.password
    if ((request.mode === 'password') !== hasPassword) throw rejected()
    if (request.action === 'migrate') {
      if (status.reason !== 'profile_choice') throw rejected()
      return replace({ mode: request.mode })
    }
    if (status.state !== 'ready') throw rejected()
    if (!request.stop && engine.needsStop) throw failed(ReasonProfileBusy, 'the connection is active')
    replace({ mode: request.mode, stop: request.stop })
  }

  return {
    ...events.subscriptions,
    failNextOpen(reason) { failure = reason },
    loseGuard() { engine.loseGuard() },
    windowsService(ready) { host.service = { ready, worker: false } },
    status: async () => ({ ...status }),
    async call(method, ...params) {
      if (status.state !== 'ready') throw unavailable()
      const run = engine.methods[method] as (params: unknown) => CoreMethods[typeof method]['result']
      return run(params[0])
    },
    async elevate() {
      if (status.reason || host.service) throw unavailable()
      replace({ elevated: true })
    },
    async restart(options) {
      if (options?.tunnel && !host.service?.ready) throw failed(ReasonTunUnavailable, 'missing network service')
      replace()
      if (host.service) host.service.worker = !!options?.tunnel
    },
    async resetData() {
      if (status.reason !== StatusDataDamaged) throw rejected()
      replace({ mode: 'plain', stop: true, reset: true })
    },
    async profileAccess(request) { access(request) },
    async browserLogin(id, allow) {
      if (status.state !== 'ready') throw unavailable()
      engine.browserLogin(id, allow)
    },
  }
}
