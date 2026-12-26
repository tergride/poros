<script setup lang="ts">
import { ArrowLeft, ArrowRight, Check } from '@lucide/vue'
import { reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import portal from '@/assets/img/portal.jpg'
import wordmark from '@/assets/img/wordmark.png'
import { Button, Checkbox, RadioGroup, RadioItem } from '@/components/ui'
import { useFailure } from '@/composables/useReason'
import type { UiMode } from '@/composables/useUiMode'
import { urlScheme } from '@/platform'
import { useCoreStore } from '@/stores/core'

const core = useCoreStore()
// Boot mounts this screen after loading settings. Keep the choices local until the user finishes.
const initial = core.settings!
const { t, tm, rt } = useI18n()
const describe = useFailure()
const steps = ['mode', 'start'] as const
const step = ref(1)
const busy = ref(false)
const failure = ref('')
const modes: UiMode[] = ['simple', 'advanced']
const uiMode = ref<UiMode>(initial.uiMode === 'advanced' ? 'advanced' : 'simple')
const modeItems = (mode: UiMode): string[] => {
  const items: string[] = tm(`wizard.mode.${mode}Items`)
  return items.map((item) => rt(item))
}

const unixDesktop = Boolean(import.meta.env.VITE_POROS_UNIX_VERSION)
const startOptions = [
  { key: 'autostart', label: unixDesktop ? 'wizard.start.login' : 'wizard.start.autostart', hint: 'wizard.start.autostartHint' },
  { key: 'autoConnect', label: 'wizard.start.autoConnect', hint: 'wizard.start.autoConnectHint' },
] as const
const start = reactive({ autostart: initial.autostart, autoConnect: initial.autoConnect })
const takeLinks = ref(!!core.info?.urlSchemeSupported)

async function finish(): Promise<void> {
  if (busy.value) return
  busy.value = true
  failure.value = ''
  try {
    if (core.info?.urlSchemeSupported && takeLinks.value) await urlScheme.set(true)
    await core.updateSettings({ ...start, uiMode: uiMode.value, onboardingDone: true })
  } catch (error) {
    failure.value = describe(error)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex min-h-0 min-w-0 flex-1">
    <aside class="relative w-[clamp(360px,40%,560px)] flex-none bg-cover bg-center" :style="{ backgroundImage: `url(${portal})` }">
      <div class="absolute inset-0 bg-[linear-gradient(to_bottom,transparent_55%,color-mix(in_srgb,var(--s0)_92%,transparent)_100%)]" />
      <div class="absolute right-8 bottom-[30px] left-8 z-10">
        <img :src="wordmark" alt="Poros" class="mb-3 block h-[18px] w-auto" />
        <p class="max-w-[320px] text-sm text-t2">{{ t('wizard.tagline') }}</p>
      </div>
    </aside>
    <section class="flex min-w-0 flex-1 flex-col bg-s1">
      <nav class="flex flex-wrap items-center gap-y-2.5 px-11 pt-7" :aria-label="t('wizard.title')">
        <template v-for="(name, i) in steps" :key="name">
          <div
            :class="['flex items-center gap-[9px] text-[13px] font-medium', i + 1 <= step ? 'text-t1' : 'text-t3']"
            :aria-current="i + 1 === step ? 'step' : undefined"
          >
            <b
              :class="[
                'grid size-[26px] place-items-center rounded-full border font-mono text-xs font-medium',
                i + 1 < step && 'border-act bg-act text-white',
                i + 1 === step && 'border-transparent bg-[image:var(--grad)] text-white',
                i + 1 > step && 'border-line2 bg-s3 text-t2',
              ]"
            >
              <Check v-if="i + 1 < step" class="size-3.5" /><template v-else>{{ i + 1 }}</template>
            </b>
            {{ t(`wizard.steps.${name}`) }}
          </div>
          <span
            v-if="i < steps.length - 1"
            :class="['mx-2.5 h-0.5 flex-1 rounded-sm', i + 1 < step ? 'bg-[image:var(--road)]' : 'bg-line2']"
          />
        </template>
      </nav>

      <div class="flex min-h-0 flex-1 flex-col gap-4 overflow-auto px-11 pt-10 pb-5">
        <template v-if="step === 1">
          <h1 class="font-disp text-2xl leading-snug font-normal">{{ t('wizard.mode.title') }}</h1>
          <RadioGroup v-model="uiMode" :disabled="busy" class="grid grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-3" :aria-label="t('mode.menuLabel')">
            <label
              v-for="mode in modes"
              :key="mode"
              :class="[
                'flex cursor-pointer flex-col gap-2.5 rounded-xl border p-4 text-[13px] transition-colors',
                uiMode === mode
                  ? 'border-blue bg-s3 text-t2 shadow-[0_0_0_1px_var(--blue)]'
                  : 'border-line bg-s2 text-t3 hover:border-line2 hover:bg-s3',
              ]"
              :data-testid="`wizard-mode-${mode}`"
            >
              <span class="flex items-center justify-between gap-2.5">
                <strong class="text-sm font-semibold text-t1">{{ t(`wizard.mode.${mode}`) }}</strong>
                <RadioItem :value="mode" />
              </span>
              <span class="grid gap-1">
                <span
                  v-for="item in modeItems(mode)"
                  :key="item"
                  class="relative pl-3.5 before:absolute before:top-[.6em] before:left-0.5 before:size-1 before:rounded-full before:bg-current"
                >
                  {{ item }}
                </span>
              </span>
            </label>
          </RadioGroup>
          <p class="text-xs text-t3">{{ t('wizard.mode.note') }}</p>
        </template>

        <template v-else>
          <h1 class="font-disp text-2xl leading-snug font-normal">{{ t('wizard.start.title') }}</h1>
          <div class="grid gap-2.5">
            <label
              v-for="option in startOptions"
              :key="option.key"
              class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2"
            >
              <Checkbox v-model="start[option.key]" :disabled="busy" :data-testid="`wizard-${option.key}`" />
              <span>
                <strong class="mb-0.5 block font-medium">{{ t(option.label) }}</strong>
                <span class="text-xs text-t3">{{ t(option.hint) }}</span>
              </span>
            </label>
            <label v-if="core.info?.urlSchemeSupported" class="flex cursor-pointer gap-3.5 rounded-xl border border-line bg-s2 px-4 py-[15px] hover:border-line2">
              <Checkbox v-model="takeLinks" :disabled="busy" data-testid="wizard-links" />
              <span>
                <strong class="mb-0.5 block font-medium">{{ t('wizard.start.urlScheme') }}</strong>
                <span class="text-xs text-t3">{{ t('wizard.start.urlSchemeHint') }}</span>
              </span>
            </label>
          </div>
          <p class="text-xs text-t3">{{ t(unixDesktop ? 'wizard.start.loginNote' : 'wizard.start.note') }}</p>
        </template>

        <p v-if="failure" role="alert" class="text-sm text-warn">{{ failure }}</p>
      </div>

      <div class="flex items-center gap-2 border-t border-line px-11 py-4">
        <Button variant="ghost" class="mr-auto" :disabled="busy" @click="finish">{{ t('common.skip') }}</Button>
        <Button v-if="step > 1" variant="ghost" :disabled="busy" @click="step--">
          <ArrowLeft />{{ t('common.back') }}
        </Button>
        <Button v-if="step < steps.length" variant="primary" :disabled="busy" @click="step++">
          {{ t('common.next') }}<ArrowRight />
        </Button>
        <Button v-else variant="primary" :disabled="busy" @click="finish">{{ t('common.done') }}<Check /></Button>
      </div>
    </section>
  </div>
</template>
