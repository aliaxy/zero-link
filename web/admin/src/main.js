import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus, { ElMessage } from 'element-plus'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
import '@fontsource-variable/geist'
import 'element-plus/dist/index.css'
import './styles/theme.css'
import './styles/global.css'
import { createAdminRouter } from './router'
import { useAuthStore } from './stores/auth'
import http, { installSession } from './api/http'
import App from './App.vue'

const app = createApp(App)

app.use(createPinia())
const auth = useAuthStore()
installSession(http, auth, (message) => ElMessage.error(message))
app.use(createAdminRouter(auth))
app.use(ElementPlus)

for (const [key, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(key, component)
}

app.mount('#app')
