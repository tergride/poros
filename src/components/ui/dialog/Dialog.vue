<script setup lang="ts">
import { Check } from '@lucide/vue'
import { cn } from 'cn'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import type { HTMLAttributes } from 'vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'

import { Button } from '@/components/ui/button'

// The dialogs of Poros: a title row, tabs under it if any, a body that scrolls, and a footer of buttons.
// An editor passes `changed`: closing it then goes through `close` of the slots, Escape or the mask, and with changes
// asks first. «Save» of the question emits `save`, the editor's own save, which closes it once it succeeds.
const props = withDefaults(defineProps<{ title: string; class?: HTMLAttributes['class']; changed?: () => boolean; canSave?: boolean }>(), {
  class: undefined,
  changed: undefined,
  canSave: true,
})
const emit = defineEmits<{ save: [] }>()
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const asking = ref(false)
function close(): void {
  if (props.changed?.()) asking.value = true
  else open.value = false
}
function answer(choice: 'save' | 'leave' | 'stay'): void {
  asking.value = false
  if (choice === 'leave') open.value = false
  else if (choice === 'save') emit('save')
}
</script>

<template>
  <DialogRoot :open="open" @update:open="(shown) => (shown ? (open = true) : close())">
    <!-- Inside the app, so that a large text size scales the dialog with it. There only while open: the dialog opened
         last comes last, over the others, as it has the focus and the clicks. force-mount puts it there at once, not a
         tick later, when what loads in it would change what takes the first focus. -->
    <DialogPortal v-if="open" to="#app" force-mount>
      <DialogOverlay class="fixed inset-0 z-50 bg-s0/75" />
      <DialogContent
        :aria-describedby="undefined"
        :class="
          cn(
            'fixed top-1/2 left-1/2 z-50 flex max-h-[calc(100%-48px)] w-[520px] max-w-[calc(100%-32px)] -translate-x-1/2 -translate-y-1/2 flex-col rounded-[14px] border border-line2 bg-s2 shadow-[0_24px_60px_rgba(0,0,0,.55)] outline-none',
            props.class,
          )
        "
      >
        <div class="flex items-center gap-2.5 px-5 pt-4 pb-3 [&>svg]:size-5">
          <slot name="icon" />
          <DialogTitle class="text-[17px] font-semibold">{{ title }}</DialogTitle>
          <div class="ml-auto flex items-center gap-2"><slot name="actions" :close="close" /></div>
        </div>
        <slot name="tabs" />
        <div class="min-h-0 flex-1 overflow-auto px-5 pt-1 pb-[18px]"><slot /></div>
        <div v-if="$slots.footer" class="flex items-center gap-2 border-t border-line px-5 py-3 [&>.sp]:mr-auto">
          <slot name="footer" :close="close" />
        </div>
      </DialogContent>
    </DialogPortal>
    <Dialog v-if="changed" :open="asking" :title="t('dialog.unsaved.title')" @update:open="(shown) => !shown && answer('stay')">
      <p class="text-t2">{{ t('dialog.unsaved.text') }}</p>
      <template #footer>
        <Button variant="ghost" class="sp" data-testid="unsaved-leave" @click="answer('leave')">{{ t('dialog.unsaved.leave') }}</Button>
        <Button variant="primary" :disabled="!canSave" data-testid="unsaved-save" @click="answer('save')"><Check />{{ t('common.save') }}</Button>
      </template>
    </Dialog>
  </DialogRoot>
</template>
