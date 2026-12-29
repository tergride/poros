import { type ComputedRef, type InjectionKey, type Ref, computed, inject, provide, ref, watch } from 'vue'

import { useProfileRequest } from '@/composables/useAttempt'
import { useProfileForms } from '@/composables/useProfileForms'
import { type RuleDraft, provideRuleDraft, ruleDraft } from '@/composables/useRuleDraft'
import { cleanProfile } from '@/lib/profileForm'
import type { Endpoint, EndpointEntry } from '@/platform/core-types'
import { ActionProxy, MethodEndpointsGet, MethodEndpointsSave } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/**
 * The endpoint its editor works on, shared by the parts of the editor: its connection and switch in entry, its rules in
 * the rule draft the list of rules and the rule dialog take, and what is wrong with it. A new endpoint is a draft with
 * no ID until it is saved.
 */
export interface EndpointDraft {
  entry: Ref<EndpointEntry | null>
  rules: RuleDraft
  failure: Ref<string>
  dirty: ComputedRef<boolean>
  listsOpen: Ref<boolean>
  ruleOpen: Ref<number | null>
  load(id: string): Promise<boolean>
  clear(): void
  start(entry: EndpointEntry): void
  /** A new draft with the connection and the rules of this one under name, off. */
  duplicate(name: string): void
  save(): Promise<Endpoint | null>
  discard(): void
}

const endpointKey: InjectionKey<EndpointDraft> = Symbol('endpoint draft')

export function provideEndpointDraft(): EndpointDraft {
  const core = useCoreStore()
  const { formOf, load: loadForms } = useProfileForms()
  const rules = ruleDraft(true)
  const entry = ref<EndpointEntry | null>(null)
  const saved = ref('')
  const { failure, told } = rules
  const request = useProfileRequest(entry)
  let loadRequest = 0
  let saving: (() => boolean) | undefined
  provideRuleDraft(rules)

  function clear(): void {
    loadRequest++
    entry.value = null
    rules.draft.value = null
    saved.value = failure.value = ''
    rules.listsOpen.value = false
    rules.ruleOpen.value = null
  }

  // The list of rules and the rule dialog read the rules in the shape of a preset's, advanced and never built-in.
  function useRules(list: EndpointEntry['rules'], name: string): void {
    rules.draft.value = { id: '', builtin: false, basedOn: '', name, advanced: true, rules: list, dns: '', directDns: '', default: ActionProxy, inherited: [] }
  }
  watch(
    () => entry.value?.profile.name,
    (name) => {
      if (rules.draft.value) rules.draft.value.name = name ?? ''
    },
  )

  const snapshot = () => JSON.stringify([entry.value, rules.draft.value?.rules])
  function take(next: EndpointEntry, savedNow: boolean): void {
    entry.value = { ...next, rules: [] }
    useRules(next.rules, next.profile.name ?? '')
    saved.value = savedNow ? snapshot() : ''
  }

  const value: EndpointDraft = {
    entry,
    rules,
    failure,
    dirty: computed(() => entry.value !== null && snapshot() !== saved.value),
    listsOpen: rules.listsOpen,
    ruleOpen: rules.ruleOpen,
    clear,
    async load(id) {
      clear()
      const serial = loadRequest
      const active = request()
      const current = () => active() && serial === loadRequest
      if (!current()) return false
      try {
        const next = await core.core().call(MethodEndpointsGet, { id })
        if (!current()) return false
        take(next, true)
        return true
      } catch (error) {
        if (current()) failure.value = told(error)
        return false
      }
    },
    start(next) {
      clear()
      take(next, false)
    },
    duplicate(name) {
      const current = entry.value
      if (!current) return
      const copy = JSON.parse(JSON.stringify({ ...current, rules: rules.draft.value?.rules ?? [] })) as EndpointEntry
      value.start({ ...copy, id: '', on: false, profile: { ...copy.profile, name } })
    },
    async save() {
      const current = request()
      const target = entry.value
      if (!target || !rules.draft.value || !current() || saving?.()) return null
      saving = current
      failure.value = ''
      try {
        // The form and its rules must come from the same edit, even if loading the schema takes time.
        const sent = snapshot()
        const [copy, list] = JSON.parse(sent) as [EndpointEntry, EndpointEntry['rules']]
        await loadForms()
        if (!current()) return null
        const profile = cleanProfile(formOf(copy.profile.type), copy.profile)
        const endpoint = await core.core().call(MethodEndpointsSave, { ...copy, profile, rules: list })
        if (!current()) return null
        const unchanged = snapshot() === sent
        // A successful create has an ID even if reading the normalized entry fails.
        target.id = endpoint.id
        target.need = endpoint.need
        const committed = snapshot()
        const stored = await core.core().call(MethodEndpointsGet, { id: endpoint.id })
        if (!current()) return null
        if (unchanged && snapshot() === committed) take(stored, true)
        else saved.value = JSON.stringify([{ ...stored, rules: [] }, stored.rules])
        return endpoint
      } catch (error) {
        if (current()) failure.value = told(error)
        return null
      } finally {
        if (saving === current) saving = undefined
      }
    },
    discard() {
      failure.value = ''
      if (!saved.value) return clear()
      const [kept, list] = JSON.parse(saved.value) as [EndpointEntry, EndpointEntry['rules']]
      take({ ...kept, rules: list }, true)
    },
  }
  provide(endpointKey, value)
  return value
}

export function useEndpointDraft(): EndpointDraft {
  const draft = inject(endpointKey)
  if (!draft) throw new Error('useEndpointDraft needs provideEndpointDraft above it')
  return draft
}
