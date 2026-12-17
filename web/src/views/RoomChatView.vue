<template>
  <div class="room-chat-page">
    <header class="rc-header">
      <div class="rc-header-inner">
        <button type="button" class="rc-icon-btn" @click="router.push('/rooms')" title="返回群聊列表">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="15 18 9 12 15 6"></polyline>
          </svg>
        </button>

        <div class="rc-title-block">
          <div class="rc-title">{{ snapshot?.room.name || '群聊加载中...' }}</div>
          <div v-if="snapshot" class="rc-subtitle">
            <span>{{ snapshot.members.length }} 人</span>
            <span>·</span>
            <span>{{ onlineAgentsCount }}/{{ snapshot.agents.length }} Agent 在线</span>
          </div>
        </div>

        <div class="rc-header-actions">
          <button
            v-if="snapshot"
            type="button"
            class="rc-pill-btn"
            title="复制群聊邀请码和链接"
            @click="copyInviteLink"
          >
            邀请码: {{ snapshot.room.inviteCode }}
          </button>
          <button
            type="button"
            class="rc-pill-btn is-primary"
            @click="openManageDrawer"
          >
            Agent & 成员 ({{ snapshot?.agents.length || 0 }})
          </button>
          <AgentThemeToggle />
        </div>
      </div>

      <!-- 快捷 @Agent 状态条 -->
      <div v-if="snapshot && snapshot.agents.length > 0" class="rc-agent-bar">
        <button
          v-for="ag in snapshot.agents"
          :key="ag.id"
          type="button"
          class="rc-agent-chip"
          :class="{ 'is-online': ag.online, 'is-mine': ag.ownerSessionId === snapshot.mySessionId }"
          :title="`${ag.ownerName || '成员'} · ${ag.engine}${ag.repoName ? ' · ' + ag.repoName : ''} · 权限 ${ag.approvalMode}`"
          @click="insertMention(ag.mentionName)"
        >
          <span class="rc-dot"></span>
          <span class="rc-mention">@{{ ag.mentionName }}</span>
          <span class="rc-mode-tag">{{ modeShortLabel(ag.approvalMode) }}</span>
        </button>
        <button
          type="button"
          class="rc-agent-chip is-all"
          title="@all 同时向群内所有在线 Agent 提问"
          @click="insertMention('all')"
        >
          <span>@all</span>
        </button>
      </div>
    </header>

    <div v-if="!agentAuth.initialized" class="rc-center-msg">Checking session...</div>
    <div v-else-if="!agentAuth.authenticated" class="rc-pair-wrap">
      <AgentPairCard @paired="onPaired" />
    </div>
    <div v-else-if="loadError" class="rc-center-msg is-error">{{ loadError }}</div>

    <template v-else-if="snapshot">
      <!-- 群聊消息时间线（仅展示最终回调结果，不展示中间思考与工具细节） -->
      <main ref="messagesScrollRef" class="rc-messages-scroll">
        <div class="rc-messages-inner">
          <div v-if="snapshot.agents.length === 0" class="rc-onboard-banner">
            <div>群里还没有接入任何 Agent。点右上角「Agent & 成员」把你电脑上的 Agent 接入群聊即可开始 @ 问答。</div>
            <button type="button" class="rc-onboard-btn" @click="openManageDrawer">立即接入我的 Agent</button>
          </div>

          <div v-for="msg in snapshot.messages" :key="msg.id" class="rc-msg-row" :class="rowClass(msg)">
            <div v-if="msg.kind === 'system'" class="rc-system-pill">
              {{ msg.content }}
            </div>

            <div v-else-if="msg.kind === 'user'" class="rc-user-bubble-wrap">
              <div class="rc-sender-meta is-right">
                <span>{{ msg.senderName }}</span>
                <span class="rc-time">{{ formatTime(msg.createdAt) }}</span>
              </div>
              <div class="rc-user-bubble">{{ msg.content }}</div>
            </div>

            <div v-else class="rc-agent-bubble-wrap">
              <div class="rc-sender-meta">
                <span class="rc-agent-badge">{{ msg.senderName }}</span>
                <span v-if="msg.senderEngine" class="rc-engine-pill">{{ msg.senderEngine }}</span>
                <span class="rc-time">{{ formatTime(msg.createdAt) }}</span>
              </div>

              <div class="rc-agent-card" :class="`is-${msg.status || 'completed'}`">
                <div v-if="msg.status === 'pending' || msg.status === 'running'" class="rc-status-line">
                  <span class="rc-spinner"></span>
                  <span>{{ msg.status === 'pending' ? '已派发至对方设备，等待启动…' : '正在本机分析并整理回答…' }}</span>
                </div>
                <div v-else-if="msg.status === 'waiting_approval'" class="rc-status-line is-approval">
                  <span>🛡️ 该操作触发权限门控，等待设备主人确认后继续…</span>
                </div>
                <div v-else-if="msg.status === 'failed'" class="rc-status-line is-failed">
                  <span>⚠️ {{ msg.error || '执行失败' }}</span>
                </div>
                <div
                  v-else
                  class="rc-markdown-body"
                  v-html="renderMarkdown(msg.content)"
                ></div>
              </div>
            </div>
          </div>
        </div>
      </main>

      <!-- 底部 @mention 输入区 -->
      <footer class="rc-composer-wrap">
        <div class="rc-composer-inner">
          <div v-if="showMentionMenu && filteredMentionAgents.length > 0" class="rc-mention-popup">
            <button
              v-for="(ag, idx) in filteredMentionAgents"
              :key="ag.id"
              type="button"
              class="rc-mention-option"
              :class="{ 'is-active': idx === mentionMenuIndex }"
              @mousedown.prevent="applyMentionAutocomplete(ag.mentionName)"
            >
              <span class="rc-dot" :class="{ 'is-online': ag.online }"></span>
              <span class="rc-opt-name">@{{ ag.mentionName }}</span>
              <span class="rc-opt-meta">{{ ag.ownerName }} · {{ ag.engine }} · {{ ag.approvalMode }}</span>
            </button>
          </div>

          <textarea
            ref="composerRef"
            v-model="draft"
            rows="2"
            class="rc-textarea"
            placeholder="输入消息，使用 @Agent名称 点名对方电脑上的 Agent 回答（Enter 发送，Shift+Enter 换行）"
            @input="handleDraftInput"
            @keydown="handleComposerKeydown"
          ></textarea>
          <button
            type="button"
            class="rc-send-btn"
            :disabled="sending || !draft.trim()"
            @click="handleSend"
          >
            {{ sending ? '发送中' : '发送' }}
          </button>
        </div>
      </footer>
    </template>

    <!-- 群成员、Agent 挂载与个人权限配置抽屉 -->
    <div v-if="showManageDrawer && snapshot" class="rc-drawer-backdrop" @click.self="showManageDrawer = false">
      <div class="rc-drawer">
        <div class="rc-drawer-head">
          <h2>群成员与 Agent 管理</h2>
          <button type="button" class="rc-close-btn" @click="showManageDrawer = false">✕</button>
        </div>

        <div class="rc-drawer-body">
          <section class="rc-drawer-section">
            <div class="rc-sec-title">群成员 ({{ snapshot.members.length }})</div>
            <div class="rc-members-chips">
              <span v-for="m in snapshot.members" :key="m.sessionId" class="rc-member-chip">
                {{ m.displayName }}
                <small v-if="m.sessionId === snapshot.mySessionId">(我)</small>
              </span>
            </div>
          </section>

          <section class="rc-drawer-section">
            <div class="rc-sec-title">已接入的 Agent ({{ snapshot.agents.length }})</div>
            <div v-if="snapshot.agents.length === 0" class="rc-muted-tip">暂无接入的 Agent</div>
            <div v-for="ag in snapshot.agents" :key="ag.id" class="rc-bound-agent-card">
              <div class="rc-bound-top">
                <div class="rc-bound-id">
                  <span class="rc-dot" :class="{ 'is-online': ag.online }"></span>
                  <strong>@{{ ag.mentionName }}</strong>
                  <span class="rc-engine-pill">{{ ag.engine }}</span>
                  <span v-if="ag.repoName" class="rc-repo-pill">{{ ag.repoName }}</span>
                </div>
                <span class="rc-owner-label">{{ ag.ownerName }} · {{ ag.deviceName || '本机' }}</span>
              </div>

              <!-- 设备主人本人可随时调整自己在当前群聊的权限等级 -->
              <div v-if="ag.ownerSessionId === snapshot.mySessionId" class="rc-owner-controls">
                <label class="rc-inline-field">
                  <span>群内权限</span>
                  <select
                    :value="ag.approvalMode"
                    @change="handleUpdateAgentMode(ag, ($event.target as HTMLSelectElement).value as RoomApprovalMode)"
                  >
                    <option value="read-only">read-only（仅只读分析）</option>
                    <option value="ask">ask（写入需我审批）</option>
                    <option value="auto">auto（自动执行）</option>
                  </select>
                </label>
                <button type="button" class="rc-remove-btn" @click="handleRemoveAgent(ag)">移除</button>
              </div>
              <div v-else class="rc-readonly-perm">
                权限等级：<span>{{ ag.approvalMode }}</span>（仅设备主人可修改）
              </div>
            </div>
          </section>

          <section class="rc-drawer-section">
            <div class="rc-sec-title">接入我的本地 Agent</div>
            <form class="rc-bind-form" @submit.prevent="handleBindAgent">
              <label class="rc-field">
                <span>选择设备</span>
                <select v-model="bindForm.deviceId" @change="loadDeviceCapabilities">
                  <option v-for="d in agentAuth.devices" :key="d.deviceId" :value="d.deviceId">
                    {{ d.name || d.hostname || d.deviceId }} {{ d.online ? '(在线)' : '(离线)' }}
                  </option>
                </select>
              </label>

              <label class="rc-field">
                <span>群内 @名称（唯一）</span>
                <input
                  v-model="bindForm.mentionName"
                  type="text"
                  placeholder="例如：devA、qaB、pmC"
                  maxlength="32"
                />
              </label>

              <label class="rc-field">
                <span>底层引擎</span>
                <select v-model="bindForm.engine">
                  <option v-for="eng in availableEngines" :key="eng.value" :value="eng.value">
                    {{ eng.label }} ({{ eng.value }})
                  </option>
                </select>
              </label>

              <label class="rc-field">
                <span>限定本地仓库（可选，留空为纯问答）</span>
                <select v-model="bindForm.repoName">
                  <option value="">不绑定仓库（纯问答/通用上下文）</option>
                  <option v-for="r in availableRepos" :key="r" :value="r">{{ r }}</option>
                </select>
              </label>

              <label class="rc-field">
                <span>本群权限等级（仅你可更改）</span>
                <select v-model="bindForm.approvalMode">
                  <option value="read-only">read-only（推荐：只读检索与问答）</option>
                  <option value="ask">ask（涉及修改需我在单人控制台确认）</option>
                  <option value="auto">auto（允许群消息直接执行）</option>
                </select>
              </label>

              <button type="submit" class="rc-bind-submit" :disabled="binding || !bindForm.mentionName.trim()">
                {{ binding ? '接入中...' : '接入到当前群聊' }}
              </button>
            </form>
          </section>

          <section class="rc-drawer-section rc-danger-zone">
            <button type="button" class="rc-leave-btn" @click="handleLeaveRoom">退出当前群聊</button>
          </section>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { getAgentEngines, getAgentTasks, type EngineInfo } from '@agent/api/agent'
