<template>
  <div :class="embedded ? 'device-manager-embedded' : 'platform-sheet-mask'" @click.self="!embedded && close()" @keydown.esc.prevent="handleEsc">
    <section :class="embedded ? 'device-manager is-embedded' : 'platform-sheet-content device-manager'" :role="embedded ? undefined : 'dialog'" :aria-modal="embedded ? undefined : 'true'" aria-labelledby="device-manager-title">
      <div v-if="!embedded" class="sheet-indicator-bar"></div>
      <header class="sheet-header">
        <h2 id="device-manager-title" ref="heading" tabindex="-1" class="sheet-title">
          {{ editor ? editorTitles[editor.action] : t('devices.title') }}
        </h2>
        <div v-if="!editor" class="device-manager-header-actions">
          <button type="button" class="device-manager-action" :title="t('devices.bindCodeTitle')" @click="emit('pair')">{{ t('devices.bindCodeBtn') }}</button>
        </div>
      </header>

      <form v-if="editor" class="device-editor" @submit.prevent="submit">
        <template v-if="editor.action === 'rename'">
          <label for="device-name-input">{{ t('devices.displayNameLabel') }}</label>
          <input id="device-name-input" ref="nameInput" v-model="name" :placeholder="editor.device.hostname" :disabled="saving" />
          <small>{{ t('devices.leaveBlankHostname') }}</small>
        </template>
        <template v-else-if="editor.action === 'update'">
          <p v-if="updateStatus?.status === 'up_to_date'">{{ t('devices.upToDateMsg', { name: deviceDisplayName(editor.device) }) }}</p>
          <p v-else>{{ t('devices.restartMsg', { name: deviceDisplayName(editor.device) }) }}</p>
          <p v-if="updateStatus?.version || updateStatus?.revision">
            {{ t('devices.currentVersion') }}
            <code v-if="updateStatus?.version">v{{ updateStatus.version }}</code>
            <span v-if="updateStatus?.version && updateStatus?.revision"> · </span>
            <code v-if="updateStatus?.revision">{{ updateStatus.revision.slice(0, 12) }}</code>
          </p>
          <p role="status" aria-live="polite">{{ updateMessage }}</p>
        </template>
        <template v-else-if="editor.action === 'revokeBrowser'">
          <p>{{ t('devices.revokeBrowserDesc', { label: editor.session.label || t('devices.webConsoleDefault') }) }}</p>
          <p class="session-peer-meta font-mono">{{ t('devices.activeAt', { time: formatSessionTime(editor.session.lastActiveAt), count: editor.session.deviceIds?.length || 1 }) }}</p>
        </template>
        <template v-else-if="editor.action === 'editGrant' || editor.action === 'share'">
          <template v-if="editor.action === 'share' && shareResult">
            <p>{{ t('devices.sharePromptDesc', { name: deviceDisplayName(editor.device) }) }}</p>
            <div class="device-sync-panel">
              <img v-if="shareResult.qrDataUrl" :src="shareResult.qrDataUrl" alt="Share device QR code" class="device-sync-qr" />
              <div class="device-sync-code-box">
                <span class="device-sync-code-label">{{ t('devices.oneTimeShareCode', { time: shareRemainingText }) }}</span>
                <button type="button" class="device-sync-code-btn font-mono" @click="copyText(shareResult.shortCode, t('devices.shareCodeCopied'))">
                  <span>{{ shareResult.shortCode }}</span>
                  <span class="device-sync-copy-tag">{{ t('common.copy') }}</span>
                </button>
              </div>
              <div class="device-sync-devices font-mono">
                {{ formatGrantSummary({ role: 'share', approvalCeiling: grantCeiling, allowedRepos: splitList(grantReposText), allowedEngines: splitList(grantEnginesText) }) }}
              </div>
              <div v-if="shareResult.pairUrl" class="device-editor-actions">
                <button type="button" class="device-manager-action is-primary" @click="copyText(shareResult.pairUrl!, t('devices.shareLinkCopied'))">{{ t('devices.copyLink') }}</button>
              </div>
            </div>
          </template>
          <template v-else>
            <p v-if="editor.action === 'editGrant'">{{ t('devices.editGrantDesc', { label: editor.session.label || t('devices.webConsoleDefault') }) }}</p>
            <p v-else>{{ t('devices.shareCreateDesc', { name: deviceDisplayName(editor.device) }) }}</p>
            <label>{{ t('devices.approvalCeilingLabel') }}</label>
            <div class="grant-ceiling-row">
              <button
                v-for="opt in approvalCeilingOptions"
                :key="opt.value"
                type="button"
                class="grant-ceiling-pill"
                :class="[`is-${opt.value}`, { 'is-active': grantCeiling === opt.value }]"
                :disabled="saving"
                @click="grantCeiling = opt.value"
              >
                <span class="safety-dot" aria-hidden="true"></span>
                <span class="font-mono">{{ opt.label }}</span>
              </button>
            </div>
            <small>{{ approvalCeilingHint }}</small>
            <label for="grant-repos-input">{{ t('devices.allowedReposLabel') }}</label>
            <input id="grant-repos-input" v-model="grantReposText" :placeholder="t('devices.allowedReposPlaceholder')" :disabled="saving" />
            <div v-if="availableRepos && availableRepos.length > 0" class="grant-chip-row">
              <button
                v-for="repo in availableRepos"
                :key="repo"
                type="button"
                class="grant-chip-btn"
                :class="{ 'is-selected': splitList(grantReposText).includes(repo) }"
                @click="toggleGrantChip('repos', repo)"
              >{{ repo }}</button>
            </div>
            <label for="grant-engines-input">{{ t('devices.allowedEnginesLabel') }}</label>
            <input id="grant-engines-input" v-model="grantEnginesText" :placeholder="t('devices.allowedEnginesPlaceholder')" :disabled="saving" />
            <div v-if="availableEngines && availableEngines.length > 0" class="grant-chip-row">
              <button
                v-for="eng in availableEngines"
                :key="eng"
                type="button"
                class="grant-chip-btn"
                :class="{ 'is-selected': splitList(grantEnginesText).includes(eng) }"
                @click="toggleGrantChip('engines', eng)"
              >{{ eng }}</button>
            </div>
            <label for="grant-custom-ttl-input">{{ t('devices.expirationLabel') }}</label>
            <div class="grant-ceiling-row">
              <button
                v-if="editor.action === 'editGrant' && currentGrantExpiresAt > 0"
                type="button"
                class="device-manager-action"
                :class="{ 'is-primary': !customTTLText.trim() && shareTTLSec === -1 }"
                :disabled="saving"
                @click="selectTTLPreset(-1)"
              >{{ t('devices.keepCurrent') }}</button>
              <button
                v-for="opt in shareTTLOptions"
                :key="opt.label"
                type="button"
                class="device-manager-action"
                :class="{ 'is-primary': !customTTLText.trim() && shareTTLSec === opt.sec }"
                :disabled="saving"
                @click="selectTTLPreset(opt.sec)"
              >{{ opt.label }}</button>
            </div>
            <input
              id="grant-custom-ttl-input"
              v-model="customTTLText"
              :placeholder="t('devices.customDurationPlaceholder')"
              :disabled="saving"
            />
            <small>{{ ttlPreviewText }}</small>
          </template>
        </template>
        <p v-else>{{ t('devices.unbindDesc', { name: deviceDisplayName(editor.device) }) }}</p>
        <p v-if="error" role="alert" class="device-manager-error">{{ error }}</p>
        <div class="device-editor-actions">
          <button type="button" class="device-manager-action" :disabled="saving" @click="close">{{ (editor.action === 'update' || (editor.action === 'share' && shareResult)) ? t('common.close') : t('common.cancel') }}</button>
          <button
            v-if="(editor.action !== 'update' || updateStatus?.status !== 'up_to_date') && !(editor.action === 'share' && shareResult)"
            type="submit"
            class="device-manager-action"
            :class="{ danger: editor.action === 'unbind' || editor.action === 'revokeBrowser', 'is-primary': editor.action === 'share' }"
            :disabled="saving || (editor.action === 'update' && !canUpdate)"
          >
            {{ editorSubmitLabels[editor.action] }}
          </button>
        </div>
      </form>

      <div v-else class="sheet-options-list">
        <div v-for="device in agentAuth.devices" :key="device.deviceId" class="device-option">
          <button
            type="button"
            class="sheet-option-item"
            :aria-pressed="device.deviceId === agentAuth.selectedDeviceId"
            @click="emit('select', device.deviceId)"
          >
            <span class="opt-info">
              <span class="opt-label">
                {{ deviceDisplayName(device) }}
                <span v-if="device.grant?.role === 'share'" class="session-share-badge" :class="`is-${normalizeCeiling(device.grant.approvalCeiling)}`">
                  {{ t('devices.shareBadge') }} · {{ formatCeilingLabel(device.grant.approvalCeiling) }}
                </span>
              </span>
              <span class="opt-desc">
                {{ device.online ? t('common.online') : t('common.offline') }}{{ device.name && device.hostname ? ` · ${device.hostname}` : '' }}
                <span v-if="device.revision" class="device-rev-tag font-mono"> · {{ device.revision.slice(0, 7) }}</span>
              </span>
              <span v-if="device.grant?.role === 'share'" class="opt-desc font-mono">
                {{ formatGrantSummary(device.grant) }}
              </span>
            </span>
            <svg v-if="device.deviceId === agentAuth.selectedDeviceId" class="check-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">
              <polyline points="20 6 9 17 4 12" />
            </svg>
          </button>

          <div class="device-option-actions">
            <button
              v-if="agentAuth.isDeviceOwner(device.deviceId)"
              type="button"
              class="device-manager-action"
              @click="edit({ action: 'share', device })"
            >{{ t('devices.shareBadge') }}</button>
            <button
              v-if="agentAuth.isDeviceOwner(device.deviceId) && device.updateAvailable"
              type="button"
              class="device-manager-action has-update"
              @click="edit({ action: 'update', device })"
            >
              <span class="update-dot" aria-hidden="true"></span>
              <span>{{ t('devices.updateAvailable') }}</span>
            </button>
            <div class="device-more-wrap" @click.stop>
              <button
                type="button"
                class="device-manager-action device-more-btn"
                :aria-label="t('devices.moreActions')"
                :title="t('devices.moreActions')"
                aria-haspopup="menu"
                :aria-expanded="moreMenuDeviceId === device.deviceId"
                @click="toggleMoreMenu(device.deviceId)"
              >···</button>
              <div
                v-if="moreMenuDeviceId === device.deviceId"
                class="device-more-menu"
                role="menu"
              >
                <button
                  v-if="agentAuth.isDeviceOwner(device.deviceId)"
                  type="button"
                  class="device-more-item"
                  role="menuitem"
                  @click="chooseMoreAction({ action: 'rename', device })"
                >{{ t('devices.renameBtnLabel') }}</button>
                <button
                  v-if="agentAuth.isDeviceOwner(device.deviceId) && !device.updateAvailable"
                  type="button"
                  class="device-more-item"
                  role="menuitem"
                  @click="chooseMoreAction({ action: 'update', device })"
                >{{ t('devices.checkUpdateMenu') }}</button>
                <button
                  type="button"
                  class="device-more-item is-danger"
                  role="menuitem"
                  @click="chooseMoreAction({ action: 'unbind', device })"
                >{{ t('devices.unbindBtnLabel') }}</button>
              </div>
            </div>
          </div>
        </div>

        <div class="authorized-sessions-section">
          <div class="authorized-sessions-head">
            <span class="authorized-sessions-title">{{ t('devices.authorizedBrowsers', { count: peerSessions.length }) }}</span>
            <button type="button" class="btn-sessions-refresh" :disabled="sessionsLoading" @click="loadPeerSessions">
              {{ sessionsLoading ? t('common.loading') : t('common.refresh') }}
            </button>
          </div>
          <div v-if="peerSessions.length === 0 && !sessionsLoading" class="authorized-sessions-empty">
            {{ t('devices.activeBrowsersEmpty') }}
          </div>
          <div v-for="sess in peerSessions" :key="sess.sessionId" class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">
                <span>{{ sess.label || t('devices.webConsoleDefault') }}</span>
                <span v-if="sess.current" class="session-current-badge">{{ t('devices.currentBadge') }}</span>
                <span v-if="firstEditableShareGrant(sess)" class="session-share-badge" :class="`is-${normalizeCeiling(firstEditableShareGrant(sess)?.grant.approvalCeiling)}`">
                  {{ t('devices.shareBadge') }} · {{ formatCeilingLabel(firstEditableShareGrant(sess)?.grant.approvalCeiling) }}
                </span>
              </div>
              <div class="session-peer-meta font-mono">
                {{ t('devices.activeAt', { time: formatSessionTime(sess.lastActiveAt), count: sess.deviceIds?.length || 1 }) }}
                <template v-if="firstEditableShareGrant(sess)">
                  · {{ formatGrantSummary(firstEditableShareGrant(sess)?.grant) }}
                </template>
              </div>
            </div>
            <div v-if="!sess.current" class="device-manager-header-actions">
              <button
                v-if="firstEditableShareGrant(sess)"
                type="button"
                class="device-manager-action"
                :disabled="sessionsLoading || !sess.sessionId"
                @click="edit({ action: 'editGrant', session: sess, deviceId: firstEditableShareGrant(sess)!.deviceId })"
              >{{ t('devices.scopeBtn') }}</button>
              <button
                type="button"
                class="device-manager-action danger"
                :disabled="sessionsLoading || !sess.sessionId"
                @click="edit({ action: 'revokeBrowser', session: sess })"
              >{{ t('devices.revokeBtnLabel') }}</button>
            </div>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  getAgentPairSessions,
  getAgentUpdateStatus,
  requestAgentUpdate,
  revokeAgentPair,
  startAgentDeviceShare,
  updateAgentPairGrant,
  type AgentUpdateStatus,
  type DeviceGrant,
  type PairedDeviceInfo,
  type PairedSessionSummary,
  type PairStartResponse
} from '@agent/api/agent'
import { deviceDisplayName, useAgentAuthStore } from '@agent/stores/agentAuth'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'

