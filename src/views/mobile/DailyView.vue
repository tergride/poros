<script setup lang="ts">
import {
  Activity, ArrowDownLeft, ArrowLeft, ArrowUpRight, Camera, ChartNoAxesColumn, Check, ChevronRight, CircleCheck, CircleHelp, ClipboardPaste,
  Copy, DatabaseBackup, File, Gauge, Globe, HardDriveDownload, House, Info, Layers, LayoutGrid, Link, LoaderCircle, Lock,
  Logs, Pencil, Plus, Power, QrCode, RefreshCw, Search, Server, Settings2, Shield, SlidersHorizontal, Square, Star, Trash2, X,
} from '@lucide/vue'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import mark from '@/assets/img/mark.png'
import portal from '@/assets/img/portal.jpg'
import wordmark from '@/assets/img/wordmark.png'
import { isCoreError } from '@/platform/core'
import type { AppInfo } from '@/platform/core-types'

import { elapsed, favorites, filterGroups, mobile, native, startVpn } from './client'
import type { AppList, AppMode, Library, MobileGroup, MobileServer, PresetResult, PresetView, Preview, RouteAction, VpnEvent, VpnState } from './client'

const { t, te, locale } = useI18n()
const tabs = [
  { id: 'home', icon: House }, { id: 'servers', icon: Server },
  { id: 'routes', icon: Layers }, { id: 'more', icon: SlidersHorizontal },
] as const
type Tab = typeof tabs[number]['id']
type Panel = 'add' | 'subscription' | 'server' | 'linkType' | 'review' | 'backup' | 'restore' | 'remove' | 'connect' | 'change' | 'diagnose' | 'protection'
  | 'apps' | 'editRoutes' | 'deletePreset' | 'journal' | 'stats' | 'incoming' | ''
const tab = ref<Tab>('home')
const panel = ref<Panel>('')
const library = ref<Library>()
const core = ref<AppInfo>()
const vpn = ref<VpnState>()
const advanced = ref(false)
const events = ref<VpnEvent[]>([])
const preview = ref<Preview>()
const incoming = ref('')
const shareCurrent = computed(() => incoming.value === vpn.value?.pendingImport)
const routing = ref(false)
const text = ref('')
const name = ref('')
const password = ref('')
const search = ref('')
const onlyStarred = ref(false)
const stars = ref(favorites())
const busy = ref(false)
const problem = ref('')
const notice = ref('')
const target = ref<MobileGroup>()
const change = ref<{ id?: string, preset?: string }>()
const latency = ref<Record<string, number>>({})
const diagnosis = ref<{ ip: string, ms: number }>()
const screen = ref<HTMLElement>()
const phase = computed(() => vpn.value?.phase ?? 'OFF')
const active = computed(() => ['STARTING', 'ON', 'RETRYING', 'OFFLINE'].includes(phase.value))
const waiting = computed(() => ['PERMISSION', 'STOPPING'].includes(phase.value))
const first = computed(() => library.value && !library.value.groups.length)
const scope = computed(() => {
  const mode = vpn.value?.mode ?? 'all'
  return mode === 'all' ? t('daily.allApps') : mode === 'unknown' ? t('daily.unknown')
    : t('daily.modes.' + mode) + ' · ' + vpn.value?.count
})
const systemStatus = (value?: boolean | null) => t('daily.' + (value == null ? 'unknown' : value ? 'on' : 'off'))
const modes = ['all', 'only', 'except'] as const
const appList = ref<AppList>()
const mode = ref<AppMode>('all')
const packages = ref(new Set<string>())
const appSearch = ref('')
const confirmApps = ref(false)
const blockConfirmed = ref(false)
const split = computed(() => mode.value !== 'all')
const missing = computed(() => {
  const installed = new Set(appList.value?.apps.map(app => app.id))
  return [...packages.value].filter(id => !installed.has(id))
})
const filteredApps = computed(() => {
  const query = appSearch.value.trim().toLocaleLowerCase()
  return appList.value?.apps.filter(app => [app.name, app.id].some(value => value.toLocaleLowerCase().includes(query)))
})
const selected = computed(() => library.value?.servers.find(s => s.id === library.value?.server))
const pendingServer = computed(() => panel.value === 'change' && change.value?.id
  ? library.value?.servers.find(s => s.id === change.value?.id) : selected.value)
const acceptedRisk = ref(false)
const incompatibleDns = computed(() => {
  const id = panel.value === 'change' ? change.value?.preset : undefined
  return pendingServer.value?.tcpOnly && library.value?.udpDns?.includes(id || library.value.preset)
})
const canStart = computed(() => pendingServer.value?.supported && !incompatibleDns.value &&
  (!pendingServer.value.unencrypted || acceptedRisk.value))
watch([panel, pendingServer], () => { acceptedRisk.value = false })
const groups = computed(() => library.value ? filterGroups(library.value, search.value, stars.value, onlyStarred.value) : [])
const preset = computed(() => library.value?.presets.find(p => p.id === library.value?.preset))
const presetName = (id: string, label: string) => ['all', 'hardened'].includes(id) ? t('daily.' + id) : label
const directions = ['proxy', 'direct', 'block'] as const
const direction = ref<RouteAction>('proxy')
const draft = ref<PresetView>()
const editing = computed(() => library.value?.presets.find(p => p.id === draft.value?.id))
const locked = computed(() => active.value || waiting.value || busy.value)
const protocol = (s: MobileServer) => s.protocol.toUpperCase()
const flag = (country: string) => /^[A-Za-z]{2}$/.test(country)
  ? Array.from(country.toUpperCase(), c => String.fromCodePoint(c.charCodeAt(0) + 127397)).join('') : ''
