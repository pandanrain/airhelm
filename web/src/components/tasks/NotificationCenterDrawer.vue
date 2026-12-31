<template>
  <transition name="nd-fade">
    <div
      v-if="isOpen"
      :class="embedded ? 'nd-embedded-wrap' : 'nd-mask'"
      @click="!embedded && close()"
      @keydown.esc.prevent="!embedded && close()"
    >
      <section
        class="nd-sheet"
        :class="{ 'is-embedded': embedded }"
        :role="embedded ? undefined : 'dialog'"
        :aria-modal="embedded ? undefined : 'true'"
        :aria-label="t('notifyDrawer.title')"
        @click.stop
      >
        <div v-if="!embedded" class="nd-drag-handle" aria-hidden="true"></div>

        <header class="nd-header">
          <div class="nd-header-left">
            <span class="nd-bell-badge" :class="statusBadge.cls" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/>
                <path d="M13.73 21a2 2 0 0 1-3.46 0"/>
              </svg>
            </span>
            <h2 class="nd-title">{{ t('notifyDrawer.title') }}</h2>
            <span class="nd-status-pill" :class="statusBadge.cls">{{ statusBadge.label }}</span>
          </div>

          <button
            v-if="!embedded"
            type="button"
            class="nd-close-btn"
            :aria-label="t('common.close')"
            @click="close"
          >
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <line x1="18" y1="6" x2="6" y2="18" />
              <line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </header>

        <div class="nd-body">
          <!-- 1. 通知推送配置 -->
          <section class="nd-card">
            <div class="nd-card-head">
              <div class="nd-card-info">
                <h3 class="nd-section-title">{{ isDesktopApp ? t('notifyDrawer.sectionDesktopPush') : t('notifyDrawer.sectionPush') }}</h3>
                <p class="nd-status-desc">{{ alertsStatusText }}</p>
              </div>
              <div v-if="alertsSupported" class="nd-card-actions">
                <button
                  v-if="alertsEffectiveOn && (isDesktopApp || webPushSubscribed)"
                  type="button"
                  class="nd-btn"
                  :disabled="testingPush"
                  @click="sendTestPush"
                >
                  {{ testingPush ? t('devices.sendingTest') : t('devices.testBtn') }}
                </button>
                <button
                  v-else-if="alertsEffectiveOn && !isDesktopApp"
                  type="button"
                  class="nd-btn is-primary"
                  :disabled="retryingPush"
                  @click="retryWebPush"
                >
                  {{ retryingPush ? t('devices.retryingPush') : t('devices.retryPushBtn') }}
                </button>
                <button
                  type="button"
                  class="nd-btn"
                  :class="{ 'is-primary': !alertsEffectiveOn, 'is-active': alertsEffectiveOn }"
                  @click="toggleAlerts"
                >
                  {{ alertsEffectiveOn ? t('devices.alertsOn') : t('devices.alertsEnable') }}
                </button>
              </div>
            </div>

            <div v-if="!isDesktopApp && alertsEffectiveOn && !webPushSubscribed && webPushError" class="nd-alert is-warn">
              {{ webPushError }}
            </div>

            <!-- 权限 / iOS 引导卡片 -->
            <div v-if="!isDesktopApp && iosHomeScreenRequired" class="nd-guide">
              <div class="nd-guide-title">{{ t('notifyDrawer.guideIosTitle') }}</div>
              <ol class="nd-guide-steps">
                <li>{{ t('notifyDrawer.guideIosStep1') }}</li>
                <li>{{ t('notifyDrawer.guideIosStep2') }}</li>
                <li>{{ t('notifyDrawer.guideIosStep3') }}</li>
              </ol>
            </div>

            <div v-else-if="alertPermission === 'denied' && isDesktopApp" class="nd-guide is-blocked">
              <div class="nd-guide-title">{{ t('notifyDrawer.guideDesktopBlockedTitle') }}</div>
              <p class="nd-guide-desc">{{ t('notifyDrawer.guideDesktopBlockedStep') }}</p>
              <div style="margin-top: 8px;">
                <button type="button" class="nd-btn" @click="openDesktopNotificationSettings">
                  {{ t('notifyDrawer.openSystemSettings') }}
                </button>
              </div>
            </div>

            <div v-else-if="alertPermission === 'denied'" class="nd-guide is-blocked">
              <div class="nd-guide-title">{{ t('notifyDrawer.guideBlockedTitle') }}</div>
              <p class="nd-guide-desc">{{ t('notifyDrawer.guideBlockedStep') }}</p>
            </div>
          </section>

          <!-- 可选插槽：嵌入 Webhook 等其他通知渠道配置（位于最近任务提醒列表上方） -->
          <slot name="after-push"></slot>

          <!-- 2. 最近任务提醒（待审批 + 未读） -->
          <section class="nd-recent-section">
            <div class="nd-recent-head">
              <div class="nd-recent-head-left">
                <h3 class="nd-section-title">{{ t('notifyDrawer.recentAlertsTitle') }}</h3>
                <span v-if="recentAlertTasks.length > 0" class="nd-count-pill">{{ recentAlertTasks.length }}</span>
              </div>
              <button
                v-if="recentAlertTasks.length > 0"
                type="button"
                class="nd-clear-all-btn"
                @click="handleClearAllAlerts"
              >
                {{ t('notifyDrawer.clearAll') }}
              </button>
            </div>

            <div v-if="recentAlertTasks.length === 0" class="nd-empty">
              {{ t('notifyDrawer.recentAlertsEmpty') }}
            </div>

            <div v-else class="nd-alert-groups">
              <div
                v-for="group in groupedAlertSections"
                :key="group.key"
                class="nd-alert-group"
                :data-group="group.key"
              >
                <div class="nd-group-head">
                  <span class="nd-group-dot" :class="group.dotClass" aria-hidden="true"></span>
                  <span class="nd-group-label">{{ group.label }}</span>
                  <span class="nd-group-count">{{ group.items.length }}</span>
                </div>
                <div class="nd-alert-list">
                  <div
                    v-for="item in group.items"
                    :key="item.task.id"
                    role="button"
                    tabindex="0"
                    class="nd-alert-row"
                    @click="handleOpenTask(item.task)"
                    @keydown.enter.prevent="handleOpenTask(item.task)"
                    @keydown.space.prevent="handleOpenTask(item.task)"
                  >
                    <div class="nd-alert-row-top">
                      <span class="nd-task-tag" :class="item.tagClass">{{ item.tagLabel }}</span>
                      <span class="nd-task-title">{{ formatTaskTitle(item.task) }}</span>
                      <span class="nd-task-time">{{ formatTimeAgo(item.task.updatedAt || item.task.createdAt) }}</span>
                      <button
                        type="button"
                        class="nd-alert-delete-btn"
                        :title="t('notifyDrawer.dismissAlert')"
                        :aria-label="t('notifyDrawer.dismissAlert')"
                        @click.stop="handleDismissAlert(item.task)"
                      >
                        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                          <line x1="18" y1="6" x2="6" y2="18" />
                          <line x1="6" y1="6" x2="18" y2="18" />
                        </svg>
                      </button>
                    </div>
                    <div v-if="item.task.repoName || item.task.clientHostname" class="nd-alert-row-meta">
                      <span v-if="item.task.repoName">{{ item.task.repoName }}</span>
                      <span v-if="item.task.repoName && item.task.clientHostname">·</span>
                      <span v-if="item.task.clientHostname">{{ item.task.clientHostname }}</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </section>
        </div>
      </section>
    </div>
  </transition>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { postWebPushTest, type AgentTask } from '@agent/api/agent'
