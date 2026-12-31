<template>
  <div class="rooms-page">
    <header class="rooms-header">
      <div class="rooms-header-inner">
        <WorkspaceModeSwitcher active-mode="rooms" />
        <h1 class="rooms-title">{{ t('rooms.title') }}</h1>
        <div class="rooms-header-tools">
          <SettingsMenuButton v-if="agentAuth.authenticated" />
        </div>
      </div>
    </header>

    <main class="rooms-body">
      <div v-if="!agentAuth.initialized" class="rooms-empty">{{ t('common.checkingSession') }}</div>

      <div v-else-if="!agentAuth.authenticated" class="rooms-pair-wrap">
        <div v-if="joinCode.trim()" class="rooms-invite-banner">
          <div class="invite-banner-head">
            <span class="invite-banner-icon">🎉</span>
            <span class="invite-banner-title">{{ t('rooms.inviteReceived') }}</span>
            <code class="invite-banner-code">{{ joinCode.trim() }}</code>
          </div>
          <p class="invite-banner-desc">
            {{ t('rooms.inviteDesc') }}
          </p>
        </div>
        <p v-else class="rooms-pair-tip">{{ t('rooms.pairTip') }}</p>

        <AgentPairCard @paired="onPaired" />

        <section class="rooms-install-card">
          <div class="install-card-head">
            <span class="install-card-title">{{ t('rooms.installTitle') }}</span>
            <span v-if="isInviteMode" class="install-invite-tag">{{ t('rooms.inviteGateTag') }}</span>
          </div>
          <ol class="install-steps-list">
            <li>{{ t('rooms.installStep1') }}</li>
            <li>{{ t('rooms.installStep2') }}</li>
          </ol>

          <div v-if="isInviteMode" class="install-token-box">
            <label class="install-token-label">{{ t('rooms.enrollTokenLabel') }}</label>
            <input
              v-model="enrollToken"
              type="text"
              class="install-token-input"
              :placeholder="t('rooms.enrollTokenPlaceholder')"
              autocomplete="off"
              spellcheck="false"
            />
          </div>

          <div class="install-cmd-box">
            <code class="install-cmd-text">{{ quickInstallCommand }}</code>
            <button type="button" class="btn-copy-install" @click="copyInstallCmd">
              {{ copiedInstall ? t('rooms.copiedCmd') : t('rooms.copyCmd') }}
            </button>
          </div>
          <div class="install-card-footer">
            <button type="button" class="btn-link-guide" @click="router.push('/about')">
              {{ t('rooms.fullGuideLink') }}
            </button>
          </div>
        </section>
      </div>

      <div v-else class="rooms-content">
        <section class="rooms-list-section">
          <div class="list-header">
            <div class="list-title-group">
              <span class="list-title">{{ t('rooms.myRoomsCount', { count: rooms.length }) }}</span>
              <button type="button" class="btn-refresh" @click="loadRooms" :disabled="loading">
                {{ loading ? t('common.refreshing') : t('common.refresh') }}
              </button>
            </div>
            <div class="list-actions">
              <button type="button" class="btn-action-secondary" @click="openActionModal('join')">
                {{ t('rooms.joinRoom') }}
              </button>
              <button type="button" class="btn-action-primary" @click="openActionModal('create')">
                {{ t('rooms.createRoom') }}
              </button>
            </div>
          </div>

          <div v-if="loading && rooms.length === 0" class="rooms-empty">{{ t('common.loading') }}</div>
          <div v-else-if="rooms.length === 0" class="rooms-empty-card">
            <div class="empty-title">{{ t('rooms.emptyTitle') }}</div>
            <p class="empty-desc">{{ t('rooms.emptyDesc') }}</p>
            <div class="empty-actions">
              <button type="button" class="btn-primary" @click="openActionModal('create')">
                {{ t('rooms.emptyCreateBtn') }}
              </button>
              <button type="button" class="btn-secondary" @click="openActionModal('join')">
                {{ t('rooms.emptyJoinBtn') }}
              </button>
            </div>
          </div>

          <div v-else class="rooms-list">
            <button
              v-for="item in rooms"
              :key="item.room.id"
              type="button"
              class="room-list-card"
              @click="router.push(`/rooms/${item.room.id}`)"
            >
              <div class="room-card-top">
                <span class="room-card-name">{{ item.room.name }}</span>
                <span class="room-invite-badge">{{ item.room.inviteCode }}</span>
              </div>
              <div class="room-card-meta">
                <span>{{ t('rooms.membersCount', { count: item.memberCount }) }}</span>
                <span>·</span>
                <span>{{ t('rooms.agentsOnline', { online: item.onlineAgentCount, total: item.agentCount }) }}</span>
                <span v-if="item.runningCount > 0" class="room-running-pill">
                  {{ t('rooms.runningCount', { count: item.runningCount }) }}
                </span>
              </div>
              <div v-if="item.lastMessage" class="room-last-msg">
                <strong>{{ formatRoomSenderName(item.lastMessage.senderName) }}{{ formatRoomSenderColon() }}</strong>
                <span>{{ formatRoomMessageContent(item.lastMessage) || formatRoomMessageError(item.lastMessage.error) || t('rooms.processingFallback') }}</span>
              </div>
            </button>
          </div>
        </section>
      </div>
    </main>

    <!-- 创建 / 加入群聊弹窗（移动端底部抽屉，桌面端居中卡片） -->
    <Transition name="rooms-sheet">
      <div
        v-if="actionModalMode"
        class="rooms-sheet-backdrop"
        @click.self="closeActionModal"
      >
        <section class="rooms-sheet-panel" role="dialog" aria-modal="true" :aria-label="actionModalMode === 'create' ? t('rooms.createModalAria') : t('rooms.joinModalAria')">
          <div class="rooms-sheet-grabber"></div>
          <div class="rooms-sheet-head">
            <div class="rooms-sheet-tabs" role="tablist">
              <button
                type="button"
                role="tab"
                class="rooms-sheet-tab"
                :class="{ 'is-active': actionModalMode === 'create' }"
                :aria-selected="actionModalMode === 'create'"
                @click="actionModalMode = 'create'"
              >
                {{ t('rooms.createTab') }}
              </button>
              <button
                type="button"
                role="tab"
                class="rooms-sheet-tab"
                :class="{ 'is-active': actionModalMode === 'join' }"
                :aria-selected="actionModalMode === 'join'"
                @click="actionModalMode = 'join'"
              >
                {{ t('rooms.joinTab') }}
              </button>
            </div>
            <button type="button" class="rooms-sheet-close" :aria-label="t('common.close')" @click="closeActionModal">×</button>
          </div>

          <form v-if="actionModalMode === 'create'" class="rooms-sheet-form" @submit.prevent="handleCreate">
            <p class="card-desc">{{ t('rooms.createDesc') }}</p>
            <label class="form-field">
              <span class="field-label">{{ t('rooms.nameLabel') }}</span>
              <input
                ref="createInputRef"
                v-model="createName"
                type="text"
                class="room-input"
                :placeholder="t('rooms.namePlaceholder')"
                maxlength="60"
              />
            </label>
            <label class="form-field">
              <span class="field-label">{{ t('rooms.nicknameLabel') }}</span>
              <input
                v-model="createDisplayName"
                type="text"
                class="room-input"
                :placeholder="t('rooms.createNicknamePlaceholder')"
                maxlength="32"
              />
            </label>
            <div class="sheet-actions">
              <button type="button" class="btn-cancel" @click="closeActionModal">{{ t('common.cancel') }}</button>
              <button type="submit" class="btn-primary" :disabled="submitting || !createName.trim()">
                {{ submitting ? t('rooms.creating') : t('rooms.createTab') }}
              </button>
            </div>
          </form>

          <form v-else class="rooms-sheet-form" @submit.prevent="handleJoin">
            <p class="card-desc">{{ t('rooms.joinDesc') }}</p>
            <label class="form-field">
              <span class="field-label">{{ t('rooms.inviteCodeLabel') }}</span>
              <input
                ref="joinInputRef"
                v-model="joinCode"
                type="text"
                class="room-input"
                :placeholder="t('rooms.inviteCodePlaceholder')"
                maxlength="32"
              />
            </label>
            <label class="form-field">
              <span class="field-label">{{ t('rooms.nicknameLabel') }}</span>
              <input
                v-model="joinDisplayName"
                type="text"
                class="room-input"
                :placeholder="t('rooms.joinNicknamePlaceholder')"
                maxlength="32"
              />
            </label>
            <div class="sheet-actions">
              <button type="button" class="btn-cancel" @click="closeActionModal">{{ t('common.cancel') }}</button>
              <button type="submit" class="btn-primary" :disabled="submitting || !joinCode.trim()">
                {{ submitting ? t('rooms.joining') : t('rooms.joinTab') }}
              </button>
            </div>
          </form>
        </section>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { createRoom, getRooms, joinRoom, type RoomSummary } from '@agent/api/rooms'