const volume = (bytes: number) => {
  const scale = bytes >= 1073741824 ? 3 : bytes >= 1048576 ? 2 : 1
  return (bytes / (1024 ** scale)).toLocaleString(locale.value, { maximumFractionDigits: 1 }) + ' ' + ['','KB','MB','GB'][scale]
}
let timer: number | undefined
let revision = 0
let stopped = false
let lastToggle = -Infinity

function explain(err: unknown) {
  const code = isCoreError(err) ? err.message : ''
  if (code === 'canceled') return ''
  const key = 'daily.errors.' + code
  return te(key) ? t(key) : t('daily.errors.failed')
}

async function run(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  problem.value = notice.value = ''
  try { await task() }
  catch (err) { problem.value = explain(err) }
  finally { busy.value = false }
}

async function sync() {
  const current = ++revision
  window.clearTimeout(timer)
  try {
    const next = await native<VpnState>('vpn.state')
    if (current !== revision || stopped) return
    if (next.phase !== 'ON') diagnosis.value = undefined
    vpn.value = next
  } catch {
    if (current === revision) problem.value = t('android.stateError')
  } finally {
    if (current === revision && !document.hidden && !stopped) timer = window.setTimeout(sync, 1000)
  }
}
function resume() {
  if (!document.hidden) void sync()
}
async function refresh() {
  library.value = await mobile<Library>({ action: 'library' })
}
function initialize() {
  try { advanced.value = localStorage.getItem('poros-advanced') === 'true' }
  catch { /* Keep the default when WebView storage is unavailable. */ }
  return run(async () => {
    core.value = await native<AppInfo>('app.info')
    await refresh()
    await sync()
  })
}
function navigate(next: Tab) {
  tab.value = next
  problem.value = notice.value = ''
  if (screen.value) screen.value.scrollTop = 0
}
function show(next: Panel) {
  problem.value = notice.value = ''
  if (next && !panel.value) history.pushState({ sheet: true }, '')
  if (!next && panel.value) history.back()
  panel.value = next
}
function close() {
  if (busy.value) return
  show(panel.value === 'deletePreset' ? 'editRoutes' : '')
}
function back() {
  if (!busy.value) panel.value = ''
}
watch(panel, (next, previous) => {
  if (previous === 'incoming' && next !== 'review' && next !== 'linkType') {
    void mobile({ action: 'discardShare', token: incoming.value }).catch(() => {})
  }
  if (next !== 'journal') events.value = []
  if (next !== 'apps') appList.value = undefined
  if (next !== 'editRoutes' && next !== 'deletePreset') draft.value = undefined
  password.value = ''
  if (next !== 'server' && next !== 'subscription') text.value = name.value = ''
  if (previous === 'review' || (previous === 'linkType' && next !== 'review')) {
    if (preview.value) void mobile({ action: 'discard' }).catch(() => {})
    preview.value = undefined
  }
  if (next !== 'review') routing.value = false
})

function openPreset(id: string) {
  return run(async () => {
    const view = await mobile<PresetView>({ action: 'preset', id })
    if (view.builtin) view.name = t('daily.copyName', { name: presetName(id, view.name) })
    draft.value = view
    direction.value = 'proxy'
    show('editRoutes')
  })
}
function savePreset() {
  if (!draft.value || locked.value) return
  const { id, name, dns, default: other, lists } = draft.value
  return run(async () => {
    const result = await mobile<PresetResult>({ action: 'savePreset', edit: { id, name, dns, default: other, lists } })
    if ('problem' in result) {
      const { action, line, reason } = result.problem
      direction.value = action
      const key = reason === 'duplicate' ? 'duplicateRule' : 'invalidRule'
      problem.value = t('daily.' + key, { line, list: t('daily.routeAction.' + action) })
      return
    }
    show('')
    await refresh()
    notice.value = t(result.saved.id === library.value?.preset ? 'daily.savedPreset' : 'daily.choosePreset', { name: result.saved.name })
  })
}
function removePreset() {
  const view = draft.value
  if (locked.value || !view || view.builtin || panel.value !== 'deletePreset') return
  return run(async () => {
    await mobile({ action: 'removePreset', id: view.id })
    show('')
    await refresh()
  })
}

function openApps() {
  return run(async () => {
    const list = await mobile<AppList>({ action: 'applications' })
    list.apps.sort((a, b) => a.name.localeCompare(b.name, locale.value))
    appList.value = list
    appSearch.value = ''
    mode.value = list.mode
    packages.value = new Set(list.packages)
    confirmApps.value = blockConfirmed.value = false
    show('apps')
  })
}
function applyApps() {
  if (split.value && (!packages.value.size || missing.value.length)) return
  const saved = appList.value
  if (saved && !saved.invalid && !vpn.value?.policyError && saved.mode === mode.value
    && (!split.value || (saved.packages.length === packages.value.size && saved.packages.every(id => packages.value.has(id))))) {
    show('')
    return
  }
  if (!confirmApps.value && (active.value || (split.value && vpn.value?.lockdown))) {
    confirmApps.value = true
    return
  }
  return run(async () => {
    try {
      await mobile({ action: 'applyApps', mode: mode.value, packages: split.value ? [...packages.value] : [],
        reconnect: active.value && confirmApps.value, blockConfirmed: blockConfirmed.value })
      show('')
    } finally { await sync() }
  })
}
function vpnSettings() {
  return run(async () => { await mobile({ action: 'vpnSettings' }) })
}

