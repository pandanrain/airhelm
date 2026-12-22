import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import { setLocale } from '@agent/i18n'

const mockState = vi.hoisted(() => ({
  permission: 'default' as NotificationPermission | 'unsupported',
  iosRequired: false,
  supported: true,
  alertsEnabled: false,
  webPushSubscribed: false,
  webPushError: '',
  setTaskAlertsEnabled: vi.fn(),
  ensureWebPushSubscription: vi.fn(),
  postWebPushTest: vi.fn(),
}))

vi.mock('@agent/api/agent', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@agent/api/agent')>()
  return {
    ...actual,
    postWebPushTest: mockState.postWebPushTest,
  }
})

vi.mock('@agent/utils/notifications', () => ({
  canUseBrowserNotifications: () => mockState.supported,
  isIOSHomeScreenRequired: () => mockState.iosRequired,
  getNotificationPermission: () => mockState.permission,
  taskAlertsEnabled: ref(false),
  webPushSubscribed: ref(false),
  webPushError: ref(''),
  setTaskAlertsEnabled: mockState.setTaskAlertsEnabled,
  ensureWebPushSubscription: mockState.ensureWebPushSubscription,
}))

import NotificationCenterDrawer from '@agent/components/tasks/NotificationCenterDrawer.vue'
import { taskAlertsEnabled, webPushSubscribed, webPushError } from '@agent/utils/notifications'

describe('NotificationCenterDrawer', () => {
  beforeEach(() => {
    setLocale('en')
    mockState.permission = 'default'
    mockState.iosRequired = false
    mockState.supported = true
    taskAlertsEnabled.value = false
    webPushSubscribed.value = false
    webPushError.value = ''
    mockState.setTaskAlertsEnabled.mockReset()
    mockState.ensureWebPushSubscription.mockReset()
    mockState.postWebPushTest.mockReset()
  })

  it('shows blocked guide when permission is denied and prioritizes waiting-approval alerts', async () => {
    mockState.permission = 'denied'
    const unreadDone = {
      id: 'task-done',
      title: 'Fix lint error',
      status: 'DONE',
      repoName: 'airhelm',
      updatedAt: '2026-12-21T10:00:00Z',
    } as any
    const waitingTask = {
      id: 'task-wait',
      title: 'Deploy production patch',
      status: 'WAITING_APPROVAL',
      repoName: 'airhelm',
      clientHostname: 'MacBook',
      updatedAt: '2026-12-21T09:00:00Z',
    } as any

    const wrapper = mount(NotificationCenterDrawer, {
      props: {
        modelValue: true,
        tasks: [unreadDone, waitingTask],
        isTaskUnread: (t) => t.id === 'task-done',
      },
    })

    expect(wrapper.text()).toContain('How to Unblock Notifications')
    const rows = wrapper.findAll('.nd-alert-row')
    expect(rows.length).toBe(2)
    expect(rows[0].text()).toContain('Approval')
    expect(rows[0].text()).toContain('Deploy production patch')

    await rows[0].trigger('click')
    expect(wrapper.emitted('open-task')?.[0]?.[0]).toEqual(waitingTask)
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([false])
  })

  it('triggers inline test push next to On button and supports dismissing alerts', async () => {
    localStorage.removeItem('airhelm_dismissed_alerts_v1')
    mockState.permission = 'granted'
    taskAlertsEnabled.value = true
    webPushSubscribed.value = true
    mockState.postWebPushTest.mockResolvedValue({ sent: 1, total: 1 })

    const unreadTask = {
      id: 'task-dismiss',
      title: 'Alert to dismiss',
      status: 'DONE',
      updatedAt: '2026-12-22T01:00:00Z',
    } as any

    const wrapper = mount(NotificationCenterDrawer, {
      props: {
        modelValue: true,
        tasks: [unreadTask],
        isTaskUnread: () => true,
      },
    })

    const testBtn = wrapper.findAll('.nd-card-actions button').find((b) => b.text() === 'Test')
    expect(testBtn).toBeTruthy()
    await testBtn!.trigger('click')
    expect(mockState.postWebPushTest).toHaveBeenCalledTimes(1)

    expect(wrapper.findAll('.nd-alert-row').length).toBe(1)
    expect(wrapper.findAll('.nd-alert-group').length).toBe(1)
    await wrapper.find('.nd-alert-delete-btn').trigger('click')
    expect(wrapper.emitted('dismiss-alert')?.[0]?.[0]).toEqual(unreadTask)
    expect(wrapper.findAll('.nd-alert-row').length).toBe(0)
    expect(wrapper.findAll('.nd-alert-group').length).toBe(0)
  })

  it('groups alerts by status in priority order and hides empty groups', () => {
    localStorage.removeItem('airhelm_dismissed_alerts_v1')
    const tasks = [
      { id: 't-unread', title: 'Streaming output', status: 'RUNNING', updatedAt: '2026-12-22T04:00:00Z' },
      { id: 't-done', title: 'Refactor done', status: 'DONE', updatedAt: '2026-12-22T03:00:00Z' },
      { id: 't-failed', title: 'Build crashed', status: 'FAILED', updatedAt: '2026-12-22T02:00:00Z' },
      { id: 't-approval', title: 'Need write approval', status: 'WAITING_APPROVAL', updatedAt: '2026-12-22T01:00:00Z' },
    ] as any[]

    const wrapper = mount(NotificationCenterDrawer, {
      props: {
        modelValue: true,
        tasks,
        isTaskUnread: () => true,
      },
    })

    const groups = wrapper.findAll('.nd-alert-group')
    expect(groups.map((g) => g.attributes('data-group'))).toEqual([
      'approval',
      'failed',
      'done',
      'unread',
    ])
    expect(groups.map((g) => g.find('.nd-group-label').text())).toEqual([
      'Needs Approval',
      'Failed',
      'Completed',
      'Unread',
    ])
  })
})
