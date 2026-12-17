<template>
  <div class="rooms-page">
    <header class="rooms-header">
      <div class="rooms-header-inner">
        <button type="button" class="btn-back-home" @click="router.push('/')">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="15 18 9 12 15 6"></polyline>
          </svg>
          <span>控制台</span>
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
        <section class="rooms-actions-grid">
          <form class="room-action-card" @submit.prevent="handleCreate">
            <div class="card-title">创建协作群聊</div>
            <p class="card-desc">拉研发、测试、产品各自电脑上的 Agent 进群，直接 @ 对方提问。</p>
            <input
              v-model="createName"
              type="text"
              class="room-input"
              placeholder="群聊名称（如：订单重构联调群）"
              maxlength="60"
            />
            <input
              v-model="createDisplayName"
              type="text"
              class="room-input"
              placeholder="你的群内昵称（如：研发A，可选）"
              maxlength="32"
            />
            <button type="submit" class="btn-primary" :disabled="submitting || !createName.trim()">
              {{ submitting ? '创建中...' : '创建群聊' }}
            </button>
          </form>

          <form class="room-action-card" @submit.prevent="handleJoin">
            <div class="card-title">加入已有群聊</div>
            <p class="card-desc">输入队友分享的邀请码，加入后即可挂载自己本机的 Agent。</p>
            <input
              v-model="joinCode"
              type="text"
              class="room-input"
              placeholder="邀请码（如：ABCD-2345）"
              maxlength="32"
            />
            <input
              v-model="joinDisplayName"
              type="text"
              class="room-input"
              placeholder="你的群内昵称（如：测试B，可选）"
              maxlength="32"
            />
            <button type="submit" class="btn-secondary" :disabled="submitting || !joinCode.trim()">
              {{ submitting ? '加入中...' : '加入群聊' }}
            </button>
          </form>
        </section>

        <section class="rooms-list-section">
          <div class="list-header">
            <span>我的群聊 ({{ rooms.length }})</span>
            <button type="button" class="btn-refresh" @click="loadRooms" :disabled="loading">
              {{ loading ? '刷新中...' : '刷新' }}
            </button>
          </div>

          <div v-if="loading && rooms.length === 0" class="rooms-empty">加载中...</div>
          <div v-else-if="rooms.length === 0" class="rooms-empty">
            还没有加入任何群聊，先创建一个并把邀请码发给队友吧。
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
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { createRoom, getRooms, joinRoom, type RoomSummary } from '@agent/api/rooms'
import { toast } from '@agent/utils/toast'
import AgentThemeToggle from '@agent/components/common/AgentThemeToggle.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'

const router = useRouter()
const route = useRoute()
const agentAuth = useAgentAuthStore()

const rooms = ref<RoomSummary[]>([])
const loading = ref(false)
const submitting = ref(false)

const createName = ref('')
const createDisplayName = ref('')
const joinCode = ref(typeof route.query.join === 'string' ? route.query.join : '')
const joinDisplayName = ref('')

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
}

onMounted(async () => {
  await agentAuth.ensureSession()
  if (agentAuth.authenticated) {
    await loadRooms()
  }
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
  gap: 4px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
  border-radius: 999px;
  padding: 6px 12px;
  font-size: 13px;
  cursor: pointer;
}

.btn-back-home svg {
  width: 15px;
  height: 15px;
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

.rooms-actions-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 14px;
  margin-bottom: 24px;
}

.room-action-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.card-title {
  font-size: 15px;
  font-weight: 600;
}

.card-desc {
  margin: 0;
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
  line-height: 1.45;
}

.room-input {
  width: 100%;
  box-sizing: border-box;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
  border-radius: 10px;
  padding: 9px 12px;
  font-size: 13.5px;
  outline: none;
}

.room-input:focus {
  border-color: var(--theme-primary, #4f46e5);
}

.btn-primary,
.btn-secondary {
  border: none;
  border-radius: 10px;
  padding: 9px 14px;
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
}

.btn-primary {
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
}

.btn-secondary {
  background: var(--agent-soft, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
  border: 1px solid var(--agent-border, #c7d2fe);
}

.btn-primary:disabled,
.btn-secondary:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.list-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 13px;
  font-weight: 600;
  color: var(--agent-text-muted, #6b7280);
  margin-bottom: 10px;
}

.btn-refresh {
  border: none;
  background: transparent;
  color: var(--theme-primary, #4f46e5);
  font-size: 12.5px;
  cursor: pointer;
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
</style>
