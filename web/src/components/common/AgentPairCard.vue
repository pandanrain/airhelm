<template>
  <div class="agent-pair-card" :class="{ 'is-modal': modalMode, 'is-desktop-onboarding': showDesktopOnboarding }">
    <div v-if="modalMode" class="pair-modal-head">
      <span class="pair-modal-title">{{ t('pair.modalTitle') }}</span>
      <button type="button" class="btn-pair-close" :aria-label="t('common.close')" @click="handleClose">✕</button>
    </div>

    <div v-else class="pair-header">
      <div class="pair-logo-mark" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="12" cy="12" r="4" />
          <path d="M12 2v4M12 18v4M2 12h4M18 12h4M4.93 4.93l2.83 2.83M16.24 16.24l2.83 2.83M19.07 4.93l-2.83 2.83M7.76 16.24l-2.83 2.83" />
        </svg>
      </div>
      <h2 class="pair-title">{{ showDesktopOnboarding ? t('pair.desktopTitle') : t('pair.title') }}</h2>
      <p class="pair-subtitle">
        {{ showDesktopOnboarding
          ? t('pair.desktopSubtitle')
          : (isMobileDevice ? t('pair.subtitleMobile') : t('pair.subtitleDesktop')) }}
      </p>
    </div>

    <!-- Desktop App First-Launch Onboarding -->
    <template v-if="showDesktopOnboarding">
      <div v-if="desktopBusy" class="pair-state-box is-loading">
        <span class="pair-spinner"></span>
        <span>{{ desktopStatusText || t('pair.desktopAutoPairing') }}</span>
      </div>

      <template v-else>
        <div class="desktop-mode-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            class="desktop-mode-tab"
            :class="{ 'is-active': desktopTab === 'local' }"
            :aria-selected="desktopTab === 'local'"
            @click="selectDesktopTab('local')"
          >
            {{ t('pair.desktopTabLocal') }}
          </button>
          <button
            type="button"
            role="tab"
            class="desktop-mode-tab"
            :class="{ 'is-active': desktopTab === 'remote' }"
            :aria-selected="desktopTab === 'remote'"
            @click="selectDesktopTab('remote')"
          >
            {{ t('pair.desktopTabRemote') }}
          </button>
        </div>

        <div v-if="desktopTab === 'local'" class="desktop-setup-panel">
          <p class="desktop-setup-desc">{{ t('pair.desktopLocalDesc') }}</p>
          <p v-if="desktopError" role="alert" class="pair-error-box">{{ desktopError }}</p>
          <button
            type="button"
            class="btn-primary-action"
            :disabled="desktopBusy"
            @click="handleDesktopLocalPair"
          >
            {{ t('pair.desktopLocalBtn') }}
          </button>
        </div>

        <form v-else class="desktop-setup-panel" @submit.prevent="handleDesktopRemoteConnect">
          <div class="desktop-field">
            <label class="desktop-field-label" for="onboarding-server-url">{{ t('pair.desktopRemoteUrlLabel') }}</label>
            <input
              id="onboarding-server-url"
              v-model="remoteServerUrl"
              type="text"
              class="pair-input font-mono"
              :placeholder="t('pair.desktopRemoteUrlPlaceholder')"
              autocomplete="off"
              spellcheck="false"
              @input="desktopError = ''"
            />
          </div>
          <label v-if="isRemoteHttpInput" class="desktop-checkbox-row">
            <input
              v-model="remoteAllowInsecureHttp"
              type="checkbox"
              @change="desktopError = ''"
            />
            <span>{{ t('pair.allowInsecureHttpLabel') }}</span>
          </label>
          <p v-if="isRemoteHttpInput && remoteAllowInsecureHttp" class="pair-warn-box">
            {{ t('pair.allowInsecureHttpWarn') }}
          </p>
          <div class="desktop-field">
            <label class="desktop-field-label" for="onboarding-enroll-token">{{ t('pair.desktopRemoteTokenLabel') }}</label>
            <input
              id="onboarding-enroll-token"
              v-model="remoteEnrollToken"
              type="text"
              class="pair-input font-mono"
              :placeholder="t('pair.desktopRemoteTokenPlaceholder')"
              autocomplete="off"
              spellcheck="false"
              @input="desktopError = ''"
            />
          </div>
          <p v-if="desktopError" role="alert" class="pair-error-box">{{ desktopError }}</p>
          <button
            type="submit"
            class="btn-primary-action"
            :disabled="desktopBusy || !remoteServerUrl.trim()"
          >
            {{ isSameRemoteTarget ? t('pair.desktopRemotePairCurrentBtn') : t('pair.desktopRemoteConnectBtn') }}
          </button>
        </form>

        <button
          type="button"
          class="desktop-secondary-link"
          @click="desktopManualMode = true"
        >
          {{ t('pair.desktopManualToggle') }}
        </button>
      </template>
    </template>

    <div v-else-if="scanning" class="qr-scanner-panel">
      <div class="scanner-viewport">
        <video ref="videoRef" class="scanner-video" playsinline muted autoplay></video>
        <div class="scanner-reticle" aria-hidden="true">
          <span class="corner tl"></span>
          <span class="corner tr"></span>
          <span class="corner bl"></span>
          <span class="corner br"></span>
          <span class="scan-laser"></span>
        </div>
        <div v-if="scannerError" class="scanner-error-overlay">
          <p>{{ scannerError }}</p>
        </div>
      </div>
      <div class="scanner-toolbar">
        <button type="button" class="btn-scanner-secondary is-cancel" @click="stopScanner">{{ t('common.cancel') }}</button>
      </div>
    </div>

    <template v-else>
      <div v-if="agentAuth.pairLoading" class="pair-state-box is-loading">
        <span class="pair-spinner"></span>
        <span>{{ t('pair.loadingDevice') }}</span>
      </div>

      <div v-else-if="agentAuth.pairPreview" class="pair-confirm-box">
        <div class="confirm-device-row">
          <div class="confirm-device-icon">{{ agentAuth.pairPreview.kind === 'sync' ? '🔄' : agentAuth.pairPreview.shareGrant?.role === 'share' ? '🔐' : '💻' }}</div>
          <div class="confirm-device-meta">
            <div class="confirm-device-name">
              {{ agentAuth.pairPreview.kind === 'sync'
                ? t('pair.syncDevicesTitle', { count: agentAuth.pairPreview.deviceCount || 1 })
                : (agentAuth.pairPreview.hostname || agentAuth.pairPreview.deviceId) }}
            </div>
            <div v-if="agentAuth.pairPreview.kind === 'sync' && agentAuth.pairPreview.deviceNames?.length" class="confirm-device-code">
              {{ agentAuth.pairPreview.deviceNames.join(' · ') }}
            </div>
            <div v-else class="confirm-device-code font-mono">{{ agentAuth.pairPreview.shortCode }}</div>
          </div>
        </div>

        <div v-if="agentAuth.pairPreview.shareGrant?.role === 'share'" class="pair-share-grant-box">
          <div class="pair-share-grant-head">
            <span class="pair-share-badge">{{ t('pair.shareBadge') }}</span>
            <span class="pair-share-ceiling font-mono">{{ agentAuth.pairPreview.shareGrant.approvalCeiling === 'auto' ? t('pair.shareCeilingAuto') : agentAuth.pairPreview.shareGrant.approvalCeiling === 'ask' ? t('pair.shareCeilingAsk') : t('pair.shareCeilingReadOnly') }}</span>
          </div>
          <div class="pair-share-grant-meta">
            <span>{{ t('pair.shareRepos', { repos: agentAuth.pairPreview.shareGrant.allowedRepos?.length ? agentAuth.pairPreview.shareGrant.allowedRepos.join(', ') : t('pair.shareUnlimited') }) }}</span>
            <span>{{ t('pair.shareEngines', { engines: agentAuth.pairPreview.shareGrant.allowedEngines?.length ? agentAuth.pairPreview.shareGrant.allowedEngines.join(', ') : t('pair.shareUnlimited') }) }}</span>
            <span v-if="agentAuth.pairPreview.shareGrant.expiresAt">
              {{ t('pair.shareExpires', { time: new Date(agentAuth.pairPreview.shareGrant.expiresAt * 1000).toLocaleString() }) }}
            </span>
          </div>
        </div>

        <div v-if="agentAuth.pairPreview.confirmed" class="pair-warn-box">
          {{ agentAuth.pairPreview.kind === 'sync'
            ? t('pair.syncUsed')
            : t('pair.pairUsed') }}
        </div>
        <template v-else>
          <input
            v-model="deviceLabel"
            type="text"
            class="pair-input"
            :placeholder="t('pair.labelPlaceholder')"
            maxlength="32"
          />
          <button
            type="button"
            class="btn-primary-action"
            :disabled="submitting"
            @click="submitCode(agentAuth.pairPreview.code)"
          >
            {{ submitting
              ? (agentAuth.pairPreview.kind === 'sync' ? t('pair.syncing') : t('pair.pairing'))
              : (agentAuth.pairPreview.kind === 'sync' ? t('pair.syncBtn') : t('pair.confirmBtn')) }}
          </button>
        </template>
      </div>

      <div v-else-if="agentAuth.pairError" class="pair-error-box">
        {{ agentAuth.pairError }}
      </div>

      <template v-if="!agentAuth.pairPreview || agentAuth.pairPreview.confirmed">
        <button v-if="isMobileDevice" type="button" class="btn-scan-primary" @click="startScanner">
          <svg class="scan-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M3 7V5a2 2 0 0 1 2-2h2" />
            <path d="M17 3h2a2 2 0 0 1 2 2v2" />
            <path d="M21 17v2a2 2 0 0 1-2 2h-2" />
            <path d="M7 21H5a2 2 0 0 1-2-2v-2" />
            <line x1="7" y1="12" x2="17" y2="12" />
          </svg>
          <span>{{ t('pair.scanQr') }}</span>
        </button>

        <div v-else class="pair-code-row">
          <input
            v-model="manualCode"
            type="text"
            class="pair-code-input font-mono"
            placeholder="AB3K-9P2M"
            autocomplete="off"
            autocapitalize="characters"
            spellcheck="false"
            @keyup.enter="handleManualConfirm"
          />
          <button
            type="button"
            class="btn-code-submit"
            :disabled="submitting || !manualCode.trim()"
            @click="handleManualConfirm"
          >
            {{ submitting ? '...' : t('pair.pairBtn') }}
          </button>
        </div>

        <button
          v-if="!modalMode && isDesktopApp && desktopManualMode"
          type="button"
          class="desktop-secondary-link"
          @click="desktopManualMode = false"
        >
          {{ t('pair.desktopBackToSetup') }}
        </button>
      </template>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'

