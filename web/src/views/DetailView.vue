<template>
  <div class="m-codex-chat">
    <div class="chat-card-wrapper">
      <!-- 顶部会话 Header -->
      <DetailHeader
        v-if="agentAuth.hasSessionHint"
        :task="task"
        :task-id="taskId"
        :is-pinned="isPinned"
        :is-client-online="isClientOnline"
        :last-sync-time="lastSyncTime"
        :show-action-menu="showActionMenu"
        :action-submitting="actionSubmitting"
        :has-running-child="hasRunningOrchChild"
        @go-back="handleNavBack"
        @back="handleNavBack"
        @select-repo="showMountRepoModal = true"
        @new-chat="openNewChat"
        @toggle-menu="showActionMenu = !showActionMenu"
        @toggle-pin="togglePin"
        @toggle-archive="toggleArchive"
        @rename="openRenameModal"
        @prompt-rename="openRenameModal"
        @prompt-delete="promptDelete"
        @stop-task="doPause"
        @copy-thread-id="copyThreadId"
        @open-changes="openChangesModal"
        @open-files="openFilesTab"
      />

      <!-- 菜单蒙层 -->
      <div v-if="showActionMenu" class="menu-backdrop" @click="showActionMenu = false"></div>

      <!-- 多 Agent 协作父子跳转条 -->
      <div v-if="task?.parentTaskId || orchChildren.length > 0" class="orch-nav-strip">
        <button
          v-if="task?.parentTaskId"
          type="button"
          class="orch-nav-pill is-parent"
          @click="openRelatedTask(task.parentTaskId)"
        >
          <span>← 返回主控会话</span>
          <span v-if="task.orchRound" class="orch-nav-round">第 {{ task.orchRound }}/{{ task.orchMaxRounds || 6 }} 轮</span>
        </button>
        <template v-if="orchChildren.length > 0">
          <span class="orch-nav-label">{{ hasRunningOrchChild ? '协作进行中:' : '协作子 Agent:' }}</span>
          <button
            v-for="child in orchChildren"
            :key="child.id"
            type="button"
            class="orch-nav-pill"
            :class="{ 'is-running': ['RUNNING', 'QUEUED'].includes((child.status || '').toUpperCase()) }"
            @click="openRelatedTask(child.id)"
          >
            <span class="orch-nav-dot"></span>
            <span>{{ child.orchLabel || child.engine }}</span>
            <span v-if="child.orchRound" class="orch-nav-round">{{ child.orchRound }}/{{ child.orchMaxRounds || 6 }}</span>
          </button>
        </template>
      </div>

      <!-- 会话流容器 (独立滚动区域) -->
      <div
        v-if="!agentAuth.initialized && !agentAuth.hasSessionHint"
        class="chat-stream-body"
        style="display:flex;align-items:center;justify-content:center;color:var(--agent-text-quiet, #9ca3af);font-size:13px;"
      >
        Checking session...
      </div>

      <div
        v-else-if="agentAuth.initialized && !agentAuth.authenticated"
        class="chat-stream-body"
        style="padding: 24px 16px; overflow-y: auto;"
      >
        <AgentPairCard
          :pair-code="typeof $route.query.pair === 'string' ? $route.query.pair : ''"
          @paired="onDetailPaired"
        />
      </div>

      <div
        v-else
        class="chat-stream-body"
        :class="{ 'has-floating-diff': diffStats.files > 0 }"
        ref="chatScrollRef"
        @scroll="onChatScroll"
        @touchstart.passive="handleTouchStart"
        @touchend.passive="handleTouchEnd"
        @touchcancel.passive="handleTouchEnd"
      >
        <div ref="messagesWrapperRef" class="messages-wrapper" :class="{ 'is-measuring': !isInitialScrolled && !isContentLoading && visibleMessages.length > 0 }">
          <!-- 历史日志分页加载提示条 (支持上滑触顶或手动点击) -->
          <div v-if="hasEarlierMessages" class="load-earlier-messages-bar">
            <button type="button" class="btn-load-earlier" @click="loadEarlierMessages()">
              <span class="earlier-arrow">↑</span>
              <span>Load earlier messages<span v-if="earlierMessagesRemaining"> ({{ earlierMessagesRemaining }} more)</span></span>
            </button>
          </div>

          <!-- 首屏无消息且拉取中时的轻量平滑骨架占位 (杜绝高度塌陷与内容跳变闪烁) -->
          <div v-if="isContentLoading" class="session-loading-skeleton">
            <div class="skeleton-bubble-user"></div>
            <div class="skeleton-bubble-assistant">
              <div class="skeleton-line line-1"></div>
              <div class="skeleton-line line-2"></div>
              <div class="skeleton-line line-3"></div>
            </div>
            <div class="session-loading-hint">
              <svg class="ios-loading-spinner-sm" viewBox="0 0 24 24">
                <line x1="12" y1="2" x2="12" y2="6" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="1" />
                <line x1="19.07" y1="4.93" x2="16.24" y2="7.76" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.875" />
                <line x1="22" y1="12" x2="18" y2="12" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.75" />
                <line x1="19.07" y1="19.07" x2="16.24" y2="16.24" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.625" />
                <line x1="12" y1="22" x2="12" y2="18" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.5" />
                <line x1="4.93" y1="19.07" x2="7.76" y2="16.24" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.375" />
                <line x1="2" y1="12" x2="6" y2="12" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.25" />
                <line x1="4.93" y1="4.93" x2="7.76" y2="7.76" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" opacity="0.125" />
              </svg>
              <span>Loading conversation...</span>
            </div>
          </div>

          <template v-if="!isContentLoading">
            <ChatMessageItem
              v-for="(msg, idx) in visibleMessages"
              :key="msg.id"
              :msg="msg"
              :is-latest="idx === visibleMessages.length - 1"
              :task="task || undefined"
              :action-submitting="actionSubmitting"
              @open-diff="openChangesModal"
              @open-file-diff="openSpecificFileDiff"
              @open-image="openImagePreview"
            />
          </template>

          <!-- 高危/写入操作手机端确认卡 (Approval Gate) -->
          <div
            v-if="pendingApproval || task?.status === 'WAITING_APPROVAL'"
            class="approval-gate-card"
            role="region"
            aria-label="Approval required"
          >
            <div class="approval-gate-header">
              <span class="approval-gate-badge">APPROVAL REQUIRED</span>
              <span v-if="pendingApproval?.engine" class="approval-gate-engine font-mono">{{ pendingApproval.engine }}</span>
            </div>
            <div class="approval-gate-title">
              {{ pendingApproval?.summary || '检测到代码变更/写入意图，等待确认放行' }}
            </div>
            <div v-if="pendingApproval?.promptPreview" class="approval-gate-preview">
              {{ pendingApproval.promptPreview }}
            </div>
            <div class="approval-gate-actions">
              <button
                type="button"
                class="btn-approval-approve"
                :disabled="actionSubmitting"
                @click="approveGate"
              >
                Approve & Run
              </button>
              <button
                type="button"
                class="btn-approval-readonly"
                :disabled="actionSubmitting"
                @click="approveReadOnly"
              >
                Read-only
              </button>
              <button
                type="button"
                class="btn-approval-reject"
                :disabled="actionSubmitting"
                @click="rejectGate"
              >
                Reject
              </button>
            </div>
          </div>

          <!-- 待办排队指令卡片 (对齐官方 OpenAI Codex 原生 Queued 气泡与菜单) -->
          <QueuedPromptCard
            v-if="displayQueuedPrompts.length > 0"
            :queued-prompts="displayQueuedPrompts"
            :native-queue="nativeMirror"
            :can-send-now="!nativeMirror || (task?.nativeCapabilities?.startQueue ?? task?.nativeControl === 'codex')"
            :action-submitting="actionSubmitting || Boolean(nativeMirror && task?.actionPending && !['prompt', 'steer', 'chat', 'correct'].includes(task.actionPending))"
            @send-now="sendQueuedPromptNow"
            @recall="recallQueuedPrompt"
            @edit="editQueuedPrompt"
            @open-image="openImagePreview"
          />
        </div>
      </div>

      <!-- 底部常驻会话输入框 (上方插槽紧贴输入框承载状态提示，上层悬浮插槽承载回底浮标与代码变更贴片) -->
      <ChatInputBar
        v-if="agentAuth.hasSessionHint"
        v-model="userPrompt"
        :task-id="task?.id"
        :repo-name="task?.repoName"
        :is-task-running="nativeMirror ? nativeCanStop : isWorking"
        :action-submitting="actionSubmitting"
        :native-session="nativeMirror"
        :send-disabled="!nativeCanSend"
        :stop-disabled="!nativeCanStop"
        :blocked="nativeMirror && Boolean(task?.actionPending && !['prompt', 'steer', 'chat', 'correct'].includes(task.actionPending))"
        :can-steer="task?.nativeCapabilities?.steer ?? (task?.nativeControl === 'codex' && Boolean(task.nativeActiveTurnId))"
        :engine-label="currentEngineLabel"
        :files="selectedFiles"
        @send="handleSend"
        @stop="doPause"
        @steer="handleUrgentSend"
        @open-engine-selector="showEngineSheet = true"
        @files-added="handleFilesAdded"
        @remove-file="removeDetailFile"
        @preview-image="openImagePreview"
      >
        <template #floating-top>
          <!-- 滚动到底部浮标 (上滑时悬浮在上方) -->
          <transition name="scroll-bottom-fade">
            <button
              v-if="showScrollBottom"
              type="button"
              class="btn-scroll-bottom"
              title="快速回到底部"
              @click="handleScrollToBottomClick"
            >
              <svg class="scroll-bottom-arrow-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round">
                <line x1="12" y1="5" x2="12" y2="19"></line>
                <polyline points="19 12 12 19 5 12"></polyline>
              </svg>
            </button>
          </transition>

          <!-- 居中代码变动浮动胶囊 (悬浮在上层，不顶开下方文案与输入框) -->
          <div v-if="diffStats.files > 0" class="input-top-diff-strip">
              <button
                type="button"
                class="floating-diff-capsule font-mono"
                :title="`${diffStats.files} file(s) changed (+${diffStats.add} -${diffStats.del}), tap to review diff`"
                @click="openChangesModal"
              >
                <span class="fdc-label">Changes</span>
              <span class="fdc-stats">
                <span class="fdc-add">+{{ diffStats.add }}</span>
                <span class="fdc-del">-{{ diffStats.del }}</span>
              </span>
            </button>
          </div>
        </template>

        <template #top>
          <div v-if="nativeMirror || task" class="detail-top-status-row">
            <div v-if="nativeMirror" class="native-control-hint" role="status">
              <template v-if="actionReceipt">{{ actionReceipt.title }}<span v-if="actionReceipt.detail"> · {{ actionReceipt.detail }}</span></template>
              <template v-else>
                {{ nativeControlHint }}
              </template>
            </div>
            <button
              v-if="task && !nativeMirror"
              type="button"
              class="detail-safety-pill"
              :class="`is-${effectiveApprovalMode}`"
              :disabled="actionSubmitting"
              title="Click to switch safety gate (Auto / Ask / Read-only)"
              @click="cycleApprovalMode"
            >
              <span class="safety-dot" aria-hidden="true"></span>
              <span class="font-mono">Gate: {{ approvalModeLabel }}</span>
            </button>
          </div>
        </template>
      </ChatInputBar>

      <!-- 目标代码仓库挂载抽屉 (Bottom Sheet) -->
      <RepoSelectorSheet
        v-model="showMountRepoModal"
        :current-repo="task?.repoName || ''"
        :all-repos="allRepos"
        :repo-details="repoDetails"
        :allow-unspecified="false"
        @select="doMountRepo"
      />

      <!-- 弹窗与抽屉 -->
      <TaskDiffModal
        v-if="showDiffModal"
        v-model="showDiffModal"
        :repo-name="task?.repoName"
        :diff-summary="modalDiffSummary"
        :mr-url="task?.mrUrl"
        :action-submitting="actionSubmitting"
      />
      <EngineSelectorSheet
        v-if="showEngineSheet"
        v-model="showEngineSheet"
        :current-engine="currentEngine"
        :current-model="getSelectedModelForEngine(currentEngine)"
        :engine-options="engineOptions"
        :refreshing-engine="refreshingEngine"
        :status-message="engineStatusMessage"
        :selected-models-map="selectedModelsMap"
        :models-only="true"
        @select-engine="selectEngine"
        @select-model="selectModelForEngine"
        @refresh="loadEngines(true, $event)"
      />
      <TaskActionModals
        :show-rename="showRenameModal"
        :show-delete="showDeleteConfirm"
        :native-mirror="nativeMirror"
        :initial-title="renameTitleInput"
        :renaming="renaming"
        :deleting="deleting"
        @update:show-rename="showRenameModal = $event"
        @update:show-delete="showDeleteConfirm = $event"
        @confirm-rename="executeRename"
        @confirm-delete="executeDelete"
        @confirm-archive="confirmArchiveFromDeleteModal"
      />
      <ImagePreviewLightbox
        v-if="showImagePreview && previewImageUrl"
        :image-url="previewImageUrl"
        :title="previewImageAlt || undefined"
        @close="closeImagePreview"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useAgentDetail } from '@agent/composables/useAgentDetail'
