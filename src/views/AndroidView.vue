<script setup lang="ts">
import { CircleCheck, CircleAlert, LoaderCircle, RefreshCw } from '@lucide/vue'
import { invoke } from '@tauri-apps/api/core'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import mark from '@/assets/img/mark.png'
import portal from '@/assets/img/portal.jpg'
import wordmark from '@/assets/img/wordmark.png'
import { isCoreError } from '@/platform/core'
import { MethodAppInfo, type AppInfo } from '@/platform/core-types'

const { t } = useI18n()
const info = ref<AppInfo>()
const loading = ref(false)
const message = ref('android.loading')

async function check() {
  if (loading.value) return
  loading.value = true
  info.value = undefined
  message.value = 'android.loading'
  try {
    const result = await invoke<AppInfo>('core_call', { method: MethodAppInfo, params: null })
    if (!result.singBox || !result.xray) throw new Error('Missing core versions')
    info.value = result
    message.value = 'android.ready'
  } catch (error) {
    const reason = isCoreError(error) ? error.message : ''
    message.value = reason === 'key_unavailable' ? 'android.key'
      : reason === 'library_missing' ? 'android.library'
        : reason === 'data_damaged' ? 'android.data' : 'android.failed'
  } finally {
    loading.value = false
  }
}

onMounted(check)
</script>

<template>
  <main class="h-full overflow-auto bg-s0 text-t1">
    <div class="screen relative mx-auto flex min-h-full max-w-[480px] flex-col gap-5 px-5">
      <div class="absolute inset-x-0 top-0 h-[48%] bg-cover bg-center" :style="{ backgroundImage: `url(${portal})` }">
        <div class="absolute inset-0 bg-[linear-gradient(var(--s0),transparent_35%,transparent_58%,var(--s0))]" />
      </div>
      <div class="relative flex min-h-12 items-center gap-2">
        <img :src="mark" alt="" class="w-7" />
        <img :src="wordmark" alt="Poros" class="w-24" />
      </div>
      <section class="relative mt-auto grid gap-4 pt-40">
        <h1 class="font-disp text-2xl">{{ t('android.title') }}</h1>
        <div class="grid gap-4 rounded-2xl border border-line bg-s2 p-4">
          <div class="flex items-center gap-3 text-base" role="status" :class="loading ? 'text-t2' : info ? 'text-ok' : 'text-warn'">
            <LoaderCircle v-if="loading" class="size-5 shrink-0 animate-spin" />
            <CircleCheck v-else-if="info" class="size-5 shrink-0" />
            <CircleAlert v-else class="size-5 shrink-0" />
            {{ t(message) }}
          </div>
          <dl v-if="info" class="grid grid-cols-[auto_1fr] gap-3 border-t border-line pt-4 [&>dd]:text-right [&>dd]:font-mono">
            <dt>sing-box</dt><dd>{{ info.singBox }}</dd>
            <dt>Xray</dt><dd>{{ info.xray }}</dd>
          </dl>
        </div>
        <p class="text-t2">{{ t('android.note') }}</p>
        <button class="flex min-h-14 items-center justify-center gap-2 rounded-2xl bg-(image:--grad) text-base font-semibold text-primary-foreground disabled:opacity-60" :disabled="loading" @click="check">
          <RefreshCw class="size-5" />{{ t('android.check') }}
        </button>
      </section>
    </div>
  </main>
</template>

<style scoped>
.screen {
  padding-top: max(24px, env(safe-area-inset-top));
  padding-bottom: max(28px, env(safe-area-inset-bottom));
}
</style>
