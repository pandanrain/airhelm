import { ref } from 'vue'
import {
  getWebPushVapidPublicKey,
  postWebPushSubscribe,
  postWebPushUnsubscribe,
  type WebPushSubscriptionPayload
} from '@agent/api/agent'
import { syncSessionPrefsPatch } from '@agent/utils/sessionPrefs'

const NOTIFY_STORAGE_KEY = 'airhelm_notify_complete'

function loadStoredNotifyPref(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return localStorage.getItem(NOTIFY_STORAGE_KEY) === 'true'
  } catch {
    return false
  }
}

export const taskAlertsEnabled = ref<boolean>(loadStoredNotifyPref())
export const webPushSubscribed = ref<boolean>(false)

export function canUseBrowserNotifications(): boolean {
  return typeof window !== 'undefined' && 'Notification' in window
}

export function canUseWebPush(): boolean {
  return (
    typeof window !== 'undefined' &&
    'serviceWorker' in navigator &&
    'PushManager' in window &&
    canUseBrowserNotifications()
  )
}

export function getNotificationPermission(): NotificationPermission | 'unsupported' {
  if (!canUseBrowserNotifications()) return 'unsupported'
  return Notification.permission
}

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4)
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/')
  const rawData = window.atob(base64)
  const buffer = new ArrayBuffer(rawData.length)
  const outputArray = new Uint8Array(buffer)
  for (let i = 0; i < rawData.length; i++) {
    outputArray[i] = rawData.charCodeAt(i)
  }
  return outputArray
}

function serializePushSubscription(sub: PushSubscription): WebPushSubscriptionPayload | null {
  const json = typeof sub.toJSON === 'function' ? sub.toJSON() : null
  const endpoint = (json?.endpoint || sub.endpoint || '').trim()
  const p256dh = (json?.keys?.p256dh || '').trim()
  const auth = (json?.keys?.auth || '').trim()
  if (!endpoint || !p256dh || !auth) return null
  return {
    endpoint,
    keys: { p256dh, auth }
  }
}

async function getReadyServiceWorkerRegistration(): Promise<ServiceWorkerRegistration | null> {
  if (!canUseWebPush()) return null
  try {
    const existing = await navigator.serviceWorker.getRegistration()
    if (existing) return existing
    const timeout = new Promise<null>((resolve) => window.setTimeout(() => resolve(null), 4000))
    return await Promise.race([navigator.serviceWorker.ready, timeout])
  } catch {
    return null
  }
}

export async function ensureWebPushSubscription(): Promise<boolean> {
  if (!canUseWebPush() || Notification.permission !== 'granted') {
    webPushSubscribed.value = false
    return false
  }
  try {
    const reg = await getReadyServiceWorkerRegistration()
    if (!reg || !reg.pushManager) {
      webPushSubscribed.value = false
      return false
    }
    const vapid = await getWebPushVapidPublicKey()
    if (!vapid?.enabled || !vapid.publicKey) {
      webPushSubscribed.value = false
      return false
    }

    let sub = await reg.pushManager.getSubscription()
    if (!sub) {
      sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(vapid.publicKey)
      })
    }
    const payload = serializePushSubscription(sub)
    if (!payload) {
      webPushSubscribed.value = false
      return false
    }
    await postWebPushSubscribe(payload)
    webPushSubscribed.value = true
    return true
  } catch {
    webPushSubscribed.value = false
    return false
  }
}

export async function removeWebPushSubscription(): Promise<void> {
  let endpoint: string | undefined
  try {
    if (canUseWebPush()) {
      const reg = await getReadyServiceWorkerRegistration()
      const existing = await reg?.pushManager?.getSubscription()
      if (existing) {
        endpoint = existing.endpoint
        await existing.unsubscribe()
      }
    }
  } catch {}
  webPushSubscribed.value = false
  try {
    await postWebPushUnsubscribe(endpoint)
  } catch {}
}

export async function syncWebPushSubscriptionIfEnabled(): Promise<void> {
  if (!taskAlertsEnabled.value) return
  if (!canUseWebPush() || Notification.permission !== 'granted') return
  await ensureWebPushSubscription()
}

export function applyTaskAlertsPref(enabled: boolean): void {
  taskAlertsEnabled.value = enabled
  if (typeof window !== 'undefined') {
    try {
      localStorage.setItem(NOTIFY_STORAGE_KEY, enabled ? 'true' : 'false')
    } catch {}
  }
}

export async function setTaskAlertsEnabled(enabled: boolean): Promise<{ ok: boolean; permission: NotificationPermission | 'unsupported'; webPush?: boolean }> {
  if (!enabled) {
    applyTaskAlertsPref(false)
    syncSessionPrefsPatch({ notifyOnComplete: false })
    await removeWebPushSubscription()
    return { ok: true, permission: getNotificationPermission(), webPush: false }
  }
  if (!canUseBrowserNotifications()) {
    applyTaskAlertsPref(false)
    return { ok: false, permission: 'unsupported', webPush: false }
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
    return { ok: false, permission: perm, webPush: false }
  }
  applyTaskAlertsPref(true)
  syncSessionPrefsPatch({ notifyOnComplete: true })
  const subscribed = await ensureWebPushSubscription()
  return { ok: true, permission: perm, webPush: subscribed }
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
  // When Web Push is active, the service worker handles background delivery to avoid duplicate alerts.
  if (webPushSubscribed.value) return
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
