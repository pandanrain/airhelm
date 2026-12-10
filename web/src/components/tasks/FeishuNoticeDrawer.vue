<template>
  <div v-if="visible" class="project-modal-overlay" @click.self="$emit('update:visible', false)">
    <div class="project-modal-content sources-drawer-content feishu-drawer-content" @click="showChatDropdown = false">
      <div class="sheet-drag-handle"></div>
      <div class="modal-header">
        <div class="modal-title-row">
          <span class="modal-title-icon">💬</span>
          <span class="modal-title-text">飞书群聊 @我 消息</span>
        </div>
        <button type="button" class="btn-close-modal" @click="$emit('update:visible', false)">✕</button>
      </div>

      <div class="modal-body sources-drawer-body">
        <!-- 1. 群聊选择与输入栏 (支持下拉选择历史群聊 + 同步显示群名称 + 快捷切换) -->
        <div class="feishu-chat-bar-wrap" @click.stop>
          <div class="feishu-chat-bar">
            <div class="feishu-input-container" :class="{ 'is-focused': isChatInputFocused, 'has-dropdown-open': showChatDropdown }">
              <span class="chat-input-prefix-icon" title="点击切换历史群聊" @click="showChatDropdown = !showChatDropdown">👥</span>
              <input
                v-model="chatInputText"
                type="text"
                class="feishu-chat-input"
                placeholder="输入群 Chat ID (如 oc_xxx) 或选择群聊..."
                @focus="isChatInputFocused = true"
                @blur="isChatInputFocused = false"
                @keyup.enter="fetchMessages(false)"
              />
              <!-- 下拉历史群聊箭头触发按钮 -->
              <button
                type="button"
                class="btn-toggle-chat-dropdown"
                :class="{ 'is-open': showChatDropdown }"
                title="展开已访问历史群聊"
                @click.stop="showChatDropdown = !showChatDropdown"
              >
                <span class="chat-dropdown-arrow">▾</span>
              </button>
            </div>

            <!-- @我 用户名过滤（同排紧凑输入框，最多约6字符宽） -->
            <div class="feishu-operator-input-wrap" :class="{ 'is-active': !!targetOperatorName }" title="按飞书用户名过滤 @我 消息（如 木鱼，留空看全群）">
              <span class="operator-prefix">@</span>
              <input
                v-model="operatorFilterInput"
                type="text"
                class="feishu-operator-input"
                placeholder="如 木鱼"
                @keyup.enter="applyOperatorFilter"
                @blur="persistOperatorFilter"
              />
              <button
                v-if="operatorFilterInput"
                type="button"
                class="btn-clear-operator"
                title="清除用户名过滤"
                @click="clearOperatorFilter"
              >✕</button>
            </div>

            <button
              type="button"
              class="btn-fetch-feishu"
              :disabled="loading || !chatInputText.trim()"
              @click="fetchMessages(false)"
            >
              {{ loading ? '拉取中...' : '拉取最近' }}
            </button>
          </div>

          <!-- 历史群聊下拉选择浮层 -->
          <div v-if="showChatDropdown" class="chat-history-dropdown-menu" @click.stop>
            <div class="dropdown-header">
              <span class="dropdown-title">已访问群聊历史</span>
              <span class="dropdown-subtitle">点击快速切换</span>
            </div>
            <div v-if="allAvailableChats.length === 0" class="dropdown-empty">
              <span>暂无历史群聊记录</span>
            </div>
            <div v-else class="dropdown-list">
              <div
                v-for="item in allAvailableChats"
                :key="item.chatId"
                class="dropdown-item"
                :class="{ 'is-current': item.chatId === currentChatId }"
                @click="selectHistoryChat(item)"
              >
                <div class="item-main">
                  <div class="item-name-row">
                    <span class="item-name">{{ item.chatName || '群聊' }}</span>
                    <span v-if="item.chatId === currentChatId" class="item-current-tag">当前</span>
                  </div>
                  <div class="item-cid font-mono">{{ item.chatId }}</div>
                </div>
                <button
                  type="button"
                  class="btn-remove-chat-history"
                  title="从历史记录移除"
                  @click.stop="removeChatHistory(item.chatId)"
                >
                  ✕
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- 加载与空态 -->
        <div v-if="loading" class="sources-loading-state">
          <div class="sources-spinner"></div>
          <span>正在拉取飞书群内最新消息...</span>
        </div>
        <div v-else-if="messages.length === 0" class="sources-empty-state">
          <span v-if="targetOperatorName">
            当前群聊暂未拉取到 @<strong>{{ targetOperatorName }}</strong> 的消息，可清除过滤后查看全群
          </span>
          <span v-else>暂未拉取到消息，请输入群 Chat ID 并点击“拉取最近”</span>
        </div>

        <!-- 消息列表 (智能问题单元模式) -->
        <div v-else class="feishu-message-list">
          <div
            v-for="(msg, idx) in messages"
            :key="msg.messageId"
            class="feishu-message-card"
            :class="{ 'is-selected': selectedMsgIds.includes(msg.messageId) }"
            @click="toggleSelectMsg(msg.messageId)"
          >
            <div class="msg-card-head">
              <div class="msg-head-left">
                <div class="msg-select-checkbox" :class="{ 'is-checked': selectedMsgIds.includes(msg.messageId) }">
                  <span v-if="selectedMsgIds.includes(msg.messageId)" class="check-mark">✓</span>
                </div>
                <span class="issue-badge">{{ idx === 0 ? '🔥 最近反馈' : `#${idx + 1} 历史反馈` }}</span>
                <span class="msg-sender">👤 {{ msg.senderName }}</span>
              </div>
              <span class="msg-time">{{ formatMsgTime(msg.createTime) }}</span>
            </div>

            <div class="msg-content issue-summary-content">{{ msg.content }}</div>

            <!-- 消息附带的图片缩略图 -->
            <div v-if="msg.attachments && msg.attachments.length > 0" class="feishu-msg-thumbs">
              <div
                v-for="(att, aIdx) in msg.attachments"
                :key="aIdx"
                class="feishu-thumb-item"
                title="点击查看高清大图"
                @click.stop="$emit('preview-image', getFeishuAttachmentUrl(att), att.name || ('飞书截图 ' + (aIdx + 1)))"
              >
                <img
                  :src="getFeishuAttachmentUrl(att)"
                  alt="截图附件"
                  class="feishu-thumb-img"
                  loading="lazy"
                  referrerpolicy="no-referrer"
                  @error="handleThumbError"
                />
                <div class="feishu-thumb-zoom-overlay">
                  <span class="zoom-icon">🔍</span>
                </div>
                <span class="feishu-thumb-badge">截图 {{ aIdx + 1 }}</span>
              </div>
            </div>
          </div>

          <!-- 加载更多历史问题按钮 (每次回溯加载 1 个更早问题) -->
          <div v-if="hasMore" class="feishu-load-more-wrap">
            <button
              type="button"
              class="btn-feishu-load-more"
              :disabled="loadingMore"
              @click="loadMoreMessages"
            >
              <span v-if="loadingMore" class="load-more-spinner"></span>
              <span>{{ loadingMore ? '正在加载更早问题...' : `加载更早的反馈问题 (已展示 ${messages.length} 个) ▾` }}</span>
            </button>
          </div>
        </div>
      </div>

      <!-- 底部多选批量开始排障悬浮栏 -->
      <div v-if="messages.length > 0" class="feishu-drawer-footer">
        <div class="footer-select-info">
          <button v-if="messages.length > 1" type="button" class="btn-toggle-select-all" @click="toggleSelectAll">
            {{ isAllSelected ? '取消全选' : '全选' }}
          </button>
          <span class="selected-count-badge">已选 {{ selectedMsgIds.length }} 个问题</span>
        </div>
        <button
          type="button"
          class="btn-launch-feishu-debug"
          :disabled="selectedMsgIds.length === 0"
          @click="handleLaunchDebug"
        >
          <span>🛠️ 开始排障 (Debug)</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import type { FeishuMentionItem } from '@agent/api/agent'