const props = withDefaults(defineProps<{
  availableRepos?: string[]
  availableEngines?: string[]
  embedded?: boolean
}>(), {
  embedded: false,
})

const emit = defineEmits<{
  close: []
  pair: []
  select: [deviceId: string]
}>()

const agentAuth = useAgentAuthStore()
const heading = ref<HTMLHeadingElement>()
const nameInput = ref<HTMLInputElement>()
const moreMenuDeviceId = ref<string | null>(null)

function toggleMoreMenu(deviceId: string) {
  moreMenuDeviceId.value = moreMenuDeviceId.value === deviceId ? null : deviceId
}

function closeMoreMenu() {
  moreMenuDeviceId.value = null
}

function chooseMoreAction(item: DeviceEditor) {
  moreMenuDeviceId.value = null
  void edit(item)
}

function handleEsc() {
  if (moreMenuDeviceId.value) {
    moreMenuDeviceId.value = null
    return
  }
  if (!props.embedded) {
    void close()
  }
}

const editorTitles = computed(() => ({
  rename: t('devices.renameTitle'),
  unbind: t('devices.unbindTitle'),
  update: t('devices.updateTitle'),
  share: t('devices.shareTitle'),
  revokeBrowser: t('devices.revokeBrowserTitle'),
  editGrant: t('devices.editGrantTitle'),
}))
const editorSubmitLabels = computed(() => ({
  rename: t('devices.saveBtn'),
  unbind: t('devices.unbindBtn'),
  update: t('devices.updateBtn'),
  share: t('devices.shareBtn'),
  revokeBrowser: t('devices.revokeBtn'),
  editGrant: t('devices.saveScopeBtn'),
}))
type DeviceEditor =
  | { action: 'rename' | 'unbind' | 'update' | 'share'; device: PairedDeviceInfo }
  | { action: 'revokeBrowser'; session: PairedSessionSummary }
  | { action: 'editGrant'; session: PairedSessionSummary; deviceId: string }