interface DesktopBridgeState {
  mode: 'local' | 'remote'
  serverUrl: string
  version?: string
  platform?: string
}

interface DesktopBridgePairResult {
  ok: boolean
  error?: string
  shortCode?: string
  pairUrl?: string
  hostname?: string
}

interface DesktopBridgeServerResult {
  ok: boolean
  error?: string
  mode?: 'local' | 'remote'
  serverUrl?: string
}

interface AirhelmDesktopBridge {
  getState: () => Promise<DesktopBridgeState>
  probeAndSaveServer: (serverUrl: string, enrollToken: string, redirectPath?: string, allowInsecureHttp?: boolean) => Promise<DesktopBridgeServerResult>
  requestPairCode: () => Promise<DesktopBridgePairResult>
}

function getDesktopBridge(): AirhelmDesktopBridge | null {
  if (typeof window === 'undefined') return null
  const bridge = (window as any).airhelmDesktop
  if (bridge && typeof bridge.getState === 'function' && typeof bridge.requestPairCode === 'function') {
    return bridge as AirhelmDesktopBridge
  }
  return null
}

const props = defineProps<{
  pairCode?: string
  modalMode?: boolean
}>()

const emit = defineEmits<{
  (e: 'paired'): void
  (e: 'close'): void
}>()

