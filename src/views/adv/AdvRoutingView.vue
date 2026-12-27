<script setup lang="ts">
import { Check, Copy, Import, Layers, Lock, MoreHorizontal, Plus, Route, Share2, Trash2 } from '@lucide/vue'
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'

import EndpointsPage from '@/components/endpoints/EndpointsPage.vue'
import ImportPresetDialog from '@/components/presets/ImportPresetDialog.vue'
import NewPresetDialog from '@/components/presets/NewPresetDialog.vue'
import PresetEditor from '@/components/presets/PresetEditor.vue'
import RoutingCommon from '@/components/presets/RoutingCommon.vue'
import RoutingDraftPage from '@/components/presets/RoutingDraftPage.vue'
import RoutingWarp from '@/components/presets/RoutingWarp.vue'
import SharePresetDialog from '@/components/presets/SharePresetDialog.vue'
import { Banner, Button, Dialog, Input, Menu, MenuItem, MenuSeparator, Tabs, TabsList, TabsTrigger } from '@/components/ui'
import { useAttempt } from '@/composables/useAttempt'
import { providePresetDraft } from '@/composables/usePresetDraft'
import { useRestartNeeded } from '@/composables/useRestartNeeded'
import type { Preset } from '@/platform/core-types'
import { MethodPresetsRemove } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

// «Routing» of the advanced mode. «Presets and rules» lists the presets and edits the chosen one beside the list:
// a change waits for «Save», and leaving with one asks first. «Endpoints» are connections of their own beside the
// server, with any preset. WARP and «General» are settings: WARP after the server, and the family of addresses first
// and the preset in use.
const core = useCoreStore()
const ui = useUiStore()
const restart = useRestartNeeded()
const route = useRoute()
const router = useRouter()
const attempt = useAttempt()
const importing = ref(false)
const sharing = ref(false)
const { t } = useI18n()
const editor = providePresetDraft()
const { draft, failure, dirty, toAdvancedOpen } = editor

const tab = computed({
  get: () => String(route.params.tab ?? 'rules'),
  set: (next: string) => void router.push(`/adv/routing/${next}`),
})
// On the route without an id, changing the active preset must not replace an unfinished edit.
const selected = computed(() => {
  const editing = dirty.value || editor.listsOpen.value || editor.ruleOpen.value !== null || toAdvancedOpen.value
  return String((tab.value === 'rules' && (route.params.id || (editing && draft.value?.id))) || core.settings?.preset || 'all')
})
watch(selected, (id) => void editor.load(id), { immediate: true })

const builtins = computed(() => core.presets.filter((p) => p.builtin))
const mine = computed(() => core.presets.filter((p) => !p.builtin))
const current = computed(() => core.presets.find((p) => p.id === selected.value))
const baseName = computed(() => editor.shownName(core.presets.find((p) => p.id === (draft.value?.basedOn || 'all'))))
// The preset to copy: "" for one from scratch, null for no dialog.
const making = ref<string | null>(null)
const removing = ref<Preset | null>(null)

async function open(id: string): Promise<void> {
  making.value = null
  await router.push(`/adv/routing/rules/${id}`)
}

// A copy takes the preset as saved, so the changes of the one open are saved or dropped first.
async function copy(id: string): Promise<void> {
  if (await ask()) making.value = id
}

const saving = ref(false)
async function save(): Promise<boolean> {
  if (saving.value) return false
  saving.value = true
  try {
    const saved = await editor.save()
    // A saved preset of the running connection waits for a restart by the chip.
    if (saved) restart.presetSaved(saved.id)
    return saved !== null && !dirty.value
  } finally {
    saving.value = false
  }
}

async function imported(preset: Preset, replaced: boolean): Promise<void> {
  await open(preset.id)
  // A notice belongs to the screen it came from: the one set after this lands on the preset opened.
  await nextTick()
  ui.notice = { tone: 'info', text: t(replaced ? 'settings.presets.replaced' : 'settings.presets.imported', { name: preset.name }) }
}