const editor = ref<DeviceEditor>()
const name = ref('')
const grantCeiling = ref<'read-only' | 'ask' | 'auto'>('read-only')
const approvalCeilingOptions = computed<Array<{ value: 'read-only' | 'ask' | 'auto'; label: string; hint: string }>>(() => [
  { value: 'read-only', label: 'Read-only', hint: t('devices.ceilingReadOnlyHint') },
  { value: 'ask', label: 'Ask', hint: t('devices.ceilingAskHint') },
  { value: 'auto', label: 'Auto', hint: t('devices.ceilingAutoHint') }
])
const approvalCeilingHint = computed(() => approvalCeilingOptions.value.find((o) => o.value === grantCeiling.value)?.hint || '')
function normalizeCeiling(raw?: string): 'read-only' | 'ask' | 'auto' {
  if (raw === 'auto') return 'auto'
  if (raw === 'ask') return 'ask'
  return 'read-only'
}
function formatCeilingLabel(raw?: string): string {
  const c = normalizeCeiling(raw)
  if (c === 'auto') return 'Auto'
  if (c === 'ask') return 'Ask'
  return 'Read-only'
}
const grantReposText = ref('')
const grantEnginesText = ref('')
const shareTTLSec = ref(0)
const customTTLText = ref('')
const currentGrantExpiresAt = ref(0)
const shareResult = ref<PairStartResponse | null>(null)
const shareTTLOptions = computed(() => [
  { label: t('devices.noExpiry'), sec: 0 },
  { label: '2h', sec: 2 * 3600 },
  { label: '24h', sec: 24 * 3600 },
  { label: '7d', sec: 7 * 24 * 3600 }
])
function parseCustomTTLSeconds(raw: string): number | null {
  const clean = raw.trim().toLowerCase()
  if (!clean) return null
  const m = clean.match(/^(\d+(?:\.\d+)?)\s*(s|m|h|d)$/)
  if (!m) return NaN
  const val = Number(m[1])
  if (!Number.isFinite(val) || val <= 0) return NaN
  const mult = m[2] === 's' ? 1 : m[2] === 'm' ? 60 : m[2] === 'h' ? 3600 : 86400
  return Math.max(1, Math.round(val * mult))
}
const ttlPreviewText = computed(() => {
  if (customTTLText.value.trim()) {
    const parsed = parseCustomTTLSeconds(customTTLText.value)
    if (parsed === null || Number.isNaN(parsed)) {
      return t('devices.invalidDuration')
    }
    return t('devices.expiresAt', { time: new Date(Date.now() + parsed * 1000).toLocaleString() })
  }
  if (shareTTLSec.value === -1 && currentGrantExpiresAt.value > 0) {
    return t('devices.currentExpiry', { time: new Date(currentGrantExpiresAt.value * 1000).toLocaleString() })
  }
  if (shareTTLSec.value > 0) {
    return t('devices.expiresAt', { time: new Date(Date.now() + shareTTLSec.value * 1000).toLocaleString() })
  }
  return t('devices.neverExpires')
})
function selectTTLPreset(sec: number) {
  customTTLText.value = ''
  shareTTLSec.value = sec
}
const shareRemainingText = computed(() => {
  if (!shareResult.value?.expiresAt) return ''
  const left = Math.max(0, shareResult.value.expiresAt - nowSec.value)
  return left > 0 ? t('devices.expiresInSec', { sec: left }) : t('devices.expired')
})
const saving = ref(false)
const error = ref('')
let editTrigger: HTMLElement | null = null
const updateStatus = ref<AgentUpdateStatus>()
const peerSessions = ref<PairedSessionSummary[]>([])
const sessionsLoading = ref(false)
const nowSec = ref(Math.floor(Date.now() / 1000))
let shareClock: number | null = null
const updateInProgress = computed(() => ['queued', 'updating', 'restarting'].includes(updateStatus.value?.status || ''))
const canUpdate = computed(() => Boolean(
  updateStatus.value?.online && updateStatus.value.supported && !updateInProgress.value &&
  updateStatus.value.status !== 'up_to_date'
))
const updateMessage = computed(() => {
  const status = updateStatus.value
  switch (status?.status) {
    case 'queued': return t('devices.updateQueued')
    case 'updating': return t('devices.updateUpdating')
    case 'restarting': return t('devices.updateRestarting')
    case 'succeeded': return t('devices.updateSucceeded', { rev: status.targetRevision?.slice(0, 12) || t('devices.updateNewBuild') })
    case 'failed': return status.error || t('devices.updateFailed')
    case 'up_to_date': return t('devices.updateUpToDate', { ver: status.latestVersion ? ` (${status.latestVersion})` : '' })
  }
  if (!status) return t('devices.updateLoading')
  if (!status.online) return t('devices.updateOffline')
  if (!status.supported) return t('devices.updateUnsupported')
  return t('devices.updateConfirm')
})

