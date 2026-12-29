import { ref, watch } from 'vue'

import type { SettingsPatch } from '@/platform/core'
import type { ConnectionTarget, SettingsView } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

type ConnectionPatch = Pick<SettingsPatch, 'server' | 'preset' | 'tun' | 'systemProxy' | 'killSwitch'>
type Change = ConnectionPatch | ((settings: SettingsView) => ConnectionPatch | undefined)
export type ConnectionChoice = { server: string } | { preset: string } | { tun: boolean }

/** Serialize connection choices in the current core without delaying Stop. */
export function useConnectionSettings() {
  const core = useCoreStore()
  let pending: Promise<SettingsView | undefined> | undefined
  let systemRevision = 0

  // A System toggle is independent. A new route or protection choice invalidates old consent,
  // even when a later edit restores the original values before the dialog returns.
  const selectionRevision = ref(0)
  watch([
    () => core.settings?.server, () => core.settings?.preset,
    () => core.settings?.tun, () => core.settings?.killSwitch,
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
      const changed = 'server' in choice ? settings.server !== choice.server
        : 'preset' in choice ? settings.preset !== choice.preset : settings.tun !== choice.tun
      return changed ? choice : undefined
    }, selected, approved)
  }

  function setSystemProxy(on: boolean) {
    systemRevision++
    return save({ systemProxy: on })
  }

  // A tray action can change System while the helper is asking for consent.
  function modes(systemProxy: boolean) {
    return { systemProxy, systemRevision }
  }

  function systemPatch(choice: { systemProxy?: boolean; systemRevision?: number }): ConnectionPatch {
    return choice.systemRevision === systemRevision && choice.systemProxy !== undefined
      ? { systemProxy: choice.systemProxy }
      : {}
  }

  function switchTarget(requestId: number | undefined, settings: SettingsView): ConnectionTarget | undefined {
    if (requestId === undefined) return
    const { server, preset, tun } = settings
    return { requestId, server, preset, tun }
  }

  function sameRoute(target?: ConnectionTarget): boolean {
    return !target || (target.server === core.settings?.server && target.preset === core.settings?.preset)
  }

  function canContinue(target?: ConnectionTarget): boolean {
    return sameRoute(target) && (!target || target.requestId === (core.connection.requestId ?? 0))
  }

  return {
    save, select, setSystemProxy, modes, systemPatch, switchTarget, sameRoute, canContinue,
    selectionRevision, selectionGuard,
    get pending() { return pending },
  }
}
