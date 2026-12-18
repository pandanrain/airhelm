<template>
  <div class="platform-sheet-mask" @click.self="close" @keydown.esc.prevent="close">
    <section class="platform-sheet-content device-manager" role="dialog" aria-modal="true" aria-labelledby="device-manager-title">
      <div class="sheet-indicator-bar"></div>
      <header class="sheet-header">
        <h2 id="device-manager-title" ref="heading" tabindex="-1" class="sheet-title">
          {{ editor ? editorTitles[editor.action] : 'Devices & Access' }}
        </h2>
        <div v-if="!editor" class="device-manager-header-actions">
          <button v-if="agentAuth.isAdmin" type="button" class="device-manager-action" title="Generate server enrollment token for a new machine" @click="openEnroll">Server Invite</button>
          <button v-if="agentAuth.hasOwnedDevice" type="button" class="device-manager-action" title="Sync current bound devices to another browser" @click="openSync">Sync</button>
          <button type="button" class="device-manager-action" title="Scan QR or enter pairing / share code" @click="emit('pair')">+ Bind Code</button>
        </div>
      </header>
      <div v-if="editor?.action === 'enroll'" class="device-editor">
        <p class="device-sync-desc">
          Generate a single-use enrollment token ({{ enrollMode === 'invite' ? 'invite-only gate active' : 'open mode' }}). Once the new machine completes first registration, this token is burned immediately and never reused.
        </p>
        <div class="device-enroll-form">
          <input v-model="enrollLabel" placeholder="Note / teammate name (optional)" :disabled="enrollLoading" />
          <button type="button" class="device-manager-action is-primary" :disabled="enrollLoading" @click="generateEnrollToken">
            {{ enrollLoading ? 'Generating...' : 'Generate Token' }}
          </button>
        </div>
        <div v-if="enrollResult" class="device-sync-panel">
          <div class="device-sync-code-box">
            <span class="device-sync-code-label">One-click install &amp; enroll (expires in {{ enrollRemainingText }})</span>
            <button type="button" class="device-sync-code-btn font-mono" @click="copyText(enrollInstallCommand, 'Install command copied')">
              <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:340px;">{{ enrollResult.token }}</span>
              <span class="device-sync-copy-tag">Copy Install</span>
            </button>
          </div>
          <pre class="device-enroll-cmd font-mono">{{ enrollInstallCommand }}</pre>
          <div class="device-sync-code-box" style="margin-top: 6px;">
            <span class="device-sync-code-label">Already installed airhelm?</span>
            <button type="button" class="device-manager-action" @click="copyText(enrollCommand, 'Command copied')">Copy Run Cmd</button>
          </div>
          <pre class="device-enroll-cmd font-mono">{{ enrollCommand }}</pre>
        </div>
        <div v-if="enrollTokens.length > 0" class="device-enroll-list">
          <div class="device-sync-code-label">Pending unused tokens ({{ enrollTokens.length }})</div>
          <div v-for="tok in enrollTokens" :key="tok.id" class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">{{ tok.label || tok.id }}</div>
              <div class="session-peer-meta font-mono">Expires in {{ Math.max(0, tok.expiresAt - nowSec) }}s</div>
            </div>
            <button type="button" class="device-manager-action danger" @click="revokePendingEnrollToken(tok.id)">Revoke</button>
          </div>
        </div>
        <p v-if="error" role="alert" class="device-manager-error">{{ error }}</p>
        <div class="device-editor-actions">
          <button type="button" class="device-manager-action" @click="close">Back</button>
        </div>
      </div>
      <div v-else-if="editor?.action === 'sync'" class="device-editor">
        <p class="device-sync-desc">
          Scan the QR code, enter the code below, or open the sync link in another browser or Dock web app to sync all {{ syncInfo?.deviceCount || agentAuth.devices.length }} bound device(s) without re-pairing in terminal.
        </p>
        <div v-if="syncLoading" class="device-sync-loading">Generating one-time sync code...</div>
        <div v-else-if="syncInfo" class="device-sync-panel">
          <img v-if="syncInfo.qrDataUrl" :src="syncInfo.qrDataUrl" alt="Browser sync QR code" class="device-sync-qr" />
          <div class="device-sync-code-box">
            <span class="device-sync-code-label">One-time sync code ({{ syncRemainingText }})</span>
            <button type="button" class="device-sync-code-btn font-mono" @click="copyText(syncInfo.shortCode, 'Sync code copied')">
              <span>{{ syncInfo.shortCode }}</span>
              <span class="device-sync-copy-tag">Copy</span>
            </button>
          </div>
          <div v-if="syncInfo.deviceNames?.length" class="device-sync-devices">
            Devices: {{ syncInfo.deviceNames.join(' · ') }}
          </div>
          <div class="device-editor-actions">
            <button type="button" class="device-manager-action" @click="close">Close</button>
            <button type="button" class="device-manager-action" @click="generateSyncCode">Refresh</button>
            <button
              v-if="syncInfo.syncUrl"
              type="button"
              class="device-manager-action is-primary"
              @click="copyText(syncInfo.syncUrl, 'Sync link copied')"
            >Copy Link</button>
          </div>
        </div>
        <p v-if="error" role="alert" class="device-manager-error">{{ error }}</p>
      </div>
      <form v-else-if="editor" class="device-editor" @submit.prevent="submit">
        <template v-if="editor.action === 'rename'">
          <label for="device-name-input">Display Name</label>
          <input id="device-name-input" ref="nameInput" v-model="name" :placeholder="editor.device.hostname" :disabled="saving" />
          <small>Leave blank to restore hostname</small>
        </template>
        <template v-else-if="editor.action === 'update'">
          <p v-if="updateStatus?.status === 'up_to_date'">"{{ deviceDisplayName(editor.device) }}" is already on the latest version.</p>
          <p v-else>"{{ deviceDisplayName(editor.device) }}" will restart after installing and briefly disconnect.</p>
          <p v-if="updateStatus?.version || updateStatus?.revision">
            Current version
            <code v-if="updateStatus?.version">v{{ updateStatus.version }}</code>
            <span v-if="updateStatus?.version && updateStatus?.revision"> · </span>
            <code v-if="updateStatus?.revision">{{ updateStatus.revision.slice(0, 12) }}</code>
          </p>
          <p role="status" aria-live="polite">{{ updateMessage }}</p>
        </template>
        <template v-else-if="editor.action === 'revokeBrowser'">
          <p>Revoke access for "{{ editor.session.label || 'Web Console' }}"? This browser will need to sync or pair again to access the devices it shares with this console.</p>
          <p class="session-peer-meta font-mono">Active {{ formatSessionTime(editor.session.lastActiveAt) }} · {{ editor.session.deviceIds?.length || 1 }} device(s)</p>
        </template>
        <template v-else-if="editor.action === 'editGrant' || editor.action === 'share'">
          <template v-if="editor.action === 'share' && shareResult">
            <p>Share "{{ deviceDisplayName(editor.device) }}" with restricted permissions. Scan QR or share this one-time code:</p>
            <div class="device-sync-panel">
              <img v-if="shareResult.qrDataUrl" :src="shareResult.qrDataUrl" alt="Share device QR code" class="device-sync-qr" />
              <div class="device-sync-code-box">
                <span class="device-sync-code-label">One-time share code ({{ shareRemainingText }})</span>
                <button type="button" class="device-sync-code-btn font-mono" @click="copyText(shareResult.shortCode, 'Share code copied')">
                  <span>{{ shareResult.shortCode }}</span>
                  <span class="device-sync-copy-tag">Copy</span>
                </button>
              </div>
              <div class="device-sync-devices font-mono">
                {{ formatGrantSummary({ role: 'share', approvalCeiling: grantCeiling, allowedRepos: splitList(grantReposText), allowedEngines: splitList(grantEnginesText) }) }}
              </div>
              <div v-if="shareResult.pairUrl" class="device-editor-actions">
                <button type="button" class="device-manager-action is-primary" @click="copyText(shareResult.pairUrl!, 'Share link copied')">Copy Link</button>
              </div>
            </div>
          </template>
          <template v-else>
            <p v-if="editor.action === 'editGrant'">Adjust share scope for "{{ editor.session.label || 'Web Console' }}"</p>
            <p v-else>Create a restricted share code for "{{ deviceDisplayName(editor.device) }}". Shared sessions can never delete tasks, update device, use source plugins, or join rooms.</p>
            <label>Approval Ceiling</label>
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
            <label for="grant-repos-input">Allowed Repos (comma-separated, empty = all)</label>
            <input id="grant-repos-input" v-model="grantReposText" placeholder="e.g. backend, airhelm" :disabled="saving" />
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
            <label for="grant-engines-input">Allowed Engines (comma-separated, empty = all)</label>
            <input id="grant-engines-input" v-model="grantEnginesText" placeholder="e.g. codex, antigravity, deepseek" :disabled="saving" />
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
            <label for="grant-custom-ttl-input">Expiration</label>
            <div class="grant-ceiling-row">
              <button
                v-if="editor.action === 'editGrant' && currentGrantExpiresAt > 0"
                type="button"
                class="device-manager-action"
                :class="{ 'is-primary': !customTTLText.trim() && shareTTLSec === -1 }"
                :disabled="saving"
                @click="selectTTLPreset(-1)"
              >Keep Current</button>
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
              placeholder="Custom duration, e.g. 30m, 4h, 3d"
              :disabled="saving"
            />
            <small>{{ ttlPreviewText }}</small>
          </template>
        </template>
        <p v-else>Unbinding "{{ deviceDisplayName(editor.device) }}" will remove its sessions and tasks from this console.</p>
        <p v-if="error" role="alert" class="device-manager-error">{{ error }}</p>
        <div class="device-editor-actions">
          <button type="button" class="device-manager-action" :disabled="saving" @click="close">{{ (editor.action === 'update' || (editor.action === 'share' && shareResult)) ? 'Close' : 'Cancel' }}</button>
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
                  Share · {{ formatCeilingLabel(device.grant.approvalCeiling) }}
                </span>
              </span>
              <span class="opt-desc">
                {{ device.online ? 'Online' : 'Offline' }}{{ device.name && device.hostname ? ` · ${device.hostname}` : '' }}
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
            <button v-if="agentAuth.isDeviceOwner(device.deviceId)" type="button" class="device-manager-action" @click="edit({ action: 'share', device })">Share</button>
            <button
              v-if="agentAuth.isDeviceOwner(device.deviceId)"
              type="button"
              class="device-manager-action"
              :class="{ 'has-update': device.updateAvailable }"
              @click="edit({ action: 'update', device })"
            >
              <span v-if="device.updateAvailable" class="update-dot" aria-hidden="true"></span>
              <span>{{ device.updateAvailable ? 'Update Available' : 'Update' }}</span>
            </button>
            <button v-if="agentAuth.isDeviceOwner(device.deviceId)" type="button" class="device-manager-action" @click="edit({ action: 'rename', device })">Rename</button>
            <button type="button" class="device-manager-action danger" @click="edit({ action: 'unbind', device })">Unbind</button>
          </div>
        </div>

        <div v-if="alertsSupported || iosHomeScreenRequired" class="authorized-sessions-section">
          <div class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">Task Completion Alerts</div>
              <div class="session-peer-meta">
                {{ alertsStatusText }}
              </div>
              <div v-if="alertsEffectiveOn && !webPushSubscribed && webPushError" class="session-peer-meta" style="color: #dc2626; margin-top: 2px;">
                {{ webPushError }}
              </div>
            </div>
            <div v-if="alertsSupported" class="device-manager-header-actions">
              <button
                v-if="alertsEffectiveOn && webPushSubscribed"
                type="button"
                class="device-manager-action"
                :disabled="testingPush"
                @click="sendTestPush"
              >{{ testingPush ? 'Sending...' : 'Test' }}</button>
              <button
                v-else-if="alertsEffectiveOn && !webPushSubscribed"
                type="button"
                class="device-manager-action"
                :disabled="retryingPush"
                @click="retryWebPush"
              >{{ retryingPush ? 'Retrying...' : 'Retry Push' }}</button>
              <button
                type="button"
                class="device-manager-action"
                :class="{ 'is-primary': alertsEffectiveOn }"
                @click="toggleAlerts"
              >
                {{ alertsEffectiveOn ? 'On' : 'Enable' }}
              </button>
            </div>
          </div>
        </div>

        <div class="authorized-sessions-section">
          <div class="authorized-sessions-head">
            <span class="authorized-sessions-title">Authorized Browsers ({{ peerSessions.length }})</span>
            <button type="button" class="btn-sessions-refresh" :disabled="sessionsLoading" @click="loadPeerSessions">
              {{ sessionsLoading ? 'Loading...' : 'Refresh' }}
            </button>
          </div>
          <div v-if="peerSessions.length === 0 && !sessionsLoading" class="authorized-sessions-empty">
            No active browser sessions
          </div>
          <div v-for="sess in peerSessions" :key="sess.sessionId" class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">
                <span>{{ sess.label || 'Web Console' }}</span>
                <span v-if="sess.current" class="session-current-badge">Current</span>
                <span v-if="firstEditableShareGrant(sess)" class="session-share-badge" :class="`is-${normalizeCeiling(firstEditableShareGrant(sess)?.grant.approvalCeiling)}`">
                  Share · {{ formatCeilingLabel(firstEditableShareGrant(sess)?.grant.approvalCeiling) }}
                </span>
              </div>
              <div class="session-peer-meta font-mono">
                Active {{ formatSessionTime(sess.lastActiveAt) }} · {{ sess.deviceIds?.length || 1 }} device(s)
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
              >Scope</button>
              <button
                type="button"
                class="device-manager-action danger"
                :disabled="sessionsLoading || !sess.sessionId"
                @click="edit({ action: 'revokeBrowser', session: sess })"
              >Revoke</button>
            </div>
          </div>
        </div>

        <div v-if="agentAuth.isAdmin" class="authorized-sessions-section">
          <div class="authorized-sessions-head">
            <span class="authorized-sessions-title">Server Enrolled Devices ({{ adminDevices.length }})</span>
            <button type="button" class="btn-sessions-refresh" :disabled="adminDevicesLoading" @click="loadAdminDevices">
              {{ adminDevicesLoading ? 'Loading...' : 'Refresh' }}
            </button>
          </div>
          <div v-for="dev in adminDevices" :key="dev.deviceId" class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">
                <span>{{ dev.hostname || dev.deviceId }}</span>
                <span v-if="dev.isSelf" class="session-current-badge">Mine</span>
              </div>
              <div class="session-peer-meta font-mono">
                {{ dev.online ? 'Online' : 'Offline' }} · {{ dev.sessionCount }} session(s) · {{ dev.deviceId }}
              </div>
            </div>
            <button
              v-if="!dev.isSelf"
              type="button"
              class="device-manager-action danger"
              :disabled="adminDevicesLoading"
              @click="kickAdminDevice(dev)"
            >Kick</button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  createAdminEnrollToken,
  deleteAdminEnrollToken,
  getAdminDevices,
  getAdminEnrollTokens,
  getAgentPairSessions,
  getAgentUpdateStatus,
  postWebPushTest,
  requestAgentUpdate,
  revokeAdminDevice,
  revokeAgentPair,
  startAgentDeviceShare,
  startAgentPairSync,
  updateAgentPairGrant,
  type AdminDeviceInfo,
  type AgentUpdateStatus,
  type CreateEnrollTokenResponse,
  type DeviceGrant,
  type EnrollTokenInfo,
  type PairedDeviceInfo,
  type PairedSessionSummary,
  type PairStartResponse,
  type PairSyncStartResponse
} from '@agent/api/agent'
import { deviceDisplayName, useAgentAuthStore } from '@agent/stores/agentAuth'
import { toast } from '@agent/utils/toast'
import {
  canUseBrowserNotifications,
  ensureWebPushSubscription,
  getNotificationPermission,
  isIOSHomeScreenRequired,
  setTaskAlertsEnabled,
  taskAlertsEnabled,
  webPushError,
  webPushSubscribed
} from '@agent/utils/notifications'