import {
  canUseBrowserNotifications,
  ensureWebPushSubscription,
  getNotificationPermission,
  isIOSHomeScreenRequired,
  setTaskAlertsEnabled,
  taskAlertsEnabled,
  webPushError,
  webPushSubscribed,
} from '@agent/utils/notifications'
import { toast } from '@agent/utils/toast'
import { formatRelativeTime, t } from '@agent/i18n'

const props = withDefaults(defineProps<{
  modelValue?: boolean
  tasks?: AgentTask[]
  isTaskUnread?: (task: AgentTask) => boolean
  formatTaskTitle?: (task: AgentTask) => string
  embedded?: boolean
}>(), {
  modelValue: false,
  tasks: () => [],
  embedded: false,
})

const isOpen = computed(() => props.embedded || props.modelValue)

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'open-task', task: AgentTask): void
  (e: 'dismiss-alert', task: AgentTask): void
  (e: 'dismiss-all', tasks: AgentTask[]): void
}>()

const DISMISSED_ALERTS_KEY = 'airhelm_dismissed_alerts_v1'

function loadDismissedAlerts(): Record<string, string> {
  try {
    const raw = localStorage.getItem(DISMISSED_ALERTS_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

function saveDismissedAlerts(map: Record<string, string>) {
  try {
    const entries = Object.entries(map)
    const trimmed = entries.length > 200 ? Object.fromEntries(entries.slice(-200)) : map
    localStorage.setItem(DISMISSED_ALERTS_KEY, JSON.stringify(trimmed))
  } catch {}
}

function getAlertVersion(task: AgentTask): string {
  return `${String(task.updatedAt || task.createdAt || '')}|${String(task.status || '').toUpperCase()}|${task.pendingApproval ? '1' : '0'}`
}

function getDesktopNotifyBridge() {
  if (typeof window === 'undefined') return null
  const bridge = (window as any).airhelmDesktop
  if (bridge && typeof bridge.getNotificationPermission === 'function') return bridge
  return null
}

const isDesktopApp = Boolean(getDesktopNotifyBridge())
const dismissedAlerts = ref<Record<string, string>>(loadDismissedAlerts())
const alertsSupported = isDesktopApp || canUseBrowserNotifications()
const iosHomeScreenRequired = !isDesktopApp && isIOSHomeScreenRequired()
const alertPermission = ref(isDesktopApp ? 'default' : getNotificationPermission())
const testingPush = ref(false)
const retryingPush = ref(false)

const alertsEffectiveOn = computed(() =>
  alertsSupported && taskAlertsEnabled.value && alertPermission.value === 'granted'
)

const statusBadge = computed(() => {
  if (iosHomeScreenRequired || !alertsSupported) {
    return { cls: 'is-off', label: t('notifyDrawer.statusOff') }
  }
  if (alertPermission.value === 'denied') {
    return { cls: 'is-blocked', label: t('notifyDrawer.statusBlocked') }
  }
  if (alertsEffectiveOn.value) {
    return (isDesktopApp || webPushSubscribed.value)
      ? { cls: 'is-ok', label: t('notifyDrawer.statusActive') }
      : { cls: 'is-warn', label: t('notifyDrawer.statusWarn') }
  }
  return { cls: 'is-off', label: t('notifyDrawer.statusOff') }
})

const alertsStatusText = computed(() => {
  if (isDesktopApp) {
    if (alertPermission.value === 'denied') return t('notifyDrawer.desktopBlockedDesc')
    if (alertsEffectiveOn.value) return t('notifyDrawer.desktopActiveDesc')
    return t('notifyDrawer.desktopDefaultDesc')
  }
  if (iosHomeScreenRequired) return t('devices.alertsIosTip')
  if (!alertsSupported) return t('devices.alertsUnsupported')
  if (alertPermission.value === 'denied') return t('devices.alertsBlocked')
  if (alertsEffectiveOn.value) {
    return webPushSubscribed.value
      ? t('devices.alertsWebPushActive')
      : t('devices.alertsBrowserActive')
  }
  return t('devices.alertsDefaultTip')
})

function formatTaskTitle(task: AgentTask): string {
  if (props.formatTaskTitle) return props.formatTaskTitle(task)
  return (task.title || task.currentPrompt || task.id || '').trim() || t('notify.defaultTaskLabel')
}

function formatTimeAgo(val?: string | number): string {
  return formatRelativeTime(val)
}

type AlertGroupKey = 'approval' | 'failed' | 'done' | 'unread'

interface AlertTaskEntry {
  task: AgentTask
  groupKey: AlertGroupKey
  priority: number
  tagLabel: string
  tagClass: string
}

interface AlertGroupSection {
  key: AlertGroupKey
  label: string
  dotClass: string
  items: AlertTaskEntry[]
}

const recentAlertTasks = computed<AlertTaskEntry[]>(() => {
  const list = props.tasks || []
  const dismissed = dismissedAlerts.value
  const items: AlertTaskEntry[] = []
  for (const task of list) {
    if (!task || task.isArchived) continue
    if (dismissed[task.id] && dismissed[task.id] === getAlertVersion(task)) continue
    const status = (task.status || '').toUpperCase()
    const isWaitingApproval = Boolean(task.pendingApproval) || status === 'WAITING_APPROVAL' || status === 'PENDING_APPROVAL'
    const unread = props.isTaskUnread ? props.isTaskUnread(task) : false
    if (!isWaitingApproval && !unread) continue

    if (isWaitingApproval) {
      items.push({
        task,
        groupKey: 'approval',
        priority: 0,
        tagLabel: t('notifyDrawer.alertWaitingApproval'),
        tagClass: 'is-approval',
      })
    } else if (status === 'ERROR' || status === 'FAILED') {
      items.push({
        task,
        groupKey: 'failed',
        priority: 1,
        tagLabel: t('notifyDrawer.alertFailed'),
        tagClass: 'is-failed',
      })
    } else if (status === 'DONE' || status === 'COMPLETED') {
      items.push({
        task,
        groupKey: 'done',
        priority: 2,
        tagLabel: t('notifyDrawer.alertDone'),
        tagClass: 'is-done',
      })
    } else {
      items.push({
        task,
        groupKey: 'unread',
        priority: 3,
        tagLabel: t('notifyDrawer.alertUnread'),
        tagClass: 'is-unread',
      })
    }
  }
  items.sort((a, b) => {
    if (a.priority !== b.priority) return a.priority - b.priority
    const ta = new Date(a.task.updatedAt || a.task.createdAt || 0).getTime() || 0
    const tb = new Date(b.task.updatedAt || b.task.createdAt || 0).getTime() || 0
    return tb - ta
  })
  return items.slice(0, 10)
})

const groupedAlertSections = computed<AlertGroupSection[]>(() => {
  const buckets: Record<AlertGroupKey, AlertTaskEntry[]> = {
    approval: [],
    failed: [],
    done: [],
    unread: [],
  }
  for (const entry of recentAlertTasks.value) {
    buckets[entry.groupKey].push(entry)
  }
  const defs: Array<{ key: AlertGroupKey; label: string; dotClass: string }> = [
    { key: 'approval', label: t('notifyDrawer.groupApproval'), dotClass: 'is-approval' },
    { key: 'failed', label: t('notifyDrawer.groupFailed'), dotClass: 'is-failed' },
    { key: 'done', label: t('notifyDrawer.groupDone'), dotClass: 'is-done' },
    { key: 'unread', label: t('notifyDrawer.groupUnread'), dotClass: 'is-unread' },
  ]
  return defs
    .filter((def) => buckets[def.key].length > 0)
    .map((def) => ({ ...def, items: buckets[def.key] }))
})

async function refreshDesktopPermission() {
  const bridge = getDesktopNotifyBridge()
  if (!bridge) return
  try {
    const res = await bridge.getNotificationPermission()
    if (res?.permission) {
      alertPermission.value = res.permission
    }
  } catch {}
}

function openDesktopNotificationSettings() {
  const bridge = getDesktopNotifyBridge()
  bridge?.openNotificationSettings?.()
}

watch(
  isOpen,
  (open) => {
    if (!open) return
    if (isDesktopApp) {
      void refreshDesktopPermission()
      return
    }
    alertPermission.value = getNotificationPermission()
    if (alertsEffectiveOn.value && !webPushSubscribed.value) {
      void ensureWebPushSubscription()
    }
  },
  { immediate: true }
)

function close() {
  emit('update:modelValue', false)
}

function handleOpenTask(task: AgentTask) {
  emit('open-task', task)
  if (!props.embedded) {
    close()
  }
}

function handleDismissAlert(task: AgentTask) {
  const next = { ...dismissedAlerts.value, [task.id]: getAlertVersion(task) }
  dismissedAlerts.value = next
  saveDismissedAlerts(next)
  emit('dismiss-alert', task)
}

function handleClearAllAlerts() {
  const targets = recentAlertTasks.value.map((item) => item.task)
  if (targets.length === 0) return
  const next = { ...dismissedAlerts.value }
  for (const task of targets) {
    next[task.id] = getAlertVersion(task)
  }
  dismissedAlerts.value = next
  saveDismissedAlerts(next)
  emit('dismiss-all', targets)
}

async function retryWebPush() {
  if (retryingPush.value) return
  retryingPush.value = true
  try {
    const ok = await ensureWebPushSubscription()
    if (ok) {
      toast.success(t('devices.pushSubscribedToast'))
    } else {
      toast.warning(webPushError.value || t('devices.pushFailedToast'))
    }
  } finally {
    retryingPush.value = false
  }
}

async function sendTestPush() {
  if (testingPush.value) return
  testingPush.value = true
  try {
    if (isDesktopApp) {
      const bridge = getDesktopNotifyBridge()
      const res = await bridge?.showNotification?.(
        t('notifyDrawer.desktopTestTitle'),
        t('notifyDrawer.desktopTestBody'),
        'airhelm-test'
      )
      if (res?.ok) {
        toast.success(t('notifyDrawer.desktopTestSent'))
      } else {
        toast.error(res?.error || t('devices.testPushFailed'))
      }
      return
    }
    const res = await postWebPushTest()
    toast.success(t('devices.testPushSent', { sent: res.sent, total: res.total }))
  } catch (err: any) {
    toast.error(err?.message || t('devices.testPushFailed'))
  } finally {
    testingPush.value = false
  }
}

async function toggleAlerts() {
  const next = !alertsEffectiveOn.value
  const res = await setTaskAlertsEnabled(next)
  alertPermission.value = res.permission
  if (res.ok) {
    if (!next) {
      toast.success(t('devices.alertsDisabledToast'))
    } else if (isDesktopApp || res.webPush) {
      toast.success(t('devices.alertsEnabledToast'))
    } else {
      toast.warning(webPushError.value || t('devices.alertsEnabledWarnToast'))
    }
  } else if (res.permission === 'denied') {
    toast.warning(isDesktopApp ? t('notifyDrawer.desktopBlockedDesc') : t('devices.alertsBlockedToast'))
  } else if (res.permission === 'unsupported') {
    toast.warning(t('devices.alertsUnsupportedToast'))
  }
}
</script>

<style scoped>
.nd-mask {
  position: fixed;
  inset: 0;
  z-index: 1200;
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  display: flex;
  justify-content: center;
  align-items: flex-end;
}

.nd-embedded-wrap {
  width: 100%;
}

.nd-sheet {
  width: 100%;
  max-width: 760px;
  max-height: 86vh;
  max-height: 86dvh;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-bottom: none;
  border-radius: 18px 18px 0 0;
  box-shadow: 0 -8px 30px rgba(0, 0, 0, 0.18);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-sizing: border-box;
}

.nd-sheet.is-embedded {
  max-width: none;
  max-height: none;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  box-shadow: none;
}

.nd-sheet.is-embedded .nd-body {
  overflow: visible;
  padding-bottom: 18px;
}

.nd-drag-handle {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 10px auto 2px;
  flex-shrink: 0;
}

.nd-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 20px 12px;
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
  flex-shrink: 0;
}

.nd-header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-wrap: wrap;
}

.nd-bell-badge {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-secondary, #475569);
}

.nd-bell-badge.is-ok {
  background: rgba(16, 185, 129, 0.14);
  color: #059669;
}

.nd-bell-badge.is-warn {
  background: rgba(245, 158, 11, 0.15);
  color: #d97706;
}

.nd-bell-badge.is-blocked {
  background: rgba(239, 68, 68, 0.12);
  color: #dc2626;
}

.nd-title {
  margin: 0;
  font-size: 17px;
  font-weight: 650;
  letter-spacing: -0.02em;
}

.nd-status-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
}

