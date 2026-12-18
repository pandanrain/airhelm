<template>
  <div class="rooms-page">
    <header class="rooms-header">
      <div class="rooms-header-inner">
        <button type="button" class="btn-back-home" title="返回控制台" aria-label="返回控制台" @click="router.push('/')">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <rect x="3" y="4" width="18" height="16" rx="3"></rect>
            <polyline points="8 9 11 12 8 15"></polyline>
            <line x1="13" y1="15" x2="16" y2="15"></line>
          </svg>
        </button>
        <h1 class="rooms-title">Agent 群聊</h1>
        <AgentThemeToggle />
      </div>
    </header>

    <main class="rooms-body">
      <div v-if="!agentAuth.initialized" class="rooms-empty">Checking session...</div>

      <div v-else-if="!agentAuth.authenticated" class="rooms-pair-wrap">
        <p class="rooms-pair-tip">请先配对你的本地 Airhelm 设备，再创建或加入多 Agent 群聊。</p>
        <AgentPairCard @paired="onPaired" />
      </div>

      <div v-else class="rooms-content">
        <section class="rooms-list-section">
          <div class="list-header">
            <div class="list-title-group">
              <span class="list-title">我的群聊 ({{ rooms.length }})</span>
              <button type="button" class="btn-refresh" @click="loadRooms" :disabled="loading">
                {{ loading ? '刷新中...' : '刷新' }}
              </button>
            </div>
            <div class="list-actions">
              <button type="button" class="btn-action-secondary" @click="openActionModal('join')">
                加入群聊
              </button>
              <button type="button" class="btn-action-primary" @click="openActionModal('create')">
                + 创建群聊
              </button>
            </div>
          </div>

          <div v-if="loading && rooms.length === 0" class="rooms-empty">加载中...</div>
          <div v-else-if="rooms.length === 0" class="rooms-empty-card">
            <div class="empty-title">还没有加入任何协作群聊</div>
            <p class="empty-desc">拉研发、测试、产品各自电脑上的 Agent 进群，直接 @ 对方提问；或输入队友分享的邀请码加入。</p>
            <div class="empty-actions">
              <button type="button" class="btn-primary" @click="openActionModal('create')">
                + 创建协作群聊
              </button>
              <button type="button" class="btn-secondary" @click="openActionModal('join')">
                输入邀请码加入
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
                <span>{{ item.memberCount }} 位成员</span>
                <span>·</span>
                <span>{{ item.onlineAgentCount }}/{{ item.agentCount }} Agent 在线</span>
                <span v-if="item.runningCount > 0" class="room-running-pill">
                  {{ item.runningCount }} 处理中
                </span>
              </div>
              <div v-if="item.lastMessage" class="room-last-msg">
                <strong>{{ item.lastMessage.senderName }}：</strong>
                <span>{{ item.lastMessage.content || item.lastMessage.error || '正在处理...' }}</span>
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
        <section class="rooms-sheet-panel" role="dialog" aria-modal="true" :aria-label="actionModalMode === 'create' ? '创建协作群聊' : '加入已有群聊'">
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
                创建群聊
              </button>
              <button
                type="button"
                role="tab"
                class="rooms-sheet-tab"
                :class="{ 'is-active': actionModalMode === 'join' }"
                :aria-selected="actionModalMode === 'join'"
                @click="actionModalMode = 'join'"
              >
                加入群聊
              </button>
            </div>
            <button type="button" class="rooms-sheet-close" aria-label="关闭" @click="closeActionModal">×</button>
          </div>

          <form v-if="actionModalMode === 'create'" class="rooms-sheet-form" @submit.prevent="handleCreate">
            <p class="card-desc">拉研发、测试、产品各自电脑上的 Agent 进群，直接 @ 对方提问。</p>
            <label class="form-field">
              <span class="field-label">群聊名称</span>
              <input
                ref="createInputRef"
                v-model="createName"
                type="text"
                class="room-input"
                placeholder="例如：订单重构联调群"
                maxlength="60"
              />
            </label>
            <label class="form-field">
              <span class="field-label">你的群内昵称（可选）</span>
              <input
                v-model="createDisplayName"
                type="text"
                class="room-input"
                placeholder="例如：研发A（留空使用设备默认名称）"
                maxlength="32"
              />
            </label>
            <div class="sheet-actions">
              <button type="button" class="btn-cancel" @click="closeActionModal">取消</button>
              <button type="submit" class="btn-primary" :disabled="submitting || !createName.trim()">
                {{ submitting ? '创建中...' : '创建群聊' }}
              </button>
            </div>
          </form>

          <form v-else class="rooms-sheet-form" @submit.prevent="handleJoin">
            <p class="card-desc">输入队友分享的邀请码，加入后即可挂载自己本机的 Agent。</p>
            <label class="form-field">
              <span class="field-label">邀请码</span>
              <input
                ref="joinInputRef"
                v-model="joinCode"
                type="text"
                class="room-input"
                placeholder="例如：ABCD-2345"
                maxlength="32"
              />
            </label>
            <label class="form-field">
              <span class="field-label">你的群内昵称（可选）</span>
              <input
                v-model="joinDisplayName"
                type="text"
                class="room-input"
                placeholder="例如：测试B（留空使用设备默认名称）"
                maxlength="32"
              />
            </label>
            <div class="sheet-actions">
              <button type="button" class="btn-cancel" @click="closeActionModal">取消</button>
              <button type="submit" class="btn-primary" :disabled="submitting || !joinCode.trim()">
                {{ submitting ? '加入中...' : '加入群聊' }}
              </button>
            </div>
          </form>
        </section>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { createRoom, getRooms, joinRoom, type RoomSummary } from '@agent/api/rooms'
