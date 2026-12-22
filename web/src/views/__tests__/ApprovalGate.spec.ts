import { describe, it, expect, vi, beforeEach } from 'vitest'
import { computed, defineComponent, ref } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { useAgentDetail } from '@agent/composables/useAgentDetail'
import DetailView from '@agent/views/DetailView.vue'

const mocks = vi.hoisted(() => ({
  getAgentTasks: vi.fn(),
  getAgentTaskDetail: vi.fn(),
  postAgentTaskAction: vi.fn(),
  deleteAgentTask: vi.fn(),
  uploadAgentAsset: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
  toastInfo: vi.fn(),
  routeParams: { id: 'task-gate-1' } as Record<string, any>,
  routeQuery: {} as Record<string, any>,
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: mocks.routeParams, query: mocks.routeQuery }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}))

vi.mock('@agent/api/agent', () => ({
  getAgentTasks: mocks.getAgentTasks,
  getAgentTaskDetail: mocks.getAgentTaskDetail,
  postAgentTaskAction: mocks.postAgentTaskAction,
  deleteAgentTask: mocks.deleteAgentTask,
  uploadAgentAsset: mocks.uploadAgentAsset,
  getStoredAgentSessionToken: () => 'test-token',
  getAgentSession: vi.fn().mockResolvedValue({ authenticated: true, sessionId: 'sess-1', devices: [{ id: 'dev-1', online: true }] }),
  getAgentEngines: vi.fn().mockResolvedValue({ engines: [] }),
  getAgentSessionPrefs: vi.fn().mockResolvedValue({ prefs: {} }),
  saveAgentSessionPrefs: vi.fn().mockResolvedValue({ prefs: {} }),
}))

vi.mock('@agent/utils/toast', () => ({
  toast: {
    success: mocks.toastSuccess,
    error: mocks.toastError,
    info: mocks.toastInfo,
    warning: vi.fn(),
  },
}))

vi.mock('@agent/composables/useAgentTasksPage', () => ({
  markTaskAsRead: vi.fn(),
}))

describe('Mobile Approval Gate flow', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    if (typeof (globalThis as any).EventSource === 'undefined') {
      ;(globalThis as any).EventSource = class MockEventSource {
        close = vi.fn()
        addEventListener = vi.fn()
        removeEventListener = vi.fn()
      }
    }
    setActivePinia(createPinia())
    localStorage.setItem('airhelm_session_hint', '1')
    mocks.getAgentTasks.mockResolvedValue({ tasks: [] })
    mocks.postAgentTaskAction.mockResolvedValue({ ok: true })
    mocks.getAgentTaskDetail.mockResolvedValue({
      task: {
        id: 'task-gate-1',
        title: 'Refactor auth middleware',
        status: 'WAITING_APPROVAL',
        engine: 'codex',
        repoName: 'airhelm',
        approvalMode: 'ask',
        currentVersion: 1,
        currentStage: 'Waiting for approval',
        pendingApproval: {
          id: 'ap-1',
          promptVersion: 1,
          engine: 'codex',
          summary: 'Write auth.go and run go test',
          promptPreview: 'Update verifyToken() in server/auth.go',
          requestedAt: new Date().toISOString(),
        },
        chatHistory: [],
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      },
    })
  })

  it('useAgentDetail transitions state cleanly across approveGate, approveReadOnly, and rejectGate', async () => {
    const Harness = defineComponent({
      setup() {
        const detail = useAgentDetail()
        detail.agentAuth.authenticated = true
        detail.agentAuth.initialized = true
        return detail
      },
      template: '<div />',
    })

    const wrapper = mount(Harness)
    await flushPromises()

    const vm = wrapper.vm as any
    vm.task = {
      id: 'task-gate-1', status: 'WAITING_APPROVAL', approvalMode: 'ask',
      pendingApproval: { id: 'ap-1', promptVersion: 1, summary: 'Write auth.go and run go test', requestedAt: '' },
    }
    expect(vm.pendingApproval?.summary).toBe('Write auth.go and run go test')

    // 1. Approve & Run
    await vm.approveGate()
    expect(mocks.postAgentTaskAction).toHaveBeenCalledWith('task-gate-1', 'approve_gate', undefined, undefined)
    expect(vm.task.status).toBe('RUNNING')
    expect(vm.pendingApproval).toBeNull()

    // 2. Approve Read-only
    vm.task.status = 'WAITING_APPROVAL'
    vm.task.pendingApproval = { id: 'ap-2', promptVersion: 2, summary: 'Edit?', requestedAt: '' }
    await vm.approveReadOnly()
    expect(mocks.postAgentTaskAction).toHaveBeenCalledWith('task-gate-1', 'approve_readonly', undefined, undefined)
    expect(vm.task.status).toBe('RUNNING')
    expect(vm.task.approvalMode).toBe('read-only')

    // 3. Reject Gate
    vm.task.status = 'WAITING_APPROVAL'
    vm.task.pendingApproval = { id: 'ap-3', promptVersion: 3, summary: 'Push?', requestedAt: '' }
    await vm.rejectGate()
    expect(mocks.postAgentTaskAction).toHaveBeenCalledWith('task-gate-1', 'reject_gate', undefined, undefined)
    expect(vm.task.status).toBe('PAUSED')
  })

  it('DetailView renders the Approval Gate card and wires all 3 confirmation actions', async () => {
    const stubs = {
      DetailHeader: true,
      OrchCollabPanel: { props: ['parentTaskId', 'currentRound', 'currentMaxRounds', 'children'], template: '<div />' },
      ChatMessageItem: true,
      QueuedPromptCard: true,
      ChatInputBar: true,
      TaskDiffModal: true,
      EngineSelectorSheet: true,
      RepoSelectorSheet: true,
      TaskActionModals: true,
      ImagePreviewLightbox: true,
      AgentPairCard: true,
    }

    for (const [button, action] of [
      ['.btn-approval-approve', 'approve_gate'],
      ['.btn-approval-readonly', 'approve_readonly'],
      ['.btn-approval-reject', 'reject_gate'],
    ] as const) {
      mocks.postAgentTaskAction.mockClear()
      const auth = useAgentAuthStore()
      auth.initialized = true
      auth.authenticated = true
      window.history.replaceState({ taskStatus: 'WAITING_APPROVAL' }, '')
      const view = mount(DetailView, {
        global: { stubs, mocks: { $route: { query: {} } } },
      })
      await flushPromises()

      const gateCard = view.find('.approval-gate-card')
      expect(gateCard.exists()).toBe(true)
      expect(gateCard.text()).toContain('APPROVAL REQUIRED')
      expect(gateCard.text()).toContain('Detected write/edit intent, waiting for approval')

      await view.find(button).trigger('click')
      await flushPromises()
      expect(mocks.postAgentTaskAction).toHaveBeenCalledWith('task-gate-1', action, undefined, undefined)
      view.unmount()
    }
  })
})