.nd-status-pill.is-ok {
  background: rgba(16, 185, 129, 0.14);
  color: #059669;
}

.nd-status-pill.is-warn {
  background: rgba(245, 158, 11, 0.15);
  color: #b45309;
}

.nd-status-pill.is-blocked {
  background: rgba(239, 68, 68, 0.12);
  color: #dc2626;
}

.nd-close-btn {
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 999px;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  display: grid;
  place-items: center;
  cursor: pointer;
}

.nd-close-btn:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.nd-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 16px 20px calc(env(safe-area-inset-bottom, 0px) + 20px);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.nd-card {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  background: var(--agent-canvas, #f8fafc);
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.nd-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.nd-card-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.nd-card-info {
  min-width: 0;
  flex: 1;
}

.nd-section-title {
  margin: 0;
  font-size: 13.5px;
  font-weight: 650;
  color: var(--agent-text, #111827);
}

.nd-status-desc {
  margin: 4px 0 0;
  font-size: 12.5px;
  line-height: 1.45;
  color: var(--agent-text-muted, #6b7280);
}

.nd-btn {
  height: 32px;
  padding: 0 12px;
  border-radius: var(--agent-radius-sm, 8px);
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #3f3f46);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}

.nd-btn:hover:not(:disabled) {
  background: var(--agent-soft, #f1f2f4);
}

.nd-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.nd-btn.is-primary {
  border: none;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
}

.nd-btn.is-primary:hover:not(:disabled) {
  background: var(--agent-cta-bg-hover, #27272a);
  color: var(--agent-cta-text, #ffffff);
}

.nd-btn.is-active {
  border-color: rgba(16, 185, 129, 0.35);
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}



.nd-alert.is-warn {
  font-size: 12px;
  line-height: 1.45;
  color: #b45309;
  background: rgba(245, 158, 11, 0.12);
  border: 1px solid rgba(245, 158, 11, 0.3);
  border-radius: 10px;
  padding: 8px 10px;
}

.nd-guide {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  padding: 10px 12px;
}

.nd-guide.is-blocked {
  border-color: rgba(239, 68, 68, 0.25);
  background: rgba(239, 68, 68, 0.06);
}

.nd-guide-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--agent-text, #111827);
  margin-bottom: 4px;
}

.nd-guide-steps {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  line-height: 1.55;
  color: var(--agent-text-secondary, #4b5563);
}

.nd-guide-desc {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--agent-text-secondary, #4b5563);
}

.nd-recent-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.nd-recent-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.nd-recent-head-left {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.nd-clear-all-btn {
  border: none;
  background: transparent;
  padding: 2px 6px;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 550;
  color: var(--agent-text-muted, #6b7280);
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.nd-clear-all-btn:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.nd-count-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-secondary, #475569);
}

.nd-empty {
  padding: 24px 12px;
  text-align: center;
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
  border: 1px dashed var(--agent-border, #d1d5db);
  border-radius: 12px;
}

.nd-alert-groups {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.nd-alert-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.nd-group-head {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0 2px;
}

.nd-group-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #3b82f6;
}

.nd-group-dot.is-approval {
  background: #f59e0b;
}

.nd-group-dot.is-failed {
  background: #ef4444;
}

.nd-group-dot.is-done {
  background: #10b981;
}

.nd-group-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-text-muted, #71717a);
}

.nd-group-count {
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-text-quiet, #a1a1aa);
}

.nd-alert-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.nd-alert-row {
  width: 100%;
  text-align: left;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 12px;
  background: var(--agent-surface, #ffffff);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  cursor: pointer;
  transition: background 0.14s ease, border-color 0.14s ease;
}

.nd-alert-row:hover {
  background: var(--agent-canvas, #f8fafc);
  border-color: var(--agent-border-strong, #cbd5e1);
}

.nd-alert-row-top {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.nd-task-tag {
  font-size: 11px;
  font-weight: 650;
  padding: 2px 6px;
  border-radius: 6px;
  flex-shrink: 0;
  background: rgba(59, 130, 246, 0.12);
  color: #2563eb;
}

.nd-task-tag.is-approval {
  background: rgba(245, 158, 11, 0.16);
  color: #b45309;
}

.nd-task-tag.is-failed {
  background: rgba(239, 68, 68, 0.14);
  color: #dc2626;
}

.nd-task-tag.is-done {
  background: rgba(16, 185, 129, 0.14);
  color: #059669;
}

.nd-task-title {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  font-weight: 550;
  color: var(--agent-text, #111827);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nd-task-time {
  font-size: 11px;
  color: var(--agent-text-quiet, #9ca3af);
  flex-shrink: 0;
}

.nd-alert-delete-btn {
  width: 22px;
  height: 22px;
  padding: 0;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--agent-text-quiet, #9ca3af);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.nd-alert-delete-btn:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.nd-alert-row-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--agent-text-muted, #71717a);
}

.nd-fade-enter-active,
.nd-fade-leave-active {
  transition: opacity 0.2s ease;
}

.nd-fade-enter-active .nd-sheet,
.nd-fade-leave-active .nd-sheet {
  transition: transform 0.22s cubic-bezier(0.16, 1, 0.3, 1);
}

.nd-fade-enter-from,
.nd-fade-leave-to {
  opacity: 0;
}

.nd-fade-enter-from .nd-sheet,
.nd-fade-leave-to .nd-sheet {
  transform: translateY(100%);
}

@media (max-width: 520px) {
  .nd-sheet {
    max-height: 90dvh;
  }
  .nd-header {
    padding: 8px 16px 10px;
  }
  .nd-body {
    padding: 14px 16px calc(env(safe-area-inset-bottom, 0px) + 16px);
  }
}
</style>
