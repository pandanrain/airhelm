import { createApp } from 'vue'
import { createPinia } from 'pinia'
import { agentPageBase, createAgentRouter } from '@agent/router'
import '@agent/style.css'
import '@agent/styles/agent-markdown.css'
import { initializeAgentTheme } from '@agent/theme'
import { ensureLocaleLoaded, locale } from '@agent/i18n'
import App from '@agent/App.vue'

initializeAgentTheme()

const legacyPath = window.location.hash.slice(1)
const legacyTarget = /^\/(?:agent-console|agent|m\/agent)(?:[/?#]|$)/.test(legacyPath)
  ? new URL(legacyPath, window.location.origin)
  : null
if (legacyTarget && (legacyTarget.pathname !== window.location.pathname || legacyTarget.search !== window.location.search)) {
  window.location.replace(legacyTarget)
} else {
  if (legacyTarget) window.history.replaceState(null, '', legacyTarget)

  const router = createAgentRouter()
  const app = createApp(App)
  app.use(createPinia())
  app.use(router)

  void Promise.all([router.isReady(), ensureLocaleLoaded(locale.value)]).then(() => {
    app.mount('#app')
  })

  if (import.meta.env.PROD && 'serviceWorker' in navigator) {
    const registerSW = () => {
      const hadController = Boolean(navigator.serviceWorker.controller)
      let updateNotified = false
      const notifyUpdate = () => {
        if (updateNotified) return
        updateNotified = true
        window.dispatchEvent(new CustomEvent('airhelm-sw-update'))
      }
      if (hadController) {
        navigator.serviceWorker.addEventListener('controllerchange', notifyUpdate)
      }
      void navigator.serviceWorker.register(`${agentPageBase}sw.js`, { updateViaCache: 'none' })
        .then((reg) => {
          if (reg.waiting && navigator.serviceWorker.controller) {
            notifyUpdate()
          }
          reg.addEventListener('updatefound', () => {
            const worker = reg.installing
            if (!worker) return
            worker.addEventListener('statechange', () => {
              if (worker.state === 'installed' && navigator.serviceWorker.controller) {
                notifyUpdate()
              }
            })
          })
          void reg.update().catch(() => {})
        })
        .catch(() => {})
    }
    if (document.readyState === 'complete') {
      registerSW()
    } else {
      window.addEventListener('load', registerSW, { once: true })
    }
  }
}
