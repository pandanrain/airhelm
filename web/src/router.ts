import { watch } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import { locale, t } from '@agent/i18n'

export const agentPageBase = import.meta.env.BASE_URL

export function createAgentRouter() {
  const router = createRouter({
    history: createWebHistory(agentPageBase),
    routes: [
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
        path: '/about',
        name: 'agent-landing',
        component: () => import('@agent/views/LandingView.vue'),
        meta: { titleKey: 'route.landing' },
      },
    ],
  })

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
    window.location.assign(to?.fullPath || window.location.href)
  })

  return router
}
