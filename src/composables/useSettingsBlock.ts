import {
  type InjectionKey,
  type WritableComputedRef,
  computed,
  getCurrentInstance,
  inject,
  onBeforeUnmount,
  provide,
  reactive,
  ref,
  shallowRef,
} from 'vue'

import { useFailure } from '@/composables/useReason'
import { logError } from '@/lib/logError'
import type { SettingsPatch } from '@/platform/core'
import type { SettingsFields, SettingsReveal, SettingsView, WARPDevice, WARPDeviceView } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/**
 * A card of settings that are typed in or work only together, such as a port, or a password with the switch that
 * asks for it: they change here and go to the core as one on «Apply». A refusal is told in the card and leaves the
 * values to be fixed; «Discard» brings back what is saved.
 */
export interface SettingsBlock {
  readonly dirty: boolean
  readonly applying: boolean
  readonly problem: string
  setting<K extends keyof SettingsFields>(key: K): WritableComputedRef<SettingsFields[K]>
  /** Only the fields the user edited, never a saved password or device key. */
  draft<K extends SettingsReveal['field']>(key: K): WritableComputedRef<SettingsPatch[K]>
  /** False when the core refused the values or newer changes are still pending. */
  apply(): Promise<boolean>
  discard(): void
}

/** The blocks of a settings page of the advanced mode, for the question before leaving it with changes. */
export interface SettingsPage {
  readonly dirty: boolean
  /** False when a block was refused or still has unsaved changes. */
  apply(): Promise<boolean>
  discard(): void
}

interface PageContext {
  page: SettingsPage
  add(block: SettingsBlock): void
  remove(block: SettingsBlock): void
}

const pageKey: InjectionKey<PageContext> = Symbol('settings page')

// A part of the settings that is an object counts by its contents.
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

// A registration or Apply may finish after another field of the same device was edited.
export function deviceChanges(edits?: Partial<WARPDevice>, saved?: Partial<WARPDevice> | WARPDeviceView): Partial<WARPDevice> | undefined {
  if (!edits) return
  const { privateKey, ...fields } = edits
  const kept = Object.entries(fields).filter(([key, value]) => value !== saved?.[key as keyof typeof fields])
  const key = saved && 'hasPrivateKey' in saved ? (saved.hasPrivateKey ? undefined : '') : saved?.privateKey
  if (privateKey !== undefined && privateKey !== key) kept.push(['privateKey', privateKey])
  return kept.length ? Object.fromEntries(kept) : undefined
}

function remaining(edits: SettingsPatch, saved: SettingsPatch | SettingsView): SettingsPatch {
  const { proxyPassword, warpWireGuard, warpMasque, ...fields } = edits
  const kept = Object.entries(fields).filter(([key, value]) => !same(value, saved[key as keyof SettingsFields]))
  const next: SettingsPatch = Object.fromEntries(kept)
  // Only a missing secret can be compared with the draft without revealing it.
  const password = 'hasProxyPassword' in saved ? (saved.hasProxyPassword ? undefined : '') : saved.proxyPassword
  if (proxyPassword !== undefined && proxyPassword !== password) next.proxyPassword = proxyPassword
  const wireGuard = deviceChanges(warpWireGuard, saved.warpWireGuard)
  const masque = deviceChanges(warpMasque, saved.warpMasque)
  if (wireGuard) next.warpWireGuard = wireGuard
  if (masque) next.warpMasque = masque
  return next
}

/** Starts a settings page of the advanced mode: the blocks of the pages below join it. */
export function provideSettingsPage(): SettingsPage {
  const blocks = shallowRef<SettingsBlock[]>([])
  const page: SettingsPage = reactive({
    dirty: computed(() => blocks.value.some((block) => block.dirty)),
    async apply() {
      let applied = true
      for (const block of blocks.value) {
        if (block.dirty && !(await block.apply())) applied = false
      }
      // Earlier cards can be edited again while a later request is pending.
      return applied && !page.dirty
    },
    discard() {
      for (const block of blocks.value) block.discard()
    },
  })
  provide(pageKey, {
    page,
    add: (block) => (blocks.value = [...blocks.value, block]),
    remove: (block) => (blocks.value = blocks.value.filter((other) => other !== block)),
  })
  return page
}

/** The settings page of the advanced mode, or null in the simple mode. */
export function useSettingsPage(): SettingsPage | null {
  return inject(pageKey, null)?.page ?? null
}

export function useSettingsBlock(describeProblem?: (error: unknown) => string | undefined): SettingsBlock {
  const core = useCoreStore()
  const failure = useFailure()
  const context = inject(pageKey, null)
  const changes = shallowRef<SettingsPatch>({})
  const applying = ref(false)
  const problem = ref('')

  const pending = computed(() => remaining(changes.value, core.settings ?? {}))

  function edit(key: keyof SettingsPatch, value: SettingsPatch[keyof SettingsPatch]): void {
    changes.value = { ...changes.value, [key]: value }
    problem.value = ''
    // The old value can itself be a new edit while another value is in flight.
    if (!applying.value) changes.value = pending.value
  }

  const block: SettingsBlock = reactive({
    dirty: computed(() => applying.value || Object.keys(pending.value).length > 0),
    applying,
    problem,
    setting<K extends keyof SettingsFields>(key: K): WritableComputedRef<SettingsFields[K]> {
      return computed({
        get: () => (key in changes.value ? changes.value[key] : core.settings?.[key]) as SettingsFields[K],
        set: (value: SettingsFields[K]) => edit(key, value),
      })
    },
    draft<K extends SettingsReveal['field']>(key: K): WritableComputedRef<SettingsPatch[K]> {
      return computed({
        get: () => changes.value[key],
        set: (value: SettingsPatch[K]) => edit(key, value),
      })
    },
    async apply() {
      if (applying.value) return false
      const sent = pending.value
      if (Object.keys(sent).length === 0) return true
      changes.value = sent
      applying.value = true
      problem.value = ''
      try {
        await core.updateSettings(sent)
        changes.value = remaining(changes.value, sent)
      } catch (error) {
        logError('settings refused', error)
        if (same(changes.value, sent)) problem.value = describeProblem?.(error) ?? failure(error)
        return false
      } finally {
        applying.value = false
        changes.value = pending.value
      }
      return !block.dirty
    },
    discard() {
      changes.value = {}
      problem.value = ''
    },
  })
  if (context) {
    context.add(block)
    if (getCurrentInstance()) onBeforeUnmount(() => context.remove(block))
  }
  return block
}