onMounted(() => {
  if (!props.embedded) heading.value?.focus()
  void loadPeerSessions()
  document.addEventListener('click', closeMoreMenu)
})

async function loadPeerSessions() {
  sessionsLoading.value = true
  try {
    const res = await getAgentPairSessions()
    peerSessions.value = Array.isArray(res?.sessions) ? res.sessions : []
  } catch {
  } finally {
    sessionsLoading.value = false
  }
}

async function revokePeerSession(sess: PairedSessionSummary) {
  const res = await revokeAgentPair({ sessionId: sess.sessionId })
  if (Array.isArray(res?.sessions)) {
    peerSessions.value = res.sessions
  } else {
    peerSessions.value = peerSessions.value.filter(s => s.sessionId !== sess.sessionId)
  }
  toast.success(t('devices.revokedToast', { label: sess.label || t('devices.webConsoleDefault') }))
}

function formatSessionTime(unixSec?: number): string {
  if (!unixSec) return '-'
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - unixSec)
  if (diff < 60) return t('common.justNow')
  if (diff < 3600) return t('common.minutesAgo', { n: Math.floor(diff / 60) })
  if (diff < 86400) return t('common.hoursAgo', { n: Math.floor(diff / 3600) })
  return t('common.daysAgo', { n: Math.floor(diff / 86400) })
}

