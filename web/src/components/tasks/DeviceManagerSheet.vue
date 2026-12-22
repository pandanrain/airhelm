<template>
  <div class="platform-sheet-mask" @click.self="close" @keydown.esc.prevent="close">
    <section class="platform-sheet-content device-manager" role="dialog" aria-modal="true" aria-labelledby="device-manager-title">
      <div class="sheet-indicator-bar"></div>
      <header class="sheet-header">
        <h2 id="device-manager-title" ref="heading" tabindex="-1" class="sheet-title">
          {{ editor ? editorTitles[editor.action] : t('devices.title') }}
        </h2>
        <div v-if="!editor" class="device-manager-header-actions">
          <button v-if="agentAuth.isAdmin" type="button" class="device-manager-action" :title="t('devices.serverInviteTitle')" @click="openEnroll">{{ t('devices.serverInviteBtn') }}</button>
          <button v-if="agentAuth.hasOwnedDevice" type="button" class="device-manager-action" :title="t('devices.syncTitleAttr')" @click="openSync">{{ t('devices.syncBtn') }}</button>
          <button type="button" class="device-manager-action" :title="t('devices.bindCodeTitle')" @click="emit('pair')">{{ t('devices.bindCodeBtn') }}</button>
        </div>
      </header>
      <div v-if="editor?.action === 'enroll'" class="device-editor">
        <p class="device-sync-desc">
          {{ t('devices.enrollDesc', { mode: enrollMode === 'invite' ? t('devices.enrollGateInvite') : t('devices.enrollGateOpen') }) }}
        </p>
        <div class="device-enroll-form">
          <input v-model="enrollLabel" :placeholder="t('devices.enrollNotePlaceholder')" :disabled="enrollLoading" />
          <button type="button" class="device-manager-action is-primary" :disabled="enrollLoading" @click="generateEnrollToken">
            {{ enrollLoading ? t('devices.generating') : t('devices.generateToken') }}
          </button>
        </div>
        <div v-if="enrollResult" class="device-sync-panel">
          <div class="device-sync-code-box">
            <span class="device-sync-code-label">{{ t('devices.enrollInstallExpires', { time: enrollRemainingText }) }}</span>
            <button type="button" class="device-sync-code-btn font-mono" @click="copyText(enrollInstallCommand, t('devices.installCmdCopied'))">
              <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:340px;">{{ enrollResult.token }}</span>
              <span class="device-sync-copy-tag">{{ t('devices.copyInstall') }}</span>
            </button>
          </div>
          <pre class="device-enroll-cmd font-mono">{{ enrollInstallCommand }}</pre>
          <div class="device-sync-code-box" style="margin-top: 6px;">
            <span class="device-sync-code-label">{{ t('devices.alreadyInstalled') }}</span>
            <button type="button" class="device-manager-action" @click="copyText(enrollCommand, t('devices.runCmdCopied'))">{{ t('devices.copyRunCmd') }}</button>
          </div>
          <pre class="device-enroll-cmd font-mono">{{ enrollCommand }}</pre>
        </div>
        <div v-if="enrollTokens.length > 0" class="device-enroll-list">
          <div class="device-sync-code-label">{{ t('devices.pendingTokens', { count: enrollTokens.length }) }}</div>
          <div v-for="tok in enrollTokens" :key="tok.id" class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">{{ tok.label || tok.id }}</div>
              <div class="session-peer-meta font-mono">{{ t('devices.expiresIn', { sec: Math.max(0, tok.expiresAt - nowSec) }) }}</div>
            </div>
            <button type="button" class="device-manager-action danger" @click="revokePendingEnrollToken(tok.id)">{{ t('devices.revoke') }}</button>
          </div>
        </div>
        <p v-if="error" role="alert" class="device-manager-error">{{ error }}</p>
        <div class="device-editor-actions">
          <button type="button" class="device-manager-action" @click="close">{{ t('common.back') }}</button>
        </div>
      </div>
      <div v-else-if="editor?.action === 'sync'" class="device-editor">
        <p class="device-sync-desc">
          {{ t('devices.syncDesc', { count: syncInfo?.deviceCount || agentAuth.devices.length }) }}
        </p>
        <div v-if="syncLoading" class="device-sync-loading">{{ t('devices.generatingSync') }}</div>
        <div v-else-if="syncInfo" class="device-sync-panel">
          <img v-if="syncInfo.qrDataUrl" :src="syncInfo.qrDataUrl" alt="Browser sync QR code" class="device-sync-qr" />
          <div class="device-sync-code-box">
            <span class="device-sync-code-label">{{ t('devices.oneTimeSyncCode', { time: syncRemainingText }) }}</span>
            <button type="button" class="device-sync-code-btn font-mono" @click="copyText(syncInfo.shortCode, t('devices.syncCodeCopied'))">
              <span>{{ syncInfo.shortCode }}</span>
              <span class="device-sync-copy-tag">{{ t('common.copy') }}</span>
            </button>
          </div>
          <div v-if="syncInfo.deviceNames?.length" class="device-sync-devices">
            {{ t('devices.devicesPrefix', { names: syncInfo.deviceNames.join(' · ') }) }}
          </div>
          <div class="device-editor-actions">
            <button type="button" class="device-manager-action" @click="close">{{ t('common.close') }}</button>
            <button type="button" class="device-manager-action" @click="generateSyncCode">{{ t('common.refresh') }}</button>
            <button
              v-if="syncInfo.syncUrl"
              type="button"
              class="device-manager-action is-primary"
              @click="copyText(syncInfo.syncUrl, t('devices.syncLinkCopied'))"
            >{{ t('devices.copyLink') }}</button>
          </div>
        </div>
        <p v-if="error" role="alert" class="device-manager-error">{{ error }}</p>
      </div>
      <form v-else-if="editor" class="device-editor" @submit.prevent="submit">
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
            <button v-if="agentAuth.isDeviceOwner(device.deviceId)" type="button" class="device-manager-action" @click="edit({ action: 'share', device })">{{ t('devices.shareBadge') }}</button>
            <button
              v-if="agentAuth.isDeviceOwner(device.deviceId)"
              type="button"
              class="device-manager-action"
              :class="{ 'has-update': device.updateAvailable }"
              @click="edit({ action: 'update', device })"
            >
              <span v-if="device.updateAvailable" class="update-dot" aria-hidden="true"></span>
              <span>{{ device.updateAvailable ? t('devices.updateAvailable') : t('devices.updateBtnLabel') }}</span>
            </button>
            <button v-if="agentAuth.isDeviceOwner(device.deviceId)" type="button" class="device-manager-action" @click="edit({ action: 'rename', device })">{{ t('devices.renameBtnLabel') }}</button>
            <button type="button" class="device-manager-action danger" @click="edit({ action: 'unbind', device })">{{ t('devices.unbindBtnLabel') }}</button>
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

        <div v-if="agentAuth.isAdmin" class="authorized-sessions-section">
          <div class="authorized-sessions-head">
            <span class="authorized-sessions-title">{{ t('devices.enrolledDevices', { count: adminDevices.length }) }}</span>
            <button type="button" class="btn-sessions-refresh" :disabled="adminDevicesLoading" @click="loadAdminDevices">
              {{ adminDevicesLoading ? t('common.loading') : t('common.refresh') }}
            </button>
          </div>
          <div v-for="dev in adminDevices" :key="dev.deviceId" class="session-peer-row">
            <div class="session-peer-info">
              <div class="session-peer-title">
                <span>{{ dev.hostname || dev.deviceId }}</span>
                <span v-if="dev.isSelf" class="session-current-badge">{{ t('devices.mineBadge') }}</span>
              </div>
              <div class="session-peer-meta font-mono">
                {{ dev.online ? t('common.online') : t('common.offline') }} · {{ t('devices.sessionCount', { count: dev.sessionCount }) }} · {{ dev.deviceId }}
              </div>
            </div>
            <button
              v-if="!dev.isSelf"
              type="button"
              class="device-manager-action danger"
              :disabled="adminDevicesLoading"
              @click="kickAdminDevice(dev)"
            >{{ t('devices.kickBtn') }}</button>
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
import { t } from '@agent/i18n'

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
const editorTitles = computed(() => ({
  rename: t('devices.renameTitle'),
  unbind: t('devices.unbindTitle'),
  update: t('devices.updateTitle'),
  share: t('devices.shareTitle'),
  sync: t('devices.syncTitle'),
  revokeBrowser: t('devices.revokeBrowserTitle'),
  editGrant: t('devices.editGrantTitle'),
  enroll: t('devices.enrollTitle')
}))
const editorSubmitLabels = computed(() => ({
  rename: t('devices.saveBtn'),
  unbind: t('devices.unbindBtn'),
  update: t('devices.updateBtn'),
  share: t('devices.shareBtn'),
  revokeBrowser: t('devices.revokeBtn'),
  editGrant: t('devices.saveScopeBtn')
}))
type DeviceEditor =
  | { action: 'rename' | 'unbind' | 'update' | 'share'; device: PairedDeviceInfo }
  | { action: 'revokeBrowser'; session: PairedSessionSummary }
  | { action: 'editGrant'; session: PairedSessionSummary; deviceId: string }
