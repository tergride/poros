import { normalizedProfile } from '@/lib/profileForm'

import type { Group, Server, ServersQuery, SkipReason, SubscriptionUpdate, GroupSettings } from './core-types'
import {
  CoreSingBox,
  EventServersChanged,
  EventGroupsChanged,
  GroupManual,
  GroupSubscription,
  MethodGroupsAdd,
  MethodGroupsConfigure,
  MethodGroupsList,
  MethodGroupsRemove,
  MethodGroupsRename,
  MethodLinksParse,
  MethodServersAdd,
  MethodServersCheck,
  MethodServersClone,
  MethodServersDeepLinks,
  MethodServersExport,
  MethodServersForms,
  MethodServersGet,
  MethodServersLinks,
  MethodServersList,
  MethodServersMove,
  MethodServersRemove,
  MethodServersSave,
  MethodServersClean,
  MethodServersResetTraffic,
  MethodSubscriptionsAdd,
  MethodSubscriptionsReveal,
  MethodSubscriptionsUpdate,
  ReasonDuplicate,
  LinkSubscription,
  ReasonInvalidURL,
  ReasonInvalidValue,
  ReasonNoServers,
  ReasonNotFound,
  ReasonNotManual,
  ReasonSecretsLost,
  ReasonServerUnsupported,
  ReasonSingleServer,
  ReasonSubscriptionURL,
  SignInCA,
  SignInCert,
  SignInKey,
} from './core-types'
import type { Profile } from './profile-types'
import type { StoredGroup, StubBackup } from './stubBackup'
import { partKey, readOpenVPN } from './stubEndpoints'
import { noGroupSettings, stubServers } from './stubExamples'
import { createStubMeasurements } from './stubMeasurements'
import {
  checkProfile, encodeBase64, forms, lostSecrets, parseOutsideLink,
  readShareLink, serverOf, stillLost, writeShareLink,
} from './stubProfiles'
import { failed, type StubEmit, type StubMethods } from './stubRpc'

interface CatalogHost {
  readonly selected: string
  nextId(): string
  select(server: string, announce: () => void): void
  edited(ids: string[]): void
  measureLive(id: string, clear: boolean): boolean
}

function routeChanged(a: GroupSettings, b: GroupSettings): boolean {
  return a.serverAddress !== b.serverAddress || a.frontProxy !== b.frontProxy || a.landingProxy !== b.landingProxy
}