import {
  bindRoomAgent,
  getRoomDetail,
  leaveRoom,
  removeRoomAgent,
  sendRoomMessage,
  updateRoomAgent,
  type RoomAgent,
  type RoomApprovalMode,
  type RoomMessage,
  type RoomSnapshot
} from '@agent/api/rooms'
import { renderMarkdown } from '@agent/utils/agentChat'
import { toast } from '@agent/utils/toast'
import AgentThemeToggle from '@agent/components/common/AgentThemeToggle.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'

const route = useRoute()
const router = useRouter()
const agentAuth = useAgentAuthStore()

const roomId = computed(() => String(route.params.id || ''))
const snapshot = ref<RoomSnapshot | null>(null)
const loadError = ref('')
const draft = ref('')
const sending = ref(false)
const showManageDrawer = ref(false)
const binding = ref(false)

const messagesScrollRef = ref<HTMLElement | null>(null)
const composerRef = ref<HTMLTextAreaElement | null>(null)

const showMentionMenu = ref(false)
const mentionQuery = ref('')
const mentionMenuIndex = ref(0)

const availableEngines = ref<EngineInfo[]>([
  { label: 'Claude Code', value: 'claude', desc: '', model: '', balance: '', available: true },
  { label: 'OpenAI Codex', value: 'codex', desc: '', model: '', balance: '', available: true },
  { label: 'Antigravity', value: 'antigravity', desc: '', model: '', balance: '', available: true },
  { label: 'DeepSeek', value: 'deepseek', desc: '', model: '', balance: '', available: true },
  { label: 'CodeBuddy', value: 'codebuddy', desc: '', model: '', balance: '', available: true },
])
const availableRepos = ref<string[]>([])