import DetailHeader from '@agent/components/detail/DetailHeader.vue'
import ChatMessageItem from '@agent/components/detail/ChatMessageItem.vue'
import QueuedPromptCard from '@agent/components/detail/QueuedPromptCard.vue'
import ChatInputBar from '@agent/components/detail/ChatInputBar.vue'
import TaskDiffModal from '@agent/components/common/TaskDiffModal.vue'
import EngineSelectorSheet from '@agent/components/common/EngineSelectorSheet.vue'
import RepoSelectorSheet from '@agent/components/common/RepoSelectorSheet.vue'
import TaskActionModals from '@agent/components/common/TaskActionModals.vue'
import ImagePreviewLightbox from '@agent/components/common/ImagePreviewLightbox.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'

const router = useRouter()

const hasRunningOrchChild = computed(() =>
  orchChildren.value.some((c) => ['RUNNING', 'QUEUED'].includes((c.status || '').toUpperCase()))
)

function openNewChat() {
  router.push({
    name: 'agent-tasks',
    query: { focus: '1', ...(task.value?.repoName ? { repo: task.value.repoName } : {}) },
  })
}

function handleNavBack() {
  if (taskId.value) {
    try {
      const raw = localStorage.getItem('airhelm_task_last_read_map') || '{}'
      const map = JSON.parse(raw)
      const taskUpTime = new Date(task.value?.updatedAt || task.value?.createdAt || 0).getTime()
      map[taskId.value] = Math.max(Date.now(), taskUpTime)
      localStorage.setItem('airhelm_task_last_read_map', JSON.stringify(map))
    } catch {}
  }
  const previous = router.options.history.state.back
  const previousRoute = typeof previous === 'string' ? router.resolve(previous).name : undefined
  if (previousRoute === 'agent-tasks' || previousRoute === 'agent-detail') {
    router.back()
  } else {
    router.push({ name: 'agent-tasks' })
  }
}
const {
  agentAuth,
  onDetailPaired,
  taskId,
  task,
  loading,
  isWorking,
  pendingApproval,
  effectiveApprovalMode,
  approvalModeLabel,
  approveGate,
  approveReadOnly,
  rejectGate,
  cycleApprovalMode,
  isPinned,
  isClientOnline,
  lastSyncTime,
  chatMessages,
  visibleMessages,
  hasEarlierMessages,
  earlierMessagesRemaining,
  loadEarlierMessages,
  displayQueuedPrompts,
  nativeMirror,
  nativeCanSend,
  nativeCanStop,
  nativeControlHint,
  handleUrgentSend,
  actionReceipt,
  dismissActionReceipt,
  userPrompt,
  selectedFiles,
  handleFilesAdded,
  removeDetailFile,
  handleSend,
  engineOptions,
  currentEngine,
  currentEngineLabel,
  getSelectedModelForEngine,
  selectedModelsMap,
  showEngineSheet,
  loadEngines, refreshingEngine, engineStatusMessage,
  selectEngine,
  selectModelForEngine,
  showDiffModal,
  modalDiffSummary,
  diffStats,
  openChangesModal,
  openFilesTab,
  copyThreadId,
  openSpecificFileDiff,
  showActionMenu,
  showDeleteConfirm,
  deleting,
  showRenameModal,
  renameTitleInput,
  renaming,
  actionSubmitting,
  togglePin,
  toggleArchive,
  openRenameModal,
  executeRename,
  promptDelete,
  executeDelete,
  confirmArchiveFromDeleteModal,
  doPause,
  sendQueuedPromptNow,
  recallQueuedPrompt,
  editQueuedPrompt,
  showImagePreview,
  previewImageUrl,
  previewImageAlt,
  openImagePreview,
  closeImagePreview,
  isContentLoading,
  isInitialScrolled,
  showScrollBottom,
  handleScrollToBottomClick,
  scrollToBottom,
  onChatScroll,
  handleTouchStart,
  handleTouchEnd,
  chatScrollRef,
  messagesWrapperRef,
  showMountRepoModal,
  allRepos,
  repoDetails,
  doMountRepo,
  orchChildren,
  openRelatedTask
} = useAgentDetail()
</script>

