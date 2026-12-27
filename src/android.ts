import { createApp } from 'vue'

import { createAppI18n } from './i18n'
import AndroidRoot from './views/mobile/AndroidRoot.vue'
import './styles/main.css'

const i18n = createAppI18n(navigator.languages)
document.documentElement.lang = i18n.global.locale.value
createApp(AndroidRoot).use(i18n).mount('#app')