const bindForm = ref({
  deviceId: '',
  mentionName: '',
  engine: 'claude',
  repoName: '',
  approvalMode: 'read-only' as RoomApprovalMode,
})

const onlineAgentsCount = computed(() => (snapshot.value?.agents || []).filter((a) => a.online).length)

const filteredMentionAgents = computed(() => {
  const list = snapshot.value?.agents || []
  const q = mentionQuery.value.toLowerCase()
  if (!q) return list
  return list.filter((a) => a.mentionName.toLowerCase().includes(q) || (a.ownerName || '').toLowerCase().includes(q))
})

let sseSource: EventSource | null = null
let fallbackTimer: any = null

function modeShortLabel(mode: string): string {
  if (mode === 'read-only') return '只读'
  if (mode === 'ask') return '审批'
  return '自动'
}

function rowClass(msg: RoomMessage): string {
  if (msg.kind === 'system') return 'is-system'
  if (msg.kind === 'user') return 'is-user'
  return 'is-agent'
}

function formatTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

function scrollToBottom() {
  nextTick(() => {
    const el = messagesScrollRef.value
    if (el) {
      el.scrollTop = el.scrollHeight
    }
  })
}

async function fetchSnapshot() {
  if (!roomId.value || !agentAuth.authenticated) return
  try {
    const prevCount = snapshot.value?.messages.length || 0
    const next = await getRoomDetail(roomId.value)
    snapshot.value = next
    loadError.value = ''
    if (next.messages.length > prevCount) {
      scrollToBottom()
    }
  } catch (e: any) {
    loadError.value = e?.message || '加载群聊失败'
  }
}