import { getAgentFeishuMessages } from '@agent/api/agent'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { toast } from '@agent/utils/toast'
import { resolveAssetUrl } from '@agent/utils/agentChat'

export interface FeishuChatHistoryItem {
  chatId: string
  chatName: string
  lastUsed: number
}

const RECENT_FEISHU_CHATS_KEY = 'agent_feishu_recent_chats'
const LAST_SELECTED_CHAT_KEY = 'agent_feishu_chat_id'

const props = defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'open-debug', msgs: FeishuMentionItem[]): void
  (e: 'preview-image', url: string, name: string): void
  (e: 'count-change', count: number): void
}>()

const FEISHU_OPERATOR_STORAGE_KEY = 'gov_agent_feishu_operator'

function loadSavedOperator(): string {
  if (typeof window === 'undefined') return ''
  try {
    return (localStorage.getItem(FEISHU_OPERATOR_STORAGE_KEY) || '').trim()
  } catch {
    return ''
  }
}

function saveSavedOperator(val: string) {
  if (typeof window === 'undefined') return
  try {
    const trimmed = val.trim()
    if (trimmed) {
      localStorage.setItem(FEISHU_OPERATOR_STORAGE_KEY, trimmed)
    } else {
      localStorage.removeItem(FEISHU_OPERATOR_STORAGE_KEY)
    }
  } catch {}
}

