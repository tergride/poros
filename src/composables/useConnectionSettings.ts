import { ref, watch } from 'vue'

import { type ConnectionMode, connectionMode, modeSettings } from '@/lib/connectionMode'
import type { SettingsPatch } from '@/platform/core'
import type { ConnectionTarget, SettingsView } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

type ConnectionPatch = Pick<SettingsPatch, 'server' | 'preset' | 'tun' | 'systemProxy' | 'killSwitch'>
type Change = ConnectionPatch | ((settings: SettingsView) => ConnectionPatch | undefined)
export type ConnectionChoice = { server: string } | { preset: string } | { mode: ConnectionMode }

/** Serialize connection choices in the current core without delaying Stop. */
export function useConnectionSettings() {
  const core = useCoreStore()
  let pending: Promise<SettingsView | undefined> | undefined

  // Returning to a previous selection never revives an earlier confirmation.
  const selectionRevision = ref(0)
  watch([
    () => core.settings?.server, () => core.settings?.preset,
    () => core.settings?.tun, () => core.settings?.systemProxy, () => core.settings?.killSwitch,
  ], () => { selectionRevision.value++ }, { flush: 'sync' })
  watch(() => core.generation, () => { pending = undefined }, { flush: 'sync' })

  function selectionGuard() {
    const revision = selectionRevision.value
    return () => revision === selectionRevision.value
  }

  async function save(change: Change, selected = () => true, approved?: () => boolean): Promise<SettingsView | undefined> {
    const current = core.requestGuard()
    const previous = pending
    async function apply() {
      if (previous) await previous.catch(() => undefined)
      // Applying the patch can itself advance the selection revision.
      if (!current() || !selected() || !core.settings || (approved && !approved())) return
      const patch = typeof change === 'function' ? change(core.settings) : change
      return patch ? core.updateSettings(patch) : core.settings
    }
    const write = apply()
    pending = write
    try {
      const saved = await write
      return current() && selected() ? saved : undefined
    } catch (error) {
      if (current() && selected()) throw error
      return undefined
    } finally {
      if (pending === write) pending = undefined
    }
  }

  function select(choice: ConnectionChoice, selected: () => boolean, approved?: () => boolean) {
    // Compare with the last completed write even if the UI still shows this choice.
    return save((settings) => {
      if ('mode' in choice) return connectionMode(settings) === choice.mode ? undefined : modeSettings(choice.mode)
      const changed = 'server' in choice ? settings.server !== choice.server : settings.preset !== choice.preset
      return changed ? choice : undefined
    }, selected, approved)
  }

  function switchTarget(requestId: number | undefined, settings: SettingsView): ConnectionTarget | undefined {
    if (requestId === undefined) return
    const { server, preset, tun, systemProxy } = settings
    return { requestId, server, preset, tun, systemProxy }
  }

  function sameRoute(target?: ConnectionTarget): boolean {
    return !target || (target.server === core.settings?.server && target.preset === core.settings?.preset)
  }

  function canContinue(target?: ConnectionTarget): boolean {
    return sameRoute(target) && (!target || target.requestId === (core.connection.requestId ?? 0))
  }

  return {
    save, select, switchTarget, sameRoute, canContinue,
    selectionRevision, selectionGuard,
    get pending() { return pending },
  }
}
