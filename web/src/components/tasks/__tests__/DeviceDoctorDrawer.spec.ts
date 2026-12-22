import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import DeviceDoctorDrawer from '@agent/components/tasks/DeviceDoctorDrawer.vue'
import { useAgentAuthStore } from '@agent/stores/agentAuth'

const mocks = vi.hoisted(() => ({
  getAgentDoctor: vi.fn(),
  postRefreshAgentDoctor: vi.fn(),
  readCachedAgentDoctor: vi.fn(),
  writeCachedAgentDoctor: vi.fn(),
}))

vi.mock('@agent/api/agent', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@agent/api/agent')>()
  return {
    ...actual,
    getAgentDoctor: mocks.getAgentDoctor,
    postRefreshAgentDoctor: mocks.postRefreshAgentDoctor,
    readCachedAgentDoctor: mocks.readCachedAgentDoctor,
    writeCachedAgentDoctor: mocks.writeCachedAgentDoctor,
  }
})

describe('DeviceDoctorDrawer', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    sessionStorage.clear()
    const auth = useAgentAuthStore()
    auth.sessionId = 'sess-1'
    auth.authenticated = true
  })

  it('renders cached report immediately without blocking spinner and shows dynamic category count', async () => {
    const cachedReport = {
      isOnline: true,
      clientCount: 1,
      hostname: 'mac-pro.local',
      report: {
        timestamp: 1700000000,
        deviceId: 'dev-1',
        hostname: 'mac-pro.local',
        version: '1.1.6',
        overallStatus: 'ok' as const,
        summary: 'All good',
        categories: [
          { key: 'c1', title: 'Core', icon: '🌐', status: 'ok' as const, items: [] },
          { key: 'c2', title: 'IDE', icon: '🔌', status: 'ok' as const, items: [] },
          { key: 'c3', title: 'Skills', icon: '🎯', status: 'ok' as const, items: [] },
          { key: 'c4', title: 'Node', icon: '🤖', status: 'ok' as const, items: [] },
          { key: 'c5', title: 'Security', icon: '🛡️', status: 'ok' as const, items: [] },
        ],
        rawOutput: 'ok',
      },
    }
    mocks.readCachedAgentDoctor.mockReturnValue(cachedReport)
    mocks.getAgentDoctor.mockResolvedValue(cachedReport)

    const wrapper = mount(DeviceDoctorDrawer, {
      props: {
        visible: true,
        device: { deviceId: 'dev-1', hostname: 'mac-pro.local', online: true },
      },
    })

    expect(wrapper.find('.doctor-loading-state').exists()).toBe(false)
    expect(wrapper.text()).toContain('Structured Report (5)')
    await flushPromises()
    expect(mocks.getAgentDoctor).toHaveBeenCalledWith('dev-1')
  })
})