function connectSSE() {
  closeSSE()
  if (!roomId.value || !agentAuth.authenticated || typeof EventSource === 'undefined') return
  const src = new EventSource(`/api/agent/rooms/stream?id=${encodeURIComponent(roomId.value)}`, { withCredentials: true })
  src.addEventListener('snapshot', (ev: MessageEvent) => {
    try {
      const prevCount = snapshot.value?.messages.length || 0
      const parsed = JSON.parse(ev.data) as RoomSnapshot
      snapshot.value = parsed
      loadError.value = ''
      if (parsed.messages.length > prevCount) {
        scrollToBottom()
      }
    } catch {}
  })
  src.onerror = () => {
    // EventSource 会自动重连，同时保留兜底定时刷新
  }
  sseSource = src
}

function closeSSE() {
  if (sseSource) {
    sseSource.close()
    sseSource = null
  }
}

function insertMention(name: string) {
  const token = `@${name} `
  if (!draft.value.endsWith(' ') && draft.value.length > 0) {
    draft.value += ' '
  }
  draft.value += token
  showMentionMenu.value = false
  nextTick(() => composerRef.value?.focus())
}

function handleDraftInput() {
  const el = composerRef.value
  const pos = el?.selectionStart ?? draft.value.length
  const before = draft.value.slice(0, pos)
  const match = before.match(/(?:^|\s)@([\p{L}\p{N}_\-]*)$/u)
  if (match) {
    mentionQuery.value = match[1] || ''
    mentionMenuIndex.value = 0
    showMentionMenu.value = true
  } else {
    showMentionMenu.value = false
  }
}

function applyMentionAutocomplete(mentionName: string) {
  const el = composerRef.value
  const pos = el?.selectionStart ?? draft.value.length
  const before = draft.value.slice(0, pos)
  const after = draft.value.slice(pos)
  const replaced = before.replace(/@[\p{L}\p{N}_\-]*$/u, `@${mentionName} `)
  draft.value = replaced + after
  showMentionMenu.value = false
  nextTick(() => {
    if (composerRef.value) {
      composerRef.value.focus()
      composerRef.value.setSelectionRange(replaced.length, replaced.length)
    }
  })
}

function handleComposerKeydown(e: KeyboardEvent) {
  if (showMentionMenu.value && filteredMentionAgents.value.length > 0) {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      mentionMenuIndex.value = (mentionMenuIndex.value + 1) % filteredMentionAgents.value.length
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      mentionMenuIndex.value = (mentionMenuIndex.value - 1 + filteredMentionAgents.value.length) % filteredMentionAgents.value.length
      return
    }
    if (e.key === 'Enter' || e.key === 'Tab') {
      e.preventDefault()
      const picked = filteredMentionAgents.value[mentionMenuIndex.value]
      if (picked) applyMentionAutocomplete(picked.mentionName)
      return
    }
    if (e.key === 'Escape') {
      showMentionMenu.value = false
      return
    }
  }
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    void handleSend()
  }
}