const agentAuth = useAgentAuthStore()
const manualCode = ref('')
const deviceLabel = ref('')
const submitting = ref(false)

const scanning = ref(false)
const scannerError = ref('')
const videoRef = ref<HTMLVideoElement | null>(null)

// Desktop App onboarding state
const isDesktopApp = computed(() => Boolean(getDesktopBridge()))
const desktopManualMode = ref(false)
const desktopTab = ref<'local' | 'remote'>('local')
const desktopServerMode = ref<'local' | 'remote'>('local')
const desktopCurrentServerUrl = ref('')
const remoteServerUrl = ref('')
const remoteEnrollToken = ref('')
const remoteAllowInsecureHttp = ref(false)
const isRemoteHttpInput = computed(() => {
  const s = remoteServerUrl.value.trim().toLowerCase()
  if (!s.startsWith('http' + '://')) return false
  try {
    const h = new URL(s).hostname.toLowerCase()
    return h !== 'localhost' && h !== '127.0.0.1' && h !== '::1'
  } catch {
    return false
  }
})
const desktopBusy = ref(false)
const desktopStatusText = ref('')
const desktopError = ref('')

const showDesktopOnboarding = computed(() => {
  return !props.modalMode && !props.pairCode && isDesktopApp.value && !desktopManualMode.value && !agentAuth.pairPreview
})

