import { ref } from 'vue'
import { syncSessionPrefsPatch } from '@agent/utils/sessionPrefs'

const NOTIFY_STORAGE_KEY = 'gov_agent_notify_complete'

function loadStoredNotifyPref(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return localStorage.getItem(NOTIFY_STORAGE_KEY) === 'true'
  } catch {
    return false
  }
}

export const taskAlertsEnabled = ref<boolean>(loadStoredNotifyPref())

export function canUseBrowserNotifications(): boolean {
  return typeof window !== 'undefined' && 'Notification' in window
}

export function getNotificationPermission(): NotificationPermission | 'unsupported' {
  if (!canUseBrowserNotifications()) return 'unsupported'
  return Notification.permission
}

export function applyTaskAlertsPref(enabled: boolean): void {
  taskAlertsEnabled.value = enabled
  if (typeof window !== 'undefined') {
    try {
      localStorage.setItem(NOTIFY_STORAGE_KEY, enabled ? 'true' : 'false')
    } catch {}
  }
}

export async function setTaskAlertsEnabled(enabled: boolean): Promise<{ ok: boolean; permission: NotificationPermission | 'unsupported' }> {
  if (!enabled) {
    applyTaskAlertsPref(false)
    syncSessionPrefsPatch({ notifyOnComplete: false })
    return { ok: true, permission: getNotificationPermission() }
  }
  if (!canUseBrowserNotifications()) {
    applyTaskAlertsPref(false)
    return { ok: false, permission: 'unsupported' }
  }
  let perm: NotificationPermission = Notification.permission
  if (perm === 'default') {
    try {
      perm = await Notification.requestPermission()
    } catch {
      perm = Notification.permission
    }
  }
  if (perm !== 'granted') {
    applyTaskAlertsPref(false)
    syncSessionPrefsPatch({ notifyOnComplete: false })
    return { ok: false, permission: perm }
  }
  applyTaskAlertsPref(true)
  syncSessionPrefsPatch({ notifyOnComplete: true })
  return { ok: true, permission: perm }
}

export function isTerminalTaskStatus(status?: string): boolean {
  const s = (status || '').toLowerCase()
  return s === 'completed' || s === 'finished' || s === 'resolved' || s === 'failed' || s === 'paused'
}

export function notifyTaskFinished(
  task: { id: string; title?: string; status?: string; repoName?: string },
  onOpen?: () => void
): void {
  if (!taskAlertsEnabled.value) return
  if (!canUseBrowserNotifications() || Notification.permission !== 'granted') return
  if (typeof document !== 'undefined' && !document.hidden) return

  const rawStatus = (task.status || '').toLowerCase()
  const label = (task.title || task.repoName || 'Agent task').trim()
  const prefix = rawStatus === 'failed' ? 'Task Failed' : rawStatus === 'paused' ? 'Task Paused' : 'Task Completed'
  const body = task.repoName ? `${task.repoName} · ${label}` : label

  try {
    const n = new Notification(prefix, {
      body,
      tag: `airhelm-task-${task.id}`
    })
    n.onclick = () => {
      try {
        window.focus()
        onOpen?.()
        n.close()
      } catch {}
    }
  } catch {}
}
