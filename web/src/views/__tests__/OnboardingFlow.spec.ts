import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory } from 'vue-router'
import RoomsView from '@agent/views/RoomsView.vue'
import LandingView from '@agent/views/LandingView.vue'
import * as agentApi from '@agent/api/agent'

vi.mock('@agent/api/agent', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@agent/api/agent')>()
  return {
    ...actual,
    getAgentSession: vi.fn(),
    getAgentStatus: vi.fn().mockResolvedValue({ active: false, clientCount: 0, devices: [] }),
  }
})

function makeRouter(initialPath: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'agent-tasks', component: { template: '<div />' } },
      { path: '/about', name: 'agent-landing', component: LandingView },
      { path: '/site', name: 'agent-site', component: { template: '<div />' } },
      { path: '/rooms', name: 'agent-rooms', component: RoomsView },
    ],
  })
  return router.push(initialPath).then(() => router.isReady()).then(() => router)
}

describe('Room invite & install onboarding flow', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    sessionStorage.clear()
    vi.clearAllMocks()
  })

  it('shows invite banner, install guide, and live enroll-token update on /rooms?join=SLCN-ENET in invite mode', async () => {
    vi.mocked(agentApi.getAgentSession).mockResolvedValue({
      authenticated: false,
      enrollMode: 'invite',
      devices: [],
    })

    const router = await makeRouter('/rooms?join=SLCN-ENET')
    const wrapper = mount(RoomsView, {
      global: { plugins: [router] },
    })
    await flushPromises()

    expect(wrapper.find('.rooms-invite-banner').text()).toContain('SLCN-ENET')
    expect(wrapper.find('.btn-settings-gear').exists()).toBe(false)
    expect(wrapper.find('.rooms-install-card').text()).toContain('Airhelm not installed on your computer yet?')
    expect(wrapper.find('.install-invite-tag').exists()).toBe(true)
    expect(sessionStorage.getItem('airhelm_pending_room_join')).toBe('SLCN-ENET')

    const cmdBefore = wrapper.find('.install-cmd-text').text()
    expect(cmdBefore).toContain('curl -fsSL')
    expect(cmdBefore).toContain('--server')
    expect(cmdBefore).toContain('-d')
    expect(cmdBefore).not.toContain('agent_bin')

    await wrapper.find('.install-token-input').setValue('ENROLL-999')
    expect(wrapper.find('.install-cmd-text').text()).toContain('--enroll-token ENROLL-999')
  })

  it('shows invite mode notice, pending room banner, and live enroll-token update on /about', async () => {
    sessionStorage.setItem('airhelm_pending_room_join', 'SLCN-ENET')
    vi.mocked(agentApi.getAgentSession).mockResolvedValue({
      authenticated: false,
      enrollMode: 'invite',
      devices: [],
    })

    const router = await makeRouter('/about')
    const wrapper = mount(LandingView, {
      global: { plugins: [router] },
    })
    await flushPromises()

    expect(wrapper.find('.pending-room-banner').text()).toContain('SLCN-ENET')
    expect(wrapper.find('.invite-inline-label').exists()).toBe(true)

    const cmdBefore = wrapper.find('.term-command').text()
    expect(cmdBefore).toContain('curl -fsSL')
    expect(cmdBefore).not.toContain('agent_bin')

    await wrapper.find('.invite-inline-input').setValue('TOK-ABC-123')
    expect(wrapper.find('.term-command').text()).toContain('--enroll-token TOK-ABC-123')
  })
})
