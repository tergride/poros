<script setup lang="ts">
import { Eye, EyeOff, Pencil } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import NoteText from '@/components/settings/NoteText.vue'
import { Banner, Button, Checkbox, Dialog, Input, Select, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui'
import { hasSubscriptionLink, useProfileActions } from '@/composables/useProfileActions'
import { useReason } from '@/composables/useReason'
import type { Group, GroupSettings } from '@/platform/core-types'
import { GroupManual, MethodGroupsConfigure, MethodSubscriptionsReveal } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// A group as a whole: its name and link, the proxies around its servers, how a subscription asks and updates.
const props = defineProps<{ group: Group | null }>()
const emit = defineEmits<{ close: [] }>()

const core = useCoreStore()
const actions = useProfileActions()
const reason = useReason()
const { t } = useI18n()

const fixedHours = [1, 6, 24]
const frequency = ref('')
const customHours = ref('12')
const tab = ref('base')
const name = ref('')
const settings = ref<GroupSettings | null>(null)
const failure = ref('')
const saving = ref(false)

// Viewing the saved link must not turn it into a replacement on Save.
const subscription = computed(() => core.groups.find((group) => group.id === props.group?.id))
const canReveal = computed(() => core.ready && hasSubscriptionLink(props.group) && hasSubscriptionLink(subscription.value))
const draft = ref('')
const revealed = ref('')
const shown = ref(false)
const loading = ref(false)
const replacement = computed(() => draft.value.trim() === revealed.value ? '' : draft.value.trim())
let request = 0

function hideUrl(): void {
  request++
  shown.value = loading.value = false
  if (!replacement.value) draft.value = ''
  revealed.value = ''
}
watch([subscription, canReveal, () => core.generation], hideUrl, { flush: 'sync' })
onBeforeUnmount(hideUrl)

function editUrl(value: string): void {
  if (loading.value || !value) hideUrl()
  draft.value = value
}

async function toggleUrl(): Promise<void> {
  if (shown.value) return hideUrl()
  if (!canReveal.value || !props.group || loading.value) return
  if (draft.value) {
    shown.value = true
    return
  }
  const before = ++request
  loading.value = true
  failure.value = ''
  try {
    const { url } = await core.core().call(MethodSubscriptionsReveal, { id: props.group.id })
    if (before !== request) return
    revealed.value = url
    shown.value = true
  } catch (error) {
    if (before === request) failure.value = reason(error)
  } finally {
    if (before === request) loading.value = false
  }
}

watch(
  () => props.group,
  (group) => {
    hideUrl()
    draft.value = ''
    saving.value = false
    if (!group) {
      settings.value = null
      return
    }
    tab.value = 'base'
    name.value = group.name
    settings.value = { ...group.settings }
    const { update, updateHours } = group.settings
    frequency.value = update !== 'hours' ? update : fixedHours.includes(updateHours) ? String(updateHours) : 'custom'
    customHours.value = frequency.value === 'custom' ? String(updateHours) : '12'
    failure.value = ''
  },
  { immediate: true },
)
const manual = computed(() => props.group?.kind === GroupManual)

// The proxies are servers of the other groups, by name and group.
const proxies = computed(() => [
  { value: '', label: t('groupEditor.none') },
  ...core.servers
    .filter((s) => s.groupId !== props.group?.id && s.protocol !== 'chain' && s.protocol !== 'direct')
    .map((s) => ({ value: s.id, label: `${s.name} · ${core.groups.find((g) => g.id === s.groupId)?.name ?? ''}` })),
])
const versions = (choices: string[]) => [
  { value: '', label: t('groupEditor.asSettings') },
  // The keys of the versions hold no dots: vue-i18n reads a dot as a level of the key.
  ...choices.map((value) => ({ value, label: t(`groupEditor.version.${value.replace('.', '_')}`) })),
]
const deviceChoices = computed(() => [
  { value: '', label: t('groupEditor.asSettings') },
  { value: 'on', label: t('groupEditor.on') },
  { value: 'off', label: t('groupEditor.off') },
])

// How often, as one choice: the settings of all subscriptions, the provider, a few fixed intervals, one of the
// user's, or never.
const frequencies = computed(() => [
  { value: '', label: t('groupEditor.frequency.default') },
  { value: 'provider', label: t('groupEditor.frequency.provider') },
  ...fixedHours.map((h) => ({ value: String(h), label: t(`groupEditor.frequency.h${h}`) })),
  { value: 'custom', label: t('groupEditor.frequency.custom') },
  { value: 'never', label: t('groupEditor.frequency.never') },
])
watch([frequency, customHours], ([choice, hours]) => {
  const s = settings.value
  if (!s) return
  if (choice === '' || choice === 'provider' || choice === 'never') {
    s.update = choice
    s.updateHours = 0
  } else {
    s.update = 'hours'
    s.updateHours = Number(choice === 'custom' ? hours : choice)
  }
})
// The actions by a test's results need the test.
watch(
  () => settings.value?.test,
  (test) => {
    if (!test && settings.value) settings.value.removeUnavailable = settings.value.sortByLatency = false
  },
)

const groupIds = computed(() => core.servers.filter((s) => s.groupId === props.group?.id).map((s) => s.id))

async function save(): Promise<void> {
  const group = props.group
  const next = settings.value
  if (!group || !next || !canSave.value) return
  const generation = core.generation
  const url = manual.value ? '' : replacement.value
  const current = () => settings.value === next && generation === core.generation && url === replacement.value
  saving.value = true
  failure.value = ''
  try {
    // A group of the user's takes only the address and the proxies.
    const sent = manual.value
      ? { ...group.settings, serverAddress: next.serverAddress, frontProxy: next.frontProxy, landingProxy: next.landingProxy }
      : next
    await core.core().call(MethodGroupsConfigure, {
      id: group.id,
      ...(name.value.trim() !== group.name && { name: name.value.trim() }),
      url,
      settings: sent,
    })
    if (current()) emit('close')
  } catch (error) {
    if (current()) failure.value = reason(error)
  } finally {
    if (settings.value === next) saving.value = false
  }
}

const canSave = computed(() => {
  if (saving.value) return false
  if (manual.value) return !!name.value.trim()
  const hours = Number(customHours.value)
  return frequency.value !== 'custom' || (Number.isInteger(hours) && hours >= 1 && hours <= 168)
})
const changed = () => {
  const group = props.group
  if (!group || !settings.value) return false
  return name.value.trim() !== group.name || !!replacement.value || JSON.stringify(settings.value) !== JSON.stringify(group.settings)
}
</script>

<template>
  <Tabs v-model="tab">
    <Dialog
      :open="group !== null"
      :title="t('groupEditor.title')"
      class="h-[560px] w-[720px]"
      :changed="changed"
      :can-save="canSave"
      @update:open="(open) => !open && emit('close')"
      @save="save()"
    >
      <template #icon><Pencil /></template>
      <template #tabs>
        <TabsList class="px-3">
          <TabsTrigger value="base">{{ t('groupEditor.tab.base') }}</TabsTrigger>
          <TabsTrigger value="request">{{ t(manual ? 'groupEditor.tab.address' : 'groupEditor.tab.request') }}</TabsTrigger>
          <TabsTrigger v-if="!manual" value="update">{{ t('groupEditor.tab.update') }}</TabsTrigger>
        </TabsList>
      </template>
      <template v-if="settings">
        <TabsContent value="base" class="grid grid-cols-2 gap-3 pt-3">
          <label class="grid gap-1.5">
            <span class="text-xs text-t3">{{ t('groupEditor.name') }}</span>
            <Input v-model="name" data-testid="group-name" />
          </label>
          <div v-if="!manual" class="col-span-2 grid gap-1.5">
            <label for="group-url" class="text-xs text-t3">{{ t('groupEditor.url') }}</label>
            <div class="relative">
              <Input
                id="group-url"
                :model-value="draft || revealed"
                :type="shown || !hasSubscriptionLink(group) ? 'text' : 'password'"
                :placeholder="group?.host"
                :class="['font-mono', canReveal && 'pr-9']"
                autocomplete="new-password"
                spellcheck="false"
                data-testid="group-url"
                @update:model-value="editUrl"
              />
              <Button
                v-if="canReveal"
                type="button"
                variant="ghost"
                size="icon-sm"
                class="absolute inset-y-0 right-[3px] my-auto"
                :disabled="loading"
                :aria-label="t(shown ? 'profileEditor.hide' : 'profileEditor.show')"
                data-testid="group-url-show"
                @click="toggleUrl"
              >
                <EyeOff v-if="shown" /><Eye v-else />
              </Button>
            </div>
          </div>
          <label class="grid gap-1.5">
            <span class="text-xs text-t3">{{ t('groupEditor.front') }}</span>
            <Select v-model="settings.frontProxy" :options="proxies" :aria-label="t('groupEditor.front')" />
          </label>
          <label class="grid gap-1.5">
            <span class="text-xs text-t3">{{ t('groupEditor.landing') }}</span>
            <Select v-model="settings.landingProxy" :options="proxies" :aria-label="t('groupEditor.landing')" />
          </label>
          <p class="col-span-2 text-xs text-t3">{{ t('groupEditor.proxiesHint') }}</p>
          <div class="col-span-2 flex flex-wrap gap-2">
            <Button size="sm" :disabled="groupIds.length === 0" @click="actions.copyLinks(groupIds)">{{ t('groupEditor.copyLinks') }}</Button>
            <Button size="sm" :disabled="groupIds.length === 0" @click="actions.copyDeepLinks(groupIds)">{{ t('groupEditor.copyDeepLinks') }}</Button>
          </div>
        </TabsContent>
        <TabsContent value="request" class="grid grid-cols-2 gap-3 pt-3">
          <label class="col-span-2 grid gap-1.5">
            <span class="text-xs text-t3"><NoteText :title="t('groupEditor.address')" :note="t('groupEditor.addressNote')" /></span>
            <Input v-model="settings.serverAddress" class="font-mono" :placeholder="t('groupEditor.addressPlaceholder')" data-testid="group-address" />
            <span class="text-xs text-t3">{{ t('groupEditor.addressHint') }}</span>
          </label>
          <template v-if="!manual">
            <label class="col-span-2 grid gap-1.5">
              <span class="text-xs text-t3">User Agent</span>
              <Input v-model="settings.userAgent" :placeholder="t('groupEditor.asSettings')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('groupEditor.tls') }}</span>
              <Select v-model="settings.tls" :options="versions(['auto', '1.2', '1.3'])" :aria-label="t('groupEditor.tls')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('groupEditor.http') }}</span>
              <Select v-model="settings.http" :options="versions(['auto', '1.1'])" :aria-label="t('groupEditor.http')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">{{ t('groupEditor.deviceInfo') }}</span>
              <Select v-model="settings.deviceInfo" :options="deviceChoices" :aria-label="t('groupEditor.deviceInfo')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">HWID</span>
              <Input v-model="settings.deviceId" class="font-mono" :placeholder="t('groupEditor.poros')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">OS</span>
              <Input v-model="settings.os" :placeholder="t('groupEditor.poros')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">OS Version</span>
              <Input v-model="settings.osVersion" :placeholder="t('groupEditor.poros')" />
            </label>
            <label class="grid gap-1.5">
              <span class="text-xs text-t3">Device Model</span>
              <Input v-model="settings.deviceModel" />
            </label>
          </template>
        </TabsContent>
        <TabsContent v-if="!manual" value="update" class="grid gap-3 pt-3">
          <div class="flex items-end gap-3">
            <label class="grid flex-1 gap-1.5">
              <span class="text-xs text-t3">{{ t('groupEditor.frequency.title') }}</span>
              <Select v-model="frequency" :options="frequencies" :aria-label="t('groupEditor.frequency.title')" />
            </label>
            <label v-if="frequency === 'custom'" class="grid w-[140px] gap-1.5">
              <span class="text-xs text-t3">{{ t('groupEditor.frequency.hours') }}</span>
              <Input :model-value="customHours" type="number" min="1" max="168" @update:model-value="customHours = String($event)" />
            </label>
          </div>
          <p class="pt-1 text-xs text-t3">{{ t('groupEditor.afterUpdate') }}</p>
          <label class="flex items-start gap-2.5">
            <Checkbox v-model="settings.keepWorking" /><span>{{ t('groupEditor.keepWorking') }}<br /><span class="text-xs text-t3">{{ t('groupEditor.keepWorkingHint') }}</span></span>
          </label>
          <label class="flex items-center gap-2.5"><Checkbox v-model="settings.removeDuplicates" />{{ t('groupEditor.removeDuplicates') }}</label>
          <label class="flex items-center gap-2.5"><Checkbox v-model="settings.removeInsecure" />{{ t('groupEditor.removeInsecure') }}</label>
          <label class="flex items-center gap-2.5"><Checkbox v-model="settings.test" data-testid="group-test" />{{ t('groupEditor.test') }}</label>
          <label :class="['flex items-start gap-2.5 pl-7', !settings.test && 'opacity-55']">
            <Checkbox v-model="settings.removeUnavailable" :disabled="!settings.test" /><span>{{ t('groupEditor.removeUnavailable') }}<br /><span class="text-xs text-t3">{{ t('groupEditor.byTest') }}</span></span>
          </label>
          <label :class="['flex items-start gap-2.5 pl-7', !settings.test && 'opacity-55']">
            <Checkbox v-model="settings.sortByLatency" :disabled="!settings.test" /><span>{{ t('groupEditor.sortByLatency') }}<br /><span class="text-xs text-t3">{{ t('groupEditor.byTest') }}</span></span>
          </label>
        </TabsContent>
      </template>
      <Banner v-if="failure" class="mt-3" data-testid="group-failure">{{ failure }}</Banner>
      <template #footer="{ close }">
        <Button variant="ghost" class="sp" data-testid="group-cancel" @click="close()">{{ t('common.cancel') }}</Button>
        <Button variant="primary" :disabled="!canSave" data-testid="group-save" @click="save()">{{ t('common.save') }}</Button>
      </template>
    </Dialog>
  </Tabs>
</template>