const isSameRemoteTarget = computed(() => {
  if (desktopServerMode.value !== 'remote') return false
  const cur = desktopCurrentServerUrl.value.trim().replace(/\/+$/, '')
  const next = remoteServerUrl.value.trim().replace(/\/+$/, '')
  return Boolean(cur) && cur === next && remoteEnrollToken.value.trim() === ''
})

function selectDesktopTab(tab: 'local' | 'remote') {
  desktopTab.value = tab
  desktopError.value = ''
}

function sleep(ms: number) {
  return new Promise((resolve) => window.setTimeout(resolve, ms))
}

async function performDesktopAutoPair(maxAttempts = 3) {
  const bridge = getDesktopBridge()
  if (!bridge || desktopBusy.value) return
  desktopBusy.value = true
  desktopStatusText.value = t('pair.desktopAutoPairing')
  desktopError.value = ''
  try {
    let lastError = ''
    for (let attempt = 0; attempt < maxAttempts; attempt++) {
      const pairRes = await bridge.requestPairCode()
      if (pairRes?.ok && pairRes.shortCode) {
        const confirmRes = await agentAuth.confirmPair(pairRes.shortCode, t('pair.labelDesktopApp'))
        toast.success(
          t('pair.pairedToast', {
            name: confirmRes.device?.hostname || confirmRes.device?.deviceId || t('pair.pairedFallbackDevice')
          })
        )
        emit('paired')
        return
      }
      lastError = pairRes?.error || ''
      if (attempt < maxAttempts - 1) {
        await sleep(900)
      }
    }
    desktopError.value = lastError || t('pair.desktopAutoPairFailed')
  } catch (err: any) {
    desktopError.value = err?.message || t('pair.desktopAutoPairFailed')
  } finally {
    desktopBusy.value = false
    desktopStatusText.value = ''
  }
}

async function handleDesktopLocalPair() {
  const bridge = getDesktopBridge()
  if (!bridge || desktopBusy.value) return
  if (desktopServerMode.value === 'remote') {
    desktopBusy.value = true
    desktopStatusText.value = t('pair.desktopSwitchingLocal')
    desktopError.value = ''
    try {
      const res = await bridge.probeAndSaveServer('', '', '/?desktop_autopair=1')
      if (!res?.ok) {
        desktopError.value = res?.error || t('common.networkError')
        desktopBusy.value = false
        desktopStatusText.value = ''
      }
      // On success, the native desktop wrapper reloads the WebView to /?desktop_autopair=1.
    } catch (err: any) {
      desktopError.value = err?.message || t('common.networkError')
      desktopBusy.value = false
      desktopStatusText.value = ''
    }
    return
  }
  await performDesktopAutoPair(3)
}

async function handleDesktopRemoteConnect() {
  const bridge = getDesktopBridge()
  if (!bridge || desktopBusy.value) return
  const targetUrl = remoteServerUrl.value.trim()
  if (!targetUrl) return

  if (isSameRemoteTarget.value) {
    await performDesktopAutoPair(3)
    return
  }

  desktopBusy.value = true
  desktopStatusText.value = t('pair.desktopRemoteConnecting')
  desktopError.value = ''
  try {
    const res = await bridge.probeAndSaveServer(targetUrl, remoteEnrollToken.value.trim(), '/?desktop_autopair=1', isRemoteHttpInput.value && remoteAllowInsecureHttp.value)
    if (!res?.ok) {
      desktopError.value = res?.error || t('common.networkError')
      desktopBusy.value = false
      desktopStatusText.value = ''
    }
    // On success, the native desktop wrapper reloads the WebView to the remote server at /?desktop_autopair=1.
  } catch (err: any) {
    desktopError.value = err?.message || t('common.networkError')
    desktopBusy.value = false
    desktopStatusText.value = ''
  }
}

