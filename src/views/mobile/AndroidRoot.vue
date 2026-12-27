<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import AndroidView from '../AndroidView.vue'
import DailyView from './DailyView.vue'
import { native } from './client'

const { t } = useI18n()
const checkMode = ref<boolean>()
const failed = ref(false)
let timer: number | undefined
let generation = 0

// A recreated WebView can issue its first request before the plugin is attached.
// Only the current read may choose a screen. Never replay a VPN command.
function open(attempt = 0) {
  failed.value = false
  const current = ++generation
  function retry() {
    if (generation !== current) return
    ++generation
    window.clearTimeout(timer)
    if (attempt === 2) failed.value = true
    else timer = window.setTimeout(() => open(attempt + 1), 250 * (attempt + 1))
  }
  timer = window.setTimeout(retry, 4000)
  void native<{ checkMode: boolean }>('vpn.state').then(state => {
    if (generation !== current) return
    if (typeof state?.checkMode !== 'boolean') return retry()
    window.clearTimeout(timer)
    checkMode.value = state.checkMode
  }).catch(retry)
}

onMounted(() => open())
onUnmounted(() => {
  ++generation
  window.clearTimeout(timer)
})
</script>

<template>
  <AndroidView v-if="checkMode === true" />
  <DailyView v-else-if="checkMode === false" />
  <main v-else class="opening">
    <p role="status">{{ t(failed ? 'android.stateError' : 'android.loading') }}</p>
    <button v-if="failed" @click="open()">{{ t('android.check') }}</button>
  </main>
</template>

<style scoped>
.opening {
  box-sizing: border-box;
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  background: var(--s0);
  color: var(--t1);
  font: 16px/1.5 Onest, system-ui, sans-serif;
  text-align: center;
  padding: 20px;
}
button {
  background: var(--grad);
  color: var(--primary-foreground);
  min-height: 48px;
  padding: 10px 20px;
  margin-top: 16px;
  border: 0;
  border-radius: 17px;
  font: inherit;
}
</style>
