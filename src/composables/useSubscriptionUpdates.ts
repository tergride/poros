import { useI18n } from 'vue-i18n'

import { useReason } from '@/composables/useReason'
import { type Group, GroupManual, MethodSubscriptionsUpdate } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

/** One update per subscription, including when moving between views or using a shortcut. */
export function useSubscriptionUpdates() {
  const ui = useUiStore()
  const core = useCoreStore()
  const reason = useReason()
  const { t } = useI18n()

  async function updateGroup(group: Group): Promise<void> {
    const active = ui.updatingGroups
    if (!core.ready || core.profileBlocked || active.has(group.id)) return
    const generation = core.generation
    const current = () => generation === core.generation && active === ui.updatingGroups
    active.add(group.id)
    if (!ui.subscriptionBatch) ui.notice = null
    try {
      const { added, removed, changed } = await core.core().call(MethodSubscriptionsUpdate, { id: group.id })
      if (current() && core.settings?.showChanges && ui.notice?.tone !== 'warn') {
        ui.notice = { tone: 'info', text: t('list.updated', { added, removed, changed }) }
      }
    } catch (error) {
      if (current()) ui.notice = { tone: 'warn', text: t('list.failed', { name: group.name, reason: reason(error) }) }
    } finally {
      active.delete(group.id)
    }
  }

  async function updateAll(): Promise<void> {
    if (!core.ready || core.profileBlocked || ui.subscriptionBatch) return
    const generation = core.generation
    const groups = core.groups.filter((g) => g.kind !== GroupManual && !g.need?.length && !ui.updatingGroups.has(g.id))
    if (!groups.length) return
    ui.notice = null
    ui.subscriptionBatch = { current: 0, total: groups.length }
    const batch = ui.subscriptionBatch
    try {
      for (const group of groups) {
        if (core.generation !== generation || ui.subscriptionBatch !== batch) break
        batch.current++
        await updateGroup(group)
      }
    } finally {
      if (ui.subscriptionBatch === batch) ui.subscriptionBatch = null
    }
  }

  return { updateGroup, updateAll }
}