function begin(next: Panel) {
  if (active.value || waiting.value) { problem.value = t('daily.errors.disconnect_first'); return }
  show(next)
}
function review(request: Parameters<typeof mobile>[0]) {
  if (active.value || waiting.value) { problem.value = t('daily.errors.disconnect_first'); return }
  return run(async () => {
    preview.value = await mobile<Preview>(request)
    show(preview.value.kind === 'link' || preview.value.kind === 'subscriptionLink' ? 'linkType' : 'review')
  })
}
function paste() {
  return run(async () => {
    const clip = await mobile<{ text: string }>({ action: 'paste' })
    if (!clip.text) { problem.value = t('daily.emptyClipboard'); return }
    text.value = clip.text
  })
}
function apply() {
  const p = preview.value
  if (!p) return
  return run(async () => {
    await mobile({ action: 'confirm', token: p.token, routing: routing.value })
    preview.value = undefined
    show('')
    search.value = ''
    onlyStarred.value = false
    latency.value = {}
    await refresh()
    navigate('servers')
    notice.value = t('daily.applied', { n: p.count })
  })
}
function save() {
  return run(async () => {
    await mobile({ action: 'backup', password: password.value })
    show('')
    notice.value = t('daily.saved')
  })
}
function remove() {
  const group = target.value
  if (!group) return
  return run(async () => {
    await mobile({ action: 'remove', id: group.id })
    show('')
    await refresh()
    if (first.value) navigate('home')
  })
}
function star(id: string) {
  if (stars.value.has(id)) stars.value.delete(id)
  else stars.value.add(id)
  try { localStorage.setItem('poros-favorites', JSON.stringify([...stars.value])) }
  catch { problem.value = t('daily.errors.failed') }
}
function toggle() {
  if (performance.now() - lastToggle < 500 || busy.value || waiting.value) return
  if (vpn.value?.alwaysOn) return vpnSettings()
  if (!active.value) {
    if (!selected.value?.supported) { navigate('servers'); return }
    show('connect')
    return
  }
  return run(async () => {
    lastToggle = performance.now()
    await native('vpn.stop')
    await sync()
  })
}
function start() {
  if (!canStart.value) return
  const approval = pendingServer.value?.unencrypted ? pendingServer.value.id : undefined
  return run(async () => {
    show('')
    lastToggle = performance.now()
    await startVpn(approval)
    await sync()
  })
}
function choose(next: { id?: string, preset?: string }) {
  if (next.id && next.id === selected.value?.id) { navigate('home'); return }
  if (next.preset && next.preset === preset.value?.id) return
  if (vpn.value?.alwaysOn) { show('protection'); return }
  change.value = next
  if (active.value) show('change')
  else void switchTo()
}
function switchTo() {
  const next = change.value
  const restart = active.value
  if (!next || (restart && (panel.value !== 'change' || !canStart.value))) return
  const approval = pendingServer.value?.unencrypted ? pendingServer.value.id : undefined
  return run(async () => {
    if (restart) {
      await native('vpn.stop')
      for (let n = 0; n < 40; ++n) {
        await sync()
        if (phase.value === 'OFF') break
        await new Promise(resolve => window.setTimeout(resolve, 200))
      }
      if (phase.value !== 'OFF') { problem.value = t('daily.errors.disconnect_first'); return }
    }
    await mobile({ action: 'select', ...next })
    await refresh()
    show('')
    if (next.id) navigate('home')
    if (restart) {
      await startVpn(approval)
      await sync()
    }
  })
}
const testing = ref(false)
let lastTile = ''
watch([vpn, busy, testing], () => {
  const tile = vpn.value?.pendingTile
  if (tile && tile !== lastTile && library.value && !busy.value && !testing.value && !document.hidden) {
    lastTile = tile
    const available = !panel.value && !vpn.value?.pendingImport
    void mobile<{ claimed: boolean }>({ action: 'claimTile', token: tile }).then(({ claimed }) => {
      if (!claimed || !available || stopped || document.hidden || locked.value || testing.value || panel.value ||
        vpn.value?.pendingImport || vpn.value?.alwaysOn) return
      if (first.value) begin('add')
      else if (!selected.value?.supported) navigate('servers')
      else show('connect')
    }).catch(() => { if (!stopped) problem.value = t('android.stateError') })
  }
  const token = vpn.value?.pendingImport
  if (!token || token === incoming.value || !library.value || panel.value || busy.value || testing.value || document.hidden) return
  incoming.value = token
  show('incoming')
})
const tcpServers = computed(() => groups.value.flatMap(g => g.items).filter(s => s.supported && s.tcpLatency))
let batch = 0
async function testLatency() {
  const current = ++batch
  if (testing.value) { testing.value = false; return }
  if (active.value || waiting.value) { problem.value = t('daily.errors.disconnect_first'); return }
  testing.value = true
  for (const server of tcpServers.value) {
    if (current !== batch || stopped || active.value || tab.value !== 'servers') break
    try {
      const result = await mobile<{ ms: number }>({ action: 'latency', id: server.id })
      if (current === batch) latency.value[server.id] = result.ms
    } catch { if (current === batch) latency.value[server.id] = -1 }
  }
  if (current === batch) testing.value = false
}
function toggleAdvanced() {
  advanced.value = !advanced.value
  try { localStorage.setItem('poros-advanced', String(advanced.value)) }
  catch { problem.value = t('daily.errors.failed') }
}
function readJournal(clear = false) {
  return run(async () => {
    const result = await mobile<{ entries: VpnEvent[] }>({ action: clear ? 'clearJournal' : 'journal' })
    events.value = result.entries
    show('journal')
  })
}
function diagnose() {
  show('diagnose')
  if (phase.value === 'ON') void run(async () => {
    diagnosis.value = await native<{ ip: string, ms: number }>('vpn.diagnose')
  })
}

