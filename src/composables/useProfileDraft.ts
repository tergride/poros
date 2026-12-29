import { computed, onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { useDialogRequest } from '@/composables/useDialogRequest'
import { useProfileForms } from '@/composables/useProfileForms'
import { useReason } from '@/composables/useReason'
import { cleanProfile, jsonErrorLine, sameProfile } from '@/lib/profileForm'
import { MethodServersCheck, MethodServersGet, MethodServersSave, type ServerCheck } from '@/platform/core-types'
import { type Profile, TabCommon } from '@/platform/profile-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

type Draft = Record<string, unknown>
const copyOf = (value: unknown): Draft => JSON.parse(JSON.stringify(value)) as Draft

/** Owns the form and JSON drafts for one open profile. */
export function useProfileDraft() {
  const ui = useUiStore()
  const core = useCoreStore()
  const { t } = useI18n()
  const reason = useReason()
  const { forms, load, formOf } = useProfileForms()
  const { busy: saving, error: failure, guard, run } = useDialogRequest(() => ui.profileEdit)
  const draft = ref<Draft | null>(null)
  const tab = ref<string>(TabCommon)
  const check = ref<ServerCheck | null>(null)
  const jsonText = ref('')
  const jsonError = ref('')
  const type = computed(() => String(draft.value?.type ?? ''))
  const form = computed(() => formOf(type.value))
  const clean = (): Profile | null => (draft.value ? cleanProfile(form.value, draft.value as unknown as Profile) : null)
  const invalidJson = computed(() => tab.value === 'json' && !!jsonError.value)
  let opened: Profile | null = null

  function clearDraft() {
    draft.value = opened = null
    check.value = null
    jsonText.value = jsonError.value = ''
    tab.value = TabCommon
  }
  onScopeDispose(clearDraft)
  watch(
    [() => ui.profileEdit, () => core.ready, () => core.generation],
    async ([edit, ready], [previous]) => {
      if (edit !== previous) clearDraft()
      if (!edit || !ready || draft.value) return
      const current = guard()
      if (!current()) return
      try {
        const [, saved] = await Promise.all([load(), edit.profile ? null : core.core().call(MethodServersGet, { id: edit.id })])
        if (!current()) return
        if (saved) edit.target.groupId = saved.server.groupId
        draft.value = copyOf(saved?.profile ?? edit.profile)
        opened = clean()
      } catch (error) {
        if (current()) failure.value = reason(error)
      }
    },
    { immediate: true, flush: 'sync' },
  )

  // The type can change: the profile starts again from what «New profile» gives, with its name and address.
  const compound = ['chain', 'custom', 'direct']
  const typeChoice = computed({
    get: () => type.value,
    set: (next: string) => {
      const old = draft.value
      if (!old || next === type.value) return
      const start = forms.value?.new.find((n) => n.profile.type === next)?.profile ?? { type: next, [next]: {} }
      const fresh = copyOf(start)
      if (old.name) fresh.name = old.name
      if (!compound.includes(next) && !compound.includes(type.value)) {
        fresh.server = old.server
        fresh.server_port = old.server_port
      }
      draft.value = fresh
    },
  })

  // A replacement core must validate the current draft before a link can be copied.
  watch(
    [draft, form, invalidJson, () => ui.profileEdit?.id, () => core.generation, () => core.ready],
    (_, __, cleanup) => {
      check.value = null
      if (!draft.value || !form.value || invalidJson.value || !core.ready) return
      const active = core.requestGuard()
      let stale = false
      const timer = setTimeout(async () => {
        if (!active() || stale) return
        const profile = clean()
        if (!profile) return
        try {
          const answer = await core.core().call(MethodServersCheck, { id: ui.profileEdit?.id ?? '', groupId: '', profile })
          if (active() && !stale) check.value = answer
        } catch {
          // A failed check leaves the link unavailable.
        }
      }, 300)
      cleanup(() => {
        stale = true
        clearTimeout(timer)
      })
    },
    { deep: true },
  )

  // The JSON tab shows the profile as the core stores it; what is typed there replaces it once it reads.
  watch(tab, (next) => {
    if (next === 'json' && draft.value) {
      jsonText.value = JSON.stringify(draft.value, null, 2)
      jsonError.value = ''
    }
  })
  function onJson(text: string): void {
    jsonText.value = text
    let parsed: unknown
    try {
      parsed = JSON.parse(text)
    } catch (error) {
      const line = jsonErrorLine(text, error)
      jsonError.value = line ? t('profileEditor.jsonLine', { line }) : t('profileEditor.notJson')
      return
    }
    if (typeof parsed !== 'object' || parsed === null || !('type' in parsed) || typeof parsed.type !== 'string') {
      jsonError.value = t('profileEditor.jsonNoType')
      return
    }
    if (!formOf(parsed.type)) {
      jsonError.value = t('profileEditor.jsonUnknownType')
      return
    }
    jsonError.value = ''
    draft.value = parsed
  }

  const canSave = computed(() => core.ready && !saving.value && !!draft.value && !!form.value && !invalidJson.value)
  const changed = () => !!draft.value && (invalidJson.value || !sameProfile(clean(), opened))

  async function save(): Promise<void> {
    const edit = ui.profileEdit
    const profile = clean()
    if (!edit || !profile || !canSave.value) return
    await run(async (current) => {
      const { groupId, newGroup } = edit.target
      const saved = await core.core().call(MethodServersSave, {
        id: edit.id, groupId, profile,
        ...(!edit.id && !groupId && { newGroup: newGroup.trim() || t('profiles.myServers') }),
      })
      if (!current()) return
      // Only the submitted snapshot was saved. Newer edits now belong to that same server.
      opened = profile
      if (!changed()) {
        ui.profileEdit = null
        return
      }
      edit.id = saved.id
      edit.target = { groupId: saved.groupId, newGroup: '' }
      edit.profile = null
    }, reason)
  }

  return { draft, form, forms, type, typeChoice, tab, check, jsonText, jsonError, onJson, failure, saving, save, canSave, changed }
}