async function initDesktopOnboarding() {
  const bridge = getDesktopBridge()
  if (!bridge || props.modalMode || props.pairCode) return
  try {
    const st = await bridge.getState()
    desktopServerMode.value = st.mode === 'remote' ? 'remote' : 'local'
    desktopCurrentServerUrl.value = st.serverUrl || ''
    remoteServerUrl.value = st.serverUrl || ''
    desktopTab.value = desktopServerMode.value
  } catch {
    // ignore
  }

  if (typeof window !== 'undefined') {
    const params = new URLSearchParams(window.location.search)
    if (params.get('desktop_autopair') === '1') {
      params.delete('desktop_autopair')
      const cleanQuery = params.toString()
      const cleanUrl = window.location.pathname + (cleanQuery ? `?${cleanQuery}` : '') + window.location.hash
      window.history.replaceState({}, '', cleanUrl)
      await performDesktopAutoPair(4)
    }
  }
}

const isMobileDevice = computed(() => {
  if (typeof navigator === 'undefined') return false
  const ua = navigator.userAgent || ''
  const mobileUA = /Android|webOS|iPhone|iPad|iPod|BlackBerry|IEMobile|Opera Mini/i.test(ua)
  const iPadOS = navigator.platform === 'MacIntel' && (navigator.maxTouchPoints || 0) > 1
  return mobileUA || iPadOS
})

let mediaStream: MediaStream | null = null
let scanTimer: number | null = null
let scanCanvas: HTMLCanvasElement | null = null
type JsQRDecodeFn = typeof import('jsqr').default
let jsQRLoader: Promise<JsQRDecodeFn> | null = null

function loadJsQR(): Promise<JsQRDecodeFn> {
  if (!jsQRLoader) {
    jsQRLoader = import('jsqr').then((m) => m.default)
  }
  return jsQRLoader
}

function extractPairCode(raw: string): string {
  const clean = (raw || '').trim()
  if (!clean) return ''
  try {
    const u = new URL(clean)
    const p = u.searchParams.get('pair') || u.searchParams.get('code')
    if (p) return p.trim()
  } catch {}
  return clean
}

watch(
  () => props.pairCode,
  (code) => {
    const clean = extractPairCode(code || '')
    if (clean) {
      manualCode.value = clean
      void agentAuth.loadPairInfo(clean)
    }
  },
  { immediate: true }
)

async function submitCode(raw: string) {
  const clean = extractPairCode(raw)
  if (!clean || submitting.value) return
  submitting.value = true
  try {
    const isSync = agentAuth.pairPreview?.kind === 'sync'
    const res = await agentAuth.confirmPair(clean, deviceLabel.value)
    if (isSync) {
      toast.success(t('pair.syncedToast', { count: res.devices?.length || 1 }))
    } else {
      toast.success(t('pair.pairedToast', { name: res.device?.hostname || res.device?.deviceId || t('pair.pairedFallbackDevice') }))
    }
    manualCode.value = ''
    emit('paired')
  } catch (err: any) {
    toast.error(err?.message || t('pair.pairFailed'))
  } finally {
    submitting.value = false
  }
}

function handleManualConfirm() {
  void submitCode(manualCode.value)
}

function handleDecodedQR(raw: string) {
  const code = extractPairCode(raw)
  if (!code) return
  stopScanner()
  manualCode.value = code
  void agentAuth.loadPairInfo(code)
}

async function startScanner() {
  scannerError.value = ''
  scanning.value = true
  await nextTick()

  if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
    scannerError.value = t('pair.cameraUnavailable')
    return
  }

  try {
    mediaStream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: { ideal: 'environment' } },
      audio: false
    })
    if (!videoRef.value) {
      stopScanner()
      return
    }
    videoRef.value.srcObject = mediaStream
    await videoRef.value.play()
    startScanLoop()
  } catch (err: any) {
    scannerError.value = err?.name === 'NotAllowedError'
      ? t('pair.cameraDenied')
      : t('pair.cameraHttps')
  }
}

function startScanLoop() {
  if (scanTimer) {
    window.clearInterval(scanTimer)
    scanTimer = null
  }
  const DetectorCtor = (window as any).BarcodeDetector
  const detector = DetectorCtor ? new DetectorCtor({ formats: ['qr_code'] }) : null

  scanTimer = window.setInterval(async () => {
    const video = videoRef.value
    if (!video || !scanning.value || video.readyState < 2 || video.videoWidth === 0) return

    try {
      if (detector) {
        const codes = await detector.detect(video)
        if (codes && codes.length > 0 && codes[0].rawValue) {
          handleDecodedQR(codes[0].rawValue)
          return
        }
      }
      if (!scanCanvas) {
        scanCanvas = document.createElement('canvas')
      }
      const w = video.videoWidth
      const h = video.videoHeight
      scanCanvas.width = w
      scanCanvas.height = h
      const ctx = scanCanvas.getContext('2d', { willReadFrequently: true })
      if (!ctx) return
      ctx.drawImage(video, 0, 0, w, h)
      const imgData = ctx.getImageData(0, 0, w, h)
      const decodeQR = await loadJsQR()
      const res = decodeQR(imgData.data, w, h, { inversionAttempts: 'attemptBoth' })
      if (res && res.data) {
        handleDecodedQR(res.data)
      }
    } catch {}
  }, 160)
}