async function handleSend() {
  const text = draft.value.trim()
  if (!text || sending.value || !roomId.value) return
  sending.value = true
  showMentionMenu.value = false
  try {
    const snap = await sendRoomMessage(roomId.value, text)
    snapshot.value = snap
    draft.value = ''
    scrollToBottom()
  } catch (e: any) {
    toast.error(e?.message || '发送失败')
  } finally {
    sending.value = false
  }
}

async function copyInviteLink() {
  if (!snapshot.value) return
  const code = snapshot.value.room.inviteCode
  const url = `${window.location.origin}/rooms?join=${encodeURIComponent(code)}`
  try {
    await navigator.clipboard.writeText(`加入 Airhelm 群聊「${snapshot.value.room.name}」\n邀请码: ${code}\n链接: ${url}`)
    toast.success('已复制邀请码与链接')
  } catch {
    toast.info(`邀请码：${code}`)
  }
}

async function loadDeviceCapabilities() {
  const devId = bindForm.value.deviceId
  if (!devId) return
  try {
    const [engRes, taskRes] = await Promise.all([
      getAgentEngines(false, undefined, devId),
      getAgentTasks(false, devId),
    ])
    if (engRes.engines?.length) {
      availableEngines.value = engRes.engines.filter((e) => e.available !== false)
      if (!availableEngines.value.some((e) => e.value === bindForm.value.engine) && availableEngines.value[0]) {
        bindForm.value.engine = availableEngines.value[0].value
      }
    }
    availableRepos.value = taskRes.availableRepos || []
  } catch {}
}

function openManageDrawer() {
  if (!bindForm.value.deviceId && agentAuth.devices.length > 0) {
    bindForm.value.deviceId = agentAuth.selectedDeviceId || agentAuth.devices[0].deviceId
  }
  showManageDrawer.value = true
  void loadDeviceCapabilities()
}

async function handleBindAgent() {
  if (!roomId.value || !bindForm.value.deviceId || !bindForm.value.mentionName.trim() || binding.value) return
  binding.value = true
  try {
    const snap = await bindRoomAgent(roomId.value, {
      deviceId: bindForm.value.deviceId,
      mentionName: bindForm.value.mentionName.trim(),
      engine: bindForm.value.engine,
      repoName: bindForm.value.repoName,
      approvalMode: bindForm.value.approvalMode,
    })
    snapshot.value = snap
    bindForm.value.mentionName = ''
    toast.success('已接入群聊')
  } catch (e: any) {
    toast.error(e?.message || '接入失败')
  } finally {
    binding.value = false
  }
}

async function handleUpdateAgentMode(ag: RoomAgent, mode: RoomApprovalMode) {
  if (!roomId.value) return
  try {
    const snap = await updateRoomAgent(roomId.value, { agentId: ag.id, approvalMode: mode })
    snapshot.value = snap
    toast.success(`@${ag.mentionName} 权限已设为 ${mode}`)
  } catch (e: any) {
    toast.error(e?.message || '更新权限失败')
  }
}

async function handleRemoveAgent(ag: RoomAgent) {
  if (!roomId.value) return
  try {
    const snap = await removeRoomAgent(roomId.value, ag.id)
    snapshot.value = snap
    toast.success(`已移除 @${ag.mentionName}`)
  } catch (e: any) {
    toast.error(e?.message || '移除失败')
  }
}

async function handleLeaveRoom() {
  if (!roomId.value) return
  try {
    await leaveRoom(roomId.value)
    toast.success('已退出群聊')
    router.push('/rooms')
  } catch (e: any) {
    toast.error(e?.message || '退出失败')
  }
}

async function onPaired() {
  await agentAuth.ensureSession(true)
  await fetchSnapshot()
  connectSSE()
}

watch(roomId, async () => {
  if (agentAuth.authenticated) {
    await fetchSnapshot()
    connectSSE()
  }
})