async function remove(): Promise<void> {
  const preset = removing.value
  removing.value = null
  if (!preset) return
  await attempt(async () => {
    await core.core().call(MethodPresetsRemove, { id: preset.id })
    // Removing the active preset can already have opened its replacement via settings.changed.
    if (draft.value?.id !== preset.id) return
    editor.discard()
    draft.value = null
    await router.push('/adv/routing/rules')
  })
}

// The question before leaving with changes: the answer resolves the navigation it holds.
const asking = ref<((go: boolean) => void) | null>(null)
function ask(): Promise<boolean> | boolean {
  asking.value?.(false)
  asking.value = null
  if (saving.value) return false
  if (!dirty.value) return true
  return new Promise((resolve) => (asking.value = resolve))
}
function answer(choice: 'save' | 'leave' | 'stay'): void {
  const resolve = asking.value
  asking.value = null
  if (!resolve) return
  if (choice === 'leave') {
    editor.discard()
    resolve(true)
  } else if (choice === 'save') {
    void save().then(resolve)
  } else resolve(false)
}
onBeforeRouteLeave(ask)
onBeforeRouteUpdate(ask)
</script>

<template>
  <div class="flex min-h-0 min-w-0 flex-1 flex-col">
    <Tabs v-model="tab">
      <TabsList>
        <TabsTrigger value="rules">{{ t('routing.tabs.rules') }}</TabsTrigger>
        <TabsTrigger value="endpoints" data-testid="routing-tab-endpoints">{{ t('routing.tabs.endpoints') }}</TabsTrigger>
        <TabsTrigger value="warp">WARP</TabsTrigger>
        <TabsTrigger value="common">{{ t('routing.tabs.common') }}</TabsTrigger>
      </TabsList>
    </Tabs>
    <div v-if="tab === 'rules'" class="flex min-h-0 flex-1">
      <aside class="flex w-[230px] flex-none flex-col border-r border-line bg-s1">
        <div class="px-3.5 pt-3 pb-1 text-[12.5px] font-semibold">{{ t('routing.presets') }}</div>
        <nav class="min-h-0 flex-1 overflow-auto px-2 pb-2">
          <template v-for="group in [{ label: t('settings.presets.builtin'), list: builtins }, { label: t('routing.mine'), list: mine }]" :key="group.label">
            <div v-if="group.list.length > 0" class="px-2 pt-2 pb-0.5 text-[11.5px] text-t3">{{ group.label }}</div>
            <RouterLink
              v-for="preset in group.list"
              :key="preset.id"
              :to="`/adv/routing/rules/${preset.id}`"
              :class="[
                'flex min-h-9 items-center gap-2.5 rounded-lg px-2.5 text-[13px]',
                preset.id === selected ? 'bg-s4 text-white' : 'text-t2 hover:bg-s3 hover:text-t1',
              ]"
              data-testid="routing-preset"
            >
              <component :is="preset.builtin ? Lock : Route" class="size-4 flex-none" />
              <span class="min-w-0 flex-1 truncate">{{ editor.shownName(preset) }}</span>
              <span class="text-[11.5px] text-t3">{{ preset.rules }}</span>
            </RouterLink>
          </template>
        </nav>
        <div class="grid gap-1.5 p-2">
          <Button size="sm" data-testid="preset-create" @click="making = ''"><Plus />{{ t('settings.presets.create') }}</Button>
          <Button size="sm" data-testid="preset-import" @click="importing = true"><Import />{{ t('settings.presets.import') }}</Button>
        </div>
      </aside>
      <div class="flex min-w-0 flex-1 flex-col">
        <div v-if="draft" class="flex flex-none flex-wrap items-center gap-2 border-b border-line px-5 py-2.5">
          <template v-if="draft.builtin">
            <strong class="text-[14px]">{{ editor.shownName(draft) }}</strong>
            <span class="inline-flex h-[22px] items-center gap-[5px] rounded-md bg-s4 px-2 text-[11.5px] text-t2"><Lock class="size-3" />{{ t('presets.builtin') }}</span>
            <Button size="sm" class="ml-auto" data-testid="preset-copy" @click="making = draft.id"><Copy />{{ t('settings.presets.makeCopy') }}</Button>
          </template>
          <template v-else>
            <Input v-model="draft.name" class="h-[30px] w-[200px] shrink-0" :aria-label="t('presetEdit.name')" data-testid="preset-name" />
            <span v-if="draft.basedOn" class="inline-flex h-[22px] items-center rounded-md bg-s4 px-2 text-[11.5px] whitespace-nowrap text-t2" data-testid="preset-base">
              {{ t('presetEdit.copyOf', { name: baseName }) }}
            </span>
            <span v-if="draft.advanced" class="inline-flex h-[22px] items-center rounded-md bg-s4 px-2 text-[11.5px] whitespace-nowrap text-t2" data-testid="preset-advanced">
              {{ t('presets.advanced') }}
            </span>
            <!-- The buttons go under the name as one group when the window is too narrow for both. -->
            <div class="ml-auto flex items-center gap-2">
              <Button v-if="!draft.advanced" size="sm" data-testid="preset-to-advanced" @click="toAdvancedOpen = true"><Layers />{{ t('toAdvanced.button') }}</Button>
              <Button size="sm" data-testid="preset-share" @click="sharing = true"><Share2 />{{ t('settings.presets.share') }}</Button>
              <Menu align="end" min-width="220px">
                <template #trigger>
                  <Button variant="ghost" size="icon-sm" :aria-label="t('common.more')" data-testid="preset-menu"><MoreHorizontal /></Button>
                </template>
                <MenuItem data-testid="preset-copy" @select="copy(draft.id)"><Copy />{{ t('settings.presets.makeCopy') }}</MenuItem>
                <MenuSeparator />
                <MenuItem danger data-testid="preset-remove" @select="removing = current ?? null"><Trash2 />{{ t('common.remove') }}</MenuItem>
              </Menu>
            </div>
          </template>
        </div>
        <div class="min-h-0 flex-1 overflow-auto px-7 pt-4 pb-7">
          <Banner v-if="failure" class="mb-3" data-testid="preset-failure">{{ failure }}</Banner>
          <p v-if="draft?.builtin" class="mb-2.5 flex items-center gap-1.5 text-xs text-t3"><Lock class="size-3.5" />{{ t('presetEdit.builtinNote') }}</p>
          <PresetEditor lists-button />
        </div>
        <div v-if="dirty" class="flex flex-none items-center gap-3 border-t border-line bg-s2 px-7 py-2.5" role="status" data-testid="savebar">
          <span class="flex-1 text-t2">{{ t('presetEdit.unsaved', { name: draft?.name.trim() ?? '' }) }}</span>
          <Button variant="primary" size="sm" :disabled="saving" data-testid="preset-save" @click="save()"><Check />{{ t('common.save') }}</Button>
        </div>
      </div>
    </div>
    <EndpointsPage v-else-if="tab === 'endpoints'" />
    <RoutingDraftPage v-else-if="tab === 'common'"><RoutingCommon /></RoutingDraftPage>
    <RoutingDraftPage v-else><RoutingWarp /></RoutingDraftPage>

    <NewPresetDialog :source="making" @close="making = null" @created="open" />
    <ImportPresetDialog v-model:open="importing" @added="imported" />
    <SharePresetDialog v-model:open="sharing" :preset="current ?? null" />
    <Dialog :open="removing !== null" :title="t('settings.presets.removeTitle')" @update:open="(o) => !o && (removing = null)">
      <p class="text-t2">
        {{ t('settings.presets.removeText', { name: removing?.name ?? '', base: baseName }) }}
      </p>
      <template #footer>
        <Button variant="ghost" class="sp" @click="removing = null">{{ t('common.cancel') }}</Button>
        <Button variant="danger" data-testid="preset-remove-confirm" @click="remove">{{ t('common.remove') }}</Button>
      </template>
    </Dialog>
    <Dialog :open="asking !== null" :title="t('adv.unsaved.title')" @update:open="(o) => !o && answer('stay')">
      <p class="text-t2">{{ t('adv.unsaved.text') }}</p>
      <template #footer>
        <Button variant="ghost" class="sp" data-testid="unsaved-leave" @click="answer('leave')">{{ t('adv.unsaved.leave') }}</Button>
        <Button variant="primary" data-testid="unsaved-save" @click="answer('save')"><Check />{{ t('common.save') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
