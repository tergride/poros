<script setup lang="ts">
import { History, X } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

import changelog from '../../../CHANGELOG.md?raw'
import { Button, Dialog } from '@/components/ui'
import { noteBlocks, releaseHistory } from '@/lib/releaseNotes'
import { useCoreStore } from '@/stores/core'

const open = defineModel<boolean>('open', { default: false })
const core = useCoreStore()
const { t, locale } = useI18n()
const releases = computed(() => releaseHistory(changelog, core.updates, locale.value))
</script>

<template>
  <Dialog v-model:open="open" :title="t('updates.whatsNew')" class="max-h-[min(640px,calc(100%-48px))] w-[660px]">
    <template #icon><History /></template>
    <template #actions>
      <Button variant="ghost" size="icon-sm" :aria-label="t('common.close')" @click="open = false"><X /></Button>
    </template>
    <section tabindex="0" :aria-label="t('updates.whatsNew')" class="rounded-md select-text">
      <article v-for="release in releases" :key="release.version" class="grid gap-3 border-t border-line py-4 first:border-0 first:pt-0 last:pb-0">
        <div class="flex items-center gap-2.5">
          <h3 class="font-semibold">Poros {{ release.version }}</h3>
          <span v-if="release.version === core.updates.current" class="text-xs text-t3">{{ t('updates.installed') }}</span>
          <span v-else-if="release.version === core.updates.version" class="text-xs text-blue">{{ t('updates.pending') }}</span>
        </div>
        <component
          :is="block.list ? 'ul' : 'p'"
          v-for="(block, i) in noteBlocks(release.text)"
          :key="i"
          class="leading-relaxed wrap-anywhere text-t2"
          :class="block.list && 'list-disc space-y-2 pl-5 marker:text-blue'"
        >
          <component :is="block.list ? 'li' : 'span'" v-for="(line, j) in block.lines" :key="j">
            <template v-for="(part, k) in line" :key="k">
              <code v-if="part.code" class="rounded bg-s4 px-1 font-mono text-[13px]" :class="part.bold && 'font-semibold text-t1'">{{ part.text }}</code>
              <strong v-else-if="part.bold" class="font-semibold text-t1">{{ part.text }}</strong>
              <template v-else>{{ part.text }}</template>
            </template>
          </component>
        </component>
      </article>
    </section>
  </Dialog>
</template>