import { buildInstallCommand } from '@agent/utils/installCommand'
import { clearPendingRoomJoin, getPendingRoomJoin, normalizeRoomJoinCode, savePendingRoomJoin } from '@agent/utils/pendingRoomJoin'
import { toast } from '@agent/utils/toast'
import SettingsMenuButton from '@agent/components/common/SettingsMenuButton.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'
import WorkspaceModeSwitcher from '@agent/components/common/WorkspaceModeSwitcher.vue'
import { t } from '@agent/i18n'
import { formatRoomMessageContent, formatRoomMessageError, formatRoomSenderColon, formatRoomSenderName } from '@agent/utils/roomI18n'

type ActionModalMode = 'create' | 'join' | null

const router = useRouter()
const route = useRoute()
const agentAuth = useAgentAuthStore()

const rooms = ref<RoomSummary[]>([])
const loading = ref(false)
const submitting = ref(false)
const actionModalMode = ref<ActionModalMode>(null)

const createName = ref('')
const createDisplayName = ref('')
const initialJoinFromQuery = normalizeRoomJoinCode(typeof route.query.join === 'string' ? route.query.join : '')
if (initialJoinFromQuery) {
  savePendingRoomJoin(initialJoinFromQuery)
}
const joinCode = ref(initialJoinFromQuery || getPendingRoomJoin())
const joinDisplayName = ref('')
const enrollToken = ref('')
const copiedInstall = ref(false)

