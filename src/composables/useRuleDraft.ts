import { type InjectionKey, type Ref, inject, provide, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { useProfileRequest } from '@/composables/useAttempt'
import { useFailure } from '@/composables/useReason'
import { advancedActions, problemText, ruleActions } from '@/lib/rules'
import { isCoreError } from '@/platform'
import { MethodPresetsCheck, type PresetCopy, type PresetRule } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

/**
 * The rules an editor works on, shared by the list of rules, the rule dialog and the lists window: those of a preset,
 * or of an endpoint, whose rules all go through it. The core checks every rule as it comes, so a wrong one is told at
 * once and not only at saving.
 */
export interface RuleDraft {
  /** The rules are draft.rules; an endpoint gives them in the same shape, advanced and never built-in. */
  draft: Ref<PresetCopy | null>
  endpoint: boolean
  failure: Ref<string>
  listsOpen: Ref<boolean>
  // The rule the rule dialog changes, by its place; -1 is a new one, null keeps the dialog closed.
  ruleOpen: Ref<number | null>
  /** The rules as the core keeps them, or null with the problem in failure; the draft stays as it was. */
  checked(rules: PresetRule[]): Promise<PresetRule[] | null>
  /** Puts the rules into the draft and checks them there: a wrong value stays for the user to fix. */
  apply(rules: PresetRule[]): Promise<boolean>
  /** Where a rule of the draft may send its traffic, as choices of a list; none for an endpoint. */
  targets(): { value: string; label: string }[]
}

const ruleKey: InjectionKey<RuleDraft> = Symbol('rule draft')

/** The parts of a rule draft every editor shares; a rule the core refused is named by what is wrong with it. */
export function ruleDraft(endpoint: boolean): RuleDraft & { told(error: unknown): string } {
  const core = useCoreStore()
  const failureOf = useFailure()
  const { t } = useI18n()
  const draft = ref<PresetCopy | null>(null)
  const failure = ref('')
  const profileRequest = useProfileRequest(draft)
  let checkRequest = 0

  function told(error: unknown): string {
    if (isCoreError(error) && typeof error.data?.rule === 'number') return problemText(error.data, t)
    return failureOf(error)
  }

  async function checked(rules: PresetRule[]): Promise<PresetRule[] | null> {
    const target = draft.value
    const active = profileRequest()
    if (!target || !active()) return null
    const previous = target.rules
    const request = ++checkRequest
    const current = () => request === checkRequest && active() && target.rules === previous
    try {
      const result = await core.core().call(MethodPresetsCheck, { advanced: target.advanced, endpoint, rules })
      if (!current()) return null
      failure.value = ''
      return result.rules
    } catch (error) {
      if (current()) failure.value = told(error)
      return null
    }
  }

  return {
    draft,
    endpoint,
    failure,
    listsOpen: ref(false),
    ruleOpen: ref(null),
    checked,
    async apply(rules) {
      const copy = draft.value
      const active = profileRequest()
      if (!copy || !active()) return false
      copy.rules = rules
      const pending = copy.rules
      const result = await checked(rules)
      if (!result || !active() || copy.rules !== pending) return false
      copy.rules = result
      return true
    },
    targets() {
      if (endpoint) return []
      return (draft.value?.advanced ? advancedActions : ruleActions).map((action) => ({ value: action, label: t(`action.${action}`) }))
    },
    told,
  }
}

export function provideRuleDraft(value: RuleDraft): void {
  provide(ruleKey, value)
}

export function useRuleDraft(): RuleDraft {
  const draft = inject(ruleKey)
  if (!draft) throw new Error('useRuleDraft needs a rule draft above it')
  return draft
}
