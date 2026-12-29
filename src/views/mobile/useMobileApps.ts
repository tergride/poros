import { computed, onScopeDispose, type Ref, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

import { type AppList, type AppMode, mobile, type VpnState } from './client'
import type { MobilePanel } from './useMobilePanel'

export function useMobileApps({ panel, request }: MobilePanel, vpn: Readonly<Ref<VpnState | undefined>>, active: Readonly<Ref<boolean>>) {
  const { t, locale } = useI18n()
  const scope = computed(() => {
    const current = vpn.value?.mode ?? 'all'
    return current === 'all' ? t('daily.allApps') : current === 'unknown' ? t('daily.unknown')
      : t('daily.modes.' + current) + ' · ' + vpn.value?.count
  })
  const modes = ['all', 'only', 'except'] as const
  const appList = ref<AppList>()
  const mode = ref<AppMode>('all')
  const packages = ref(new Set<string>())
  const appSearch = ref('')
  const confirmApps = ref(false)
  const blockConfirmed = ref(false)
  const split = computed(() => mode.value !== 'all')
  const blocked = computed(() => split.value && !!vpn.value?.lockdown)
  const missing = computed(() => {
    const installed = new Set(appList.value?.apps.map(app => app.id))
    return [...packages.value].filter(id => !installed.has(id))
  })
  const filteredApps = computed(() => {
    const query = appSearch.value.trim().toLocaleLowerCase()
    return appList.value?.apps.filter(app => [app.name, app.id].some(value => value.toLocaleLowerCase().includes(query)))
  })
  const canApply = computed(() => !!appList.value && (!split.value || (packages.value.size > 0 && !missing.value.length
    && (!confirmApps.value || !blocked.value || blockConfirmed.value))))

  function edit(next: AppMode = mode.value) {
    mode.value = next
    confirmApps.value = blockConfirmed.value = false
  }

  function clear() {
    appList.value = undefined
    appSearch.value = ''
    packages.value.clear()
    edit('all')
  }

  watch(panel, next => { if (next !== 'apps') clear() }, { flush: 'sync' })
  watch(blocked, () => { blockConfirmed.value = false }, { flush: 'sync' })
  onScopeDispose(clear)

  async function load() {
    const result = await request(mobile<AppList>({ action: 'applications' }))
    if (!result) return false
    const list = result.value
    list.apps.sort((a, b) => a.name.localeCompare(b.name, locale.value))
    appList.value = list
    packages.value = new Set(list.packages)
    edit(list.mode)
    return true
  }

  async function apply(sync: () => Promise<void>) {
    const saved = appList.value
    if (!saved || panel.value !== 'apps' || !canApply.value) return false
    if (!saved.invalid && !vpn.value?.policyError && saved.mode === mode.value
      && (!split.value || (saved.packages.length === packages.value.size && saved.packages.every(id => packages.value.has(id))))) {
      return true
    }
    if (!confirmApps.value && (active.value || blocked.value)) {
      confirmApps.value = true
      return false
    }
    const result = await request(mobile({ action: 'applyApps', mode: mode.value, packages: split.value ? [...packages.value] : [],
      reconnect: active.value && confirmApps.value, blockConfirmed: blocked.value && blockConfirmed.value }).finally(sync))
    return !!result
  }

  return { scope, modes, appList, mode, packages, appSearch, confirmApps, blockConfirmed, split, blocked, missing, filteredApps,
    canApply, edit, load, apply }
}
