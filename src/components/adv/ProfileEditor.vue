<script setup lang="ts">
import { Copy, LoaderCircle, SquarePen } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import ProfileField from '@/components/adv/ProfileField.vue'
import { Banner, Button, Dialog, LoadingState, Select, Tabs, TabsContent, TabsList, TabsTrigger, Textarea, vTooltip } from '@/components/ui'
import { useProfileActions } from '@/composables/useProfileActions'
import { useProfileDraft } from '@/composables/useProfileDraft'
import { protocolName } from '@/lib/format'
import { fieldState, getAt, holds, isSet, securityOf } from '@/lib/profileForm'
import { profileProblemText } from '@/lib/profileProblem'
import { CoreXray } from '@/platform/core-types'
import type { Field, FieldCondition } from '@/platform/profile-types'
import { FieldSecurity, TabAdvanced, TabCommon, TabMux, TabSecurity, TabTransport } from '@/platform/profile-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

// The editor of one profile: a form the core describes, tab by tab, and the profile as JSON. The core checks the
// profile as it is typed, tells which of its cores would run it and gives its link.
const ui = useUiStore()
const core = useCoreStore()
const actions = useProfileActions()
const { t, te } = useI18n()
const {
  draft, form, forms, type, typeChoice, tab, check, jsonText, jsonError, onJson, failure, saving, save, canSave, changed,
} = useProfileDraft()

const tabOrder = [TabCommon, TabTransport, TabSecurity, TabMux, TabAdvanced]
const tabs = computed(() => [...tabOrder.filter((id) => form.value?.fields.some((f) => f.tab === id)), 'json'])

// Why an inactive field does not apply: the first condition it fails, named by the field that condition looks at.
function nameOf(condition: FieldCondition): string {
  const fields = form.value?.fields ?? []
  const security = fields.find(
    (f) => f.kind === FieldSecurity && (condition.path === `${f.path}.enabled` || condition.path === `${f.path}.reality.enabled`),
  )
  if (security) return condition.path === `${security.path}.reality.enabled` ? 'REALITY' : 'TLS'
  const field = fields.find((f) => f.path === condition.path)
  return field ? t(`profileEditor.field.${field.label}`) : condition.path
}
function reasonOf(field: Field, profile: Record<string, unknown>): string {
  if (fieldState(field, profile) !== 'inactive') return ''
  const failed = (field.when ?? []).find((c) => !c.in?.length && !holds(c, profile))
  if (!failed) return ''
  return t(failed.not ? 'profileEditor.excludes' : 'profileEditor.needs', { name: nameOf(failed) })
}
const shown = computed(() => {
  const profile = draft.value
  if (!profile || !form.value) return []
  return form.value.fields
    .map((field, index) => ({ field, index, state: fieldState(field, profile), reason: reasonOf(field, profile) }))
    .filter((f) => f.state !== 'hidden')
})
const fieldsOf = (id: string) => shown.value.filter((f) => f.field.tab === id)

// The secrets of the server that were saved on another computer and are still empty here, by the names of their fields.
const lostFields = computed(() => {
  const profile = draft.value
  const need = core.servers.find((s) => s.id === ui.profileEdit?.id)?.need ?? []
  if (!profile || !form.value || need.length === 0) return ''
  return need
    .filter((name) => !isSet(getAt(profile, name)))
    .map((name) => {
      const field = form.value?.fields.find((f) => f.path === name)
      return field ? t(`profileEditor.field.${field.label}`) : name
    })
    .join(', ')
})

const types = computed(() => (forms.value?.forms ?? []).map((f) => ({ value: f.type, label: protocolName(f.type, t) })))

// The chips of the title: the protocol with its security, and the core.
const securityName = computed(() => {
  const profile = draft.value
  if (!profile) return ''
  const field = form.value?.fields.find((f) => f.kind === FieldSecurity)
  const choice = field ? securityOf(profile, field.path) : getAt(profile, `${type.value}.tls.enabled`) ? 'tls' : ''
  if (getAt(profile, 'shadowsocks.shadowtls.version')) return 'ShadowTLS'
  return { tls: 'TLS', reality: 'REALITY' }[choice] ?? ''
})
const chip = computed(() => [protocolName(type.value, t), securityName.value].filter(Boolean).join(' · '))
const coreName = computed(() => (check.value ? (check.value.core === CoreXray ? 'Xray' : 'sing-box') : ''))
const problem = computed(() => (check.value?.problem ? profileProblemText(check.value.problem, t, te) : ''))
</script>