function stopScanner() {
  if (scanTimer) {
    window.clearInterval(scanTimer)
    scanTimer = null
  }
  if (mediaStream) {
    for (const track of mediaStream.getTracks()) {
      track.stop()
    }
    mediaStream = null
  }
  if (videoRef.value) {
    videoRef.value.srcObject = null
  }
  scanning.value = false
  scannerError.value = ''
}

function handleClose() {
  stopScanner()
  emit('close')
}

onMounted(() => {
  void initDesktopOnboarding()
})

onUnmounted(() => {
  stopScanner()
})
</script>

<style scoped>
.agent-pair-card {
  width: 100%;
  max-width: 380px;
  margin: 0 auto;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 20px;
  padding: 28px 22px 24px;
  box-shadow: 0 4px 20px rgba(0, 0, 0, 0.04);
  display: flex;
  flex-direction: column;
  gap: 18px;
  box-sizing: border-box;
}

.agent-pair-card.is-desktop-onboarding {
  max-width: 420px;
}

.agent-pair-card.is-modal {
  box-shadow: 0 20px 44px rgba(15, 23, 42, 0.2);
  padding: 20px 18px;
}

.pair-modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.pair-modal-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--agent-text, #111827);
}

.btn-pair-close {
  width: 28px;
  height: 28px;
  border-radius: 999px;
  border: none;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
  font-size: 13px;
  cursor: pointer;
}

.pair-header {
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  text-align: center;
}

.pair-logo-mark {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 2px;
}

.pair-logo-mark svg {
  width: 22px;
  height: 22px;
}

