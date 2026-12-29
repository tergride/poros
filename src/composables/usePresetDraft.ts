import { type ComputedRef, type InjectionKey, type Ref, computed, inject, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { useProfileRequest } from '@/composables/useAttempt'
import { sentence } from '@/composables/useReason'
import { type RuleDraft, provideRuleDraft, ruleDraft } from '@/composables/useRuleDraft'
import { MethodPresetsGet, MethodPresetsSave, type Preset, type PresetCopy } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

/** The preset an editor works on: its rules, and its loading, saving and kind. */
export interface PresetDraft extends RuleDraft {
  dirty: ComputedRef<boolean>
  toAdvancedOpen: Ref<boolean>
  load(id: string): Promise<boolean>
  save(): Promise<Preset | null>
  discard(): void
  shownName(preset: Pick<Preset, 'id' | 'name' | 'builtin'> | undefined): string
}

const presetKey: InjectionKey<PresetDraft> = Symbol('preset draft')

export function providePresetDraft(): PresetDraft {
  const core = useCoreStore()
  const ui = useUiStore()
  const { t, te } = useI18n()
  const rules = ruleDraft(false)
  const { draft, failure, told } = rules
  const saved = ref('')
  const profileRequest = useProfileRequest(draft)
  let loadRequest = 0

  const shownName = (preset: Pick<Preset, 'id' | 'name' | 'builtin'> | undefined) =>
    !preset ? '' : preset.builtin && te(`presets.name.${preset.id}`) ? t(`presets.name.${preset.id}`) : preset.name

  const value: PresetDraft = {
    ...rules,
    dirty: computed(() => draft.value !== null && !draft.value.builtin && JSON.stringify(draft.value) !== saved.value),
    toAdvancedOpen: ref(false),
    async load(id) {
      const request = ++loadRequest
      draft.value = null
      saved.value = ''
      value.listsOpen.value = false
      value.ruleOpen.value = null
      value.toAdvancedOpen.value = false
      failure.value = ''
      const active = profileRequest()
      const current = () => active() && request === loadRequest
      if (!current()) return false
      try {
        const copy = await core.core().call(MethodPresetsGet, { id })
        if (!current()) return false
        draft.value = copy
        saved.value = JSON.stringify(copy)
        return true
      } catch (error) {
        if (current()) failure.value = told(error)
        return false
      }
    },
    async save() {
      const copy = draft.value
      const current = profileRequest()
      if (!copy || copy.builtin || !current()) return null
      failure.value = ''
      // The core knows the built-in presets by their English names; the ones the user sees are checked here.
      const name = copy.name.trim().toLowerCase()
      if (core.presets.some((p) => p.id !== copy.id && shownName(p).trim().toLowerCase() === name)) {
        failure.value = sentence(t('reason.preset_name_taken'))
        return null
      }
      try {
        const sent = JSON.stringify(copy)
        const preset = await core.core().call(MethodPresetsSave, JSON.parse(sent) as PresetCopy)
        if (!current()) return null
        const stored = await core.core().call(MethodPresetsGet, { id: preset.id })
        if (!current()) return null
        // The core normalizes the saved rules. Keep any edits made while saving on top of that baseline.
        saved.value = JSON.stringify(stored)
        if (JSON.stringify(copy) === sent) draft.value = stored
        return preset
      } catch (error) {
        if (current()) failure.value = told(error)
        return null
      }
    },
    discard() {
      if (saved.value) draft.value = JSON.parse(saved.value) as PresetCopy
      failure.value = ''
    },
    shownName,
  }
  // A draft of a replaced preset would save the old one back, so it goes at once, with what is open over it. At
  // once also for the route change that follows an import: there are no changes left to ask about.
  watch(
    () => ui.replacedPreset,
    (replaced) => {
      if (!replaced || draft.value?.id !== replaced.id) return
      void value.load(replaced.id)
    },
    { flush: 'sync' },
  )
  provide(presetKey, value)
  provideRuleDraft(value)
  return value
}

export function usePresetDraft(): PresetDraft {
  const draft = inject(presetKey)
  if (!draft) throw new Error('usePresetDraft needs providePresetDraft above it')
  return draft
}