watch(editor, (item, _, onCleanup) => {
  updateStatus.value = undefined
  if (item?.action !== 'update') return
  const targetDeviceId = item.device.deviceId
  let closed = false
  let reading = false
  async function loadStatus() {
    if (reading || saving.value) return
    reading = true
    try {
      const result = await getAgentUpdateStatus(targetDeviceId)
      if (!closed && !saving.value) {
        if (!updateStatus.value) error.value = ''
        const prevStatus = updateStatus.value?.status
        updateStatus.value = result
        if (result.status === 'succeeded' && prevStatus !== 'succeeded') {
          void agentAuth.ensureSession(true)
        }
      }
    } catch (err) {
      if (!closed && !updateStatus.value) error.value = err instanceof Error ? err.message : t('devices.loadBuildFailed')
    } finally {
      reading = false
    }
  }
  void loadStatus()
  const timer = window.setInterval(() => {
    if (!updateStatus.value || updateInProgress.value) void loadStatus()
  }, 2000)
  onCleanup(() => {
    closed = true
    window.clearInterval(timer)
  })
})

onUnmounted(() => {
  document.removeEventListener('click', closeMoreMenu)
  if (shareClock !== null) {
    window.clearInterval(shareClock)
    shareClock = null
  }
})

function copyText(text: string, okMsg: string) {
  navigator.clipboard?.writeText(text).then(() => {
    toast.success(okMsg)
  }).catch(() => {
    toast.error(t('common.copyFailed'))
  })
}

