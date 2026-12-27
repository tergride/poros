import { onScopeDispose, type Ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { useAttempt } from '@/composables/useAttempt'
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

  return (group: Group) => attempt(async () => {
    const before = ++request
    const generation = core.generation
    const current = () => before === request && core.ready && core.generation === generation &&
      (!selected || selected.value === group) && core.groups.includes(group) && hasSubscriptionLink(group)
    if (!current()) return
    try {
      const { url } = await core.core().call(MethodSubscriptionsReveal, { id: group.id })
      if (!current() || !url) return
      await appControls.copy(url)
      if (current()) ui.notice = { tone: 'info', text: t('list.copied') }
    } catch (error) {
      if (current()) throw error
    }
  })
}

/** What the profiles of the advanced mode do with the selected rows: links, copies, moves, tests and their results. */
export function useProfileActions() {
  const core = useCoreStore()
  const ui = useUiStore()
  const connect = useConnect()
  const attempt = useAttempt()
  const reason = useReason()
  const { t } = useI18n()
  const call = core.core

  const tell = (text: string) => (ui.notice = { tone: 'info', text })

  async function copy(text: string, what: string): Promise<void> {
    await appControls.copy(text)
    tell(what)
  }

  return {
    copyText: (text: string) => attempt(() => copy(text, t('list.copied'))),
    copyLinks: (ids: string[]) =>
      attempt(async () => {
        const { links } = await call().call(MethodServersLinks, { ids })
        await copy(links.join('\n'), t('profiles.copiedLinks', links.length))
      }),
    copyDeepLinks: (ids: string[]) =>
      attempt(async () => {
        const { links } = await call().call(MethodServersDeepLinks, { ids })
        await copy(links.join('\n'), t('profiles.copiedLinks', links.length))
      }),
    // One config stands alone; several come as a JSON list of them, each as its core reads it.
    exportConfigs: (ids: string[]) =>
      attempt(async () => {
        const configs = []
        for (const id of ids) configs.push(await call().call(MethodServersExport, { id }))
        const text = configs.length === 1 ? configs[0]!.json : `[\n${configs.map((c) => c.json).join(',\n')}\n]`
        await copy(text, t('profiles.copiedConfigs', configs.length))
      }),
    copyResult: (server: Server) =>
      attempt(async () => {
        const parts = [server.name]
        if (server.latency > 0) parts.push(t('ping.ms', { n: server.latency }))
        if (server.latency < 0) parts.push(t('ping.none'))
        if (server.speedDown) parts.push(`↓ ${server.speedDown}`)
        if (server.speedUp) parts.push(`↑ ${server.speedUp}`)
        if (server.exitIp) parts.push(`IP ${server.exitIp}${server.exitCountry ? ` ${server.exitCountry}` : ''}`)
        await copy(parts.join(' · '), t('profiles.copiedResult'))
      }),
    clone: (ids: string[]) => attempt(() => call().call(MethodServersClone, { ids })),
    moveTo: (ids: string[], target: ProfileTarget) =>
      attempt(async () => {
        const groupId = target.newGroup ? (await call().call(MethodGroupsAdd, { name: target.newGroup })).id : target.groupId
        await call().call(MethodServersMove, { ids, groupId })
      }),
    remove: (ids: string[]) => attempt(() => call().call(MethodServersRemove, { ids })),
    resolve: (ids: string[]) =>
      attempt(async () => {
        const { resolved } = await call().call(MethodServersResolve, { groupId: '', ids })
        tell(t('profiles.resolved', resolved))
      }),
    clearResults: (ids: string[]) => attempt(() => call().call(MethodServersClearResults, { groupId: '', ids })),
    resetTraffic: (ids: string[]) => attempt(() => call().call(MethodServersResetTraffic, { groupId: '', ids })),
    start: (id: string) => attempt(() => connect.chooseServer(id, true)),
    /**
     * Adds the servers of a text: to a new group of newGroup's name, to the group if it is the user's, else to the
     * first group of the user's, else to a new «My servers». What did not become servers is told beside the count.
     */
    addText: (text: string, group: Group | null, newGroup = '') =>
      attempt(async () => {
        const target = newGroup ? undefined : group?.kind === GroupManual ? group : core.groups.find((g) => g.kind === GroupManual)
        let added: ServersAdded
        try {
          added = await call().call(
            MethodServersAdd,
            target ? { groupId: target.id, newGroup: '', text } : { groupId: '', newGroup: newGroup || t('profiles.myServers'), text },
          )
        } catch (error) {
          ui.notice = { tone: 'warn', text: t('profiles.addFailed', { reason: reason(error) }) }
          return
        }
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
    newGroup: (name: string) => attempt(() => call().call(MethodGroupsAdd, { name })),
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
