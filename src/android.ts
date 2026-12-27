import { invoke } from '@tauri-apps/api/core'
import { createApp } from 'vue'

import { createAppI18n } from './i18n'
import AndroidView from './views/AndroidView.vue'
import DailyView from './views/mobile/DailyView.vue'
import './styles/main.css'

const i18n = createAppI18n(navigator.languages)
document.documentElement.lang = i18n.global.locale.value
async function mount() {
  const test = await invoke<{ checkMode: boolean }>('core_call', { method: 'vpn.state', params: null })
    .then(state => state.checkMode === true, () => false)
  createApp(test ? AndroidView : DailyView).use(i18n).mount('#app')
}

void mount()
