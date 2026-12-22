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
  getAgentWorktrees: vi.fn(),
  pruneAgentWorktrees: vi.fn(),
  getAgentWeeklyStats: vi.fn(),
}))

vi.mock('@agent/api/agent', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@agent/api/agent')>()
  return {
    ...actual,
    getAgentDoctor: mocks.getAgentDoctor,
    postRefreshAgentDoctor: mocks.postRefreshAgentDoctor,
    readCachedAgentDoctor: mocks.readCachedAgentDoctor,
    writeCachedAgentDoctor: mocks.writeCachedAgentDoctor,
    getAgentWorktrees: mocks.getAgentWorktrees,
    pruneAgentWorktrees: mocks.pruneAgentWorktrees,
    getAgentWeeklyStats: mocks.getAgentWeeklyStats,
  }
})

describe('DeviceDoctorDrawer', () => {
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

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    sessionStorage.clear()
    const auth = useAgentAuthStore()
    auth.sessionId = 'sess-1'
    auth.authenticated = true
    mocks.readCachedAgentDoctor.mockReturnValue(cachedReport)
    mocks.getAgentDoctor.mockResolvedValue(cachedReport)
  })

  it('renders cached report immediately without blocking spinner and shows dynamic category count', async () => {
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

  it('loads local worktrees tab and supports one-click idle pruning', async () => {
    mocks.getAgentWorktrees.mockResolvedValue({
      deviceId: 'dev-1',
      workspaceRoot: '/Users/dev/ws',
      worktreesDir: '/Users/dev/ws/.worktrees',
      maxWorktrees: 9,
      idleTtlHours: 72,
      totalCount: 2,
      idleCount: 1,
      prunableCount: 1,
      totalSizeBytes: 5 * 1024 * 1024,
      items: [
        {
          name: 'task-idle-1',
          path: '/Users/dev/ws/.worktrees/task-idle-1',
          repoName: 'airhelm',
          branch: 'feat/obs',
          sizeBytes: 3 * 1024 * 1024,
          lastModified: 1700000000,
          idle: true,
          prunable: true,
          idleHours: 14.5,
        },
        {
          name: 'task-run-2',
          path: '/Users/dev/ws/.worktrees/task-run-2',
          repoName: 'airhelm',
          branch: 'feat/active',
          sizeBytes: 2 * 1024 * 1024,
          lastModified: 1700000000,
          running: true,
        },
      ],
    })
    mocks.pruneAgentWorktrees.mockResolvedValue({
      removedCount: 1,
      freedBytes: 3 * 1024 * 1024,
      snapshot: {
        deviceId: 'dev-1',
        workspaceRoot: '/Users/dev/ws',
        worktreesDir: '/Users/dev/ws/.worktrees',
        maxWorktrees: 9,
        idleTtlHours: 72,
        totalCount: 1,
        idleCount: 0,
        prunableCount: 0,
        totalSizeBytes: 2 * 1024 * 1024,
        items: [
          {
            name: 'task-run-2',
            path: '/Users/dev/ws/.worktrees/task-run-2',
            repoName: 'airhelm',
            branch: 'feat/active',
            sizeBytes: 2 * 1024 * 1024,
            lastModified: 1700000000,
            running: true,
          },
        ],
      },
    })

    const wrapper = mount(DeviceDoctorDrawer, {
      props: {
        visible: true,
        device: { deviceId: 'dev-1', hostname: 'mac-pro.local', online: true },
      },
    })
    await flushPromises()

    const tabs = wrapper.findAll('.doctor-view-tab')
    await tabs[1].trigger('click')
    await flushPromises()

    expect(mocks.getAgentWorktrees).toHaveBeenCalledWith('dev-1')
    expect(wrapper.text()).toContain('task-idle-1')
    expect(wrapper.text()).toContain('5.0 MB')
    expect(wrapper.text()).toContain('Idle TTL: 72h')

    await wrapper.find('.btn-wt-prune').trigger('click')
    await flushPromises()

    expect(mocks.pruneAgentWorktrees).toHaveBeenCalledWith({ deviceId: 'dev-1', mode: 'idle' })
    expect(wrapper.text()).toContain('Removed 1 worktree(s), freed 3.0 MB')
    expect(wrapper.text()).not.toContain('task-idle-1')
  })

  it('loads weekly usage stats tab and switches between engine and project breakdown', async () => {
    mocks.getAgentWeeklyStats.mockResolvedValue({
      deviceId: 'dev-1',
      days: 7,
      fromTimestamp: 1700000000,
      toTimestamp: 1700604800,
      totalTasks: 4,
      totalTurns: 9,
      totalDurationSec: 185,
      totalInputTokens: 12000,
      totalOutputTokens: 3000,
      totalCacheReadTokens: 1000,
      totalTokens: 16000,
      totalCostUsd: 0.12,
      byEngine: [
        { key: 'claude', label: 'claude', tasks: 3, turns: 7, durationSec: 140, inputTokens: 10000, outputTokens: 2000, cacheReadTokens: 1000, totalTokens: 13000, costUsd: 0.1 },
        { key: 'codex', label: 'codex', tasks: 1, turns: 2, durationSec: 45, inputTokens: 2000, outputTokens: 1000, cacheReadTokens: 0, totalTokens: 3000, costUsd: 0.02 },
      ],
      byProject: [
        { key: 'airhelm', label: 'airhelm', tasks: 4, turns: 9, durationSec: 185, inputTokens: 12000, outputTokens: 3000, cacheReadTokens: 1000, totalTokens: 16000, costUsd: 0.12 },
      ],
    })

    const wrapper = mount(DeviceDoctorDrawer, {
      props: {
        visible: true,
        device: { deviceId: 'dev-1', hostname: 'mac-pro.local', online: true },
      },
    })
    await flushPromises()

    const tabs = wrapper.findAll('.doctor-view-tab')
    await tabs[2].trigger('click')
    await flushPromises()

    expect(mocks.getAgentWeeklyStats).toHaveBeenCalledWith('dev-1', 7)
    expect(wrapper.text()).toContain('16.0K')
    expect(wrapper.text()).toContain('$0.12')
    expect(wrapper.text()).toContain('claude')

    // Switch to By Project
    const segBtns = wrapper.findAll('.stats-seg-btn')
    await segBtns[3].trigger('click')
    expect(wrapper.text()).toContain('airhelm')

    // Switch to 30d
    await segBtns[1].trigger('click')
    await flushPromises()
    expect(mocks.getAgentWeeklyStats).toHaveBeenCalledWith('dev-1', 30)
  })
})