function splitList(raw: string): string[] {
  return Array.from(new Set(raw.split(/[,，]/).map(s => s.trim()).filter(Boolean)))
}

function toggleGrantChip(kind: 'repos' | 'engines', val: string) {
  const target = kind === 'repos' ? grantReposText : grantEnginesText
  const list = splitList(target.value)
  const idx = list.indexOf(val)
  if (idx >= 0) list.splice(idx, 1)
  else list.push(val)
  target.value = list.join(', ')
}

function firstEditableShareGrant(sess: PairedSessionSummary): { deviceId: string; grant: DeviceGrant } | null {
  if (!sess.grants) return null
  for (const [devID, g] of Object.entries(sess.grants)) {
    if (g && g.role === 'share' && agentAuth.isDeviceOwner(devID)) {
      return { deviceId: devID, grant: g }
    }
  }
  return null
}

function formatGrantSummary(g?: DeviceGrant | null): string {
  if (!g || g.role !== 'share') return ''
  const repos = g.allowedRepos?.length ? g.allowedRepos.join(',') : t('devices.allRepos')
  const engines = g.allowedEngines?.length ? g.allowedEngines.join(',') : t('devices.allEngines')
  return `${repos} · ${engines}`
}

async function edit(item: DeviceEditor) {
  editTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : null
  editor.value = item
  shareResult.value = null
  name.value = item.action === 'rename' ? item.device.name || '' : ''
  if (item.action === 'editGrant') {
    const g = item.session.grants?.[item.deviceId]
    grantCeiling.value = normalizeCeiling(g?.approvalCeiling)
    grantReposText.value = (g?.allowedRepos || []).join(', ')
    grantEnginesText.value = (g?.allowedEngines || []).join(', ')
    currentGrantExpiresAt.value = g?.expiresAt || 0
    shareTTLSec.value = g?.expiresAt ? -1 : 0
    customTTLText.value = ''
  } else if (item.action === 'share') {
    grantCeiling.value = 'read-only'
    grantReposText.value = ''
    grantEnginesText.value = ''
    currentGrantExpiresAt.value = 0
    shareTTLSec.value = 0
    customTTLText.value = ''
  }
  error.value = ''
  await nextTick()
  if (item.action === 'rename') nameInput.value?.focus()
  else heading.value?.focus()
}

