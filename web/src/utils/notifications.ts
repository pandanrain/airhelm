import { ref } from 'vue'
import {
  getWebPushVapidPublicKey,
  postWebPushSubscribe,
  postWebPushUnsubscribe,
  type WebPushSubscriptionPayload
} from '@agent/api/agent'
import { syncSessionPrefsPatch } from '@agent/utils/sessionPrefs'
import { t } from '@agent/i18n'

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
export const webPushError = ref<string>('')
let syncedPushKey = ''
let syncedPrefsOnce = false

export function isIOSHomeScreenRequired(): boolean {
  if (typeof window === 'undefined' || typeof navigator === 'undefined') return false
  const ua = navigator.userAgent || ''
  const isIOS = /iPad|iPhone|iPod/.test(ua) || (navigator.platform === 'MacIntel' && (navigator.maxTouchPoints || 0) > 1)
  return isIOS && !('Notification' in window)
}

function getDesktopNotifyBridge(): {
  getNotificationPermission?: () => Promise<{ permission?: string }>
  requestNotificationPermission?: () => Promise<{ permission?: string }>
  showNotification?: (title: string, body: string, tag?: string) => Promise<{ ok?: boolean; error?: string }>
  openNotificationSettings?: () => Promise<{ ok?: boolean }>
} | null {
  if (typeof window === 'undefined') return null
  const bridge = (window as any).airhelmDesktop
  if (bridge && typeof bridge.requestNotificationPermission === 'function') {
    return bridge
  }
  return null
}

export function canUseBrowserNotifications(): boolean {
  if (getDesktopNotifyBridge()) return true
  return typeof window !== 'undefined' && 'Notification' in window
}

export function canUseWebPush(): boolean {
  if (getDesktopNotifyBridge()) return false
  return (
    typeof window !== 'undefined' &&
    'serviceWorker' in navigator &&
    'PushManager' in window &&
    canUseBrowserNotifications()
  )
}

export function getNotificationPermission(): NotificationPermission | 'unsupported' {
  if (getDesktopNotifyBridge()) return 'default'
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
    if (existing?.active) return existing
    const timeout = new Promise<null>((resolve) => window.setTimeout(() => resolve(null), 8000))
    const ready = await Promise.race([navigator.serviceWorker.ready, timeout])
    if (ready?.active) return ready
    return existing || null
  } catch {
    return null
  }
}

function arrayBuffersEqual(a?: ArrayBuffer | null, b?: Uint8Array | null): boolean {
  if (!a || !b) return false
  const viewA = new Uint8Array(a)
  if (viewA.length !== b.length) return false
  for (let i = 0; i < viewA.length; i++) {
    if (viewA[i] !== b[i]) return false
  }
  return true
}

export async function ensureWebPushSubscription(): Promise<boolean> {
  if (!canUseWebPush() || Notification.permission !== 'granted') {
    webPushSubscribed.value = false
    webPushError.value = !canUseWebPush() ? t('notify.unavailable') : ''
    syncedPushKey = ''
    return false
  }
  try {
    const reg = await getReadyServiceWorkerRegistration()
    if (!reg || !reg.active || !reg.pushManager) {
      webPushSubscribed.value = false
      webPushError.value = t('notify.swNotActive')
      return false
    }
    const vapid = await getWebPushVapidPublicKey()
    if (!vapid?.enabled || !vapid.publicKey) {
      webPushSubscribed.value = false
      webPushError.value = t('notify.vapidDisabled')
      return false
    }
    const expectedServerKey = urlBase64ToUint8Array(vapid.publicKey)

    let sub = await reg.pushManager.getSubscription()
    if (sub && sub.options?.applicationServerKey && !arrayBuffersEqual(sub.options.applicationServerKey, expectedServerKey)) {
      await sub.unsubscribe().catch(() => {})
      sub = null
      syncedPushKey = ''
    }
    if (!sub) {
      sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: expectedServerKey
      })
    }
    const payload = serializePushSubscription(sub)
    if (!payload) {
      webPushSubscribed.value = false
      webPushError.value = t('notify.incompleteSub')
      return false
    }
    const cacheKey = `${vapid.publicKey}::${payload.endpoint}`
    if (syncedPushKey !== cacheKey) {
      await postWebPushSubscribe(payload)
      syncedPushKey = cacheKey
    }
    webPushSubscribed.value = true
    webPushError.value = ''
    return true
  } catch (err: any) {
    webPushSubscribed.value = false
    webPushError.value = err?.message || t('notify.subFailed')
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
  webPushError.value = ''
  syncedPushKey = ''
  try {
    await postWebPushUnsubscribe(endpoint)
  } catch {}
}

export async function syncWebPushSubscriptionIfEnabled(): Promise<void> {
  if (!taskAlertsEnabled.value) return
  if (!canUseWebPush() || Notification.permission !== 'granted') return
  if (!syncedPrefsOnce) {
    syncedPrefsOnce = true
    syncSessionPrefsPatch({ notifyOnComplete: true })
  }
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

export async function setTaskAlertsEnabled(enabled: boolean): Promise<{ ok: boolean; permission: NotificationPermission | 'unsupported'; webPush?: boolean; desktop?: boolean }> {
  const desktop = getDesktopNotifyBridge()
  if (!enabled) {
    applyTaskAlertsPref(false)
    syncSessionPrefsPatch({ notifyOnComplete: false })
    if (desktop) {
      const st = await desktop.getNotificationPermission?.().catch(() => null)
      const perm = (st?.permission as NotificationPermission | 'unsupported') || 'default'
      return { ok: true, permission: perm, webPush: false, desktop: true }
    }
    await removeWebPushSubscription()
    return { ok: true, permission: getNotificationPermission(), webPush: false }
  }
  if (desktop) {
    const res = await desktop.requestNotificationPermission?.().catch(() => null)
    const perm = (res?.permission as NotificationPermission | 'unsupported') || 'denied'
    if (perm !== 'granted') {
      applyTaskAlertsPref(false)
      syncSessionPrefsPatch({ notifyOnComplete: false })
      return { ok: false, permission: perm, webPush: false, desktop: true }
    }
    applyTaskAlertsPref(true)
    syncSessionPrefsPatch({ notifyOnComplete: true })
    return { ok: true, permission: 'granted', webPush: false, desktop: true }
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

  const rawStatus = (task.status || '').toLowerCase()
  const label = (task.title || task.repoName || t('notify.defaultTaskLabel')).trim()
  const prefix = rawStatus === 'failed' ? t('notify.taskFailed') : rawStatus === 'paused' ? t('notify.taskPaused') : t('notify.taskCompleted')
  const body = task.repoName ? `${task.repoName} · ${label}` : label

  const desktop = getDesktopNotifyBridge()
  if (desktop?.showNotification) {
    void desktop.showNotification(prefix, body, `airhelm-task-${task.id}`)
    return
  }

  // When Web Push is active, the service worker handles background delivery to avoid duplicate alerts.
  if (webPushSubscribed.value) return
  if (!canUseBrowserNotifications() || Notification.permission !== 'granted') return
  if (typeof document !== 'undefined' && !document.hidden) return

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