onMounted(() => {
  document.addEventListener('visibilitychange', resume)
  window.addEventListener('popstate', back)
  void initialize()
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', resume)
  window.removeEventListener('popstate', back)
  stopped = true
  ++revision
  window.clearTimeout(timer)
})
</script>

<template>
  <div class="daily">
    <main ref="screen" :aria-hidden="panel ? 'true' : undefined">
      <section v-if="!library || first || tab === 'home'" class="home" :class="{ welcome: first || !library }">
        <div class="portal" :style="{ backgroundImage: 'url(' + portal + ')' }">
          <div class="brand">
            <img :src="mark" width="25" alt="" /><img :src="wordmark" width="94" alt="Poros" />
            <button v-if="!first && library" class="shield" @click="show('protection')"><Shield />{{ t('daily.protection') }}</button>
          </div>
        </div>
        <div v-if="!library" class="stack">
          <h1>{{ busy ? t('android.loading') : t('android.failed') }}</h1>
          <button v-if="!busy" class="primary" @click="initialize">{{ t('android.check') }}</button>
        </div>
        <div v-else-if="first" class="stack">
          <h1>{{ t('daily.welcome') }}</h1>
          <p>{{ t('daily.intro') }}</p>
          <button class="primary" :disabled="busy" @click="begin('add')"><Plus />{{ t('daily.add') }}</button>
          <button class="secondary" :disabled="busy" @click="review({ action: 'open', kind: 'qr' })"><QrCode />{{ t('daily.qr') }}</button>
          <button class="plain" :disabled="busy" @click="begin('restore')"><DatabaseBackup />{{ t('daily.restore') }}</button>
        </div>
        <div v-else class="stack">
          <div class="status" role="status" :class="{ ok: phase === 'ON', warn: ['RETRYING','OFFLINE','DENIED','FAILED'].includes(phase) }">
            <i />{{ t('android.phase.' + phase) }} <b v-if="phase === 'ON'">· {{ elapsed(vpn?.seconds ?? 0) }}</b>
          </div>
          <button class="choice" @click="navigate('servers')"><span v-if="selected">{{ flag(selected.country) }}</span>
            <strong>{{ selected?.name ?? t('daily.choose') }}</strong><ChevronRight /></button>
          <p v-if="selected" class="muted">{{ selected.protocol.toUpperCase() }} · {{ library.groups.find(g => g.id === selected?.group)?.name }}</p>
          <p v-if="phase === 'RETRYING' || phase === 'OFFLINE'" class="warn">{{ t('android.risk') }}</p>
          <div class="stats">
            <div><small><ArrowDownLeft />{{ t('daily.rx') }}</small><b>{{ phase === 'ON' ? volume(vpn?.rx ?? 0) : '—' }}</b></div>
            <div><small><ArrowUpRight />{{ t('daily.tx') }}</small><b>{{ phase === 'ON' ? volume(vpn?.tx ?? 0) : '—' }}</b></div>
            <div><small><Gauge />{{ t('daily.ping') }}</small><b>{{ diagnosis ? diagnosis.ms + ' ' + t('daily.ms') : '—' }}</b></div>
          </div>
          <button :class="active ? 'secondary' : 'primary'" :disabled="waiting || busy || testing" @click="toggle">
            <Shield v-if="vpn?.alwaysOn" /><Square v-else-if="active" /><Power v-else />
            {{ vpn?.alwaysOn ? t('daily.vpnSettings') : active ? t('android.disconnect') : selected?.supported ? t('android.connect') : t('daily.choose') }}
          </button>
          <p v-if="vpn?.policyError" class="warn">{{ t('daily.errors.invalid_apps') }}</p>
          <div class="card">
            <button class="row" @click="navigate('routes')"><Layers />{{ t('daily.preset') }}<small class="end">{{ presetName(library.preset, preset?.name ?? '') }}</small><ChevronRight /></button>
            <button class="row" @click="openApps"><LayoutGrid />{{ t('daily.apps') }}<small class="end">{{ scope }}</small><ChevronRight /></button>
          </div>
          <button class="row muted" @click="diagnose"><Activity />{{ t('daily.diagnose') }}<ChevronRight class="end" /></button>
        </div>
      </section>

      <section v-else-if="tab === 'servers'" class="page stack">
        <header><h1>{{ t('daily.servers') }}</h1><button class="icon" :aria-label="t('daily.add')" :disabled="testing" @click="begin('add')"><Plus /></button></header>
        <label class="search"><Search /><input v-model="search" type="search" :placeholder="t('daily.search')" :aria-label="t('daily.search')" /></label>
        <div class="tools">
          <button class="secondary grow" :disabled="busy || (!testing && !tcpServers.length)" @click="testLatency"><Gauge />{{ testing ? t('android.cancel') : t('daily.latency') }}</button>
          <button class="icon" :class="{ starred: onlyStarred }" :aria-pressed="onlyStarred" :aria-label="t('daily.starred')" @click="onlyStarred = !onlyStarred"><Star /></button>
        </div>
        <p v-if="!groups.length">{{ t('daily.empty') }}</p>
        <article v-for="group in groups" :key="group.id" class="card">
          <header class="group"><div class="grow"><strong>{{ group.name }}</strong><small>{{ t('daily.count', { n: group.items.length }) }}</small></div>
            <button v-if="group.kind === 'subscription'" class="icon" :disabled="busy || testing" :aria-label="t('daily.update')" @click="review({ action:'preview', kind:'update', id:group.id })"><RefreshCw /></button>
            <button class="icon" :aria-label="t('daily.remove')" :disabled="busy || testing" @click="target = group; begin('remove')"><Trash2 /></button>
          </header>
          <div v-if="group.total > 0" class="quota"><small>{{ volume(group.used) }} / {{ volume(group.total) }}</small><progress :value="group.used" :max="group.total" /></div>
          <small v-if="group.expire > 0" class="expiry">{{ t('daily.expires', { date: new Date(group.expire).toLocaleDateString(locale) }) }}</small>
          <div v-for="server in group.items" :key="server.id" class="item" :class="{ chosen: server.id === library.server }">
            <button class="row grow" :disabled="busy || testing || waiting || !server.supported" @click="choose({ id: server.id })">
              <span v-if="flag(server.country)" class="flag">{{ flag(server.country) }}</span><Globe v-else />
              <span class="grow">{{ server.name }}<small>{{ protocol(server) }}{{ !server.supported ? ' · ' + t('daily.unsupported') : '' }}</small></span>
              <Check v-if="server.id === library.server" class="ok" />
              <small v-if="latency[server.id]" class="ok">{{ latency[server.id] === -1 ? '—' : latency[server.id] + ' ' + t('daily.ms') }}</small>
            </button>
            <button class="icon" :class="{ starred: stars.has(server.id) }" :aria-label="t('daily.starred')" :aria-pressed="stars.has(server.id)" @click="star(server.id)"><Star /></button>
          </div>
        </article>
      </section>

      <section v-else-if="tab === 'routes'" class="page stack">
        <h1>{{ t('daily.routes') }}</h1>
        <div class="card">
          <button class="row" @click="openApps"><LayoutGrid />{{ t('daily.apps') }}<small class="end">{{ scope }}</small><ChevronRight /></button>
        </div>
        <p>{{ t('daily.preset') }}</p>
        <div class="card">
          <div v-for="route in library.presets" :key="route.id" class="item">
            <button class="row grow" :disabled="busy || waiting || testing" :aria-pressed="route.id === library.preset" @click="choose({ preset: route.id })">
              <CircleCheck v-if="route.id === library.preset" class="ok" /><i v-else class="radio" />
              <span>{{ presetName(route.id, route.name) }}<small>{{ route.builtin ? t('daily.' + route.id + 'Hint') : t('daily.rules', { n: route.rules }) }}</small></span>
            </button>
            <button class="icon" :disabled="busy || testing" :aria-label="t(route.builtin ? 'daily.copyPreset' : 'daily.editPreset', { name: presetName(route.id, route.name) })" @click="openPreset(route.id)">
              <Copy v-if="route.builtin" /><Pencil v-else />
            </button>
          </div>
        </div>
        <div class="card">
          <button class="row" :disabled="!preset || busy || testing" @click="preset && openPreset(preset.id)"><Globe />DNS<small class="end">{{ t('daily.remoteDns') }}</small><ChevronRight /></button>
          <button class="row" @click="show('protection')"><Lock />{{ t('daily.protection') }}<ChevronRight class="end" /></button>
        </div>
        <p>{{ t('daily.routingOrder') }}</p>
      </section>

      <section v-else class="page stack">
        <h1>{{ t('daily.more') }}</h1>
        <div class="card">
          <button class="row" role="switch" :aria-checked="advanced" @click="toggleAdvanced">
            <Settings2 /><span class="grow">{{ t('daily.advanced') }}<small>{{ t('daily.advancedHint') }}</small></span><i class="switch" />
          </button>
        </div>
        <div class="card">
          <button class="row" @click="openApps"><LayoutGrid />{{ t('daily.apps') }}<small class="end">{{ scope }}</small><ChevronRight /></button>
          <button class="row" @click="diagnose"><Activity />{{ t('daily.diagnose') }}<ChevronRight class="end" /></button>
          <button class="row" @click="show('protection')"><Shield />{{ t('daily.protection') }}<ChevronRight class="end" /></button>
        </div>
        <template v-if="advanced">
          <p>{{ t('daily.monitoring') }}</p>
          <div class="card">
            <button class="row" :disabled="busy" @click="readJournal()"><Logs />{{ t('daily.journal') }}<ChevronRight class="end" /></button>
            <button class="row" @click="show('stats')"><ChartNoAxesColumn />{{ t('daily.stats') }}<ChevronRight class="end" /></button>
          </div>
        </template>
        <p>{{ t('daily.transfer') }}</p>
        <div class="card">
          <button class="row" @click="begin('restore')"><DatabaseBackup />{{ t('daily.restore') }}<ChevronRight class="end" /></button>
          <button class="row" @click="begin('backup')"><HardDriveDownload />{{ t('daily.backup') }}<ChevronRight class="end" /></button>
        </div>
        <div class="card"><div class="row">sing-box <small class="end">{{ core?.singBox }}</small></div><div class="row">Xray <small class="end">{{ core?.xray }}</small></div></div>
      </section>
    </main>
    <aside v-if="!panel && (problem || notice || busy)" role="status" :class="{ warn: problem }">
      <LoaderCircle v-if="busy" class="spinner" />{{ busy ? t('daily.busy') : problem || notice }}
      <button v-if="!busy" class="icon end" :aria-label="t('daily.close')" @click="problem = notice = ''"><X /></button>
    </aside>
    <nav v-if="library && !first" :aria-hidden="panel ? 'true' : undefined">
      <button v-for="item in tabs" :key="item.id" :class="{ here: item.id === tab }" :disabled="busy" @click="navigate(item.id)">
        <span><component :is="item.icon" /></span>{{ t('daily.' + item.id) }}
      </button>
    </nav>

    <section v-if="panel === 'apps' && appList" class="app-picker" role="dialog" aria-modal="true" aria-labelledby="appsTitle">
      <header><button class="icon" :aria-label="t('daily.close')" :disabled="busy" @click="close"><ArrowLeft /></button>
        <h2 id="appsTitle">{{ t('daily.apps') }}</h2></header>
      <div class="scroll stack">
        <div class="modes">
          <button v-for="item in modes" :key="item" :aria-pressed="item === mode" :disabled="busy"
            @click="mode = item; confirmApps = blockConfirmed = false">{{ t('daily.modes.' + item) }}</button>
        </div>
        <p v-if="appList.invalid" class="warn">{{ t('daily.errors.invalid_apps') }}</p>
        <p class="hint" :class="{ warn: split && vpn?.lockdown }"><Info />{{ t('daily.' + (split && vpn?.lockdown ? 'blockedApps.' : 'appHint.') + mode) }}</p>
        <template v-if="confirmApps">
          <p class="warn">{{ t('daily.restart') }}</p>
          <label v-if="split && vpn?.lockdown" class="row"><input v-model="blockConfirmed" type="checkbox" />{{ t('daily.confirmBlock') }}</label>
          <button class="plain" :disabled="busy" @click="confirmApps = blockConfirmed = false">{{ t('daily.editApps') }}</button>
        </template>
        <template v-else-if="split">
          <label class="search"><Search /><input v-model="appSearch" type="search" :placeholder="t('daily.findApp')" :aria-label="t('daily.findApp')" /></label>
          <p>{{ t('daily.selectedApps', { count: packages.size, total: appList.apps.length }) }}</p>
          <button v-for="id in missing" :key="id" class="row warn" :disabled="busy" @click="packages.delete(id)">{{ t('daily.missingApp', { id }) }}<X class="end" /></button>
          <div class="card">
            <label v-for="app in filteredApps" :key="app.id" class="row">
              <LayoutGrid /><span class="grow">{{ app.name }}<small>{{ app.id }}</small></span>
              <input v-model="packages" :value="app.id" :disabled="busy" type="checkbox" />
            </label>
          </div>
          <p v-if="!filteredApps?.length">{{ t('daily.empty') }}</p>
          <small>{{ t('daily.visibility') }}</small>
        </template>
        <button v-else class="row card" @click="show('protection')"><Shield />{{ t('daily.protection') }}<ChevronRight class="end" /></button>
      </div>
      <footer class="stack">
        <p v-if="problem" role="alert" class="warn">{{ problem }}</p>
        <p v-else-if="split && !packages.size" class="warn">{{ t('daily.pickApp') }}</p>
        <button class="primary" :disabled="busy || waiting || (split && (!packages.size || !!missing.length || (confirmApps && !!vpn?.lockdown && !blockConfirmed)))" @click="applyApps">
          {{ t(confirmApps ? 'daily.reconnect' : 'daily.done') }}
        </button>
      </footer>
    </section>
    <div v-else-if="panel" class="scrim" @click.self="close">
      <section :key="panel" class="sheet stack" role="dialog" aria-modal="true" aria-labelledby="sheetTitle">
        <header><h2 id="sheetTitle">{{ t('daily.' + panel) }}</h2><button class="icon" :aria-label="t('daily.close')" :disabled="busy" @click="close"><X /></button></header>
        <template v-if="panel === 'add'">
          <div class="card">
            <button class="row" @click="show('subscription')"><Link />{{ t('daily.subscription') }}<ChevronRight class="end" /></button>
            <button class="row" @click="show('server')"><Server />{{ t('daily.server') }}<ChevronRight class="end" /></button>
            <button class="row" :disabled="locked" @click="review({ action: 'camera', title: t('daily.cameraHint') })"><Camera />{{ t('daily.camera') }}<ChevronRight class="end" /></button>
            <button class="row" :disabled="busy" @click="review({ action: 'open', kind: 'qr' })"><QrCode />{{ t('daily.qr') }}<ChevronRight class="end" /></button>
            <button class="row" :disabled="busy" @click="review({ action: 'open', kind: 'text', name: t('daily.file') })"><File />{{ t('daily.file') }}<ChevronRight class="end" /></button>
            <button class="row" @click="show('restore')"><DatabaseBackup />{{ t('daily.restore') }}<ChevronRight class="end" /></button>
          </div>
        </template>
        <template v-else-if="panel === 'incoming'">
          <p>{{ t('daily.incomingHint') }}</p>
          <p>{{ t('daily.fetch') }}</p>
          <p v-if="!shareCurrent && !busy && !problem" class="warn">{{ t('daily.errors.share_expired') }}</p>
          <p v-else-if="active || waiting" class="warn">{{ t('daily.errors.disconnect_first') }}</p>
          <button class="primary" :disabled="locked || !shareCurrent" @click="review({ action: 'reviewShare', token: incoming })">{{ t('daily.review') }}</button>
        </template>
        <template v-else-if="panel === 'linkType' && preview">
          <p v-if="preview.kind === 'link'">{{ t('daily.chooseLink') }}</p>
          <p>{{ t('daily.fetch') }}</p>
          <div class="card">
            <button class="row" :disabled="locked" @click="review({ action: 'resolveLink', kind: 'subscription', token: preview.token })"><Link />{{ t('daily.subscription') }}<ChevronRight class="end" /></button>
            <button v-if="preview.kind === 'link'" class="row" :disabled="locked" @click="review({ action: 'resolveLink', kind: 'server', token: preview.token })">
              <Server /><span>{{ t('daily.server') }}<small>{{ t('daily.localPreview') }}</small></span><ChevronRight class="end" />
            </button>
          </div>
        </template>
        <template v-else-if="panel === 'subscription' || panel === 'server'">
          <label>{{ t('daily.group') }}<input v-model="name" maxlength="96" :disabled="busy" autocomplete="off" /></label>
          <label>{{ t(panel === 'subscription' ? 'daily.subscriptionInput' : 'daily.serverInput') }}<textarea v-model="text" rows="4" :disabled="busy" autocapitalize="off" autocomplete="off" :spellcheck="false" /></label>
          <button class="plain" :disabled="busy" @click="paste"><ClipboardPaste />{{ t('daily.paste') }}</button>
          <p>{{ t(panel === 'subscription' ? 'daily.fetch' : 'daily.localPreview') }}</p>
          <button class="primary" :disabled="locked || !text.trim()" @click="review({ action:'preview', kind: panel, text, name })">{{ t('daily.review') }}</button>
        </template>
        <template v-else-if="panel === 'review' && preview">
          <strong>{{ preview.name || t('daily.restore') }}</strong>
          <p>{{ t('daily.summary', { n: preview.count, skipped: preview.skipped, duplicates: preview.duplicates }) }}</p>
          <div class="card"><div v-for="(sample, i) in preview.names" :key="i" class="row">{{ sample }}</div></div>
          <p v-if="preview.unsupported" class="warn">{{ t('daily.limited', { n: preview.unsupported }) }}</p>
          <template v-if="preview.backup">
            <p class="warn">{{ t('daily.replace') }}</p>
            <label v-if="preview.routing" class="row"><input v-model="routing" type="checkbox" />{{ t('daily.replaceRoutes', { n: preview.backup.presets }) }}</label>
            <p v-else-if="preview.backup.parts.includes('routing')" class="warn">{{ t('daily.incompatible') }}</p>
          </template>
          <button class="primary" :disabled="busy" @click="apply">{{ t(preview.backup ? 'daily.applyRestore' : preview.kind === 'update' ? 'daily.update' : 'daily.import') }}</button>
        </template>
        <template v-else-if="panel === 'restore' || panel === 'backup'">
          <p>{{ t(panel === 'restore' ? 'daily.restoreHint' : 'daily.backupHint') }}</p>
          <label>{{ t('daily.password') }}<input v-model="password" type="password" autocomplete="off" :disabled="busy" /></label>
          <button class="primary" :disabled="busy || !password.trim()" @click="panel === 'restore' ? review({ action: 'open', kind:'backup', password }) : save()">{{ t(panel === 'restore' ? 'daily.open' : 'daily.save') }}</button>
        </template>
        <template v-else-if="panel === 'remove'">
          <p>{{ t('daily.deleteHint', { name: target?.name }) }}</p>
          <button class="secondary warn" :disabled="busy" @click="remove">{{ t('daily.remove') }}</button>
        </template>
        <template v-else-if="panel === 'editRoutes' && draft">
          <p v-if="draft.builtin">{{ t('daily.builtinCopy') }}</p>
          <label>{{ t('daily.presetName') }}<input v-model="draft.name" :disabled="locked" maxlength="96" autocomplete="off" /></label>
          <label>DNS · {{ t('daily.remoteDns') }}
            <input v-model="draft.dns" :disabled="locked" :placeholder="t('daily.defaultDns')" autocomplete="off" autocapitalize="off" spellcheck="false" />
            <small>{{ t('daily.dnsFormat') }}</small>
          </label>
          <strong>{{ t('daily.routeLists') }}</strong>
          <div class="modes" role="group" :aria-label="t('daily.routeLists')">
            <button v-for="item in directions" :key="item" :aria-pressed="direction === item" @click="direction = item">{{ t('daily.routeAction.' + item) }}</button>
          </div>
          <label>{{ t(draft.advanced ? 'daily.advancedLines' : 'daily.routeLines') }}
            <textarea v-model="draft.lists[direction]" :disabled="locked" :aria-label="t('daily.routeAction.' + direction)" rows="4" autocomplete="off" autocapitalize="off" spellcheck="false"></textarea>
          </label>
          <small v-if="draft.hidden">{{ t('daily.extraRules', { n: draft.hidden }) }}</small>
          <strong>{{ t('daily.routeDefault') }}</strong>
          <div class="modes" role="group" :aria-label="t('daily.routeDefault')">
            <button v-for="item in directions" :key="item" :disabled="locked" :aria-pressed="draft.default === item" @click="draft.default = item">{{ t('daily.routeAction.' + item) }}</button>
          </div>
          <p v-if="draft.default === 'direct' || draft.lists.direct.trim()" class="warn">{{ t('daily.directTraffic') }}</p>
          <p v-if="active || waiting" class="warn">{{ t('daily.errors.disconnect_first') }}</p>
          <button class="primary" :disabled="locked || !draft.name.trim()" @click="savePreset">{{ t(draft.builtin ? 'daily.saveCopy' : 'daily.savePreset') }}</button>
          <button v-if="!draft.builtin" class="secondary" :disabled="locked" @click="show('deletePreset')"><Trash2 />{{ t('daily.deletePreset') }}</button>
        </template>
        <template v-else-if="panel === 'deletePreset' && draft">
          <p>{{ t('daily.deletePresetHint', { name: editing?.name }) }}</p>
          <button class="primary" :disabled="locked" @click="removePreset">{{ t('daily.deletePreset') }}</button>
        </template>
        <template v-else-if="panel === 'connect' || panel === 'change'">
          <strong v-if="pendingServer">{{ pendingServer.name }} · {{ protocol(pendingServer) }}</strong>
          <p>{{ t(panel === 'connect' ? 'daily.consent' : 'daily.restart') }}</p>
          <p class="warn">{{ !vpn?.mode || vpn.mode === 'all' ? t('daily.scope') : scope + '. ' + t('daily.splitRisk') }}</p>
          <p v-if="panel === 'connect'">{{ t('daily.monitor') }}</p>
          <p v-if="pendingServer?.tcpOnly" class="warn">{{ t('daily.tcpOnly') }}</p>
          <p v-if="incompatibleDns" class="warn">{{ t('daily.tcpOnlyDns') }}</p>
          <template v-if="pendingServer?.unencrypted">
            <p class="warn">{{ t('daily.unencrypted') }}</p>
            <label class="row"><input v-model="acceptedRisk" :disabled="busy" type="checkbox" />{{ t('daily.confirmUnencrypted') }}</label>
          </template>
          <button class="primary" :disabled="busy || !canStart" @click="panel === 'connect' ? start() : switchTo()">{{ t('daily.continue') }}</button>
        </template>
        <template v-else-if="panel === 'journal'">
          <p>{{ t('daily.journalHint') }}</p>
          <button class="secondary" :disabled="busy" @click="readJournal()"><RefreshCw />{{ t('daily.refreshJournal') }}</button>
          <div v-if="events.length" class="card">
            <div v-for="(event, index) in events" :key="index" class="row">
              <span class="grow">{{ t('android.phase.' + event.phase) }}</span>
              <small class="end">{{ new Date(event.time).toLocaleString(locale) }}</small>
            </div>
          </div>
          <p v-else>{{ t('daily.noEvents') }}</p>
          <button v-if="events.length" class="secondary" :disabled="busy" @click="readJournal(true)"><Trash2 />{{ t('daily.clearJournal') }}</button>
        </template>
        <template v-else-if="panel === 'stats'">
          <strong>{{ t('android.phase.' + phase) }}</strong>
          <div v-if="active && vpn" class="card">
            <div v-if="phase === 'ON'" class="row">{{ t('daily.duration') }}<b class="end">{{ elapsed(vpn.seconds) }}</b></div>
            <div class="row"><ArrowDownLeft />{{ t('daily.rx') }}<b class="end">{{ volume(vpn.rx) }}</b></div>
            <div class="row"><ArrowUpRight />{{ t('daily.tx') }}<b class="end">{{ volume(vpn.tx) }}</b></div>
          </div>
          <p>{{ t('daily.statsHint') }}</p>
        </template>
        <template v-else-if="panel === 'diagnose'">
          <div class="status">{{ t('android.phase.' + phase) }}</div>
          <p v-if="phase !== 'ON'">{{ t('daily.needVpn') }}</p>
          <div v-else-if="diagnosis" class="card">
            <div class="row">IP <b class="end">{{ diagnosis.ip }}</b></div>
            <div class="row">DNS / HTTPS <b class="ok end">{{ diagnosis.ms }} {{ t('daily.ms') }}</b></div>
          </div>
          <p>{{ t('daily.diagHint') }}</p>
          <p>{{ t('daily.counters') }}</p>
        </template>
        <template v-else-if="panel === 'protection'">
          <div class="card">
            <div class="row">{{ t('daily.alwaysOn') }}<small class="end">{{ systemStatus(vpn?.alwaysOn) }}</small></div>
            <div class="row">{{ t('daily.lockdown') }}<small class="end">{{ systemStatus(vpn?.lockdown) }}</small></div>
          </div>
          <p v-if="vpn?.alwaysOn">{{ t('daily.managed') }}</p>
          <p>{{ t(vpn?.lockdown ? 'daily.blocked' : 'daily.notBlocked') }}</p>
          <p>{{ t('daily.splitRisk') }}</p>
          <button class="primary" :disabled="busy" @click="vpnSettings">{{ t('daily.vpnSettings') }}</button>
          <p><CircleHelp /> {{ t('daily.limits') }}</p>
        </template>
        <p v-if="problem" role="alert" class="warn">{{ problem }}</p>
        <p v-if="busy"><LoaderCircle class="spinner" /> {{ t('daily.busy') }}</p>
        <button v-else class="plain" @click="close">{{ t(['diagnose', 'protection', 'journal', 'stats'].includes(panel) ? 'daily.close' : 'android.cancel') }}</button>
      </section>
    </div>
  </div>
</template>

<style scoped src="./daily.css"></style>
