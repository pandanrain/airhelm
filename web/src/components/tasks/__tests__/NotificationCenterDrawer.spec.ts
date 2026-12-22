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

  it('triggers test push when active and subscribed', async () => {
    mockState.permission = 'granted'
    taskAlertsEnabled.value = true
    webPushSubscribed.value = true
    mockState.postWebPushTest.mockResolvedValue({ sent: 1, total: 1 })

    const wrapper = mount(NotificationCenterDrawer, {
      props: { modelValue: true },
    })

    const testBtn = wrapper.findAll('.nd-push-actions button').find((b) => b.text() === 'Test')
    expect(testBtn).toBeTruthy()
    await testBtn!.trigger('click')
    expect(mockState.postWebPushTest).toHaveBeenCalledTimes(1)
  })
})