async function close() {
  if (saving.value) return
  if (!editor.value) {
    if (!props.embedded) emit('close')
    return
  }
  editor.value = undefined
  shareResult.value = null
  if (shareClock !== null) {
    window.clearInterval(shareClock)
    shareClock = null
  }
  await nextTick()
  if (editTrigger?.isConnected) editTrigger.focus()
  else heading.value?.focus()
}

async function submit() {
  const item = editor.value
  if (!item || saving.value) return
  const { action } = item
  if (action === 'update' && !canUpdate.value) return
  const cleanName = name.value.trim()
  if (action === 'rename' && Array.from(cleanName).length > 40) {
    error.value = t('devices.nameTooLong')
    return
  }
  if (action === 'share' || action === 'editGrant') {
    if (customTTLText.value.trim()) {
      const parsed = parseCustomTTLSeconds(customTTLText.value)
      if (parsed === null || Number.isNaN(parsed)) {
        error.value = t('devices.invalidDuration')
        return
      }
    }
  }
  const resolveRequestedExpiresAt = (): number | undefined => {
    if (customTTLText.value.trim()) {
      const parsed = parseCustomTTLSeconds(customTTLText.value)
      if (parsed && !Number.isNaN(parsed)) {
        return Math.floor(Date.now() / 1000) + parsed
      }
    }
    if (shareTTLSec.value === -1) return undefined
    if (shareTTLSec.value > 0) return Math.floor(Date.now() / 1000) + shareTTLSec.value
    return 0
  }
  saving.value = true
  error.value = ''
  try {
    if (action === 'update') {
      updateStatus.value = await requestAgentUpdate(item.device.deviceId)
      return
    }
    if (action === 'share') {
      const expiresAt = resolveRequestedExpiresAt() || 0
      shareResult.value = await startAgentDeviceShare({
        deviceId: item.device.deviceId,
        hostname: item.device.hostname,
        shareGrant: {
          role: 'share',
          allowedRepos: splitList(grantReposText.value),
          allowedEngines: splitList(grantEnginesText.value),
          approvalCeiling: grantCeiling.value,
          expiresAt: expiresAt || undefined
        }
      })
      nowSec.value = Math.floor(Date.now() / 1000)
      if (shareClock === null) {
        shareClock = window.setInterval(() => {
          nowSec.value = Math.floor(Date.now() / 1000)
        }, 1000)
      }
      return
    }
    if (action === 'revokeBrowser') await revokePeerSession(item.session)
    else if (action === 'editGrant') {
      const res = await updateAgentPairGrant({
        sessionId: item.session.sessionId,
        deviceId: item.deviceId,
        allowedRepos: splitList(grantReposText.value),
        allowedEngines: splitList(grantEnginesText.value),
        approvalCeiling: grantCeiling.value,
        expiresAt: resolveRequestedExpiresAt()
      })
      if (Array.isArray(res?.sessions)) {
        peerSessions.value = res.sessions
      } else {
        await loadPeerSessions()
      }
      toast.success(t('devices.scopeUpdated'))
    }
    else if (action === 'rename') await agentAuth.renameDevice(item.device.deviceId, cleanName)
    else await agentAuth.revokeDevice(item.device.deviceId)
    editor.value = undefined
    await nextTick()
    heading.value?.focus()
  } catch (err) {
    error.value = err instanceof Error ? err.message : action === 'revokeBrowser' ? t('devices.revokeSessionFailed') : t('devices.actionFailed')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.device-manager-embedded {
  width: 100%;
}

.device-manager.is-embedded {
  width: 100%;
  max-width: none;
  max-height: none;
  padding: 0;
  border: none;
  border-radius: 0;
  box-shadow: none;
  background: transparent;
}

.device-manager.is-embedded .sheet-header {
  padding: 0 0 12px;
}

.device-manager.is-embedded .sheet-options-list {
  max-height: none;
  overflow: visible;
  padding: 0;
}

.device-more-wrap {
  position: relative;
  display: inline-flex;
}

.device-more-btn {
  min-width: 32px;
  padding: 0 8px !important;
  letter-spacing: 0.08em;
}

.device-more-menu {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  z-index: 40;
  min-width: 148px;
  padding: 4px;
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  box-shadow: 0 10px 28px rgba(15, 23, 42, 0.14);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.device-more-item {
  width: 100%;
  padding: 7px 10px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--agent-text, #111827);
  font-size: 13px;
  font-weight: 500;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
}

.device-more-item:hover {
  background: var(--agent-soft, #f3f4f6);
}

.device-more-item.is-danger {
  color: var(--agent-red-text, #dc2626);
}

.device-more-item.is-danger:hover {
  background: rgba(239, 68, 68, 0.08);
}
</style>
