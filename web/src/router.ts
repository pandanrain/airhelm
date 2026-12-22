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

  return router
}
