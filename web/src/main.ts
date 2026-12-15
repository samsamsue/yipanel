import { createApp } from 'vue'
import './style.css'
import App from './App.vue'
import { router } from './router'
import { restoreCachedAppearance } from './composables/theme'

restoreCachedAppearance()
createApp(App).use(router).mount('#app')
