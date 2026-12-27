import { createApp } from 'vue'

import { createAppI18n } from './i18n'
import AndroidView from './views/AndroidView.vue'
import './styles/main.css'

const i18n = createAppI18n(navigator.languages)
document.documentElement.lang = i18n.global.locale.value
createApp(AndroidView).use(i18n).mount('#app')