export function createStubCatalog(host: CatalogHost, emit: StubEmit) {
  let groups: StoredGroup[] = []
  let servers: Server[] = []
  // The whole profile of each server, for servers.get; subscriptions bring theirs from stubServers.
  const profiles = new Map<string, Profile>()

  // As core/engine/groups.go: subscriptions first, each kind in the order it was added; each counts its servers.
  const groupView = ({ url, ...group }: StoredGroup): Group => ({
    ...group,
    settings: { ...group.settings },
    host: url ? subscriptionHost(url) : '',
    servers: servers.filter((s) => s.groupId === group.id).length,
  })
  const orderedGroups = () =>
    [...groups].sort((a, b) => Number(a.kind === GroupManual) - Number(b.kind === GroupManual) || a.addedAt - b.addedAt)
  const groupList = (): Group[] => orderedGroups().map(groupView)
  function selected({ groupId, ids }: ServersQuery): Server[] {
    const picked = ids?.length ? new Set(ids) : undefined
    const order = new Map(orderedGroups().map((group, i) => [group.id, i]))
    return servers
      .filter((s) => picked ? picked.has(s.id) : groupId === '' || s.groupId === groupId)
      .sort((a, b) => order.get(a.groupId)! - order.get(b.groupId)!)
  }
  const changed = (...ids: string[]) => {
    emit(EventGroupsChanged, groupList())
    for (const groupId of ids) emit(EventServersChanged, { groupId })
  }
  const measurements = createStubMeasurements(selected, changed, emit, host.measureLive)
  const find = (id: string) => {
    const group = groups.find((g) => g.id === id)
    if (!group) throw failed(ReasonNotFound, `there is no group "${id}"`)
    return group
  }
  const manual = (id: string) => {
    const group = find(id)
    if (group.kind !== GroupManual) throw failed(ReasonNotManual, `servers go only to a group of the user's, and "${id}" is a subscription`)
    return group
  }
  const newGroup = (name: string): StoredGroup => ({
    id: host.nextId(),
    kind: GroupManual,
    name,
    url: '',
    addedAt: Date.now(),
    updatedAt: 0,
    servers: 0,
    skipped: 0,
    upload: 0,
    download: 0,
    total: 0,
    expire: 0,
    webPageUrl: '',
    supportUrl: '',
    announce: '',
    error: '',
    errorText: '',
    settings: { ...noGroupSettings },
  })
  function manualTarget(groupId: string, name = ''): StoredGroup {
    if (groupId && name) throw failed(ReasonInvalidValue, 'choose one destination group')
    if (groupId) return manual(groupId)
    if (!name.trim()) throw failed(ReasonInvalidValue, 'a group needs a name')
    return newGroup(name.trim())
  }
  const addServer = (p: Profile, groupId: string, after = -1): Server => {
    const server = serverOf(p, host.nextId(), groupId)
    profiles.set(server.id, p)
    servers = after < 0 ? [...servers, server] : [...servers.slice(0, after + 1), server, ...servers.slice(after + 1)]
    return server
  }
  const findServer = (id: string) => {
    const server = servers.find((s) => s.id === id)
    if (!server) throw failed(ReasonNotFound, `there is no server "${id}"`)
    return server
  }
  // As the core: a server that waits for its secrets gives no link and no config.
  const withSecrets = (id: string) => {
    const server = findServer(id)
    if (server.need?.length) throw lostSecrets(server)
    return server
  }
  const chosenGroup = () => servers.find((s) => s.id === host.selected)?.groupId ?? ''

  const noChanges = (group: StoredGroup): SubscriptionUpdate => ({
    group: groupView(group),
    added: 0,
    removed: 0,
    changed: 0,
    addedNames: [],
    removedNames: [],
    skips: [],
  })
  function subscriptionHost(link: string): string {
    try {
      const parsed = new URL(link)
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') throw new Error()
      return parsed.hostname.replace(/^\[|\]$/g, '')
    } catch {
      if (/^[a-z][a-z0-9+.-]*:\/\/\S/i.test(link)) {
        throw failed(ReasonSingleServer, 'this is a link to one server, not a subscription')
      }
      throw failed(ReasonInvalidURL, 'a subscription link starts with http:// or https://')
    }
  }

  function subscription(id: string): StoredGroup {
    const group = find(id)
    if (group.kind === GroupManual) throw failed(ReasonInvalidValue, 'the group is not a subscription')
    if (group.need?.length || !group.url) throw failed(ReasonSecretsLost, 'the subscription link is unavailable')
    return group
  }

  function copyServer(server: Server, target: string, after = -1): Server {
    const copy = addServer(structuredClone(profiles.get(server.id)!), target, after)
    if (server.need) copy.need = [...server.need]
    return copy
  }

  function remove(gone: Server[], removedGroup?: string) {
    if (!gone.length && !removedGroup) return
    const preferred = chosenGroup()
    const ids = new Set(gone.map((s) => s.id))
    const touched = new Set(gone.map((s) => s.groupId))
    if (removedGroup) {
      groups = groups.filter((g) => g.id !== removedGroup)
      touched.add(removedGroup)
    }
    servers = servers.filter((s) => !ids.has(s.id))
    for (const id of ids) profiles.delete(id)

    // A catalog listener can read settings immediately, before the next event.
    let selected = host.selected
    if (ids.has(selected)) {
      const first = new Map<string, string>()
      for (const s of servers) if (!first.has(s.groupId)) first.set(s.groupId, s.id)
      const fallback = groupList().find((group) => first.has(group.id))
      selected = first.get(preferred) ?? (fallback && first.get(fallback.id)) ?? ''
    }
    host.select(selected, () => changed(...touched))
    host.edited([...ids])
  }

  const methods = {
    ...measurements.methods,
    [MethodGroupsList]: () => groupList(),
    [MethodGroupsAdd]: ({ name }) => {
      const group = manualTarget('', name)
      groups.push(group)
      changed()
      return groupList().find((g) => g.id === group.id)!
    },
    [MethodGroupsRename]: ({ id, name }) => {
      const group = find(id)
      if (!name.trim() && group.kind === GroupManual) throw failed(ReasonInvalidValue, 'a group needs a name')
      const renamed = { ...group, name: name.trim() || new URL(group.url).hostname }
      groups = groups.map((g) => (g.id === id ? renamed : g))
      changed()
      return groupList().find((g) => g.id === id)!
    },
    [MethodGroupsConfigure]: ({ id, name, url, settings }) => {
      const group = find(id)
      if (name !== undefined && !name.trim() && group.kind === GroupManual) throw failed(ReasonInvalidValue, 'a group needs a name')
      if (group.kind === GroupManual && url) throw failed(ReasonInvalidValue, "a group of the user's has no URL")
      if (settings.frontProxy && settings.frontProxy === settings.landingProxy) {
        throw failed(ReasonInvalidValue, 'the front and the landing proxy are two servers')
      }
      if ((settings.removeUnavailable || settings.sortByLatency) && !settings.test) {
        throw failed(ReasonInvalidValue, 'removing unavailable servers and sorting by delay go by the test after the update')
      }
      const link = url.trim()
      if (link && link !== group.url) {
        subscriptionHost(link)
        if (groups.some((g) => g.url === link)) throw failed(ReasonDuplicate, 'this subscription is already added')
      }
      // A link typed in again is no longer lost.
      const { need, ...kept } = group
      const configured = { ...kept, ...(link ? { url: link } : { need }), settings: { ...settings } }
      if (name !== undefined) configured.name = name.trim() || (configured.url ? subscriptionHost(configured.url) : group.name)
      groups = groups.map((g) => (g.id === id ? configured : g))
      changed(id)
      if (routeChanged(group.settings, settings)) {
        host.edited(servers.filter((s) => s.groupId === id).map((s) => s.id))
      }
      return groupList().find((g) => g.id === id)!
    },
    [MethodGroupsRemove]: ({ id }) => {
      find(id)
      remove(servers.filter((s) => s.groupId === id), id)
      return null
    },
    [MethodSubscriptionsAdd]: ({ url, name, selectIfEmpty }) => {
      const link = url.trim()
      const hostname = subscriptionHost(link)
      if (groups.some((g) => g.url === link)) throw failed(ReasonDuplicate, 'this subscription is already added')
      const now = Date.now()
      const sub: StoredGroup = {
        ...newGroup(name.trim() || hostname),
        kind: GroupSubscription,
        url: link,
        addedAt: now,
        updatedAt: now,
        upload: 20_000_000_000,
        download: 18_200_000_000,
        total: 100_000_000_000,
        expire: now + 35 * 24 * 3600 * 1000,
      }
      groups = [...groups, sub]
      const added = stubServers.map(({ measured: _, ...s }) =>
        addServer({ type: s.protocol, name: s.name, server: s.host, server_port: s.port, [s.protocol]: {} }, sub.id),
      )
      const selected = selectIfEmpty && !host.selected && added[0] ? added[0].id : host.selected
      host.select(selected, () => changed(sub.id))
      return { ...noChanges(sub), added: added.length, addedNames: added.map((s) => s.name) }
    },
    [MethodSubscriptionsReveal]: ({ id }) => ({ url: subscription(id).url }),
    [MethodSubscriptionsUpdate]: ({ id }) => {
      const group = subscription(id)
      const sub = { ...group, updatedAt: Date.now() }
      groups = groups.map((g) => (g.id === id ? sub : g))
      // The provider brings its servers whole, their secrets with them.
      servers = servers.map((server) => {
        if (server.groupId !== id) return server
        const { need: _, ...updated } = server
        return updated
      })
      changed(id)
      return noChanges(sub)
    },
    [MethodServersList]: (query) => selected(query).map((s) => ({ ...s })),
    [MethodServersAdd]: ({ groupId, newGroup: newName, text }) => {
      const body = text.trim()
      if (/^https?:\/\/[^\s:@/]+(\/\S*)?$/i.test(body)) throw failed(ReasonSubscriptionURL, "this is a subscription's link: add it as a subscription")
      const ovpn = readOpenVPN(body)
      if (ovpn?.need.some((name) => [SignInCA, SignInCert, SignInKey].includes(name))) return { group: groupList()[0]!, ids: [], skips: [], draft: ovpn.profile }
      const lines = body.split('\n').map((line) => line.trim()).filter((line) => line && !line.startsWith('#'))
      const read = lines.map(readShareLink)
      const found = read.filter((p): p is Profile => p !== null)
      if (found.length === 0) throw failed(ReasonNoServers, 'the text holds no servers')
      const group = manualTarget(groupId, groupId ? '' : newName)
      if (!groupId) groups.push(group)
      const ids = found.map((p) => addServer(p, group.id).id)
      const broken = read.length - found.length
      const skips: SkipReason[] = broken ? [{ reason: 'the link could not be read', unsupported: false, count: broken, names: [] }] : []
      changed(group.id)
      return { group: groupList().find((g) => g.id === group.id)!, ids, skips }
    },
    [MethodServersGet]: ({ id }) => {
      const server = findServer(id)
      return { server: { ...server }, profile: structuredClone(profiles.get(id)!) }
    },
    [MethodServersSave]: ({ id, groupId, newGroup: name, profile }) => {
      if (id && name) throw failed(ReasonInvalidValue, 'a server update cannot create a group')
      if (!forms.forms.some((f) => f.type === profile.type)) throw failed(ReasonServerUnsupported, `unknown server type "${profile.type}"`)
      const problem = checkProfile(profile).problem
      if (problem) throw failed(ReasonInvalidValue, problem.text)
      let saved: Server
      if (id) {
        const old = findServer(id)
        const need = stillLost(old.need, profile)
        const previous = profiles.get(id)
        const edited = JSON.stringify({ ...previous, name: '' }) !== JSON.stringify({ ...profile, name: '' })
        saved = { ...serverOf(profile, id, old.groupId), latency: edited ? 0 : old.latency, ...(need && { need }) }
        profiles.set(id, profile)
        servers = servers.map((s) => (s.id === id ? saved : s))
        if (edited) host.edited([saved.id])
      } else {
        const target = manualTarget(groupId, name)
        if (!groupId) groups.push(target)
        saved = addServer(profile, target.id)
      }
      changed(saved.groupId)
      return { ...saved }
    },
    [MethodServersRemove]: ({ ids }) => {
      const removed = new Set(ids)
      remove(servers.filter((s) => removed.has(s.id)))
      return null
    },
    [MethodServersClone]: ({ ids }) => {
      const sources = ids.map(findServer)
      const copies = sources.map((s) => copyServer(s, s.groupId, servers.indexOf(s)))
      if (copies.length) changed(...new Set(copies.map((s) => s.groupId)))
      return { ids: copies.map((s) => s.id) }
    },
    [MethodServersMove]: ({ ids, groupId, newGroup: name }) => {
      if (name && !ids.length) throw failed(ReasonInvalidValue, 'choose servers for the new group')
      const target = manualTarget(groupId, name)
      // Validate the entire batch before moving the first row.
      const sources = ids.map(findServer)
      for (const server of sources) {
        if (server.groupId === target.id || find(server.groupId).kind !== GroupManual) continue
        if (server.id === target.settings.frontProxy || server.id === target.settings.landingProxy) {
          throw failed(ReasonInvalidValue, 'a group proxy must belong to another group')
        }
      }
      if (!groupId) groups.push(target)
      const touched = new Set<string>()
      const edited: string[] = []
      const moved = sources.map((server) => {
        if (server.groupId === target.id) return server.id
        const origin = find(server.groupId)
        touched.add(target.id)
        if (origin.kind !== GroupManual) return copyServer(server, target.id).id
        if (routeChanged(origin.settings, target.settings)) edited.push(server.id)
        touched.add(origin.id)
        servers = [...servers.filter((s) => s.id !== server.id), { ...server, groupId: target.id }]
        return server.id
      })
      if (touched.size) changed(...touched)
      if (edited.length) host.edited(edited)
      return { ids: moved }
    },
    [MethodServersLinks]: ({ ids }) => ({ links: ids.map((id) => (withSecrets(id), writeShareLink(profiles.get(id)!))) }),
    [MethodServersDeepLinks]: ({ ids }) => ({
      links: ids.map((id) => (withSecrets(id), 'poros://add/' + encodeBase64(JSON.stringify(profiles.get(id)!)))),
    }),
    [MethodServersForms]: () => structuredClone(forms),
    [MethodServersCheck]: ({ profile }) => checkProfile(profile),
    [MethodServersExport]: ({ id }) => {
      withSecrets(id)
      const { type, server, server_port, [partKey(type)]: part } = profiles.get(id)! as unknown as Record<string, unknown> & { type: string }
      const outbound = { type, tag: 'proxy', server, server_port, ...(part as object) }
      return { core: CoreSingBox, json: JSON.stringify(outbound, null, 2) }
    },
    [MethodServersResetTraffic]: (query) => {
      const rows = selected(query)
      for (const server of rows) {
        server.upload = 0
        server.download = 0
      }
      changed(...new Set(rows.map((s) => s.groupId)))
      return null
    },
    [MethodServersClean]: ({ groupId, unavailable, insecure, duplicates }) => {
      const seen = new Set<string>()
      const gone = servers.filter((s) => {
        if (groupId && s.groupId !== groupId) return false
        if ((unavailable && s.latency < 0) || (insecure && s.security !== '')) return true
        if (!duplicates) return false
        const key = JSON.stringify([s.groupId, normalizedProfile({ ...profiles.get(s.id), name: '' })])
        if (seen.has(key)) return true
        seen.add(key)
        return false
      })
      remove(gone)
      return { ids: gone.map((s) => s.id) }
    },
    [MethodLinksParse]: ({ link }) => {
      const info = parseOutsideLink(link)
      if (info.kind !== LinkSubscription) return info
      const known = groups.find((group) => group.kind === GroupSubscription && group.url === info.url)
      return known ? { ...info, url: '', groupId: known.id } : info
    },
  } satisfies Partial<StubMethods>

  return {
    methods,
    profiles,
    get servers() { return servers },
    get selectedGroup() {
      const groupId = chosenGroup()
      return groups.find((group) => group.id === groupId)?.settings
    },
    snapshot: () => ({ groups, servers, profiles }),
    restore(file: StubBackup) {
      groups = file.groups ?? []
      servers = (file.servers ?? []).map((x) => x.server)
      profiles.clear()
      for (const x of file.servers ?? []) profiles.set(x.server.id, x.profile)
    },
    announce: () => changed(''),
    stop: measurements.stop,
  }
}
