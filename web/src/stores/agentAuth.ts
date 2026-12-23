import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { t } from '@agent/i18n'
import {
  confirmAgentPair,
  getAgentPairInfo,
  getAgentSession,
  getStoredAgentSessionToken,
  logoutAgentSession,
  renameAgentDevice,
  revokeAgentPair,
  setStoredAgentSessionToken,
  type DeviceGrant,
  type PairConfirmResponse,
  type PairedDeviceInfo,
  type PairInfoResponse
} from '@agent/api/agent'

const LAST_SESSION_ID_KEY = 'airhelm_last_session_id'

function readLastSessionId(): string {
  if (typeof window === 'undefined') return ''
  try {
    return localStorage.getItem(LAST_SESSION_ID_KEY) || ''
  } catch {
    return ''
  }
}

function writeLastSessionId(id: string) {
  if (typeof window === 'undefined') return
  try {
    if (id) {
      localStorage.setItem(LAST_SESSION_ID_KEY, id)
    } else {
      localStorage.removeItem(LAST_SESSION_ID_KEY)
    }
  } catch {}
}

let unauthorizedBound = false

export function deviceDisplayName(device: PairedDeviceInfo): string {
  return device.name || device.hostname || device.deviceId
}

export const useAgentAuthStore = defineStore('agentAuth', () => {
  const initialized = ref(false)
  const loading = ref(false)
  const authenticated = ref(false)
  const sessionId = ref('')
  const isAdmin = ref(false)
  const enrollMode = ref<'open' | 'invite'>('open')
  const cachedSessionId = ref(readLastSessionId())
  const hasSessionHint = computed(() =>
    authenticated.value || (!initialized.value && Boolean(cachedSessionId.value || getStoredAgentSessionToken()))
  )
  const devices = ref<PairedDeviceInfo[]>([])
  const selectedDeviceId = ref('')
  const selectedDevice = computed(() => devices.value.find(device => device.deviceId === selectedDeviceId.value) || null)
  let inFlightSessionPromise: Promise<boolean> | null = null
  let sessionRevision = 0

  function updateSession(id: string, boundDevices: PairedDeviceInfo[], adminFlag = false) {
    let preferred = selectedDeviceId.value
    if (id !== sessionId.value && id) {
      preferred = ''
      try { preferred = localStorage.getItem(`airhelm_selected_device_${id}`) || '' } catch {}
    }
    authenticated.value = boundDevices.length > 0
    sessionId.value = authenticated.value ? id : ''
    isAdmin.value = authenticated.value && Boolean(adminFlag)
    cachedSessionId.value = authenticated.value ? id : ''
    writeLastSessionId(authenticated.value ? id : '')
    devices.value = boundDevices
    selectedDeviceId.value = boundDevices.some(device => device.deviceId === preferred)
      ? preferred
      : (boundDevices[0]?.deviceId || '')
    initialized.value = true
    if (!authenticated.value) setStoredAgentSessionToken('')
  }

  function selectDevice(deviceId: string) {
    if (!devices.value.some(device => device.deviceId === deviceId)) return
    selectedDeviceId.value = deviceId
    try { localStorage.setItem(`airhelm_selected_device_${sessionId.value}`, deviceId) } catch {}
  }

  function invalidateSessionRequest() {
    sessionRevision++
    inFlightSessionPromise = null
    loading.value = false
  }

  const pairPreview = ref<PairInfoResponse | null>(null)
  const pairLoading = ref(false)
  const pairError = ref('')

  if (typeof window !== 'undefined' && !unauthorizedBound) {
    unauthorizedBound = true
    window.addEventListener('airhelm-unauthorized', () => {
      invalidateSessionRequest()
      updateSession('', [])
    })
  }

  const onlineDevices = computed(() => devices.value.filter(d => d.online))

  function deviceGrant(deviceId?: string): DeviceGrant | null {
    const id = deviceId || selectedDeviceId.value
    if (!id) return null
    return devices.value.find(d => d.deviceId === id)?.grant || null
  }

  function isDeviceOwner(deviceId?: string): boolean {
    if (!deviceId) {
      return devices.value.length === 0 || devices.value.some(d => d.grant?.role !== 'share')
    }
    const dev = devices.value.find(d => d.deviceId === deviceId)
    if (!dev) {
      return devices.value.length === 0 || devices.value.every(d => !d.deviceId)
    }
    return dev.grant?.role !== 'share'
  }

  function deviceApprovalCeiling(deviceId?: string): 'auto' | 'ask' | 'read-only' {
    const g = deviceGrant(deviceId)
    if (!g || g.role !== 'share') return 'auto'
    if (g.approvalCeiling === 'auto') return 'auto'
    return g.approvalCeiling === 'ask' ? 'ask' : 'read-only'
  }

  const ownedDevices = computed(() => devices.value.filter(d => d.grant?.role !== 'share'))
  const hasOwnedDevice = computed(() => ownedDevices.value.length > 0)

  async function ensureSession(force = false): Promise<boolean> {
    if (initialized.value && !force) {
      return authenticated.value
    }
    if (inFlightSessionPromise) {
      return inFlightSessionPromise
    }

    loading.value = true
    const revision = sessionRevision
    const run = (async () => {
      try {
        const res = await getAgentSession()
        if (revision === sessionRevision) {
          enrollMode.value = res?.enrollMode === 'invite' ? 'invite' : 'open'
          updateSession(res?.sessionId || '', res?.authenticated && Array.isArray(res.devices) ? res.devices : [], Boolean(res?.isAdmin))
        }
      } catch {
        if (revision === sessionRevision) initialized.value = true
      } finally {
        if (revision === sessionRevision) {
          loading.value = false
          inFlightSessionPromise = null
        }
      }
      return authenticated.value
    })()

    inFlightSessionPromise = run
    return run
  }

  async function loadPairInfo(code: string): Promise<PairInfoResponse | null> {
    const clean = (code || '').trim()
    if (!clean) {
      pairPreview.value = null
      pairError.value = ''
      return null
    }
    pairLoading.value = true
    pairError.value = ''
    try {
      const info = await getAgentPairInfo(clean)
      pairPreview.value = info
      return info
    } catch (err: any) {
      pairPreview.value = null
      pairError.value = err?.message || t('pair.invalidOrExpired')
      return null
    } finally {
      pairLoading.value = false
    }
  }

  async function confirmPair(code: string, label?: string): Promise<PairConfirmResponse> {
    const clean = (code || '').trim()
    const res = await confirmAgentPair(clean, label?.trim() || defaultClientLabel())
    if (res?.sessionToken) {
      setStoredAgentSessionToken(res.sessionToken)
    }
    invalidateSessionRequest()
    updateSession(res.sessionId || '', Array.isArray(res.devices) ? res.devices : (res.device ? [res.device] : []), isAdmin.value)
    void ensureSession(true)
    pairPreview.value = null
    pairError.value = ''
    if (typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent('airhelm-paired-success'))
    }
    return res
  }

  async function revokeDevice(deviceId?: string): Promise<void> {
    const res = await revokeAgentPair({ deviceId, all: !deviceId })
    invalidateSessionRequest()
    if (Array.isArray(res.devices)) {
      updateSession(sessionId.value, res.devices)
    } else {
      await ensureSession(true)
    }
  }

  async function renameDevice(deviceId: string, name: string): Promise<void> {
    const id = sessionId.value
    const res = await renameAgentDevice(deviceId, name)
    if (id !== sessionId.value || !authenticated.value) return
    invalidateSessionRequest()
    updateSession(id, res.devices)
  }

  async function logout(): Promise<void> {
    try {
      await logoutAgentSession()
    } catch {}
    invalidateSessionRequest()
    updateSession('', [])
  }

  function clearPairPreview() {
    pairPreview.value = null
    pairError.value = ''
  }

  return {
    initialized,
    loading,
    authenticated,
    sessionId,
    isAdmin,
    enrollMode,
    cachedSessionId,
    hasSessionHint,
    devices,
    onlineDevices,
    ownedDevices,
    hasOwnedDevice,
    deviceGrant,
    isDeviceOwner,
    deviceApprovalCeiling,
    selectedDeviceId,
    selectedDevice,
    selectDevice,
    pairPreview,
    pairLoading,
    pairError,
    ensureSession,
    loadPairInfo,
    confirmPair,
    revokeDevice,
    renameDevice,
    logout,
    clearPairPreview
  }
})

function defaultClientLabel(): string {
  if (typeof navigator === 'undefined') return 'Mobile Console'
  const ua = navigator.userAgent || ''
  if (/iPhone/i.test(ua)) return t('pair.labelIphone')
  if (/iPad/i.test(ua)) return t('pair.labelIpad')
  if (/Android/i.test(ua)) return t('pair.labelAndroid')
  if (/Macintosh/i.test(ua)) return t('pair.labelMac')
  return t('pair.labelWeb')
}