const props = defineProps<{
  availableRepos?: string[]
  availableEngines?: string[]
}>()

const emit = defineEmits<{
  close: []
  pair: []
  select: [deviceId: string]
}>()

const agentAuth = useAgentAuthStore()
const heading = ref<HTMLHeadingElement>()
const nameInput = ref<HTMLInputElement>()
const editorTitles = { rename: 'Rename Device', unbind: 'Unbind Device', update: 'Update Agent', share: 'Share Device Access', sync: 'Sync to New Browser', revokeBrowser: 'Revoke Browser Access', editGrant: 'Share Access Scope', enroll: 'Server Enrollment Invite' }
const editorSubmitLabels = { rename: 'Save', unbind: 'Unbind', update: 'Update & Restart', share: 'Generate Share Code', revokeBrowser: 'Revoke', editGrant: 'Save Scope' }
type DeviceEditor =
  | { action: 'rename' | 'unbind' | 'update' | 'share'; device: PairedDeviceInfo }
  | { action: 'revokeBrowser'; session: PairedSessionSummary }
  | { action: 'editGrant'; session: PairedSessionSummary; deviceId: string }
const editor = ref<DeviceEditor | { action: 'sync' } | { action: 'enroll' }>()
const name = ref('')
const grantCeiling = ref<'read-only' | 'ask' | 'auto'>('read-only')
const approvalCeilingOptions: Array<{ value: 'read-only' | 'ask' | 'auto'; label: string; hint: string }> = [
  { value: 'read-only', label: 'Read-only', hint: '仅只读查看与分析，禁止批准执行或写入修改' },
  { value: 'ask', label: 'Ask', hint: '支持在授权项目内发起修改，写入前需在控制台审批放行' },
  { value: 'auto', label: 'Auto', hint: '支持在授权项目内自动写入（不弹窗确认；部分 CLI 引擎无 OS 强隔离，请仅授信协作者）' }
]
const approvalCeilingHint = computed(() => approvalCeilingOptions.find((o) => o.value === grantCeiling.value)?.hint || '')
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
const shareTTLOptions = [
  { label: 'No Expiry', sec: 0 },
  { label: '2h', sec: 2 * 3600 },
  { label: '24h', sec: 24 * 3600 },
  { label: '7d', sec: 7 * 24 * 3600 }
]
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
      return 'Invalid format — use s / m / h / d (e.g. 30m, 4h, 3d)'
    }
    return `Expires at: ${new Date(Date.now() + parsed * 1000).toLocaleString()}`
  }
  if (shareTTLSec.value === -1 && currentGrantExpiresAt.value > 0) {
    return `Current expiry: ${new Date(currentGrantExpiresAt.value * 1000).toLocaleString()}`
  }
  if (shareTTLSec.value > 0) {
    return `Expires at: ${new Date(Date.now() + shareTTLSec.value * 1000).toLocaleString()}`
  }
  return 'Never expires until revoked'
})
function selectTTLPreset(sec: number) {
  customTTLText.value = ''
  shareTTLSec.value = sec
}
const shareRemainingText = computed(() => {
  if (!shareResult.value?.expiresAt) return ''
  const left = Math.max(0, shareResult.value.expiresAt - nowSec.value)
  return left > 0 ? `expires in ${left}s` : 'expired'
})
const saving = ref(false)
const error = ref('')
let editTrigger: HTMLElement | null = null
const updateStatus = ref<AgentUpdateStatus>()
const syncInfo = ref<PairSyncStartResponse | null>(null)
const syncLoading = ref(false)
const peerSessions = ref<PairedSessionSummary[]>([])
const sessionsLoading = ref(false)
const enrollMode = ref<'invite' | 'open'>('open')
const enrollTokens = ref<EnrollTokenInfo[]>([])
const enrollLabel = ref('')
const enrollLoading = ref(false)
const enrollResult = ref<CreateEnrollTokenResponse | null>(null)
const adminDevices = ref<AdminDeviceInfo[]>([])
const adminDevicesLoading = ref(false)
const nowSec = ref(Math.floor(Date.now() / 1000))
let syncClock: number | null = null
const alertsSupported = canUseBrowserNotifications()
const iosHomeScreenRequired = isIOSHomeScreenRequired()
const alertPermission = ref(getNotificationPermission())
const testingPush = ref(false)
const retryingPush = ref(false)
const alertsEffectiveOn = computed(() => alertsSupported && taskAlertsEnabled.value && alertPermission.value === 'granted')
const alertsStatusText = computed(() => {
  if (iosHomeScreenRequired) return 'In Safari, tap Share → Add to Home Screen, then open the installed app to enable Web Push alerts'
  if (!alertsSupported) return 'Not supported in this browser'
  if (alertPermission.value === 'denied') return 'Blocked in browser site settings'
  if (alertsEffectiveOn.value) {
    return webPushSubscribed.value
      ? 'Web Push active for background task & approval alerts'
      : 'Browser alerts active when tab is in background (Web Push inactive)'
  }
  return 'Notify on task completion & approvals while tab is in background'
})
async function retryWebPush() {
  if (retryingPush.value) return
  retryingPush.value = true
  try {
    const ok = await ensureWebPushSubscription()
    if (ok) {
      toast.success('Web Push subscribed and active')
    } else {
      toast.warning(webPushError.value || 'Web Push subscription failed — try refreshing')
    }
  } finally {
    retryingPush.value = false
  }
}
async function sendTestPush() {
  if (testingPush.value) return
  testingPush.value = true
  try {
    const res = await postWebPushTest()
    toast.success(`Test push sent (${res.sent}/${res.total})`)
  } catch (err: any) {
    toast.error(err?.message || 'Failed to send test push')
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
      toast.success('Completion alerts disabled')
    } else if (res.webPush) {
      toast.success('Web Push alerts enabled')
    } else {
      toast.warning(webPushError.value || 'Browser alerts enabled, but background Web Push did not subscribe yet')
    }
  } else if (res.permission === 'denied') {
    toast.warning('Notifications blocked by browser settings')
  } else if (res.permission === 'unsupported') {
    toast.warning('Browser notifications are not supported here')
  }
}
const syncRemainingText = computed(() => {
  if (!syncInfo.value?.expiresAt) return ''
  const left = Math.max(0, syncInfo.value.expiresAt - nowSec.value)
  return left > 0 ? `expires in ${left}s` : 'expired'
})
const enrollRemainingText = computed(() => {
  if (!enrollResult.value?.info?.expiresAt) return ''
  const left = Math.max(0, enrollResult.value.info.expiresAt - nowSec.value)
  return left > 0 ? `${left}s` : 'expired'
})
const enrollCommand = computed(() => {
  if (!enrollResult.value?.token) return ''
  const origin = typeof window !== 'undefined' ? window.location.origin : 'https://your-server'
  return `airhelm up --server ${origin} --enroll-token ${enrollResult.value.token}`
})
const enrollInstallCommand = computed(() => {
  if (!enrollResult.value?.token) return ''
  const origin = typeof window !== 'undefined' ? window.location.origin : 'https://your-server'
  return `curl -fsSL ${origin}/install.sh | sh -s -- --enroll-token ${enrollResult.value.token}`
})
const updateInProgress = computed(() => ['queued', 'updating', 'restarting'].includes(updateStatus.value?.status || ''))
const canUpdate = computed(() => Boolean(
  updateStatus.value?.online && updateStatus.value.supported && !updateInProgress.value &&
  updateStatus.value.status !== 'up_to_date'
))
const updateMessage = computed(() => {
  const status = updateStatus.value
  switch (status?.status) {
    case 'queued': return 'Queued, waiting for device pickup.'
    case 'updating': return 'Downloading and verifying update on device.'
    case 'restarting': return 'Installed, waiting for restarted agent to come online.'
    case 'succeeded': return `Updated to ${status.targetRevision?.slice(0, 12) || 'new build'} and back online.`
    case 'failed': return status.error || 'Update did not complete. Please try again.'
    case 'up_to_date': return status.latestVersion ? `Already on the latest version (${status.latestVersion}).` : 'Already running the latest version.'
  }
  if (!status) return 'Loading device version...'
  if (!status.online) return 'Device offline. Update when online.'
  if (!status.supported) return 'Run `airhelm update` on this machine first to enable remote updates.'
  return 'Confirm to update to the latest published build.'
})