.pair-title {
  margin: 0;
  font-size: 19px;
  font-weight: 650;
  color: var(--agent-text, #111827);
  letter-spacing: -0.02em;
}

.pair-subtitle {
  margin: 0;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
  line-height: 1.45;
}

.desktop-mode-tabs {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 4px;
  padding: 4px;
  border-radius: 12px;
  background: var(--agent-soft, #f3f4f6);
  border: 1px solid var(--agent-border, #e5e7eb);
}

.desktop-mode-tab {
  height: 34px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.desktop-mode-tab.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}

.desktop-setup-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.desktop-setup-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--agent-text-muted, #6b7280);
  background: var(--agent-canvas, #f9fafb);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  padding: 10px 12px;
}

.desktop-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.desktop-field-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-text-secondary, #374151);
}

.desktop-checkbox-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  color: var(--agent-text-secondary, #374151);
  cursor: pointer;
}

.desktop-secondary-link {
  align-self: center;
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-size: 12.5px;
  cursor: pointer;
  padding: 2px 6px;
  text-decoration: underline;
  text-underline-offset: 3px;
}

.desktop-secondary-link:hover {
  color: var(--agent-text, #111827);
}

.btn-scan-primary {
  width: 100%;
  height: 46px;
  border: none;
  border-radius: 12px;
  background: #111827;
  color: #ffffff;
  font-size: 15px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  cursor: pointer;
  transition: opacity 0.15s ease;
}

.btn-scan-primary:active {
  opacity: 0.85;
}

.scan-icon {
  width: 18px;
  height: 18px;
}

.pair-code-row {
  display: flex;
  gap: 8px;
}

.pair-code-input {
  flex: 1;
  min-width: 0;
  height: 44px;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 11px;
  padding: 0 12px;
  font-size: 14px;
  letter-spacing: 0.04em;
  color: var(--agent-text, #111827);
  background: var(--agent-canvas, #f9fafb);
  outline: none;
  box-sizing: border-box;
}

.pair-code-input:focus {
  background: var(--agent-surface, #ffffff);
  border-color: #111827;
}

.btn-code-submit {
  flex-shrink: 0;
  height: 44px;
  padding: 0 20px;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 11px;
  background: #111827;
  color: #ffffff;
  font-size: 14px;
  font-weight: 500;
  cursor: pointer;
}

.btn-code-submit:disabled {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-quiet, #9ca3af);
  cursor: not-allowed;
}

.pair-state-box.is-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 16px;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
  background: var(--agent-canvas, #f9fafb);
  border-radius: 12px;
}

.pair-spinner {
  width: 15px;
  height: 15px;
  border: 2px solid var(--agent-border-strong, #d1d5db);
  border-top-color: #111827;
  border-radius: 50%;
  animation: pairSpin 0.8s linear infinite;
}

@keyframes pairSpin {
  to { transform: rotate(360deg); }
}

.pair-confirm-box {
  background: var(--agent-canvas, #f9fafb);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.confirm-device-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.confirm-device-icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
  flex-shrink: 0;
}

.confirm-device-meta {
  min-width: 0;
  flex: 1;
}

.confirm-device-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--agent-text, #111827);
  word-break: break-word;
}

.confirm-device-code {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.pair-input {
  width: 100%;
  height: 40px;
  box-sizing: border-box;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  padding: 0 11px;
  font-size: 13px;
  color: var(--agent-text, #111827);
  background: var(--agent-surface, #ffffff);
  outline: none;
}

.pair-input:focus {
  border-color: #111827;
}

.btn-primary-action {
  width: 100%;
  height: 42px;
  border: none;
  border-radius: 10px;
  background: #111827;
  color: #ffffff;
  font-size: 14px;
  font-weight: 500;
  cursor: pointer;
}

.btn-primary-action:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.pair-warn-box {
  font-size: 12.5px;
  color: var(--agent-amber-text, #b45309);
  background: var(--agent-amber-surface, #fffbeb);
  border-radius: 8px;
  padding: 8px 10px;
}

.pair-error-box {
  margin: 0;
  font-size: 12.5px;
  color: var(--agent-red-text, #dc2626);
  background: var(--agent-red-surface, #fef2f2);
  border-radius: 10px;
  padding: 9px 12px;
  text-align: center;
}

.qr-scanner-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.scanner-viewport {
  position: relative;
  width: 100%;
  aspect-ratio: 1 / 1;
  max-height: 280px;
  border-radius: 14px;
  overflow: hidden;
  background: #000000;
}

.scanner-video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.scanner-reticle {
  position: absolute;
  inset: 20%;
  pointer-events: none;
}

.corner {
  position: absolute;
  width: 18px;
  height: 18px;
  border-color: #ffffff;
  border-style: solid;
}

.corner.tl { top: 0; left: 0; border-width: 2.5px 0 0 2.5px; border-top-left-radius: 4px; }
.corner.tr { top: 0; right: 0; border-width: 2.5px 2.5px 0 0; border-top-right-radius: 4px; }
.corner.bl { bottom: 0; left: 0; border-width: 0 0 2.5px 2.5px; border-bottom-left-radius: 4px; }
.corner.br { bottom: 0; right: 0; border-width: 0 2.5px 2.5px 0; border-bottom-right-radius: 4px; }

.scan-laser {
  position: absolute;
  left: 4px;
  right: 4px;
  top: 10%;
  height: 2px;
  background: linear-gradient(90deg, transparent, var(--agent-surface, #ffffff), transparent);
  animation: scanMove 2s ease-in-out infinite;
}

@keyframes scanMove {
  0%, 100% { top: 10%; }
  50% { top: 88%; }
}

.scanner-error-overlay {
  position: absolute;
  inset: 0;
  background: rgba(17, 24, 39, 0.9);
  color: #f9fafb;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 18px;
  text-align: center;
  font-size: 13px;
}

.scanner-toolbar {
  display: flex;
  gap: 8px;
}

.btn-scanner-secondary {
  flex: 1;
  height: 38px;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.btn-scanner-secondary.is-cancel {
  color: var(--agent-text-muted, #6b7280);
}

.pair-share-grant-box {
  background: var(--agent-canvas, #f9fafb);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  padding: 10px 12px;
  display: grid;
  gap: 6px;
}

.pair-share-grant-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.pair-share-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  background: #eff6ff;
  color: #1d4ed8;
}

.pair-share-ceiling {
  font-size: 11px;
  color: var(--agent-text-muted, #6b7280);
}

.pair-share-grant-meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}
</style>
