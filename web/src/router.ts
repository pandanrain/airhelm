import { watch } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import { locale, t } from '@agent/i18n'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { saveWorkspaceModePreference, shouldRedirectRootToRooms } from '@agent/utils/workspaceMode'

export const agentPageBase = import.meta.env.BASE_URL
export const isStaticSite = import.meta.env.VITE_STATIC_SITE === '1'

export function createAgentRouter() {
  const routes = isStaticSite
    ? [
        {
          path: '/',
          name: 'agent-site',
          component: () => import('@agent/views/OfficialSiteView.vue'),
          meta: { titleKey: 'route.site' },
        },
        {
          path: '/site',
          name: 'agent-site-alias',
          component: () => import('@agent/views/OfficialSiteView.vue'),
          meta: { titleKey: 'route.site' },
        },
        {
          path: '/about',
          name: 'agent-landing',
          component: () => import('@agent/views/LandingView.vue'),
          meta: { titleKey: 'route.landing' },
        },
        {
          path: '/:pathMatch(.*)*',
          redirect: '/',
        },
      ]
    : [
        {
          path: '/',
          name: 'agent-tasks',
          component: () => import('@agent/views/TasksView.vue'),
        },
        {
          path: '/tasks/:id',
          name: 'agent-detail',
          component: () => import('@agent/views/DetailView.vue'),
        },
        {
          path: '/rooms',
          name: 'agent-rooms',
          component: () => import('@agent/views/RoomsView.vue'),
          meta: { titleKey: 'route.rooms' },
        },
        {
          path: '/rooms/:id',
          name: 'agent-room-chat',
          component: () => import('@agent/views/RoomChatView.vue'),
          meta: { titleKey: 'route.roomChat' },
        },
        {
          path: '/settings',
          name: 'agent-settings',
          component: () => import('@agent/views/SettingsView.vue'),
          meta: { titleKey: 'route.settings' },
        },
        {
          path: '/about',
          name: 'agent-landing',
          component: () => import('@agent/views/LandingView.vue'),
          meta: { titleKey: 'route.landing' },
        },
        {
          path: '/site',
          name: 'agent-site',
          component: () => import('@agent/views/OfficialSiteView.vue'),
          meta: { titleKey: 'route.site' },
        },
      ]

  const router = createRouter({
    history: createWebHistory(agentPageBase),
    routes,
  })

  if (!isStaticSite) {
    router.beforeEach(async (to) => {
      if (to.path !== '/') return true
      if (!shouldRedirectRootToRooms({ authenticated: true, query: to.query })) return true
      try {
        const agentAuth = useAgentAuthStore()
        const ok = agentAuth.initialized ? agentAuth.authenticated : await agentAuth.ensureSession()
        if (ok) {
          saveWorkspaceModePreference('rooms')
          return { path: '/rooms', replace: true }
        }
      } catch {
        // Pinia 未挂载或会话检查异常时保持原路由
      }
      return true
    })
  }

  const applyRouteTitle = (titleKey?: unknown) => {
    document.title = typeof titleKey === 'string' ? t(titleKey) : t('route.home')
  }

  router.afterEach((to, _from, failure) => {
    if (!failure) {
      applyRouteTitle(to.meta.titleKey)
    }
  })

  watch(locale, () => {
    applyRouteTitle(router.currentRoute.value?.meta?.titleKey)
  })

  router.onError((err, to) => {
    const msg = String((err as Error)?.message || err || '')
    const isChunkLoadError =
      msg.includes('Failed to fetch dynamically imported module') ||
      msg.includes('Importing a module script failed') ||
      msg.includes('Load failed') ||
      msg.includes('MIME type') ||
      msg.includes('Loading chunk') ||
      msg.includes('ChunkLoadError')
    if (!isChunkLoadError || typeof window === 'undefined') return
    const reloadKey = 'airhelm_chunk_reload_at'
    const now = Date.now()
    try {
      const last = Number(sessionStorage.getItem(reloadKey) || '0')
      if (now - last < 10_000) return
      sessionStorage.setItem(reloadKey, String(now))
    } catch {}
    const target = to?.fullPath || window.location.href
    const clearAndGo = async () => {
      if (typeof caches !== 'undefined') {
        try {
          const keys = await caches.keys()
          await Promise.all(keys.filter((k) => k.startsWith('airhelm-shell-')).map((k) => caches.delete(k)))
        } catch {}
      }
      window.location.assign(target)
    }
    void clearAndGo()
  })

  return router
}