<style scoped>
.native-control-hint {
  padding: 0 8px 6px;
  color: var(--agent-text-muted, #667085);
  font-size: 12px;
  line-height: 1.4;
}

.native-control-hint a {
  margin-inline-start: 4px;
}

.m-codex-chat {
  display: flex;
  flex-direction: column;
  height: 100% !important;
  height: 100vh !important;
  height: 100dvh !important;
  max-height: 100dvh !important;
  width: 100% !important;
  max-width: 100vw !important;
  box-sizing: border-box;
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
  overflow: hidden;
  overflow-x: hidden;
  position: relative;
}

@media (min-width: 768px) {
  .m-codex-chat {
    padding: 14px 16px 20px;
    align-items: center;
  }
}

/* 详情页统一大卡片容器 (PC 端与列表页对齐，高质感白卡片收拢主体) */
.chat-card-wrapper {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  background: var(--agent-surface, #ffffff);
  overflow: hidden;
  position: relative;
  box-sizing: border-box;
}

@media (min-width: 768px) {
  .chat-card-wrapper {
    max-width: 960px;
    border: 1px solid var(--agent-border, #e2e8f0);
    border-radius: 16px;
    box-shadow: 0 4px 20px -2px rgba(0, 0, 0, 0.05), 0 1px 3px rgba(0, 0, 0, 0.03);
  }
}

/* 会话流主体 (优化底部留白，紧贴输入框，消除过大空白) */
.chat-stream-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  box-sizing: border-box;
  width: 100%;
  padding: 12px 14px 44px 14px;
  background: var(--agent-surface, #ffffff);
  -webkit-overflow-scrolling: touch;
  touch-action: pan-y pinch-zoom;
}

.chat-stream-body.has-floating-diff {
  padding-bottom: 44px;
}

/* 首屏加载骨架屏占位指示器 (轻量内嵌，杜绝整屏闪烁与高度塌陷) */
.session-loading-skeleton {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 12px 0;
  width: 100%;
}

.skeleton-bubble-user {
  align-self: flex-end;
  width: 50%;
  height: 40px;
  background: var(--agent-soft, #f1f5f9);
  border-radius: 16px 16px 4px 16px;
  animation: skeleton-pulse 1.5s ease-in-out infinite;
}

.skeleton-bubble-assistant {
  align-self: flex-start;
  width: 82%;
  padding: 16px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #f1f5f9);
  border-radius: 16px 16px 16px 4px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.skeleton-line {
  height: 12px;
  background: var(--agent-hover, #e2e8f0);
  border-radius: 6px;
  animation: skeleton-pulse 1.5s ease-in-out infinite;
}

.skeleton-line.line-1 { width: 92%; }
.skeleton-line.line-2 { width: 78%; }
.skeleton-line.line-3 { width: 55%; }

.session-loading-hint {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 12px 0;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 13px;
}

@keyframes skeleton-pulse {
  0%, 100% { opacity: 0.7; }
  50% { opacity: 0.35; }
}

.session-loading-placeholder {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 40px 0;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 13px;
}

.ios-loading-spinner-sm {
  width: 16px;
  height: 16px;
  color: var(--agent-text-quiet, #94a3b8);
  animation: ios-spinner-spin 1s steps(8, end) infinite;
}

@keyframes ios-spinner-spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.messages-wrapper {
  display: flex;
  flex-direction: column;
  gap: 18px;
  width: 100%;
  max-width: 960px;
  margin: 0 auto;
  box-sizing: border-box;
}

.messages-wrapper.is-measuring {
  opacity: 0 !important;
  pointer-events: none;
}

/* 快速回到底部贴片 (上滑超过 60px 悬浮在输入框上层) */
.btn-scroll-bottom {
  pointer-events: auto;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  color: var(--agent-text-secondary, #374151);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  touch-action: manipulation;
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.12), 0 1px 3px rgba(0, 0, 0, 0.06);
  transition: transform 0.15s ease, background 0.15s ease, box-shadow 0.15s ease;
}

.btn-scroll-bottom:hover {
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
}

.btn-scroll-bottom:active {
  transform: scale(0.92);
}

.scroll-bottom-arrow-svg {
  width: 17px;
  height: 17px;
}

.scroll-bottom-fade-enter-active,
.scroll-bottom-fade-leave-active {
  transition: all 0.2s cubic-bezier(0.16, 1, 0.3, 1);
}

.scroll-bottom-fade-enter-from,
.scroll-bottom-fade-leave-to {
  opacity: 0;
  transform: translateY(8px) scale(0.85);
}

/* Codex 消息底栏反应行 (复刻截图 7) */
.assistant-reaction-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 10px;
  padding-left: 2px;
}

.reaction-icons {
  display: flex;
  align-items: center;
  gap: 4px;
}

.btn-react {
  background: transparent;
  border: none;
  width: 32px;
  height: 32px;
  color: var(--agent-text-quiet, #9ca3af);
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-react:hover,
.btn-react:active {
  color: var(--agent-text, #111827);
  background: var(--agent-soft, #f3f4f6);
}

.react-svg {
  width: 15px;
  height: 15px;
}

.react-timestamp {
  font-size: 11.5px;
  color: var(--agent-text-quiet, #9ca3af);
}

.btn-confirm-archive {
  padding: 8px 14px;
  border-radius: 6px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #334155);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}
.btn-confirm-archive:hover {
  background: var(--agent-hover, #e2e8f0);
}

/* 居中代码变动浮动胶囊 (悬浮在输入栏上层，不顶开下方文案与输入框) */
.input-top-diff-strip {
  display: flex;
  justify-content: center;
  width: 100%;
  pointer-events: none;
}

.input-top-mount-strip {
  display: flex;
  justify-content: center;
  margin-bottom: 6px;
  width: 100%;
}

.btn-mount-repo-pill {
  pointer-events: auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--agent-blue-surface, #eff6ff);
  border: 1px solid var(--agent-blue-border, #bfdbfe);
  color: var(--agent-blue-text, #1d4ed8);
  padding: 4px 12px;
  border-radius: 9999px;
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  box-shadow: 0 1px 3px rgba(37, 99, 235, 0.08);
  transition: all 0.18s ease;
}

.btn-mount-repo-pill:hover,
.btn-mount-repo-pill:active {
  background: var(--agent-blue-surface, #dbeafe);
  border-color: var(--agent-blue-border, #93c5fd);
  transform: translateY(-1px);
}

.btn-mount-repo-pill .m-arrow {
  font-weight: 700;
  margin-left: 2px;
}

.floating-diff-capsule {
  pointer-events: auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: rgba(var(--agent-surface-rgb, 255, 255, 255), 0.96);
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
  border: 1px solid var(--agent-border, #e2e8f0);
  box-shadow: 0 4px 14px rgba(15, 23, 42, 0.08), 0 1px 3px rgba(15, 23, 42, 0.04);
  padding: 4px 12px;
  border-radius: 9999px;
  cursor: pointer;
  touch-action: manipulation;
  transition: all 0.18s ease;
}

.floating-diff-capsule:hover {
  background: var(--agent-canvas, #f8fafc);
  border-color: var(--agent-border-strong, #cbd5e1);
  transform: translateY(-1px);
  box-shadow: 0 4px 10px rgba(0, 0, 0, 0.08);
}

.floating-diff-capsule:active {
  transform: translateY(0);
}

.fdc-label {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--agent-text-secondary, #4b5563);
  margin-right: 6px;
}

.fdc-stats {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.2;
}

.fdc-add {
  color: var(--agent-green-text, #16a34a);
}

.fdc-del {
  color: var(--agent-red-text, #dc2626);
}

/* 历史日志翻看加载提示条 */
.load-earlier-messages-bar {
  display: flex;
  justify-content: center;
  padding: 8px 0 16px;
  width: 100%;
}

.btn-load-earlier {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 14px;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  border-radius: 9999px;
  color: var(--agent-text-secondary, #475569);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.04);
  transition: all 0.15s ease;
  user-select: none;
  touch-action: manipulation;
}

.btn-load-earlier:hover,
.btn-load-earlier:active {
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-text, #1e293b);
  transform: translateY(-1px);
}

.earlier-arrow {
  font-weight: 700;
  font-size: 11px;
}

.orch-nav-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  overflow-x: auto;
  border-bottom: 1px solid var(--agent-border, rgba(148, 163, 184, 0.2));
  background: var(--agent-surface-soft, rgba(148, 163, 184, 0.06));
  flex-shrink: 0;
}
.orch-nav-label {
  font-size: 11.5px;
  color: var(--agent-text-quiet, #64748b);
  white-space: nowrap;
}
.orch-nav-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 10px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, rgba(148, 163, 184, 0.28));
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #1e293b);
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
}
.orch-nav-pill.is-parent {
  border-color: rgba(99, 102, 241, 0.35);
  color: #4f46e5;
}
.orch-nav-pill.is-running {
  border-color: rgba(59, 130, 246, 0.45);
  color: #2563eb;
}
.orch-nav-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #22c55e;
}
.orch-nav-pill.is-running .orch-nav-dot {
  background: #3b82f6;
}
.orch-nav-round {
  font-size: 11px;
  opacity: 0.75;
  font-variant-numeric: tabular-nums;
}

.detail-top-status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.detail-safety-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin: 0 8px 6px;
  padding: 3px 10px;
  border-radius: 9999px;
  font-size: 11.5px;
  font-weight: 600;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text-secondary, #475569);
  cursor: pointer;
}

.detail-safety-pill .safety-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #94a3b8;
}

.detail-safety-pill.is-ask {
  border-color: #fcd34d;
  background: #fffbeb;
  color: #b45309;
}

.detail-safety-pill.is-ask .safety-dot {
  background: #f59e0b;
}

.detail-safety-pill.is-read-only {
  border-color: #93c5fd;
  background: #eff6ff;
  color: #1d4ed8;
}

.detail-safety-pill.is-read-only .safety-dot {
  background: #3b82f6;
}

.approval-gate-card {
  border: 1.5px solid #f59e0b;
  background: linear-gradient(180deg, rgba(255, 251, 235, 0.95) 0%, rgba(254, 243, 199, 0.45) 100%);
  border-radius: 14px;
  padding: 14px 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  box-shadow: 0 4px 14px rgba(245, 158, 11, 0.12);
}

.approval-gate-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.approval-gate-badge {
  font-size: 10.5px;
  font-weight: 700;
  letter-spacing: 0.05em;
  color: #b45309;
  background: #fef3c7;
  border: 1px solid #fcd34d;
  border-radius: 6px;
  padding: 2px 7px;
}

.approval-gate-engine {
  font-size: 11px;
  color: #78350f;
}

.approval-gate-title {
  font-size: 14px;
  font-weight: 600;
  color: #1f2937;
  line-height: 1.4;
}

.approval-gate-preview {
  font-size: 12.5px;
  color: #4b5563;
  background: rgba(255, 255, 255, 0.8);
  border: 1px solid rgba(217, 119, 6, 0.25);
  border-radius: 8px;
  padding: 8px 10px;
  white-space: pre-wrap;
  word-break: break-word;
}

.approval-gate-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.btn-approval-approve,
.btn-approval-readonly,
.btn-approval-reject {
  padding: 7px 14px;
  border-radius: 9px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid transparent;
  transition: transform 0.12s ease, opacity 0.12s ease;
}

.btn-approval-approve:disabled,
.btn-approval-readonly:disabled,
.btn-approval-reject:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.btn-approval-approve {
  background: #0f172a;
  color: #ffffff;
}

.btn-approval-readonly {
  background: #eff6ff;
  color: #1d4ed8;
  border-color: #bfdbfe;
}

.btn-approval-reject {
  background: #ffffff;
  color: #dc2626;
  border-color: #fecaca;
}
</style>
