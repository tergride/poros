import { onScopeDispose, type Ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { useAttempt, useProfileAttempt } from '@/composables/useAttempt'
import { useConnect } from '@/composables/useConnect'
import { useReason } from '@/composables/useReason'
import { appControls } from '@/platform'
import type { Group, Server, ServersAdded } from '@/platform/core-types'
import {
  GroupManual,
  GroupSubscription,
  MethodGroupsAdd,
  MethodServersAdd,
  MethodServersClearResults,
  MethodServersClone,
  MethodServersDeepLinks,
  MethodServersExport,
  MethodServersLinks,
  MethodServersMove,
  MethodServersRemove,
  MethodServersResetTraffic,
  MethodServersResolve,
  MethodSubscriptionsReveal,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { type ProfileTarget, useUiStore } from '@/stores/ui'

export function hasSubscriptionLink(group: Group | null | undefined): boolean {
  return group?.kind === GroupSubscription && !!group.host && !group.need?.includes('url')
}

export function useCopySubscription(selected?: Readonly<Ref<Group | null>>) {
  const core = useCoreStore()
  const ui = useUiStore()
  const attempt = useAttempt()
  const { t } = useI18n()
  let request = 0
  const cancel = () => { request++ }
  if (selected) watch(selected, cancel, { flush: 'sync' })
  onScopeDispose(cancel)

  return (group: Group) => {
    const before = ++request
    const active = core.requestGuard()
    const current = () => before === request && active() &&
      (!selected || selected.value === group) && core.groups.includes(group) && hasSubscriptionLink(group)
    return attempt(async () => {
      if (!current()) return
      const { url } = await core.core().call(MethodSubscriptionsReveal, { id: group.id })
      if (!current() || !url) return
      await appControls.copy(url)
      if (current()) ui.notice = { tone: 'info', text: t('list.copied') }
    }, current)
  }
}

/** What the profiles of the advanced mode do with the selected rows: links, copies, moves, tests and their results. */
export function useProfileActions() {
  const core = useCoreStore()
  const ui = useUiStore()
  const connect = useConnect()
  const attempt = useAttempt()
  const run = useProfileAttempt()
  const reason = useReason()
  const { t } = useI18n()
  const client = core.core

  const tell = (text: string) => (ui.notice = { tone: 'info', text })

  async function copy(current: () => boolean, text: string, what: string): Promise<void> {
    if (!current()) return
    await appControls.copy(text)
    if (current()) tell(what)
  }

  function copyLinks(method: typeof MethodServersLinks | typeof MethodServersDeepLinks, ids: string[]) {
    return run(async (current) => {
      const { links } = await client().call(method, { ids })
      await copy(current, links.join('\n'), t('profiles.copiedLinks', links.length))
    })
  }

  return {
    copyText: (text: string) => run((current) => copy(current, text, t('list.copied'))),
    copyLinks: (ids: string[]) => copyLinks(MethodServersLinks, ids),
    copyDeepLinks: (ids: string[]) => copyLinks(MethodServersDeepLinks, ids),
    // One config stands alone; several come as a JSON list of them, each as its core reads it.
    exportConfigs: (ids: string[]) =>
      run(async (current) => {
        const configs = []
        for (const id of ids) {
          configs.push(await client().call(MethodServersExport, { id }))
          if (!current()) return
        }
        const text = configs.length === 1 ? configs[0]!.json : `[\n${configs.map((c) => c.json).join(',\n')}\n]`
        await copy(current, text, t('profiles.copiedConfigs', configs.length))
      }),
    copyResult: (server: Server) =>
      run(async (current) => {
        const parts = [server.name]
        if (server.latency > 0) parts.push(t('ping.ms', { n: server.latency }))
        if (server.latency < 0) parts.push(t('ping.none'))
        if (server.speedDown) parts.push(`↓ ${server.speedDown}`)
        if (server.speedUp) parts.push(`↑ ${server.speedUp}`)
        if (server.exitIp) parts.push(`IP ${server.exitIp}${server.exitCountry ? ` ${server.exitCountry}` : ''}`)
        await copy(current, parts.join(' · '), t('profiles.copiedResult'))
      }),
    clone: (ids: string[]) => run(() => client().call(MethodServersClone, { ids })),
    moveTo: (ids: string[], target: ProfileTarget) =>
      run(async (current) => {
        const groupId = target.newGroup ? (await client().call(MethodGroupsAdd, { name: target.newGroup })).id : target.groupId
        if (current()) await client().call(MethodServersMove, { ids, groupId })
      }),
    remove: (ids: string[]) => run(() => client().call(MethodServersRemove, { ids })),
    resolve: (ids: string[]) =>
      run(async (current) => {
        const { resolved } = await client().call(MethodServersResolve, { groupId: '', ids })
        if (current()) tell(t('profiles.resolved', resolved))
      }),
    clearResults: (ids: string[]) => run(() => client().call(MethodServersClearResults, { groupId: '', ids })),
    resetTraffic: (ids: string[]) => run(() => client().call(MethodServersResetTraffic, { groupId: '', ids })),
    start: (id: string) => attempt(() => connect.chooseServer(id, true)),
    /**
     * Adds the servers of a text: to a new group of newGroup's name, to the group if it is the user's, else to the
     * first group of the user's, else to a new «My servers». What did not become servers is told beside the count.
     */
    addText: (text: string, group: Group | null, newGroup = '') =>
      run(async (current) => {
        const target = newGroup ? undefined : group?.kind === GroupManual ? group : core.groups.find((g) => g.kind === GroupManual)
        let added: ServersAdded
        try {
          added = await client().call(
            MethodServersAdd,
            target ? { groupId: target.id, newGroup: '', text } : { groupId: '', newGroup: newGroup || t('profiles.myServers'), text },
          )
        } catch (error) {
          if (current()) ui.notice = { tone: 'warn', text: t('profiles.addFailed', { reason: reason(error) }) }
          return
        }
        if (!current()) return
        // An .ovpn with its keys in files of their own opens in the editor, where they are chosen.
        if (added.draft) {
          const into = target ? { groupId: target.id, newGroup: '' } : { groupId: '', newGroup: newGroup || t('profiles.myServers') }
          if (!ui.profileEdit) ui.profileEdit = { id: '', profile: added.draft, target: into }
          tell(t('profiles.ovpnFiles'))
          return
        }
        const skipped = added.skips.reduce((sum, skip) => sum + skip.count, 0)
        tell(skipped ? t('profiles.addedSkipped', { added: t('servers.count', added.ids.length), skipped }) : t('profiles.added', { added: t('servers.count', added.ids.length) }))
      }),
    newGroup: (name: string) => run(() => client().call(MethodGroupsAdd, { name })),
    /** Opens the editor on a server. */
    edit: (id: string) => {
      ui.profileEdit = { id, profile: null, target: { groupId: '', newGroup: '' } }
    },
    /** Opens «New profile» for a group of the user's: the given one, else the first, else a new «My servers». */
    newProfile: (group: Group | null) => {
      const target = group?.kind === GroupManual ? group : core.groups.find((g) => g.kind === GroupManual)
      ui.profilePicker = target ? { groupId: target.id, newGroup: '' } : { groupId: '', newGroup: t('profiles.myServers') }
    },
  }
}
