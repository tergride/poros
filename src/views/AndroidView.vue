<script setup lang="ts">
import { CircleCheck, CircleAlert, LoaderCircle, Power, RefreshCw } from '@lucide/vue'
import { invoke } from '@tauri-apps/api/core'
import { computed, onMounted, onUnmounted, ref } from 'vue'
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
const phases = ['OFF', 'PERMISSION', 'STARTING', 'ON', 'OFFLINE', 'RETRYING', 'STOPPING', 'DENIED', 'FAILED'] as const
type Phase = typeof phases[number]
interface VpnState { phase: Phase, seconds: number, available: boolean, remote: boolean }
const vpn = ref<VpnState>()
const sending = ref(false)
const starting = ref(false)
const unavailable = ref(false)
const recovering = computed(() => vpn.value?.phase === 'OFFLINE' || vpn.value?.phase === 'RETRYING')
const active = computed(() => recovering.value || vpn.value?.phase === 'ON' || vpn.value?.phase === 'STARTING')
const uptime = computed(() => {
  const total = vpn.value?.seconds ?? 0
  return [Math.floor(total / 3600), Math.floor(total / 60) % 60, total % 60]
    .map(part => String(part).padStart(2, '0')).join(':')
})
let timer: number | undefined
let tapTimer: number | undefined
let revision = 0

async function syncVpn() {
  const current = ++revision
  window.clearTimeout(timer)
  try {
    const state = await invoke<VpnState>('core_call', { method: 'vpn.state', params: null })
    if (!state || !phases.includes(state.phase) || typeof state.available !== 'boolean' || typeof state.remote !== 'boolean'
      || !Number.isSafeInteger(state.seconds) || state.seconds < 0) throw new Error('Invalid VPN state')
    if (current !== revision) return
    vpn.value = state
    unavailable.value = false
  } catch {
    if (current === revision) unavailable.value = true
  } finally {
    if (current === revision && !document.hidden) timer = window.setTimeout(syncVpn, 1000)
  }
}

async function toggleVpn() {
  if (sending.value || starting.value) return
  sending.value = true
  try {
    const method = active.value ? 'vpn.stop' : 'vpn.start'
    if (method === 'vpn.start') {
      // A quick start can turn the second tap into an unintended cancellation.
      starting.value = true
      tapTimer = window.setTimeout(() => { starting.value = false }, 500)
    }
    await invoke('core_call', { method, params: null })
    await syncVpn()
  } catch {
    unavailable.value = true
  } finally {
    sending.value = false
  }
}

function visibility() {
  if (!document.hidden && info.value) void syncVpn()
}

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
    void syncVpn()
  } catch (error) {
    const reason = isCoreError(error) ? error.message : ''
    message.value = reason === 'key_unavailable' ? 'android.key'
      : reason === 'library_missing' ? 'android.library'
        : reason === 'data_damaged' ? 'android.data' : 'android.failed'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  document.addEventListener('visibilitychange', visibility)
  void check()
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', visibility)
  ++revision
  window.clearTimeout(timer)
  window.clearTimeout(tapTimer)
})
</script>

<template>
  <main>
    <div class="screen">
      <div class="portal" :style="{ backgroundImage: `url(${portal})` }" />
      <header>
        <img :src="mark" alt="" width="28" />
        <img :src="wordmark" alt="Poros" width="96" />
      </header>
      <section>
        <h1>{{ t('android.title') }}</h1>
        <div class="versions">
          <div role="status" :class="loading ? 'pending' : info ? 'ok' : 'warn'">
            <LoaderCircle v-if="loading" class="loading" :size="20" />
            <CircleCheck v-else-if="info" :size="20" />
            <CircleAlert v-else :size="20" />
            {{ t(message) }}
          </div>
          <dl v-if="info">
            <dt>sing-box</dt><dd>{{ info.singBox }}</dd>
            <dt>Xray</dt><dd>{{ info.xray }}</dd>
          </dl>
        </div>
        <template v-if="info && vpn && (vpn.available || active)">
          <div aria-live="polite">
            <div class="state" :class="{ ok: vpn.phase === 'ON' }">
              {{ t(`android.phase.${vpn.phase}`) }}
              <span v-if="vpn.phase === 'ON'">{{ uptime }}</span>
            </div>
            <p>{{ t(vpn.remote ? 'android.remote' : 'android.scope') }}</p>
            <p v-if="recovering" class="warn">{{ t('android.risk') }}</p>
          </div>
          <button :disabled="sending || starting || vpn.phase === 'PERMISSION' || vpn.phase === 'STOPPING'" @click="toggleVpn">
            <Power :size="20" />
            {{ t(vpn.phase === 'STARTING' ? 'android.cancel' : active ? 'android.disconnect' : 'android.connect') }}
          </button>
        </template>
        <p v-else-if="info && !unavailable">{{ t('android.note') }}</p>
        <p v-if="unavailable" role="alert" class="warn">{{ t('android.stateError') }}</p>
        <button v-if="!info || !vpn?.available && !active" :disabled="loading" @click="check">
          <RefreshCw :size="20" />{{ t('android.check') }}
        </button>
      </section>
    </div>
  </main>
</template>

<style scoped>
/* Android 10's original WebView skips styles inside CSS cascade layers. */
:global(body) { margin: 0; }
main {
  height: 100vh;
  overflow: auto;
  background: var(--s0);
  color: var(--t1);
  font: 14px/1.45 Onest, system-ui, sans-serif;
}
.screen, .screen * { box-sizing: border-box; margin: 0; }
.screen {
  position: relative;
  display: flex;
  flex-direction: column;
  max-width: 480px;
  min-height: 100%;
  margin: 0 auto;
  padding: 24px 20px 28px;
}
@supports (padding: max(1px, 2px)) {
  .screen {
    padding-top: max(24px, env(safe-area-inset-top));
    padding-bottom: max(28px, env(safe-area-inset-bottom));
  }
}
.portal {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  height: 48%;
  background: center / cover;
}
.portal::after {
  display: block;
  content: '';
  height: 100%;
  background: linear-gradient(var(--s0), transparent 35%, transparent 58%, var(--s0));
}
header, button, .state, [role=status] { display: flex; align-items: center; }
header { position: relative; min-height: 48px; }
.screen header img + img { margin-left: 8px; }
.screen section { position: relative; margin-top: auto; padding-top: 132px; }
section, .versions { display: grid; gap: 16px; }
h1 { font: 400 24px/1.35 Unbounded, Onest, sans-serif; }
.versions { background: var(--s2); border: 1px solid var(--line); padding: 16px; border-radius: 16px; }
.screen svg { flex: none; margin-right: 10px; }
dl { display: grid; gap: 12px; grid-template-columns: auto 1fr; border-top: 1px solid var(--line); padding-top: 16px; }
dd, .state span { text-align: right; font-family: 'JetBrains Mono', monospace; overflow-wrap: anywhere; }
.state { justify-content: space-between; font-weight: 600; }
[role=status], .state { font-size: 16px; line-height: 1.5; }
[aria-live] { display: grid; gap: 4px; }
p, .pending { color: var(--t2); }
.ok { color: var(--ok); }
.warn { color: var(--warn); }
button {
  justify-content: center;
  touch-action: manipulation;
  min-height: 56px;
  border: none;
  border-radius: 16px;
  background: var(--grad);
  color: var(--primary-foreground);
  font: 600 16px/1.5 Onest, sans-serif;
}
button:disabled { opacity: .6; }
.loading { animation: spin 1s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>
