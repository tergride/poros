<script setup lang="ts">
import { CircleCheck, CircleAlert, LoaderCircle, Power, RefreshCw } from '@lucide/vue'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

import mark from '@/assets/img/mark.png'
import portal from '@/assets/img/portal.jpg'
import wordmark from '@/assets/img/wordmark.png'
import { isCoreError } from '@/platform/core'

import { elapsed, type EngineVersions, native, readEngineVersions, startVpn } from './mobile/client'
import { useVpnStatus } from './mobile/useVpnStatus'

const { t } = useI18n()
type CheckResult =
  | { message: 'android.ready'; versions: EngineVersions }
  | { message: 'android.loading' | 'android.key' | 'android.library' | 'android.data' | 'android.failed'; versions?: never }
const result = ref<CheckResult>()
const info = computed(() => result.value?.versions)
const loading = computed(() => result.value?.message === 'android.loading')
const { vpn, phase, active, waiting, unavailable, sync, reset } = useVpnStatus()
const sending = ref(false)
const starting = ref(false)
const recovering = computed(() => phase.value === 'OFFLINE' || phase.value === 'RETRYING')
let tapTimer: number | undefined

async function toggleVpn() {
  if (sending.value || starting.value) return
  sending.value = true
  try {
    if (active.value) await native('vpn.stop')
    else {
      // A quick start can turn the second tap into an unintended cancellation.
      starting.value = true
      tapTimer = window.setTimeout(() => { starting.value = false }, 500)
      await startVpn()
    }
    await sync()
  } catch {
    unavailable.value = true
  } finally {
    sending.value = false
  }
}

async function check() {
  if (loading.value) return
  reset()
  result.value = { message: 'android.loading' }
  try {
    const versions = await readEngineVersions()
    if (!versions) throw new Error('Missing core versions')
    result.value = { message: 'android.ready', versions }
    void sync()
  } catch (error) {
    const reason = isCoreError(error) ? error.message : ''
    const message = reason === 'key_unavailable' ? 'android.key'
      : reason === 'library_missing' ? 'android.library'
        : reason === 'data_damaged' ? 'android.data' : 'android.failed'
    result.value = { message }
  }
}

onMounted(check)
onUnmounted(() => window.clearTimeout(tapTimer))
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
        <div class="versions" role="status" aria-atomic="true">
          <div class="result" :class="loading ? 'pending' : info ? 'ok' : 'warn'">
            <LoaderCircle v-if="loading" class="loading" :size="20" />
            <CircleCheck v-else-if="info" :size="20" />
            <CircleAlert v-else :size="20" />
            {{ t(result?.message ?? 'android.loading') }}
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
              <span v-if="vpn.phase === 'ON'">{{ elapsed(vpn.seconds) }}</span>
            </div>
            <p>{{ t(vpn.remote ? 'android.remote' : 'android.scope') }}</p>
            <p v-if="recovering" class="warn">{{ t('android.risk') }}</p>
          </div>
          <button :disabled="sending || starting || waiting" @click="toggleVpn">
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
header, button, .state, .result { display: flex; align-items: center; }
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
.result, .state { font-size: 16px; line-height: 1.5; }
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