const agentAuth = useAgentAuthStore()
const operatorFilterInput = ref(loadSavedOperator())
const targetOperatorName = computed(() => operatorFilterInput.value.trim())

function persistOperatorFilter() {
  const trimmed = operatorFilterInput.value.trim()
  if (trimmed !== operatorFilterInput.value) {
    operatorFilterInput.value = trimmed
  }
  saveSavedOperator(trimmed)
}

function applyOperatorFilter() {
  persistOperatorFilter()
  if (chatInputText.value.trim() || currentChatId.value.trim() || allAvailableChats.value.length > 0) {
    fetchMessages(false)
  } else {
    toast.success(targetOperatorName.value ? `已设置过滤 @${targetOperatorName.value}` : '已重置为查看全群消息')
  }
}

function clearOperatorFilter() {
  operatorFilterInput.value = ''
  saveSavedOperator('')
  if (chatInputText.value.trim() || currentChatId.value.trim() || allAvailableChats.value.length > 0) {
    fetchMessages(false)
  }
}

function getFeishuAttachmentUrl(att: any): string {
  if (!att) return ''
  return resolveAssetUrl(att)
}

function handleThumbError(e: Event) {
  const img = e.target as HTMLImageElement
  if (!img) return
  if (!img.dataset.retried) {
    img.dataset.retried = '1'
    setTimeout(() => {
      const cur = img.src
      img.src = cur + (cur.includes('?') ? '&' : '?') + '_r=' + Date.now()
    }, 500)
  }
}

const loading = ref(false)
const loadingMore = ref(false)
const hasMore = ref(false)
const currentLimit = ref(1)
const isChatInputFocused = ref(false)
const showChatDropdown = ref(false)
const currentChatId = ref('')
const chatInputText = ref('')
const messages = ref<FeishuMentionItem[]>([])
const selectedMsgIds = ref<string[]>([])

watch(
  () => [agentAuth.sessionId, agentAuth.authenticated],
  ([newSid, authed], [oldSid]) => {
    if (newSid !== oldSid || !authed) {
      messages.value = []
      selectedMsgIds.value = []
      emit('count-change', 0)
    }
  }
)

function loadRecentChats(): FeishuChatHistoryItem[] {
  try {
    const raw = localStorage.getItem(RECENT_FEISHU_CHATS_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      if (Array.isArray(parsed)) return parsed
    }
  } catch {}
  return []
}

function saveRecentChats(list: FeishuChatHistoryItem[]) {
  try {
    localStorage.setItem(RECENT_FEISHU_CHATS_KEY, JSON.stringify(list.slice(0, 20)))
  } catch {}
}

const recentChats = ref<FeishuChatHistoryItem[]>(loadRecentChats())

const allAvailableChats = computed(() => {
  return [...recentChats.value].sort((a, b) => b.lastUsed - a.lastUsed)
})

const isAllSelected = computed(() => {
  return messages.value.length > 0 && selectedMsgIds.value.length === messages.value.length
})

function formatShortChatId(id: string): string {
  if (!id) return ''
  return id.length > 14 ? id.slice(0, 6) + '...' + id.slice(-4) : id
}

