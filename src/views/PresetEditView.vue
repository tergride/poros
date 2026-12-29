<script setup lang="ts">
import { ArrowLeft, Check, Layers, Lock, TextAlignStart } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'

import PresetEditor from '@/components/presets/PresetEditor.vue'
import { Banner, Button, Dialog, Input } from '@/components/ui'
import { useAttempt, useProfileRequest } from '@/composables/useAttempt'
import { providePresetDraft } from '@/composables/usePresetDraft'
import { useCoreStore } from '@/stores/core'

// The editor of a preset in the simple mode, a page of its own. It works on a draft: leaving with changes, «Cancel»
// too, asks first, and the next visit starts from what the core holds. Saving applies the preset too.
const core = useCoreStore()
const route = useRoute()
const router = useRouter()
const attempt = useAttempt()
const request = useProfileRequest(() => route.params.id)
const { t } = useI18n()
const editor = providePresetDraft()
const { draft, failure, listsOpen, toAdvancedOpen } = editor

watch(
  () => route.params.id,
  (id) => {
    if (id) void editor.load(String(id))
  },
  { immediate: true },
)

const baseName = computed(() => editor.shownName(core.presets.find((p) => p.id === draft.value?.basedOn)))
const back = () => router.push('/settings/presets')

const saving = ref(false)
async function store(): Promise<boolean> {
  const current = request()
  if (saving.value || !current()) return false
  saving.value = true
  try {
    const saved = await editor.save()
    if (!current() || !saved || draft.value?.id !== saved.id || editor.dirty.value) return false
    // The preset in use changes; a running connection takes it when the user restarts it from the chip.
    await core.updateSettings({ preset: saved.id })
    return current() && draft.value?.id === saved.id && !editor.dirty.value
  } catch (error) {
    await attempt(() => Promise.reject(error), current)
    return false
  } finally {
    saving.value = false
  }
}

async function save(): Promise<void> {
  if (await store()) await back()
}

// The question before leaving with changes: the answer resolves the navigation it holds.
const asking = ref<((go: boolean) => void) | null>(null)
function ask(): Promise<boolean> | boolean {
  asking.value?.(false)
  asking.value = null
  if (saving.value) return false
  if (!editor.dirty.value) return true
  return new Promise((resolve) => (asking.value = resolve))
}
onBeforeRouteLeave(ask)
onBeforeRouteUpdate((to, from) => to.params.id === from.params.id || ask())
function answer(choice: 'save' | 'leave' | 'stay'): void {
  const resolve = asking.value
  asking.value = null
  if (!resolve) return
  if (choice === 'leave') {
    editor.discard()
    resolve(true)
  } else if (choice === 'save') {
    void store().then(resolve)
  } else resolve(false)
}
</script>

<template>
  <div class="flex min-w-0 flex-1 flex-col">
    <div class="min-h-0 flex-1 overflow-auto px-7 pt-[22px] pb-7">
      <div class="mb-3 flex items-center gap-2">
        <Button variant="ghost" size="sm" @click="back"><ArrowLeft />{{ t('presetEdit.back') }}</Button>
        <span v-if="draft?.builtin" class="inline-flex h-[22px] items-center gap-[5px] rounded-md bg-s4 px-2 text-[11.5px] text-t2">
          <Lock class="size-3" />{{ t('presets.builtin') }}
        </span>
        <span v-if="draft?.basedOn" class="inline-flex h-[22px] items-center rounded-md bg-s4 px-2 text-[11.5px] text-t2" data-testid="preset-base">
          {{ t('presetEdit.copyOf', { name: baseName }) }}
        </span>
        <span v-if="draft?.advanced" class="inline-flex h-[22px] items-center rounded-md bg-s4 px-2 text-[11.5px] text-t2" data-testid="preset-advanced">
          {{ t('presets.advanced') }}
        </span>
        <template v-if="draft && !draft.builtin && !draft.advanced">
          <Button size="sm" class="ml-auto" data-testid="preset-to-advanced" @click="toAdvancedOpen = true"><Layers />{{ t('toAdvanced.button') }}</Button>
          <Button size="sm" data-testid="preset-lists" @click="listsOpen = true"><TextAlignStart />{{ t('presetLists.open') }}</Button>
        </template>
      </div>
      <Banner v-if="failure" class="mb-3" data-testid="preset-failure">{{ failure }}</Banner>
      <template v-if="draft">
        <p v-if="draft.builtin" class="mb-2.5 flex items-center gap-1.5 text-xs text-t3"><Lock class="size-3.5" />{{ t('presetEdit.builtinNote') }}</p>
        <label class="mb-3.5 flex max-w-[420px] flex-col gap-[5px]">
          <span class="text-[12.5px] text-t2">{{ t('presetEdit.name') }}</span>
          <Input v-if="draft.builtin" :model-value="editor.shownName(draft)" disabled data-testid="preset-name" />
          <Input v-else v-model="draft.name" :placeholder="t('presetEdit.namePlaceholder')" data-testid="preset-name" />
        </label>
        <PresetEditor />
      </template>
    </div>
    <div class="flex items-center gap-2 border-t border-line px-5 py-3">
      <Button variant="ghost" class="mr-auto" data-testid="preset-cancel" @click="back">{{ t('common.cancel') }}</Button>
      <Button variant="primary" :disabled="saving || !draft || draft.builtin" data-testid="preset-save" @click="save">{{ t('presetEdit.save') }}</Button>
    </div>
    <Dialog :open="asking !== null" :title="t('adv.unsaved.title')" @update:open="(o) => !o && answer('stay')">
      <p class="text-t2">{{ t('adv.unsaved.text') }}</p>
      <template #footer>
        <Button variant="ghost" class="sp" data-testid="unsaved-leave" @click="answer('leave')">{{ t('adv.unsaved.leave') }}</Button>
        <Button variant="primary" data-testid="unsaved-save" @click="answer('save')"><Check />{{ t('common.save') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