const isInviteMode = computed(() => agentAuth.enrollMode === 'invite')
const quickInstallCommand = computed(() =>
  buildInstallCommand({
    enrollToken: enrollToken.value,
    enrollMode: agentAuth.enrollMode,
    daemon: true
  })
)

const createInputRef = ref<HTMLInputElement | null>(null)
const joinInputRef = ref<HTMLInputElement | null>(null)

function openActionModal(mode: 'create' | 'join') {
  actionModalMode.value = mode
}

function closeActionModal() {
  if (submitting.value) return
  actionModalMode.value = null
}

async function copyInstallCmd() {
  const text = quickInstallCommand.value
  try {
    if (navigator?.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    copiedInstall.value = true
    toast.success(t('rooms.copyInstallOk'))
    setTimeout(() => { copiedInstall.value = false }, 2000)
  } catch {
    toast.error(t('common.copyFailed'))
  }
}

watch(actionModalMode, (mode) => {
  if (!mode) return
  nextTick(() => {
    if (mode === 'create') {
      createInputRef.value?.focus()
    } else {
      joinInputRef.value?.focus()
    }
  })
})

function handleWindowKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && actionModalMode.value) {
    closeActionModal()
  }
}

async function loadRooms() {
  if (!agentAuth.authenticated) return
  loading.value = true
  try {
    const res = await getRooms()
    rooms.value = res.rooms || []
  } catch (e: any) {
    toast.error(e?.message || t('rooms.loadFail'))
  } finally {
    loading.value = false
  }
}