import { toast } from '@agent/utils/toast'
import AgentThemeToggle from '@agent/components/common/AgentThemeToggle.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'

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
const joinCode = ref(typeof route.query.join === 'string' ? route.query.join : '')
const joinDisplayName = ref('')

const createInputRef = ref<HTMLInputElement | null>(null)
const joinInputRef = ref<HTMLInputElement | null>(null)

function openActionModal(mode: 'create' | 'join') {
  actionModalMode.value = mode
}

function closeActionModal() {
  if (submitting.value) return
  actionModalMode.value = null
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
    toast.error(e?.message || '加载群聊列表失败')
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
    toast.success('群聊已创建')
    router.push(`/rooms/${snap.room.id}`)
  } catch (e: any) {
    toast.error(e?.message || '创建群聊失败')
  } finally {
    submitting.value = false
  }
}

async function handleJoin() {
  if (!joinCode.value.trim() || submitting.value) return
  submitting.value = true
  try {
    const snap = await joinRoom(joinCode.value.trim(), joinDisplayName.value.trim() || undefined)
    actionModalMode.value = null
    toast.success(`已加入「${snap.room.name}」`)
    router.push(`/rooms/${snap.room.id}`)
  } catch (e: any) {
    toast.error(e?.message || '加入群聊失败')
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
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
  display: flex;
  flex-direction: column;
}

.rooms-header {
  position: sticky;
  top: 0;
  z-index: 20;
  background: var(--agent-surface, #ffffff);
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
}

.rooms-header-inner {
  max-width: 880px;
  margin: 0 auto;
  padding: 12px 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.btn-back-home {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--agent-text-secondary, #4b5563);
  border-radius: 8px;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
}

.btn-back-home:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.btn-back-home svg {
  width: 20px;
  height: 20px;
}

.rooms-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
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
  border-radius: 999px;
  padding: 6px 13px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: opacity 0.15s ease, border-color 0.15s ease;
}

.btn-action-primary {
  border: 1px solid transparent;
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
}

.btn-action-secondary {
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
}

.btn-action-secondary:hover {
  border-color: var(--theme-primary, #4f46e5);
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
  text-align: left;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  padding: 14px 16px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
  color: inherit;
}

.room-list-card:hover {
  border-color: var(--theme-primary, #4f46e5);
}

.room-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.room-card-name {
  font-size: 15px;
  font-weight: 600;
}

.room-invite-badge {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
}

.room-card-meta {
  display: flex;
  align-items: center;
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
  font-size: 12.5px;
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
  border-radius: 10px;
  padding: 9px 16px;
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
}

.btn-primary {
  border: none;
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
}

.btn-secondary {
  background: var(--agent-soft, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
  border: 1px solid var(--agent-border, #c7d2fe);
}

.btn-cancel {
  border: 1px solid var(--agent-border, #e5e7eb);
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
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
</style>