onMounted(() => {
  heading.value?.focus()
  alertPermission.value = getNotificationPermission()
  if (alertsEffectiveOn.value && !webPushSubscribed.value) {
    void ensureWebPushSubscription()
  }
  void loadPeerSessions()
  if (agentAuth.isAdmin) {
    void loadAdminDevices()
  }
})

async function loadAdminDevices() {
  if (!agentAuth.isAdmin) return
  adminDevicesLoading.value = true
  try {
    const res = await getAdminDevices()
    adminDevices.value = Array.isArray(res?.devices) ? res.devices : []
  } catch {
  } finally {
    adminDevicesLoading.value = false
  }
}

async function kickAdminDevice(dev: AdminDeviceInfo) {
  adminDevicesLoading.value = true
  try {
    await revokeAdminDevice(dev.deviceId)
    adminDevices.value = adminDevices.value.filter((d) => d.deviceId !== dev.deviceId)
    toast.success(`Kicked device "${dev.hostname || dev.deviceId}"`)
  } catch (err: any) {
    toast.error(err?.message || 'Failed to kick device')
  } finally {
    adminDevicesLoading.value = false
  }
}

async function loadEnrollTokens() {
  try {
    const res = await getAdminEnrollTokens()
    enrollMode.value = res.enrollMode
    enrollTokens.value = Array.isArray(res.tokens) ? res.tokens : []
  } catch {}
}