<template>
  <Tabs v-model="tab">
    <Dialog
      :open="ui.profileEdit !== null"
      :title="t(ui.profileEdit?.id ? 'profileEditor.title' : 'profileEditor.newProfile')"
      class="h-[680px] w-[900px]"
      :changed="changed"
      :can-save="canSave"
      @update:open="(open) => !open && (ui.profileEdit = null)"
      @save="save()"
    >
      <template #icon><SquarePen /></template>
      <template #actions>
        <span v-if="draft" class="inline-flex h-[22px] items-center rounded-md bg-s4 px-2 text-[11.5px] whitespace-nowrap text-t2" data-testid="profile-chip">{{ chip }}</span>
        <span
          v-if="coreName"
          class="inline-flex h-[22px] items-center rounded-md bg-s4 px-2 text-[11.5px] whitespace-nowrap text-t2"
          v-tooltip="t('profileEditor.coreHint', { core: coreName })"
          data-testid="profile-core"
        >
          {{ coreName }}
        </span>
      </template>
      <template #tabs>
        <!-- Only once the form is known: the first tab takes the focus of the dialog, and a focused tab opens. -->
        <TabsList v-if="form" class="px-3">
          <TabsTrigger v-for="id in tabs" :key="id" :value="id">{{ t(`profileEditor.tab.${id}`) }}</TabsTrigger>
        </TabsList>
      </template>
      <LoadingState v-if="!draft && !failure" />
      <template v-if="draft && form">
        <TabsContent v-for="id in tabs.filter((x) => x !== 'json')" :key="id" :value="id" class="grid grid-cols-2 items-start gap-x-4 gap-y-3 pt-3">
          <template v-for="(f, i) in fieldsOf(id)" :key="`${type}-${f.index}`">
            <ProfileField :field="f.field" :profile="draft" :reason="f.reason" :server-id="ui.profileEdit?.id ?? ''" />
            <label v-if="id === 'common' && i === 0" class="grid min-w-0 content-start gap-1.5">
              <span class="text-xs text-t3">{{ t('profileEditor.type') }}</span>
              <Select v-model="typeChoice" :options="types" class="w-full" :aria-label="t('profileEditor.type')" data-testid="profile-type" />
            </label>
          </template>
        </TabsContent>
        <TabsContent value="json" class="grid gap-2 pt-3">
          <Textarea
            :model-value="jsonText"
            mono
            class="h-[440px] resize-none"
            spellcheck="false"
            :aria-label="t('profileEditor.tab.json')"
            data-testid="profile-json"
            @update:model-value="onJson"
          />
          <span v-if="jsonError" class="text-xs text-warn" data-testid="profile-json-error">{{ jsonError }}</span>
          <span v-else class="text-xs text-t3">{{ t('profileEditor.jsonHint') }}</span>
        </TabsContent>
      </template>
      <p v-if="lostFields" class="mt-3 text-xs text-warn" data-testid="profile-lost">{{ t('profileEditor.lost', { fields: lostFields }) }}</p>
      <p v-if="problem" class="mt-3 text-xs text-warn" data-testid="profile-problem">{{ problem }}</p>
      <Banner v-if="failure" class="mt-3" data-testid="profile-failure">{{ failure }}</Banner>
      <template #footer="{ close }">
        <Button variant="ghost" class="sp" :disabled="!check?.link" data-testid="profile-copy-link" @click="actions.copyText(check!.link)">
          <Copy />{{ t('profileEditor.copyLink') }}
        </Button>
        <Button variant="ghost" data-testid="profile-cancel" @click="close()">{{ t('common.cancel') }}</Button>
        <Button variant="primary" :disabled="!canSave" data-testid="profile-save" @click="save()">
          <LoaderCircle v-if="saving" class="animate-spin" />{{ t('common.save') }}
        </Button>
      </template>
    </Dialog>
  </Tabs>
</template>