onMounted(async () => {
  await agentAuth.ensureSession()
  if (agentAuth.authenticated) {
    await fetchSnapshot()
    scrollToBottom()
    connectSSE()
    fallbackTimer = setInterval(() => {
      if (!sseSource || sseSource.readyState === EventSource.CLOSED) {
        void fetchSnapshot()
      }
    }, 8000)
  }
})

onUnmounted(() => {
  closeSSE()
  if (fallbackTimer) clearInterval(fallbackTimer)
})
</script>

<style scoped>
.room-chat-page {
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
}

.rc-header {
  flex-shrink: 0;
  background: var(--agent-surface, #ffffff);
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
}

.rc-header-inner {
  max-width: 960px;
  margin: 0 auto;
  padding: 10px 14px;
  display: flex;
  align-items: center;
  gap: 10px;
}

.rc-icon-btn {
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-soft, #f3f4f6);
  color: inherit;
  border-radius: 10px;
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  cursor: pointer;
}

.rc-icon-btn svg {
  width: 16px;
  height: 16px;
}

.rc-title-block {
  flex: 1;
  min-width: 0;
}

.rc-title {
  font-size: 15px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rc-subtitle {
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
  display: flex;
  gap: 5px;
}

.rc-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rc-pill-btn {
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-soft, #f3f4f6);
  color: inherit;
  border-radius: 999px;
  padding: 6px 11px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.rc-pill-btn.is-primary {
  background: var(--theme-primary, #4f46e5);
  border-color: var(--theme-primary, #4f46e5);
  color: #ffffff;
}

.rc-agent-bar {
  max-width: 960px;
  margin: 0 auto;
  padding: 0 14px 10px;
  display: flex;
  gap: 6px;
  overflow-x: auto;
}

.rc-agent-chip {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-canvas, #f9fafb);
  color: inherit;
  border-radius: 999px;
  padding: 4px 10px;
  font-size: 12px;
  cursor: pointer;
}

.rc-agent-chip.is-mine {
  border-color: var(--theme-primary-border, #c7d2fe);
}

.rc-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #9ca3af;
}

.rc-agent-chip.is-online .rc-dot,
.rc-dot.is-online {
  background: #10b981;
}

.rc-mode-tag {
  font-size: 10.5px;
  padding: 1px 5px;
  border-radius: 6px;
  background: var(--agent-soft, #e5e7eb);
  color: var(--agent-text-muted, #6b7280);
}

.rc-messages-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 16px 14px;
}

.rc-messages-inner {
  max-width: 900px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.rc-onboard-banner {
  background: var(--agent-surface, #ffffff);
  border: 1px dashed var(--agent-border-strong, #cbd5e1);
  border-radius: 12px;
  padding: 16px;
  text-align: center;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}

.rc-onboard-btn {
  border: none;
  border-radius: 999px;
  padding: 7px 14px;
  background: var(--theme-primary, #4f46e5);
  color: #fff;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}

.rc-msg-row.is-system {
  display: flex;
  justify-content: center;
}

.rc-system-pill {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
  background: var(--agent-soft, #e5e7eb);
  padding: 4px 12px;
  border-radius: 999px;
}

.rc-user-bubble-wrap {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
}

.rc-sender-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
  margin-bottom: 4px;
}

.rc-user-bubble {
  max-width: min(76%, 620px);
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
  border-radius: 14px 14px 4px 14px;
  padding: 10px 14px;
  font-size: 14px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
}

.rc-agent-bubble-wrap {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
}

.rc-agent-badge {
  font-weight: 600;
  color: var(--theme-primary-text, #4338ca);
}

.rc-engine-pill,
.rc-repo-pill {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
}

.rc-agent-card {
  max-width: min(88%, 740px);
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 4px 14px 14px 14px;
  padding: 11px 15px;
  font-size: 14px;
  line-height: 1.6;
}

.rc-status-line {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-status-line.is-approval {
  color: var(--agent-amber-text, #b45309);
}

.rc-status-line.is-failed {
  color: var(--agent-red-text, #dc2626);
}

.rc-spinner {
  width: 14px;
  height: 14px;
  border: 2px solid var(--agent-border, #d1d5db);
  border-top-color: var(--theme-primary, #4f46e5);
  border-radius: 50%;
  animation: rc-spin 0.8s linear infinite;
}

@keyframes rc-spin {
  to { transform: rotate(360deg); }
}

.rc-markdown-body :first-child {
  margin-top: 0;
}

.rc-markdown-body :last-child {
  margin-bottom: 0;
}

.rc-markdown-body pre {
  overflow-x: auto;
  padding: 10px;
  border-radius: 8px;
  background: var(--agent-soft, #f3f4f6);
}

.rc-composer-wrap {
  flex-shrink: 0;
  background: var(--agent-surface, #ffffff);
  border-top: 1px solid var(--agent-border, #e5e7eb);
  padding: 10px 14px calc(10px + env(safe-area-inset-bottom));
}

.rc-composer-inner {
  position: relative;
  max-width: 900px;
  margin: 0 auto;
  display: flex;
  align-items: flex-end;
  gap: 8px;
}

.rc-mention-popup {
  position: absolute;
  bottom: calc(100% + 8px);
  left: 0;
  width: min(360px, 100%);
  max-height: 220px;
  overflow-y: auto;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #d1d5db);
  border-radius: 12px;
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.14);
  padding: 4px;
  z-index: 30;
}

.rc-mention-option {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  border: none;
  background: transparent;
  color: inherit;
  padding: 8px 10px;
  border-radius: 8px;
  cursor: pointer;
  text-align: left;
  font-size: 13px;
}

.rc-mention-option.is-active,
.rc-mention-option:hover {
  background: var(--agent-soft, #eef2ff);
}

.rc-opt-name {
  font-weight: 600;
}

.rc-opt-meta {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-textarea {
  flex: 1;
  resize: none;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
  border-radius: 12px;
  padding: 9px 12px;
  font-size: 14px;
  font-family: inherit;
  line-height: 1.4;
  outline: none;
}

.rc-textarea:focus {
  border-color: var(--theme-primary, #4f46e5);
}

.rc-send-btn {
  border: none;
  border-radius: 12px;
  padding: 10px 18px;
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
}

.rc-send-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.rc-drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 50;
  background: rgba(15, 23, 42, 0.48);
  display: flex;
  justify-content: flex-end;
}

.rc-drawer {
  width: min(440px, 100vw);
  height: 100%;
  background: var(--agent-surface, #ffffff);
  display: flex;
  flex-direction: column;
  box-shadow: -8px 0 32px rgba(0, 0, 0, 0.18);
}

.rc-drawer-head {
  padding: 14px 16px;
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.rc-drawer-head h2 {
  margin: 0;
  font-size: 15px;
}

.rc-close-btn {
  border: none;
  background: transparent;
  color: inherit;
  font-size: 16px;
  cursor: pointer;
}

.rc-drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.rc-sec-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--agent-text-muted, #6b7280);
  margin-bottom: 8px;
}

.rc-members-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.rc-member-chip {
  font-size: 12.5px;
  padding: 4px 10px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
}

.rc-bound-agent-card {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  padding: 10px 12px;
  margin-bottom: 8px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rc-bound-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.rc-bound-id {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}

.rc-owner-label,
.rc-readonly-perm,
.rc-muted-tip {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-owner-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.rc-inline-field {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}

.rc-inline-field select,
.rc-field select,
.rc-field input {
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f9fafb);
  color: inherit;
  border-radius: 8px;
  padding: 6px 8px;
  font-size: 12.5px;
}

.rc-remove-btn {
  border: 1px solid var(--agent-red-border, #fca5a5);
  background: transparent;
  color: var(--agent-red-text, #dc2626);
  border-radius: 8px;
  padding: 5px 10px;
  font-size: 12px;
  cursor: pointer;
}

.rc-bind-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.rc-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-bind-submit {
  border: none;
  border-radius: 10px;
  padding: 9px 14px;
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.rc-bind-submit:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.rc-danger-zone {
  padding-top: 8px;
  border-top: 1px solid var(--agent-border, #e5e7eb);
}

.rc-leave-btn {
  width: 100%;
  border: 1px solid var(--agent-red-border, #fca5a5);
  background: transparent;
  color: var(--agent-red-text, #dc2626);
  border-radius: 10px;
  padding: 8px 12px;
  font-size: 13px;
  cursor: pointer;
}

.rc-center-msg {
  padding: 48px 16px;
  text-align: center;
  font-size: 13.5px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-center-msg.is-error {
  color: var(--agent-red-text, #dc2626);
}

.rc-pair-wrap {
  max-width: 460px;
  margin: 32px auto;
  padding: 0 16px;
}

@media (max-width: 640px) {
  .rc-pill-btn {
    padding: 5px 8px;
    font-size: 11px;
  }
}
</style>