async function openEnroll() {
  editTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : null
  editor.value = { action: 'enroll' }
  enrollResult.value = null
  error.value = ''
  nowSec.value = Math.floor(Date.now() / 1000)
  if (syncClock === null) {
    syncClock = window.setInterval(() => {
      nowSec.value = Math.floor(Date.now() / 1000)
    }, 1000)
  }
  await nextTick()
  heading.value?.focus()
  await loadEnrollTokens()
}

async function generateEnrollToken() {
  enrollLoading.value = true
  error.value = ''
  try {
    enrollResult.value = await createAdminEnrollToken(enrollLabel.value.trim() || undefined, 10)
    enrollLabel.value = ''
    nowSec.value = Math.floor(Date.now() / 1000)
    await loadEnrollTokens()
  } catch (err: any) {
    error.value = err?.message || 'Failed to generate enrollment token'
  } finally {
    enrollLoading.value = false
  }
}

async function revokePendingEnrollToken(id: string) {
  try {
    await deleteAdminEnrollToken(id)
    enrollTokens.value = enrollTokens.value.filter((t) => t.id !== id)
    toast.success('Enrollment token revoked')
  } catch (err: any) {
    toast.error(err?.message || 'Failed to revoke token')
  }
}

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
  toast.success(`Revoked "${sess.label || 'Web Console'}"`)
}

