<template>
  <div class="agent-pair-card" :class="{ 'is-modal': modalMode }">
    <div v-if="modalMode" class="pair-modal-head">
      <span class="pair-modal-title">{{ t('pair.modalTitle') }}</span>
      <button type="button" class="btn-pair-close" :aria-label="t('common.close')" @click="handleClose">✕</button>
    </div>

    <div v-else class="pair-header">
      <div class="pair-logo-mark" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <rect x="2" y="3" width="20" height="14" rx="2" ry="2" />
          <line x1="8" y1="21" x2="16" y2="21" />
          <line x1="12" y1="17" x2="12" y2="21" />
        </svg>
      </div>
      <h2 class="pair-title">{{ t('pair.title') }}</h2>
    </div>

    <button type="button" class="pair-cmd-chip font-mono" :title="t('pair.copyCmdTitle')" @click="copyCmd">
      <span class="cmd-left">
        <span class="cmd-dollar">$</span>
        <span>airhelm pair</span>
      </span>
      <span class="cmd-copy-state">{{ copied ? t('common.copied') : t('common.copy') }}</span>
    </button>

    <div v-if="scanning" class="qr-scanner-panel">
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
          <button type="button" class="btn-scanner-album" @click="triggerFileScan">{{ t('pair.chooseQrImg') }}</button>
        </div>
      </div>
      <div class="scanner-toolbar">
        <button type="button" class="btn-scanner-secondary" @click="triggerFileScan">{{ t('pair.fromPhotos') }}</button>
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
          <code v-if="agentAuth.pairPreview.kind !== 'sync'">airhelm pair</code>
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
        <button type="button" class="btn-scan-primary" @click="startScanner">
          <svg class="scan-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M3 7V5a2 2 0 0 1 2-2h2" />
            <path d="M17 3h2a2 2 0 0 1 2 2v2" />
            <path d="M21 17v2a2 2 0 0 1-2 2h-2" />
            <path d="M7 21H5a2 2 0 0 1-2-2v-2" />
            <line x1="7" y1="12" x2="17" y2="12" />
          </svg>
          <span>{{ t('pair.scanQr') }}</span>
        </button>

        <div class="pair-divider">
          <span>{{ t('pair.orEnterCode') }}</span>
        </div>

        <div class="pair-code-row">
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
      </template>

      <div v-if="!modalMode" class="pair-footer">
        <router-link :to="{ name: 'agent-landing' }" class="pair-footer-link">{{ t('pair.cliGuide') }}</router-link>
        <span class="footer-sep">·</span>
        <button type="button" class="pair-footer-btn" @click="triggerFileScan">{{ t('pair.scanFromImage') }}</button>
      </div>
    </template>

    <input
      ref="fileInputRef"
      type="file"
      accept="image/*"
      capture="environment"
      class="sr-only-input"
      @change="handleFileSelected"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, watch, nextTick, onUnmounted } from 'vue'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'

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
const copied = ref(false)

const scanning = ref(false)
const scannerError = ref('')
const videoRef = ref<HTMLVideoElement | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)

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

function copyCmd() {
  navigator.clipboard?.writeText('airhelm pair').then(() => {
    copied.value = true
    toast.success(t('pair.copiedToast'))
    setTimeout(() => {
      copied.value = false
    }, 1800)
  }).catch(() => {})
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

function triggerFileScan() {
  fileInputRef.value?.click()
}

function handleFileSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return

  const img = new Image()
  const objectUrl = URL.createObjectURL(file)
  img.onload = async () => {
    try {
      const canvas = document.createElement('canvas')
      canvas.width = img.width
      canvas.height = img.height
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        toast.error(t('pair.qrParseError'))
        return
      }
      ctx.drawImage(img, 0, 0)
      const data = ctx.getImageData(0, 0, canvas.width, canvas.height)
      const decodeQR = await loadJsQR()
      const res = decodeQR(data.data, canvas.width, canvas.height, { inversionAttempts: 'attemptBoth' })
      if (res && res.data) {
        handleDecodedQR(res.data)
      } else {
        toast.warning(t('pair.qrNotFound'))
      }
    } finally {
      URL.revokeObjectURL(objectUrl)
    }
  }
  img.onerror = () => {
    URL.revokeObjectURL(objectUrl)
    toast.error(t('pair.qrReadError'))
  }
  img.src = objectUrl
}

function handleClose() {
  stopScanner()
  emit('close')
}

onUnmounted(() => {
  stopScanner()
})
</script>

<style scoped>
.agent-pair-card {
  width: 100%;
  max-width: 400px;
  margin: 0 auto;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 20px;
  padding: 24px 20px 20px;
  box-shadow: 0 4px 20px rgba(0, 0, 0, 0.04);
  display: flex;
  flex-direction: column;
  gap: 16px;
  box-sizing: border-box;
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
  gap: 10px;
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
}

.pair-logo-mark svg {
  width: 22px;
  height: 22px;
}

.pair-title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  color: var(--agent-text, #111827);
  letter-spacing: -0.01em;
}

.pair-cmd-chip {
  width: 100%;
  height: 42px;
  box-sizing: border-box;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 14px;
  border-radius: 11px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
  font-size: 13px;
  cursor: pointer;
  transition: background 0.15s ease;
}

.pair-cmd-chip:active {
  background: var(--agent-soft, #f3f4f6);
}

.cmd-left {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.cmd-dollar {
  color: var(--agent-text-quiet, #9ca3af);
}

.cmd-copy-state {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
  padding-left: 10px;
  border-left: 1px solid var(--agent-border, #e5e7eb);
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

.pair-divider {
  position: relative;
  text-align: center;
  font-size: 12px;
  color: var(--agent-text-quiet, #9ca3af);
}

.pair-divider::before {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: 50%;
  height: 1px;
  background: var(--agent-soft, #f3f4f6);
}

.pair-divider span {
  position: relative;
  background: var(--agent-surface, #ffffff);
  padding: 0 10px;
}

.pair-code-row {
  display: flex;
  gap: 8px;
}

.pair-code-input {
  flex: 1;
  min-width: 0;
  height: 42px;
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
  height: 42px;
  padding: 0 18px;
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

.btn-scanner-album {
  border: none;
  border-radius: 999px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  padding: 8px 16px;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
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

.pair-footer {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  font-size: 12px;
  color: var(--agent-text-quiet, #9ca3af);
}

.pair-footer-link {
  color: var(--agent-text-muted, #6b7280);
  text-decoration: none;
}

.pair-footer-btn {
  border: none;
  background: transparent;
  padding: 0;
  color: var(--agent-text-muted, #6b7280);
  font-size: 12px;
  cursor: pointer;
}

.footer-sep {
  color: #d1d5db;
}

.sr-only-input {
  position: absolute;
  width: 0;
  height: 0;
  opacity: 0;
  pointer-events: none;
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
