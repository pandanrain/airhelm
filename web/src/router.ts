import { createRouter, createWebHistory } from 'vue-router'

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
        meta: { title: 'Agent 群聊 · Airhelm' },
      },
      {
        path: '/rooms/:id',
        name: 'agent-room-chat',
        component: () => import('@agent/views/RoomChatView.vue'),
        meta: { title: '群聊 · Airhelm' },
      },
      {
        path: '/about',
        name: 'agent-landing',
        component: () => import('@agent/views/LandingView.vue'),
        meta: { title: 'Airhelm · Remote Agent Control Plane' },
      },
    ],
  })

  router.afterEach((to, _from, failure) => {
    if (!failure) {
      document.title = typeof to.meta.title === 'string' ? to.meta.title : 'Airhelm'
    }
  })

  return router
}