async function handleCreate() {
  if (!createName.value.trim() || submitting.value) return
  submitting.value = true
  try {
    const snap = await createRoom(createName.value.trim(), createDisplayName.value.trim() || undefined)
    actionModalMode.value = null
    toast.success(t('rooms.createdToast'))
    router.push(`/rooms/${snap.room.id}`)
  } catch (e: any) {
    toast.error(e?.message || t('rooms.createFail'))
  } finally {
    submitting.value = false
  }
}

async function handleJoin() {
  if (!joinCode.value.trim() || submitting.value) return
  submitting.value = true
  try {
    const snap = await joinRoom(joinCode.value.trim(), joinDisplayName.value.trim() || undefined)
    clearPendingRoomJoin()
    actionModalMode.value = null
    toast.success(t('rooms.joinedToast', { name: snap.room.name }))
    router.push(`/rooms/${snap.room.id}`)
  } catch (e: any) {
    toast.error(e?.message || t('rooms.joinFail'))
  } finally {
    submitting.value = false
  }
}

async function onPaired() {
  await agentAuth.ensureSession(true)
  await loadRooms()
  if (joinCode.value.trim()) {
    openActionModal('join')
  }
}

onMounted(async () => {
  window.addEventListener('keydown', handleWindowKeydown)
  await agentAuth.ensureSession()
  if (agentAuth.authenticated) {
    await loadRooms()
    if (joinCode.value.trim()) {
      openActionModal('join')
    }
  }
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleWindowKeydown)
})
</script>

<style scoped>
.rooms-page {
  min-height: 100vh;
  width: 100%;
  max-width: 100vw;
  overflow-x: hidden;
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
  display: flex;
  flex-direction: column;
}

