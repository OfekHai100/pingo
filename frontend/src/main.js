import { createApp } from 'vue'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import App from './App.vue'
import router from './router'
import messages from './i18n'
import websocketService from './services/websocket'
import { attachStatusNotificationsLifecycle } from './store/statusNotifications'
import './assets/css/index.css'

// Configure i18n
const i18n = createI18n({
  locale: 'he', // Set Hebrew as default locale
  fallbackLocale: 'en',
  messages,
  legacy: false
})

// Create Pinia store
const pinia = createPinia()

// Create and mount the Vue application
const app = createApp(App)
app.use(pinia)
app.use(router)
app.use(i18n)
attachStatusNotificationsLifecycle(app, pinia)

// Initialize WebSocket service after Pinia is set up
websocketService.init()

app.mount('#app')