const editor = ref<DeviceEditor | { action: 'sync' } | { action: 'enroll' }>()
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
const syncRemainingText = computed(() => {
  if (!syncInfo.value?.expiresAt) return ''
  const left = Math.max(0, syncInfo.value.expiresAt - nowSec.value)
  return left > 0 ? t('devices.expiresInSec', { sec: left }) : t('devices.expired')
})
const enrollRemainingText = computed(() => {
  if (!enrollResult.value?.info?.expiresAt) return ''
  const left = Math.max(0, enrollResult.value.info.expiresAt - nowSec.value)
  return left > 0 ? `${left}s` : t('devices.expired')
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
  heading.value?.focus()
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
    toast.success(t('devices.kickedToast', { name: dev.hostname || dev.deviceId }))
  } catch (err: any) {
    toast.error(err?.message || t('devices.kickFailed'))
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
    error.value = err?.message || t('devices.enrollGenFailed')
  } finally {
    enrollLoading.value = false
  }
}

async function revokePendingEnrollToken(id: string) {
  try {
    await deleteAdminEnrollToken(id)
    enrollTokens.value = enrollTokens.value.filter((t) => t.id !== id)
    toast.success(t('devices.tokenRevoked'))
  } catch (err: any) {
    toast.error(err?.message || t('devices.revokeTokenFailed'))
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
    error.value = err instanceof Error ? err.message : t('devices.syncGenFailed')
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