.rooms-header {
  position: sticky;
  top: 0;
  z-index: 20;
  background: rgba(var(--agent-surface-rgb, 255, 255, 255), 0.88);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border-bottom: 1px solid var(--agent-border, #e4e4e7);
}

.rooms-header-inner {
  position: relative;
  max-width: 880px;
  margin: 0 auto;
  padding: 10px 16px;
  min-height: 36px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.rooms-title {
  position: absolute;
  left: 50%;
  transform: translateX(-50%);
  max-width: calc(100% - 170px);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  pointer-events: none;
}

.rooms-header-tools {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.rooms-body {
  flex: 1;
  width: 100%;
  max-width: 880px;
  margin: 0 auto;
  padding: 20px 16px 40px;
  box-sizing: border-box;
}

.rooms-pair-wrap {
  max-width: 460px;
  margin: 20px auto;
}

.rooms-pair-tip {
  text-align: center;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
  margin-bottom: 14px;
}

.list-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}

.list-title-group {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.list-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--agent-text, #111827);
}

.btn-refresh {
  border: none;
  background: transparent;
  color: var(--theme-primary, #4f46e5);
  font-size: 12.5px;
  padding: 2px 4px;
  cursor: pointer;
}

.list-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.btn-action-primary,
.btn-action-secondary {
  border-radius: var(--agent-radius-pill, 999px);
  padding: 6px 13px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.btn-action-primary {
  border: 1px solid transparent;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
}

.btn-action-primary:hover {
  background: var(--agent-cta-bg-hover, #27272a);
}

.btn-action-secondary {
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #18181b);
}

.btn-action-secondary:hover {
  border-color: var(--agent-border-strong, #d4d4d8);
  background: var(--agent-soft, #f1f2f4);
}

.rooms-empty-card {
  background: var(--agent-surface, #ffffff);
  border: 1px dashed var(--agent-border, #d1d5db);
  border-radius: 16px;
  padding: 36px 20px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}

.empty-title {
  font-size: 15px;
  font-weight: 600;
}

.empty-desc {
  margin: 0;
  max-width: 420px;
  font-size: 13px;
  line-height: 1.5;
  color: var(--agent-text-muted, #6b7280);
}

.empty-actions {
  margin-top: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  flex-wrap: wrap;
}

.rooms-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.room-list-card {
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
  overflow: hidden;
  text-align: left;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e4e4e7);
  border-radius: var(--agent-radius-md, 12px);
  padding: 14px 16px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 6px;
  color: inherit;
  font: inherit;
  -webkit-appearance: none;
  appearance: none;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.room-list-card:hover {
  border-color: var(--agent-border-strong, #d4d4d8);
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.05);
}

.room-card-top {
  width: 100%;
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.room-card-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 15px;
  font-weight: 600;
}

.room-invite-badge {
  flex-shrink: 0;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  padding: 2px 8px;
  border-radius: var(--agent-radius-pill, 999px);
  background: var(--agent-soft, #f1f2f4);
  color: var(--agent-text-muted, #71717a);
}

.room-card-meta {
  width: 100%;
  min-width: 0;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.room-running-pill {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--agent-blue-surface, #dbeafe);
  color: var(--agent-blue-text, #1d4ed8);
  font-weight: 600;
}

.room-last-msg {
  display: block;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
  font-size: 12.5px;
  line-height: 1.45;
  color: var(--agent-text-secondary, #4b5563);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rooms-empty {
  text-align: center;
  padding: 40px 16px;
  font-size: 13.5px;
  color: var(--agent-text-muted, #6b7280);
}

.rooms-sheet-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(15, 23, 42, 0.42);
  display: flex;
  align-items: flex-end;
  justify-content: center;
}

.rooms-sheet-panel {
  width: 100%;
  max-width: 480px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  border-radius: 20px 20px 0 0;
  padding: 10px 18px calc(18px + env(safe-area-inset-bottom, 0px));
  box-shadow: 0 -10px 30px rgba(15, 23, 42, 0.16);
  box-sizing: border-box;
}

.rooms-sheet-grabber {
  width: 36px;
  height: 4px;
  border-radius: 999px;
  background: var(--agent-border, #d1d5db);
  margin: 0 auto 12px;
}

.rooms-sheet-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 14px;
}

.rooms-sheet-tabs {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--agent-soft, #f3f4f6);
  border: 1px solid var(--agent-border, #e5e7eb);
  gap: 4px;
}

.rooms-sheet-tab {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  padding: 6px 14px;
  border-radius: 7px;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.rooms-sheet-tab.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.06);
}

.rooms-sheet-close {
  border: none;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
  width: 28px;
  height: 28px;
  border-radius: 999px;
  font-size: 18px;
  line-height: 1;
  cursor: pointer;
}

.rooms-sheet-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.card-desc {
  margin: 0;
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
  line-height: 1.45;
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.field-label {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--agent-text-secondary, #4b5563);
}

.room-input {
  width: 100%;
  box-sizing: border-box;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
  border-radius: 10px;
  padding: 10px 12px;
  font-size: 13.5px;
  outline: none;
}

.room-input:focus {
  border-color: var(--theme-primary, #4f46e5);
}

.sheet-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 4px;
}

.btn-primary,
.btn-secondary,
.btn-cancel {
  border-radius: var(--agent-radius-sm, 8px);
  padding: 9px 16px;
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.btn-primary {
  border: none;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
}

.btn-primary:hover:not(:disabled) {
  background: var(--agent-cta-bg-hover, #27272a);
}

.btn-secondary {
  background: var(--agent-soft, #f1f2f4);
  color: var(--agent-text, #18181b);
  border: 1px solid var(--agent-border, #e4e4e7);
}

.btn-cancel {
  border: 1px solid var(--agent-border, #e4e4e7);
  background: transparent;
  color: var(--agent-text-muted, #71717a);
}

.btn-primary:disabled,
.btn-secondary:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.rooms-sheet-enter-active,
.rooms-sheet-leave-active {
  transition: opacity 0.2s ease;
}

.rooms-sheet-enter-active .rooms-sheet-panel,
.rooms-sheet-leave-active .rooms-sheet-panel {
  transition: transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}

.rooms-sheet-enter-from,
.rooms-sheet-leave-to {
  opacity: 0;
}

.rooms-sheet-enter-from .rooms-sheet-panel,
.rooms-sheet-leave-to .rooms-sheet-panel {
  transform: translateY(100%);
}

@media (min-width: 640px) {
  .rooms-sheet-backdrop {
    align-items: center;
    padding: 20px;
  }
  .rooms-sheet-panel {
    border-radius: 18px;
    padding: 18px 20px 20px;
    box-shadow: 0 20px 50px rgba(15, 23, 42, 0.22);
  }
  .rooms-sheet-grabber {
    display: none;
  }
  .rooms-sheet-enter-from .rooms-sheet-panel,
  .rooms-sheet-leave-to .rooms-sheet-panel {
    transform: translateY(16px) scale(0.98);
  }
}

.rooms-invite-banner {
  margin-bottom: 14px;
  padding: 14px 16px;
  border-radius: 14px;
  background: var(--agent-blue-surface, #eff6ff);
  border: 1px solid var(--agent-blue-border, #bfdbfe);
}

.invite-banner-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 6px;
}

.invite-banner-icon {
  font-size: 16px;
}

.invite-banner-title {
  font-size: 14px;
  font-weight: 700;
  color: var(--agent-blue-text, #1d4ed8);
}

.invite-banner-code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12.5px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 6px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-blue-text, #1d4ed8);
  border: 1px solid var(--agent-blue-border, #93c5fd);
}

.invite-banner-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--agent-text-secondary, #334155);
}

.rooms-install-card {
  margin-top: 16px;
  padding: 16px;
  border-radius: 16px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.install-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.install-card-title {
  font-size: 14px;
  font-weight: 700;
  color: var(--agent-text, #111827);
}

.install-invite-tag {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--agent-amber-surface, #fffbeb);
  color: var(--agent-amber-text, #92400e);
  border: 1px solid var(--agent-amber-border, #fcd34d);
}

.install-steps-list {
  margin: 0;
  padding-left: 18px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--agent-text-secondary, #4b5563);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.install-token-box {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.install-token-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-amber-text, #92400e);
}

.install-token-input {
  width: 100%;
  box-sizing: border-box;
  padding: 8px 10px;
  border-radius: var(--agent-radius-sm, 8px);
  border: 1px solid var(--agent-amber-border, #fcd34d);
  background: var(--agent-canvas, #f7f7f8);
  color: var(--agent-text, #18181b);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  outline: none;
}

.install-token-input:focus {
  border-color: var(--theme-primary, #2563eb);
}

.install-cmd-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 11px;
  border-radius: var(--agent-radius-sm, 8px);
  background: #0f172a;
  border: 1px solid #1e293b;
}

.install-cmd-text {
  flex: 1;
  min-width: 0;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  line-height: 1.45;
  color: #38bdf8;
  word-break: break-all;
}

.btn-copy-install {
  flex-shrink: 0;
  border: 1px solid #475569;
  background: #1e293b;
  color: #f8fafc;
  border-radius: 6px;
  padding: 5px 10px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.btn-copy-install:hover {
  background: #334155;
}

.install-card-footer {
  display: flex;
  justify-content: flex-end;
}

.btn-link-guide {
  border: none;
  background: transparent;
  color: var(--theme-primary, #4f46e5);
  font-size: 12.5px;
  font-weight: 600;
  padding: 2px 0;
  cursor: pointer;
}

.btn-link-guide:hover {
  text-decoration: underline;
}
</style>