function copyChatId(id: string) {
  if (!id) return
  navigator.clipboard?.writeText(id)
  toast.success(`已复制 Chat ID: ${id}`)
}

function selectHistoryChat(item: FeishuChatHistoryItem) {
  currentChatId.value = item.chatId
  chatInputText.value = item.chatName || item.chatId
  try {
    localStorage.setItem(LAST_SELECTED_CHAT_KEY, item.chatId)
  } catch {}
  showChatDropdown.value = false
  currentLimit.value = 1
  fetchMessages(false)
}

function removeChatHistory(chatId: string) {
  recentChats.value = recentChats.value.filter(c => c.chatId !== chatId)
  saveRecentChats(recentChats.value)
}

function toggleSelectMsg(id: string) {
  const idx = selectedMsgIds.value.indexOf(id)
  if (idx > -1) {
    selectedMsgIds.value.splice(idx, 1)
  } else {
    selectedMsgIds.value.push(id)
  }
}

function toggleSelectAll() {
  if (isAllSelected.value) {
    selectedMsgIds.value = []
  } else {
    selectedMsgIds.value = messages.value.map(m => m.messageId)
  }
}

async function fetchMessages(isLoadMore = false) {
  if (!agentAuth.authenticated) {
    messages.value = []
    selectedMsgIds.value = []
    emit('count-change', 0)
    return
  }
  let target = chatInputText.value.trim()
  if (!target) target = currentChatId.value.trim()

  if (!target.startsWith('oc_')) {
    const matched = recentChats.value.find(c => c.chatName.toLowerCase() === target.toLowerCase())
    if (matched) target = matched.chatId
  }

  if (!target && allAvailableChats.value.length > 0) {
    target = allAvailableChats.value[0].chatId
  }

  if (!target) {
    toast.warning('请输入飞书群 Chat ID')
    return
  }

  if (isLoadMore) {
    loadingMore.value = true
    currentLimit.value += 1
  } else {
    loading.value = true
    currentLimit.value = 1
  }

  try {
    const operator = targetOperatorName.value
    saveSavedOperator(operator)
    const res = await getAgentFeishuMessages(target, currentLimit.value, operator)
    if (res && Array.isArray(res.messages)) {
      messages.value = res.messages
      hasMore.value = res.messages.length >= currentLimit.value
      currentChatId.value = res.chatId || target
      if (res.chatName) {
        chatInputText.value = res.chatName
      }
      emit('count-change', res.messages.length)

      // 首次拉取自动默认勾选第 1 个最新问题，免去手动勾选步骤；空列表时清空选中
      if (!isLoadMore) {
        selectedMsgIds.value = res.messages.length > 0 ? [res.messages[0].messageId] : []
      }

      try {
        localStorage.setItem(LAST_SELECTED_CHAT_KEY, res.chatId || target)
      } catch {}

      // 更新最近群历史
      const existing = recentChats.value.filter(c => c.chatId !== (res.chatId || target))
      recentChats.value = [
        { chatId: res.chatId || target, chatName: res.chatName || target, lastUsed: Date.now() },
        ...existing
      ]
      saveRecentChats(recentChats.value)
    }
  } catch (err: any) {
    toast.error(err?.response?.data?.message || err?.message || '拉取飞书消息失败')
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

function loadMoreMessages() {
  fetchMessages(true)
}

function initDrawer() {
  const savedChatId = localStorage.getItem(LAST_SELECTED_CHAT_KEY) || ''
  if (savedChatId) {
    const found = recentChats.value.find(c => c.chatId === savedChatId)
    currentChatId.value = savedChatId
    chatInputText.value = found?.chatName || savedChatId
  } else if (allAvailableChats.value.length > 0) {
    const mostRecent = allAvailableChats.value[0]
    currentChatId.value = mostRecent.chatId
    chatInputText.value = mostRecent.chatName || mostRecent.chatId
  }

  if (currentChatId.value && messages.value.length === 0) {
    currentLimit.value = 1
    fetchMessages(false)
  }
}

watch(
  () => props.visible,
  (val) => {
    if (val) {
      initDrawer()
    }
  },
  { immediate: true }
)

function handleLaunchDebug() {
  const selected = messages.value.filter(m => selectedMsgIds.value.includes(m.messageId))
  if (selected.length === 0) {
    toast.warning('请至少勾选一条飞书消息')
    return
  }
  emit('open-debug', selected)
}

function formatMsgTime(ts: number | string): string {
  if (!ts) return ''
  let ms = typeof ts === 'string' ? parseInt(ts, 10) : ts
  if (isNaN(ms) || ms <= 0) return ''
  // 兼容秒级时间戳 (如小于 1e11 则乘 1000 转为毫秒)
  if (ms < 10000000000) {
    ms *= 1000
  }
  const d = new Date(ms)
  const now = new Date()
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  const hours = pad(d.getHours())
  const minutes = pad(d.getMinutes())

  // 是否是今天
  const isToday = d.getFullYear() === now.getFullYear() &&
                  d.getMonth() === now.getMonth() &&
                  d.getDate() === now.getDate()
  if (isToday) {
    return `${hours}:${minutes}`
  }

  // 是否是昨天
  const yesterday = new Date(now)
  yesterday.setDate(yesterday.getDate() - 1)
  const isYesterday = d.getFullYear() === yesterday.getFullYear() &&
                      d.getMonth() === yesterday.getMonth() &&
                      d.getDate() === yesterday.getDate()
  if (isYesterday) {
    return `昨天 ${hours}:${minutes}`
  }

  // 是否是今年
  if (d.getFullYear() === now.getFullYear()) {
    return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hours}:${minutes}`
  }

  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hours}:${minutes}`
}

defineExpose({
  fetchMessages,
  messages
})
</script>

<style scoped>
.project-modal-overlay {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.55);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  z-index: 1000;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
}

.project-modal-content {
  background: var(--agent-surface, #ffffff);
  border-radius: 20px 20px 0 0;
  overflow: hidden;
  box-shadow: 0 -4px 24px rgba(0, 0, 0, 0.12);
  animation: slideUp 0.22s cubic-bezier(0.16, 1, 0.3, 1);
  padding-bottom: calc(env(safe-area-inset-bottom, 0px) + 12px);
  width: 100%;
  max-width: 100vw;
  box-sizing: border-box;
}

.sheet-drag-handle {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 10px auto 4px;
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 18px 12px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
}

.modal-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.modal-title-icon {
  font-size: 16px;
}

.modal-title-text {
  font-size: 15px;
  font-weight: 700;
  color: var(--agent-text, #1e293b);
}

.btn-close-modal {
  background: var(--agent-soft, #f1f5f9);
  border: none;
  width: 28px;
  height: 28px;
  border-radius: 50%;
  color: var(--agent-text-muted, #64748b);
  font-size: 14px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
}

.sources-drawer-content {
  max-height: 88vh;
  display: flex;
  flex-direction: column;
  width: 100%;
  max-width: 100vw;
  box-sizing: border-box;
  overflow-x: hidden;
}

.sources-drawer-body {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
  padding: 14px 16px 24px;
}

.feishu-chat-bar-wrap {
  position: relative;
  margin-bottom: 12px;
  width: 100%;
  box-sizing: border-box;
}

.feishu-chat-bar {
  display: flex;
  gap: 8px;
  align-items: center;
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
}

.feishu-input-container {
  flex: 1 1 0%;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  background: var(--agent-surface, #ffffff);
  border: 1.5px solid var(--agent-border-strong, #cbd5e1);
  border-radius: 8px;
  padding: 0 8px 0 10px;
  height: 38px;
  box-sizing: border-box;
  transition: all 0.15s ease;
  overflow: hidden;
}

.feishu-input-container:focus-within,
.feishu-input-container.is-focused,
.feishu-input-container.has-dropdown-open {
  border-color: #0284c7;
  box-shadow: 0 0 0 3px rgba(2, 132, 199, 0.12);
}

.chat-input-prefix-icon {
  font-size: 15px;
  cursor: pointer;
  flex-shrink: 0;
  user-select: none;
}

.feishu-chat-input {
  flex: 1;
  min-width: 0;
  border: none;
  background: transparent;
  padding: 0;
  font-size: 13px;
  font-weight: 500;
  color: var(--agent-text, #0f172a);
  outline: none;
  box-sizing: border-box;
}

.feishu-chat-input::placeholder {
  color: var(--agent-text-quiet, #94a3b8);
  font-weight: 400;
}

.chat-id-badge {
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
  color: var(--agent-text-muted, #64748b);
  font-size: 10.5px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  padding: 2px 5px;
  border-radius: 4px;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 1;
  max-width: 76px;
  overflow: hidden;
  text-overflow: ellipsis;
  transition: all 0.15s ease;
}

.chat-id-badge:hover {
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-blue-text, #0284c7);
  border-color: var(--agent-border-strong, #cbd5e1);
}

.btn-toggle-chat-dropdown {
  background: none;
  border: none;
  padding: 4px 2px;
  color: var(--agent-text-muted, #64748b);
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  transition: transform 0.15s ease, color 0.15s ease;
}

.btn-toggle-chat-dropdown:hover,
.btn-toggle-chat-dropdown.is-open {
  color: var(--agent-blue-text, #0284c7);
}

.btn-toggle-chat-dropdown.is-open .chat-dropdown-arrow {
  transform: rotate(180deg);
}

.chat-dropdown-arrow {
  display: inline-block;
  font-size: 12px;
  transition: transform 0.15s ease;
}

.btn-fetch-feishu {
  flex-shrink: 0;
  width: 78px;
  min-width: 78px;
  height: 38px;
  padding: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  text-align: center;
  background: linear-gradient(135deg, #0284c7, #0369a1);
  color: #ffffff;
  border: none;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  touch-action: manipulation;
  white-space: nowrap;
  box-sizing: border-box;
  box-shadow: 0 2px 4px rgba(2, 132, 199, 0.25);
  transition: all 0.15s ease;
}

.btn-fetch-feishu:hover:not(:disabled) {
  opacity: 0.95;
  transform: translateY(-1px);
}

.btn-fetch-feishu:active:not(:disabled) {
  transform: scale(0.98);
}

.btn-fetch-feishu:disabled {
  opacity: 0.5;
  cursor: not-allowed;
  box-shadow: none;
}

.chat-history-dropdown-menu {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  width: 100%;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  border-radius: 8px;
  box-shadow: 0 10px 25px -5px rgba(0, 0, 0, 0.12), 0 8px 10px -6px rgba(0, 0, 0, 0.08);
  z-index: 100;
  overflow: hidden;
}

.dropdown-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 8px 12px;
  background: var(--agent-canvas, #f8fafc);
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
}

.dropdown-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #475569);
}

.dropdown-subtitle {
  font-size: 10.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

.dropdown-empty {
  padding: 16px;
  text-align: center;
  font-size: 12px;
  color: var(--agent-text-quiet, #94a3b8);
}

.dropdown-list {
  max-height: 220px;
  overflow-y: auto;
}

.dropdown-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
  cursor: pointer;
  transition: background 0.15s;
}

.dropdown-item:last-child {
  border-bottom: none;
}

.dropdown-item:hover {
  background: var(--agent-blue-surface, #f0f9ff);
}

.dropdown-item.is-current {
  background: var(--agent-blue-surface, #e0f2fe);
}

.item-main {
  flex: 1;
  min-width: 0;
}

.item-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.item-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--agent-text, #0f172a);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.item-current-tag {
  font-size: 10px;
  padding: 1px 4px;
  background: #0284c7;
  color: #ffffff;
  border-radius: 3px;
  font-weight: 500;
}

.item-cid {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.btn-remove-chat-history {
  background: none;
  border: none;
  color: var(--agent-text-quiet, #94a3b8);
  padding: 4px 6px;
  font-size: 12px;
  border-radius: 4px;
  cursor: pointer;
  margin-left: 8px;
  transition: color 0.15s, background 0.15s;
}

.btn-remove-chat-history:hover {
  color: var(--agent-red-text, #ef4444);
  background: var(--agent-red-surface, #fee2e2);
}

.feishu-operator-input-wrap {
  flex: 0 0 112px;
  width: 112px;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 4px;
  background: var(--agent-surface, #ffffff);
  border: 1.5px solid var(--agent-border-strong, #cbd5e1);
  border-radius: 8px;
  padding: 0 6px 0 8px;
  height: 38px;
  box-sizing: border-box;
  transition: all 0.15s ease;
  overflow: hidden;
}

.feishu-operator-input-wrap:focus-within {
  border-color: #0284c7;
  box-shadow: 0 0 0 3px rgba(2, 132, 199, 0.12);
}

.feishu-operator-input-wrap.is-active {
  background: var(--agent-green-surface, #f0fdf4);
  border-color: var(--agent-green-border, #86efac);
}

.feishu-operator-input-wrap.is-active:focus-within {
  border-color: #16a34a;
  box-shadow: 0 0 0 3px rgba(22, 163, 74, 0.12);
}

.operator-prefix {
  font-size: 13px;
  font-weight: 700;
  color: var(--agent-text-muted, #64748b);
  flex-shrink: 0;
  user-select: none;
}

.feishu-operator-input-wrap.is-active .operator-prefix {
  color: var(--agent-green-text, #16a34a);
}

.feishu-operator-input {
  flex: 1;
  min-width: 0;
  border: none;
  background: transparent;
  padding: 0;
  font-size: 13px;
  font-weight: 500;
  color: var(--agent-text, #0f172a);
  outline: none;
  box-sizing: border-box;
}

.feishu-operator-input::placeholder {
  color: var(--agent-text-quiet, #94a3b8);
  font-weight: 400;
}

.btn-clear-operator {
  background: none;
  border: none;
  color: var(--agent-text-quiet, #94a3b8);
  padding: 2px;
  font-size: 11px;
  border-radius: 4px;
  cursor: pointer;
  flex-shrink: 0;
  line-height: 1;
}

.btn-clear-operator:hover {
  color: var(--agent-text-secondary, #475569);
  background: rgba(148, 163, 184, 0.16);
}

.sources-loading-state,
.sources-empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 48px 16px;
  color: var(--agent-text-muted, #64748b);
  font-size: 13px;
  gap: 12px;
  text-align: center;
}

.sources-spinner {
  width: 24px;
  height: 24px;
  border: 2.5px solid var(--agent-border, #e2e8f0);
  border-top-color: #0284c7;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.feishu-message-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.feishu-message-card {
  background: var(--agent-canvas, #f8fafc);
  border: 1.5px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  padding: 12px;
  cursor: pointer;
  transition: all 0.15s ease;
  user-select: none;
  touch-action: manipulation;
  max-width: 100%;
  box-sizing: border-box;
  overflow: hidden;
}

.feishu-message-card:hover {
  background: var(--agent-surface, #ffffff);
  border-color: var(--agent-blue-border, #93c5fd);
}

.feishu-message-card.is-selected {
  background: var(--agent-blue-surface, #f0f7ff);
  border-color: #2563eb;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.12);
}

.msg-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  margin-bottom: 6px;
  font-size: 11.5px;
  max-width: 100%;
  overflow: hidden;
}

.msg-head-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
  overflow: hidden;
}

.msg-select-checkbox {
  width: 18px;
  height: 18px;
  border-radius: 50%;
  border: 1.5px solid var(--agent-border-strong, #94a3b8);
  background: var(--agent-surface, #ffffff);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  transition: all 0.15s ease;
}

.msg-select-checkbox.is-checked {
  border-color: #2563eb;
  background: #2563eb;
}

.check-mark {
  color: #ffffff;
  font-size: 11px;
  font-weight: 700;
  line-height: 1;
}

.msg-sender {
  font-weight: 600;
  color: var(--agent-blue-text, #0284c7);
  max-width: 120px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex-shrink: 1;
}

.issue-badge {
  display: inline-flex;
  align-items: center;
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #1d4ed8);
  border: 1px solid var(--agent-blue-border, #bfdbfe);
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
  flex-shrink: 0;
}

.issue-summary-content {
  font-size: 13px;
  color: var(--agent-text, #1e293b);
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #f1f5f9);
  border-radius: 6px;
  padding: 8px 10px;
  margin-top: 4px;
}

.msg-mention-tag {
  background: var(--agent-amber-surface, #fef08a);
  color: var(--agent-amber-text, #854d0e);
  padding: 1px 5px;
  border-radius: 4px;
  font-size: 10.5px;
  max-width: 90px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex-shrink: 0;
}

.msg-time {
  margin-left: auto;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 11px;
  flex-shrink: 0;
  white-space: nowrap;
}

.msg-content {
  font-size: 13px;
  color: var(--agent-text, #1e293b);
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
}

.feishu-msg-thumbs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed var(--agent-border, #e2e8f0);
}

.feishu-thumb-item {
  position: relative;
  width: 68px;
  height: 68px;
  border-radius: 6px;
  overflow: hidden;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-soft, #f1f5f9);
  cursor: pointer;
  flex-shrink: 0;
}

.feishu-thumb-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  transition: transform 0.2s ease;
}

.feishu-thumb-zoom-overlay {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(0, 0, 0, 0.35);
  display: flex;
  align-items: center;
  justify-content: center;
  opacity: 0;
  transition: opacity 0.15s ease;
}

.feishu-thumb-item:hover .feishu-thumb-zoom-overlay {
  opacity: 1;
}

.zoom-icon {
  font-size: 14px;
}

.feishu-thumb-badge {
  position: absolute;
  bottom: 2px;
  right: 2px;
  background: rgba(0, 0, 0, 0.6);
  color: #ffffff;
  font-size: 9px;
  padding: 1px 4px;
  border-radius: 3px;
}

/* 加载更多按钮 */
.feishu-load-more-wrap {
  padding: 8px 0 12px;
  display: flex;
  justify-content: center;
}

.btn-feishu-load-more {
  width: 100%;
  padding: 9px 16px;
  border: 1px dashed var(--agent-blue-border, #bfdbfe);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-blue-text, #2563eb);
  border-radius: 8px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  transition: all 0.15s ease;
}

.btn-feishu-load-more:hover:not(:disabled) {
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #60a5fa);
}

.btn-feishu-load-more:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.load-more-spinner {
  width: 13px;
  height: 13px;
  border: 2px solid var(--agent-blue-border, #93c5fd);
  border-top-color: #2563eb;
  border-radius: 50%;
  animation: spin 0.7s linear infinite;
}

.feishu-drawer-footer {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 16px;
  padding-bottom: calc(10px + env(safe-area-inset-bottom, 0px));
  background: var(--agent-surface, #ffffff);
  border-top: 1px solid var(--agent-border, #e2e8f0);
  box-shadow: 0 -4px 12px rgba(0, 0, 0, 0.05);
  z-index: 20;
}

.footer-select-info {
  display: flex;
  align-items: center;
  gap: 8px;
}

.btn-toggle-select-all {
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  color: var(--agent-text-secondary, #334155);
  font-size: 12px;
  font-weight: 500;
  padding: 5px 10px;
  border-radius: 6px;
  cursor: pointer;
  touch-action: manipulation;
  transition: background 0.15s;
}

.btn-toggle-select-all:hover {
  background: var(--agent-hover, #e2e8f0);
}

.selected-count-badge {
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
  font-weight: 500;
}

.btn-launch-feishu-debug {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 16px;
  font-size: 13px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #2563eb, #1d4ed8);
  border: none;
  border-radius: 8px;
  cursor: pointer;
  touch-action: manipulation;
  box-shadow: 0 2px 6px rgba(37, 99, 235, 0.3);
  transition: all 0.15s ease;
}

.btn-launch-feishu-debug:active {
  transform: scale(0.98);
}

.btn-launch-feishu-debug:disabled {
  opacity: 0.5;
  cursor: not-allowed;
  box-shadow: none;
}

@keyframes slideUp {
  from {
    transform: translateY(100%);
  }
  to {
    transform: translateY(0);
  }
}

@media (max-width: 480px) {
  .sources-drawer-body {
    padding: 12px 12px 20px !important;
  }
  .feishu-chat-bar {
    gap: 6px !important;
  }
  .feishu-input-container {
    padding: 0 6px 0 8px !important;
    height: 36px !important;
  }
  .feishu-chat-input {
    font-size: 12px !important;
  }
  .btn-fetch-feishu {
    width: 68px !important;
    min-width: 68px !important;
    height: 36px !important;
    font-size: 12px !important;
  }
}
</style>