function formatSessionTime(unixSec?: number): string {
  if (!unixSec) return '-'
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - unixSec)
  if (diff < 60) return 'just now'
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`
  return `${Math.floor(diff / 86400)}d ago`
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
      if (!closed && !updateStatus.value) error.value = err instanceof Error ? err.message : 'Failed to load device build'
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
  if (syncClock !== null) {
    window.clearInterval(syncClock)
    syncClock = null
  }
})

async function generateSyncCode() {
  syncLoading.value = true
  error.value = ''
  try {
    syncInfo.value = await startAgentPairSync()
    nowSec.value = Math.floor(Date.now() / 1000)
    if (syncClock === null) {
      syncClock = window.setInterval(() => {
        nowSec.value = Math.floor(Date.now() / 1000)
      }, 1000)
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Failed to generate sync code'
  } finally {
    syncLoading.value = false
  }
}

async function openSync() {
  editTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : null
  editor.value = { action: 'sync' }
  await nextTick()
  heading.value?.focus()
  await generateSyncCode()
}

function copyText(text: string, okMsg: string) {
  navigator.clipboard?.writeText(text).then(() => {
    toast.success(okMsg)
  }).catch(() => {
    toast.error('Copy failed. Please select and copy manually.')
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
  const repos = g.allowedRepos?.length ? g.allowedRepos.join(',') : 'all repos'
  const engines = g.allowedEngines?.length ? g.allowedEngines.join(',') : 'all engines'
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
    emit('close')
    return
  }
  editor.value = undefined
  syncInfo.value = null
  shareResult.value = null
  if (syncClock !== null) {
    window.clearInterval(syncClock)
    syncClock = null
  }
  await nextTick()
  if (editTrigger?.isConnected) editTrigger.focus()
  else heading.value?.focus()
}

async function submit() {
  const item = editor.value
  if (!item || item.action === 'sync' || item.action === 'enroll' || saving.value) return
  const { action } = item
  if (action === 'update' && !canUpdate.value) return
  const cleanName = name.value.trim()
  if (action === 'rename' && Array.from(cleanName).length > 40) {
    error.value = 'Device name must be 40 characters or fewer'
    return
  }
  if (action === 'share' || action === 'editGrant') {
    if (customTTLText.value.trim()) {
      const parsed = parseCustomTTLSeconds(customTTLText.value)
      if (parsed === null || Number.isNaN(parsed)) {
        error.value = 'Invalid custom duration; use s / m / h / d (e.g. 30m, 4h, 3d)'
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
      if (syncClock === null) {
        syncClock = window.setInterval(() => {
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
      toast.success('Updated share scope')
    }
    else if (action === 'rename') await agentAuth.renameDevice(item.device.deviceId, cleanName)
    else await agentAuth.revokeDevice(item.device.deviceId)
    editor.value = undefined
    await nextTick()
    heading.value?.focus()
  } catch (err) {
    error.value = err instanceof Error ? err.message : action === 'revokeBrowser' ? 'Failed to revoke session' : 'Device action failed'
  } finally {
    saving.value = false
  }
}
</script>
