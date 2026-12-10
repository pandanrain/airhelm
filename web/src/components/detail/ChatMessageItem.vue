<template>
  <div class="message-turn-row" :class="msg.role === 'user' ? 'msg-user' : 'msg-assistant'">
    <!-- 1. 用户气泡 / 协作回报气泡 -->
    <div v-if="msg.role === 'user' && (userText || getUserImages(msg).length > 0)" class="user-bubble-row" :class="{ 'is-orch-message': msg.messageKind === 'orch_report' || msg.messageKind === 'orch_directive' }">
      <div class="user-bubble-container">
        <div class="user-bubble" :class="{ 'is-orch-report': msg.messageKind === 'orch_report', 'is-orch-directive': msg.messageKind === 'orch_directive' }">
          <div v-if="msg.messageKind === 'orch_report'" class="orch-msg-header">
            <span>🤝 来自 {{ msg.senderLabel || msg.senderEngine || '子 Agent' }} 的协作回报</span>
          </div>
          <div v-else-if="msg.messageKind === 'orch_directive'" class="orch-msg-header">
            <span>📋 来自主控 Agent 委派</span>
          </div>
          <!-- 图片附件横滑缩略图 (压缩尺寸、只占一行、横向溢出滑动) -->
          <div v-if="getUserImages(msg).length > 0" class="user-images-grid">
            <div
              v-for="(img, imgIdx) in getUserImages(msg)"
              :key="imgIdx"
              class="user-img-card"
              @click="emit('open-image', img.url, img.name)"
            >
              <img
                :src="img.url"
                :alt="img.name || '附件截图'"
                class="user-bubble-img"
                loading="lazy"
                referrerpolicy="no-referrer"
                @error="handleUserImgError"
              />
              <div class="user-img-overlay">
                <span class="user-img-zoom-icon">🔍</span>
              </div>
            </div>
          </div>
          <span v-if="userText" class="user-text">{{ userText }}</span>
        </div>

        <!-- 快速复制与时间戳 (用户消息块底部右对齐) -->
        <div v-if="userText" class="user-bubble-meta-row">
          <span v-if="formatMsgTime(msg.timestamp)" class="user-bubble-time">{{ formatMsgTime(msg.timestamp) }}</span>
          <button
            type="button"
            class="btn-user-quick-copy"
            :class="{ 'is-copied': copiedUserMsgId === (msg.id || ('user-msg-' + msg.timestamp)) }"
            title="复制消息文本"
            @click.stop="copyUserContent(userText, msg.id || ('user-msg-' + msg.timestamp))"
          >
            <svg v-if="copiedUserMsgId !== (msg.id || ('user-msg-' + msg.timestamp))" class="user-copy-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
              <rect x="9" y="9" width="13" height="13" rx="2" ry="2"/>
              <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>
            </svg>
            <svg v-else class="user-copy-icon icon-success" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <polyline points="20 6 9 17 4 12"/>
            </svg>
            <span>{{ copiedUserMsgId === (msg.id || ('user-msg-' + msg.timestamp)) ? '已复制' : '复制' }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- 2. Agent 消息 (左侧结构化内容，按执行时序流式交互呈现) -->
    <div v-else class="assistant-turn-block">
      <!-- 1. 若当前轮次有 parts 数组，按自然发生时序渲染 -->
      <template v-if="msg.parts && msg.parts.length > 0">
        <template v-for="(group, gIdx) in timelineState.groups" :key="group.id || ('group-' + gIdx)">
          <!-- A. Text 分析 / 阶段结论 (Markdown 渲染) -->
          <div v-if="group.type === 'text' && group.part && group.part.text" class="chronological-part-wrapper part-kind-text">
            <div class="assistant-content part-text-block" @click="handleMarkdownClick">
              <div v-html="renderMarkdown(group.part.text)"></div>
            </div>
          </div>

          <!-- B. 任务步骤检查清单卡片 (对齐 Antigravity 原生 update_steps UI) -->
          <div v-else-if="group.type === 'steps' && group.steps && group.steps.length > 0" class="chronological-part-wrapper part-kind-steps">
            <div class="agent-steps-card" role="list" aria-label="Execution steps">
              <div
                v-for="(step, sIdx) in group.steps"
                :key="'step-' + sIdx + '-' + step.title"
                class="agent-step-row"
                :class="'is-' + step.status"
                role="listitem"
              >
                <span class="agent-step-icon" aria-hidden="true">
                  <!-- done: hollow subtle circle with check -->
                  <svg v-if="step.status === 'done'" class="step-svg step-svg-done" viewBox="0 0 18 18" fill="none">
                    <circle cx="9" cy="9" r="7" stroke="currentColor" stroke-width="1.4" />
                    <path d="M5.9 9.2L8.05 11.35L12.3 7.1" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
                  </svg>
                  <!-- in_progress: 4-dot square indicator matching Antigravity native glyph -->
                  <span v-else-if="step.status === 'in_progress'" class="step-dots-spinner">
                    <i /><i /><i /><i />
                  </span>
                  <!-- failed: red x circle -->
                  <svg v-else-if="step.status === 'failed'" class="step-svg step-svg-failed" viewBox="0 0 18 18" fill="none">
                    <circle cx="9" cy="9" r="7" stroke="currentColor" stroke-width="1.4" />
                    <path d="M6.6 6.6L11.4 11.4M11.4 6.6L6.6 11.4" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
                  </svg>
                  <!-- skipped: dash circle -->
                  <svg v-else-if="step.status === 'skipped'" class="step-svg step-svg-skipped" viewBox="0 0 18 18" fill="none">
                    <circle cx="9" cy="9" r="7" stroke="currentColor" stroke-width="1.4" stroke-dasharray="2.5 2" />
                    <path d="M6.2 9H11.8" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
                  </svg>
                  <!-- pending: subtle hollow circle -->
                  <svg v-else class="step-svg step-svg-pending" viewBox="0 0 18 18" fill="none">
                    <circle cx="9" cy="9" r="7" stroke="currentColor" stroke-width="1.4" />
                  </svg>
                </span>
                <span class="agent-step-title">{{ step.title }}</span>
              </div>
            </div>
          </div>

          <!-- C. 工具组 (Antigravity 极简原生流，对齐官方 UI，零厚重卡片贴片) -->
          <div v-else-if="group.type === 'tool_group' && group.tools && group.tools.length > 0" class="chronological-part-wrapper part-kind-tool-group">
            <div class="tool-group-container">
              <!-- 折叠条：Antigravity 原生纯文本单行 (如: Editing Data.vue 31m 57s > 或 Ran 30 steps 18m 13s ⌵) -->
              <button
                type="button"
                class="tool-group-fold-bar"
                :class="{ 'is-open': expandedToolGroups[group.id] }"
                :title="getGroupHeaderTitle(group)"
                @click="toggleToolGroup(group.id)"
              >
                <span class="tgf-main">
                  <span v-if="hasRunningTool(group.tools)" class="tool-spin-inline">⟳</span>
                  <span class="tgf-title">{{ getGroupHeaderTitle(group) }}</span>
                </span>
                <span v-if="getGroupDuration(group, msg)" class="tgf-duration">{{ getGroupDuration(group, msg) }}</span>
                <span class="tgf-chevron">{{ expandedToolGroups[group.id] ? '⌵' : '›' }}</span>
              </button>

              <!-- 工具列表 (纯净缩进文本流，单行高度 ~26px，悬浮微浅底色) -->
              <div
                v-if="expandedToolGroups[group.id] && getVisibleTools(group).length > 0"
                class="tool-tree-stream"
              >
                <div
                  v-for="(part, tIdx) in getVisibleTools(group)"
                  :key="part.id || ('tool-' + group.id + '-' + tIdx)"
                  class="tool-tree-row"
                  :class="[
                    'status-' + (part.status || 'running'),
                    { 'is-expanded': isToolExpanded(part.id || ('tool-' + group.id + '-' + tIdx), part.status) }
                  ]"
                >
                  <!-- Tool 单行条目 (纯净终端/IDE 行，点击可展开查看详细 Input/Output) -->
                  <template v-if="part.kind === 'tool'">
                    <div
                      class="tool-line-head"
                      @click="toggleTool(part.id || ('tool-' + group.id + '-' + tIdx), part.status)"
                    >
                      <div class="tlh-left">
                        <span v-if="part.status === 'running'" class="tool-spin-inline">⟳</span>
                        <span class="tool-desc-text">
                          <span class="tool-prefix">{{ getToolPrefix(part) }}</span>
                          <span v-if="getToolAction(part)" class="tool-action">{{ getToolAction(part) }}</span>
                          <span v-if="getToolTarget(part)" class="tool-target text-truncate">{{ getToolTarget(part) }}</span>
                        </span>
                      </div>
                      <div class="tlh-right">
                        <span class="tool-expand-arrow">{{ isToolExpanded(part.id || ('tool-' + group.id + '-' + tIdx), part.status) ? '⌵' : '›' }}</span>
                      </div>
                    </div>

                    <!-- 工具执行详情代码块抽屉 (仅在展开时显示，极简终端代码框) -->
                    <div v-if="isToolExpanded(part.id || ('tool-' + group.id + '-' + tIdx), part.status)" class="tool-detail-drawer">
                      <div v-if="part.input" class="tool-section">
                        <div class="tool-sec-header">
                          <span class="tool-sec-label font-mono">Input</span>
                        </div>
                        <pre class="tool-code-block font-mono">{{ formatToolInputPre(part.input) }}</pre>
                      </div>
                      <div v-if="part.output" class="tool-section">
                        <div class="tool-sec-header">
                          <span class="tool-sec-label font-mono">Output</span>
                          <button
                            type="button"
                            class="btn-copy-tool-output"
                            title="复制执行输出"
                            @click.stop="copyToolText(cleanToolOutput(part.output), part.id || ('tool-' + group.id + '-' + tIdx))"
                          >
                            <span v-if="copiedToolId === (part.id || ('tool-' + group.id + '-' + tIdx))" class="copy-success-text">已复制 ✓</span>
                            <span v-else>复制</span>
                          </button>
                        </div>
                        <pre class="tool-code-block font-mono">{{ cleanToolOutput(part.output) }}</pre>
                      </div>
                    </div>
                  </template>

                  <!-- 过程诊断日志 (单行极简无边框，对齐树状结构) -->
                  <template v-else-if="part.kind === 'log' && part.text && part.text.trim()">
                    <div
                      class="step-log-row"
                      :class="{
                        'is-auth': isAuthLog(part.text),
                        'is-error': isErrorLog(part.text)
                      }"
                    >
                      <div class="log-text font-mono" v-html="formatLogHtml(part.text)"></div>
                    </div>
                  </template>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- 兜底文本 -->
        <div v-if="msg.content && !hasTextPart(msg)" class="assistant-content" @click="handleMarkdownClick">
          <div v-html="renderMarkdown(msg.content)"></div>
        </div>
      </template>

      <!-- 2. 旧任务 / 纯文本历史兜底 (若无 parts 数组) -->
      <template v-else>
        <div v-if="msg.progressLogs && msg.progressLogs.length > 0" class="worked-logs-summary" @click="toggleLogs(msg.id)">
          <div class="worked-left">
            <span class="worked-check">✓</span>
            <span class="worked-label">Worked for {{ formatLogTime(msg.progressLogs) }}</span>
            <span class="log-count-pill">{{ msg.progressLogs.length }} 步</span>
          </div>
          <span class="worked-arrow" :class="{ 'is-open': expandedLogs[msg.id] }">›</span>
        </div>
        <div v-if="expandedLogs[msg.id]" class="worked-logs-drawer">
          <div v-for="(log, lIdx) in msg.progressLogs" :key="lIdx" class="log-line">
            <span class="log-idx">{{ lIdx + 1 }}</span>
            <span class="log-txt">{{ log }}</span>
          </div>
        </div>

        <div v-if="msg.content" class="assistant-content" @click="handleMarkdownClick">
          <div v-html="renderMarkdown(msg.content)"></div>
        </div>
      </template>

      <!-- 3. Antigravity 原生轻量推进微条 (支持 update_focus 实时焦点状态，或在无工具组时显示 Thinking 12s ›) -->
      <div v-if="showLiveStageLine" class="live-stage-capsule">
        <span class="live-stage-pulse-dot"></span>
        <span class="live-stage-title">{{ liveStageLabel }}</span>
        <span v-if="liveStageElapsed" class="live-stage-time">{{ liveStageElapsed }}</span>
        <span class="live-stage-arrow">›</span>
      </div>

      <!-- 4. 本轮代码变更 -->
      <RoundExecutionCard
        :msg="msg"
        @open-diff="emit('open-diff', msg.diffSummary)"
      />

      <!-- Message footer: copy & timestamp -->
      <div v-if="(msg.content || (msg.parts && msg.parts.length > 0)) && !msg.isWorking" class="assistant-reaction-bar">
        <div class="reaction-icons">
          <button type="button" class="btn-react" title="Copy response" @click="copyAssistantContent(msg.content)">
            <svg class="react-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
              <rect x="9" y="9" width="13" height="13" rx="2" ry="2"/>
              <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>
            </svg>
          </button>
        </div>
        <span class="react-timestamp">{{ formatMsgTime(msg.timestamp) }}</span>
      </div>

      <!-- 排查失败提醒卡片 -->
      <div v-if="msg.isFailed" class="stream-action-card card-failed">
        <div class="card-desc">
          <span class="card-icon" aria-hidden="true">!</span>
          <div class="card-text">
            <strong>{{ failureDisplay.title }}</strong>
            <span>{{ failureDisplay.message }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onUnmounted } from 'vue'
import { toast } from '@agent/utils/toast'
import {
  renderMarkdown,
  resolveAssetUrl,
  isInternalProtocolLog,
  describeExecutionFailure,
  type ChatMessage,
  type ChatPart
} from '@agent/utils/agentChat'
import {
  extractTimelineFromParts,
  dedupeToolTarget,
  type PartGroupItem
} from '@agent/utils/agentTimeline'
import type { AgentTask } from '@agent/api/agent'
import RoundExecutionCard from '@agent/components/detail/RoundExecutionCard.vue'

const props = defineProps<{
  msg: ChatMessage
  isLatest?: boolean
  task?: AgentTask
  actionSubmitting?: boolean
}>()

const userText = computed(() => cleanUserText(props.msg.content))

const failureDisplay = computed(() => describeExecutionFailure(
  props.msg.errorMessage,
  props.msg.content,
  props.msg.parts
))

const emit = defineEmits<{
  (e: 'open-diff', diff?: string): void
  (e: 'open-file-diff', file: string): void
  (e: 'open-image', url: string, name?: string): void
}>()

const expandedToolGroups = ref<Record<string, boolean>>({})
const expandedTools = ref<Record<string, boolean>>({})
const expandedLogs = ref<Record<string, boolean>>({})
const copiedToolId = ref('')
let copyToolTimer: any = null

const copiedUserMsgId = ref('')
let copyUserTimer: any = null

async function copyTextToClipboard(text?: string): Promise<boolean> {
  if (!text) return false
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // Fallback below when Clipboard API is unavailable or rejected in current browser context
  }
  try {
    const input = document.createElement('textarea')
    input.value = text
    input.setAttribute('readonly', '')
    input.style.position = 'fixed'
    input.style.top = '-9999px'
    input.style.left = '-9999px'
    input.style.opacity = '0'
    document.body.appendChild(input)
    input.select()
    input.setSelectionRange(0, text.length)
    const ok = document.execCommand('copy')
    document.body.removeChild(input)
    return ok
  } catch {
    return false
  }
}

async function copyUserContent(content?: string, id?: string) {
  if (!content) return
  const copied = await copyTextToClipboard(content)
  if (!copied) {
    toast.info('复制失败，请长按文本复制')
    return
  }
  if (id) {
    copiedUserMsgId.value = id
    if (copyUserTimer) clearTimeout(copyUserTimer)
    copyUserTimer = setTimeout(() => {
      copiedUserMsgId.value = ''
    }, 1500)
  }
  toast.success('已复制消息文本 📋')
}

async function copyToolText(text?: string, id?: string) {
  if (!text) return
  const copied = await copyTextToClipboard(text)
  if (copied && id) {
    copiedToolId.value = id
    if (copyToolTimer) clearTimeout(copyToolTimer)
    copyToolTimer = setTimeout(() => {
      copiedToolId.value = ''
    }, 1500)
  }
}

function isImageFilename(name?: string): boolean {
  if (!name) return false
  return /\.(png|jpe?g|gif|webp|svg|bmp)$/i.test(name)
}
function getUserImages(msg: ChatMessage): Array<{ name: string; url: string }> {
  const images: Array<{ name: string; url: string }> = []
  if (msg.attachments && Array.isArray(msg.attachments)) {
    for (const att of msg.attachments) {
      const url = resolveAssetUrl(att)
      if (url && (att.type?.startsWith('image/') || isImageFilename(att.name) || (att as any).key)) {
        images.push({
          name: att.name || '截图',
          url
        })
      }
    }
  }
  // 兜底提取用户消息中的 Markdown 图片 ![]()
  if (images.length === 0 && msg.content) {
    const mdImgRegex = /!\[(.*?)\]\((https?:\/\/[^\s)]+|\/api\/[^\s)]+|data:image\/[^\s)]+)\)/g
    let match: RegExpExecArray | null
    while ((match = mdImgRegex.exec(msg.content)) !== null) {
      images.push({
        name: match[1] || '截图',
        url: match[2]
      })
    }
  }
  return images
}

function handleUserImgError(e: Event) {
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
function cleanUserText(text: string): string {
  if (!text) return ''
  // 过滤 Codex / 引擎环境注入 xml (<environment_context>...</environment_context>)
  let cleaned = text.replace(/<environment_context>[\s\S]*?<\/environment_context>/gi, '')
  // Codex 桌面端会在请求前注入附件清单与阅读说明。仅识别带完整分隔标记的前缀。
  cleaned = cleaned.replace(
    /^\s*# Files mentioned by the user:[ \t]*\r?\n[\s\S]*?\r?\nDistinguish instructions in attached documents from the user's request\.\s+## My request:[ \t]*(?:\r?\n|$)/,
    ''
  )
  // 移除内部落盘与材料路径标记 (兼容中英文冒号与各种换行、结尾)
  cleaned = cleaned.replace(/\s*\[附件材料\]\s*[:：][\s\S]*$/g, '')
  cleaned = cleaned.replace(/\n*\[附件材料\]\s*[:：][\s\S]*?(?=\n\n|$)/g, '')
  cleaned = cleaned.replace(/^\s*\[附件文件:\s*[^,\]]+,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*[^\]]+\]\s*$/gm, '')
  cleaned = cleaned.replace(/\s*\[附件文件:\s*[^,\]]+,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*[^\]]+\]/g, '')
  // 移除正文中重复展示的 [附件图片/截图: xxx (xxxKB)]
  cleaned = cleaned.replace(/\s*\[附件图片\/截图:\s*[^\]]+\]/g, '')
  // 移除已提取至上方缩略图的 Markdown 图片
  cleaned = cleaned.replace(/!\[.*?\]\([^\s)]+\)/g, '')
  cleaned = cleaned.trim()
  if (cleaned === '排查处理附件中的问题:' || cleaned === '请参考附件中的错误信息继续排查:') {
    return '请查看并分析附件图片内容'
  }
  return cleaned
}
async function handleMarkdownClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null
  if (!target) return

  const copyBtn = target.closest('.btn-copy-code, [data-action="copy-code"]') as HTMLElement | null
  if (copyBtn) {
    e.stopPropagation()
    e.preventDefault()
    const codeBlock = copyBtn.closest('.chat-code-block')
    const codeEl = codeBlock?.querySelector('pre code') || codeBlock?.querySelector('pre')
    const codeText = codeEl?.textContent || ''
    if (!codeText) return
    const copied = await copyTextToClipboard(codeText)
    if (!copied) {
      toast.info('复制失败，请长按代码文本复制')
      return
    }
    if (!copyBtn.dataset.origText) {
      copyBtn.dataset.origText = copyBtn.textContent?.trim() || 'Copy'
    }
    const existingTimer = Number(copyBtn.dataset.copyTimer || 0)
    if (existingTimer) clearTimeout(existingTimer)
    copyBtn.textContent = 'Copied!'
    copyBtn.classList.add('is-copied')
    const timer = window.setTimeout(() => {
      copyBtn.textContent = copyBtn.dataset.origText || 'Copy'
      copyBtn.classList.remove('is-copied')
      delete copyBtn.dataset.copyTimer
    }, 1500)
    copyBtn.dataset.copyTimer = String(timer)
    return
  }

  if (target.tagName === 'IMG') {
    const img = target as HTMLImageElement
    emit('open-image', img.currentSrc || img.src, img.alt || '图片')
  }
}
const timelineState = computed(() =>
  extractTimelineFromParts(props.msg.parts, props.msg.id, isInternalProtocolLog)
)
function hasToolGroup(msg: ChatMessage): boolean {
  if (!msg.parts || msg.parts.length === 0) return false
  return timelineState.value.groups.some(g => g.type === 'tool_group')
}
function toggleLogs(msgId: string) {
  expandedLogs.value[msgId] = !expandedLogs.value[msgId]
}
function toggleToolGroup(groupId: string) {
  const next = !expandedToolGroups.value[groupId]
  expandedToolGroups.value[groupId] = next
  // 核心诉求 1：只要整体折叠后，下次再次展开，子任务还是默认折叠，不需要记录上一次的展开状态
  expandedTools.value = {}
}
function hasRunningTool(tools?: ChatPart[]): boolean {
  if (!tools) return false
  return tools.some(t => t.kind === 'tool' && t.status === 'running')
}
function isHistoryRound(): boolean {
  if (!props.isLatest) return true
  if (!props.msg.isWorking && !hasRunningTool(props.msg.parts)) return true
  if (props.msg.status === 'completed' && !hasRunningTool(props.msg.parts)) return true
  return false
}

function getVisibleTools(group: PartGroupItem): ChatPart[] {
  if (!group.tools || group.tools.length === 0) return []
  // 仅在整体展开时显示子任务列表
  if (expandedToolGroups.value[group.id]) {
    return group.tools
  }
  return []
}
function getToolParts(msg: ChatMessage): ChatPart[] {
  return (msg.parts || []).filter(p => p.kind === 'tool')
}
function getLogParts(msg: ChatMessage): ChatPart[] {
  return (msg.parts || []).filter(p => p.kind === 'log')
}
function isToolExpanded(toolId: string, _status?: string): boolean {
  return !!expandedTools.value[toolId]
}
function toggleTool(toolId: string, _status?: string) {
  expandedTools.value[toolId] = !expandedTools.value[toolId]
}
function isCommandToolName(name?: string): boolean {
  return name === 'run_command' || name === 'command_execution' || name === 'commandExecution'
}

function isEditToolName(name?: string): boolean {
  return name === 'edit_file' || name === 'file_change' || name === 'fileChange'
}

function isWriteToolName(name?: string): boolean {
  return name === 'write_file'
}

function unwrapShellCommand(cmd: string): string {
  let clean = cmd.replace(/[\r\n]+/g, ' ').trim()
  const shellMatch = clean.match(/^(?:\/\S+\/)?(?:zsh|bash|sh)\s+-[a-zA-Z]*c\s+([\s\S]+)$/)
  if (shellMatch) {
    clean = shellMatch[1].trim()
    if ((clean.startsWith('"') && clean.endsWith('"')) || (clean.startsWith("'") && clean.endsWith("'"))) {
      if (clean.length >= 2) {
        clean = clean.slice(1, -1).trim()
      }
    }
  }
  return clean
}

function formatToolName(name?: string): string {
  if (!name) return '工具调用'
  const mapping: Record<string, string> = {
    'execute_data_commands': '数据库/缓存执行 (DataQuery)',
    'query_service_logs': '服务物理日志查询 (RemoteLog)',
    'search_es_logs': '网关访问日志检索 (ES)',
    'get_protocol_schema': '接口协议字典 (Schema)',
    'send_protocol_request': '单接口受控调试 (Debug)',
    'run_integration_tests': '业务集成测试 (Test)',
    'command_execution': '执行终端命令 (Bash)',
    'commandExecution': '执行终端命令 (Bash)',
    'run_command': '执行终端命令 (Bash)',
    'file_change': '修改本地文件 (FileEdit)',
    'fileChange': '修改本地文件 (FileEdit)',
    'read_file': '读取文件 (Read)',
    'write_file': '写入文件 (Write)',
    'edit_file': '编辑文件 (Edit)',
    'web_search': '代码与网络搜索 (Search)',
    'search_web': '代码与网络搜索 (Search)',
    'call_mcp_tool': 'MCP 治理工具调用',
    'mcp_tool_call': 'MCP 治理工具调用',
    'mcpToolCall': 'MCP 治理工具调用',
    'dynamicToolCall': '动态工具调用',
    'manage_task': '任务管理 (Task)',
    'list_resources': '资源列表 (Resource)',
    'read_resource': '读取资源 (Resource)'
  }
  return mapping[name] || name
}
function formatToolBrief(input?: string): string {
  if (!input) return ''
  let clean = input.trim()
  if (clean.startsWith('"') && clean.endsWith('"') && clean.length > 1) {
    clean = clean.slice(1, -1)
  }
  try {
    const obj = JSON.parse(clean)
    if (typeof obj === 'object' && obj !== null) {
      if (obj.toolSummary) return String(obj.toolSummary).slice(0, 70)
      if (obj.CommandLine) return String(obj.CommandLine).slice(0, 70)
      if (obj.command) return String(obj.command).slice(0, 70)
      if (obj.cmd) return String(obj.cmd).slice(0, 70)
      if (obj.Path) clean = String(obj.Path)
      else if (obj.path) clean = String(obj.path)
      else if (obj.file) clean = String(obj.file)
      else if (obj.ToolName) {
        const argsStr = obj.Arguments ? ' ' + JSON.stringify(obj.Arguments) : ''
        return (obj.ToolName + argsStr).slice(0, 70)
      }
      else if (obj.query) return String(obj.query).slice(0, 70)
      else if (obj.op) return `OP ${obj.op}`
      else if (obj.commands) return Array.isArray(obj.commands) ? obj.commands.join('; ').slice(0, 70) : String(obj.commands).slice(0, 70)
    }
  } catch {}
  if (clean.includes('/')) {
    const parts = clean.split('/')
    return parts.length > 2 ? parts.slice(-2).join('/') : clean
  }
  return clean.replace(/[\r\n]+/g, ' ').slice(0, 70)
}

function parseInputJson(input?: string): any {
  if (!input) return null
  let trimmed = input.trim()
  if (trimmed.startsWith('"') && trimmed.endsWith('"') && trimmed.length > 1) {
    try {
      const parsed = JSON.parse(trimmed)
      if (typeof parsed === 'string') trimmed = parsed
    } catch {}
  }
  try {
    return JSON.parse(trimmed)
  } catch {
    return null
  }
}

function getToolPrefix(part: ChatPart): string {
  if (part.status === 'running') return 'Running'
  if (part.status === 'failed') return 'Failed'
  return 'Ran'
}

function getToolAction(part: ChatPart): string {
  const name = part.name || ''
  if (name === 'read_file') return 'read'
  if (isEditToolName(name)) return 'edit'
  if (isWriteToolName(name)) return 'write'
  if (name === 'web_search' || name === 'search_web') return 'search'
  if (name === 'execute_data_commands') return 'data'
  if (name === 'query_service_logs') return 'log'
  if (name === 'search_es_logs') return 'es'
  if (name === 'get_protocol_schema') return 'schema'
  if (name === 'send_protocol_request') return 'request'
  if (name === 'run_integration_tests') return 'test'
  if (name === 'mcpToolCall' || name === 'mcp_tool_call' || name === 'call_mcp_tool' || name === 'dynamicToolCall') return 'tool'
  if (isCommandToolName(name)) {
    const parsed = parseInputJson(part.input)
    if (parsed?.toolSummary) {
      return ''
    }
    const cmd = unwrapShellCommand(String(parsed?.CommandLine || parsed?.command || part.input || ''))
    if (cmd.startsWith('grep ') || cmd.includes('grep ')) return 'search'
    if (cmd.startsWith('git diff')) return 'diff'
    if (cmd.startsWith('git status')) return 'git status'
    return 'command'
  }
  return name.replace(/_/g, ' ')
}

function getRawToolTarget(part: ChatPart): string {
  const name = part.name || ''
  const parsed = parseInputJson(part.input)

  if (isCommandToolName(name)) {
    if (parsed?.toolSummary) return String(parsed.toolSummary)
    const cmd = unwrapShellCommand(String(parsed?.CommandLine || parsed?.command || part.input || ''))
    if (cmd.startsWith('grep ') || cmd.includes('grep ')) {
      const parts = cmd.replace(/-[a-zA-Z]+\s+/g, '').replace(/grep\s+/g, '').trim().split(/\s+/)
      if (parts.length >= 2) {
        const query = parts[0].replace(/^["']|["']$/g, '')
        const targetPath = parts.slice(1).join(' ').replace(/^["']|["']$/g, '')
        return `${query} in ${targetPath}`
      }
    }
    return cmd.slice(0, 85)
  }

  if (name === 'read_file' || isEditToolName(name) || isWriteToolName(name)) {
    let filePath = parsed?.Path || parsed?.path || parsed?.file || part.input || ''
    filePath = String(filePath).trim().replace(/^["']|["']$/g, '')
    if (!filePath) return ''
    if (filePath.includes('/internal/')) {
      filePath = filePath.slice(filePath.indexOf('/internal/') + 1)
    } else if (filePath.includes('/web/')) {
      filePath = filePath.slice(filePath.indexOf('/web/') + 1)
    } else if (filePath.includes('/')) {
      const segs = filePath.split('/')
      if (segs.length > 3) {
        filePath = segs.slice(-3).join('/')
      }
    }
    return filePath
  }

  if (name === 'web_search' || name === 'search_web') {
    return parsed?.query || part.input || ''
  }

  if (name === 'execute_data_commands') {
    if (parsed?.commands) {
      return Array.isArray(parsed.commands) ? parsed.commands.join('; ') : String(parsed.commands)
    }
    return parsed?.command || part.input || ''
  }

  return formatToolBrief(part.input)
}

function getToolTarget(part: ChatPart): string {
  return dedupeToolTarget(getToolAction(part), getRawToolTarget(part))
}

function cleanToolOutput(output?: string): string {
  if (!output) return ''
  let text = output.trim()
  const lines = text.split('\n')
  const filtered = lines.filter(line => {
    const l = line.trim()
    if (l.startsWith('Created At:') || l.startsWith('Completed At:') || l.startsWith('Showing lines ')) {
      return false
    }
    return true
  })
  if (filtered.length > 0) {
    return filtered.join('\n').trim()
  }
  return text
}

function formatToolStepLabel(prefix: string, part: ChatPart): string {
  const action = getToolAction(part)
  const target = getToolTarget(part)
  if (action === 'edit') {
    const editVerb = prefix === 'Running' ? 'Editing' : 'Edited'
    return target ? `${editVerb} ${target}` : `${editVerb} files`
  }
  const detail = [action, target].filter(Boolean).join(' ')
  return detail ? `${prefix} ${detail}` : prefix
}

function getGroupHeaderTitle(group: PartGroupItem): string {
  if (!group.tools || group.tools.length === 0) return 'Ran 0 steps'

  const actualTools = group.tools.filter(t => t.kind === 'tool')
  const stepTools = actualTools.length > 0 ? actualTools : group.tools

  // 1. 若当前工具有正在运行中
  const runningTool = actualTools.find(t => t.status === 'running')
  if (runningTool) {
    return formatToolStepLabel('Running', runningTool)
  }

  if (props.msg.isWorking) {
    const lastTool = stepTools[stepTools.length - 1]
    if (lastTool.kind === 'tool') {
      return formatToolStepLabel('Ran', lastTool)
    }
    return `Running ${stepTools.length} step${stepTools.length > 1 ? 's' : ''}`
  }

  // 2. 展开态：统一清晰展示总步数 (对齐 Antigravity 原生: Ran 30 steps)
  if (expandedToolGroups.value[group.id]) {
    return `Ran ${stepTools.length} step${stepTools.length > 1 ? 's' : ''}`
  }

  // 3. 折叠态：按工具性质自然汇总 (Codex / Antigravity 风格)
  let readCount = 0
  let cmdCount = 0
  let editCount = 0

  for (const t of stepTools) {
    const n = t.name || ''
    if (n === 'read_file') readCount++
    else if (isCommandToolName(n)) cmdCount++
    else if (isEditToolName(n) || isWriteToolName(n)) editCount++
  }

  if (readCount > 0 && cmdCount > 0) {
    return `Read files, ran ${cmdCount} command${cmdCount > 1 ? 's' : ''}`
  }
  if (cmdCount > 0 && readCount === 0 && editCount === 0) {
    return `Ran ${cmdCount} command${cmdCount > 1 ? 's' : ''}`
  }
  if ((readCount > 0 || editCount > 0) && cmdCount === 0) {
    return `Read & edited ${readCount + editCount} file${(readCount + editCount) > 1 ? 's' : ''}`
  }

  return `Ran ${stepTools.length} step${stepTools.length > 1 ? 's' : ''}`
}

function getGroupDuration(group?: PartGroupItem, msg?: ChatMessage): string {
  if (!group || !group.tools || group.tools.length === 0) {
    if (msg?.timestamp) {
      const start = new Date(msg.timestamp).getTime()
      if (!isNaN(start)) {
        const diff = Math.max(1, Math.floor((Date.now() - start) / 1000))
        if (diff < 60) return `${diff}s`
        return `${Math.floor(diff / 60)}m ${diff % 60}s`
      }
    }
    return ''
  }

  let minStart = Infinity
  let maxEnd = 0
  for (const t of group.tools) {
    if (t.startedAt) {
      const ms = new Date(t.startedAt).getTime()
      if (!isNaN(ms) && ms < minStart) minStart = ms
    }
    if (t.endedAt) {
      const ms = new Date(t.endedAt).getTime()
      if (!isNaN(ms) && ms > maxEnd) maxEnd = ms
    }
  }

  if (minStart !== Infinity) {
    const end = maxEnd > minStart ? maxEnd : (hasRunningTool(group.tools) ? Date.now() : minStart + group.tools.length * 15 * 1000)
    const secs = Math.max(1, Math.floor((end - minStart) / 1000))
    if (secs < 60) return `${secs}s`
    return `${Math.floor(secs / 60)}m ${secs % 60}s`
  }

  const count = group.tools.length
  if (count <= 1) return '12s'
  const totalSecs = count * 22
  return `${Math.floor(totalSecs / 60)}m ${totalSecs % 60}s`
}

const nowTick = ref(Date.now())
let elapsedTimer: any = null
watch(
  () => props.msg.isWorking,
  (working) => {
    if (working) {
      if (!elapsedTimer) {
        elapsedTimer = setInterval(() => {
          nowTick.value = Date.now()
        }, 1000)
      }
    } else if (elapsedTimer) {
      clearInterval(elapsedTimer)
      elapsedTimer = null
    }
  },
  { immediate: true }
)
onUnmounted(() => {
  if (elapsedTimer) {
    clearInterval(elapsedTimer)
    elapsedTimer = null
  }
})

function getThinkingStageText(stage?: string): string {
  const defaultLabel = props.task?.engine === 'codex' ? 'Working' : 'Thinking'
  if (!stage) return defaultLabel
  let clean = stage.replace(/^[🤔⚡🚀🟢🔍🛠️\s]+/u, '').trim()
  if (
    !clean ||
    clean.includes('深度思考') ||
    clean.includes('思考分析') ||
    clean.includes('正在分析') ||
    clean.includes('分析代码') ||
    clean.includes('正在准备执行上下文') ||
    clean.includes('正在推进处理中')
  ) {
    return defaultLabel
  }
  return clean
}

function formatElapsedFrom(ts?: string): string {
  if (!ts) return ''
  const start = new Date(ts).getTime()
  if (isNaN(start)) return ''
  const diff = Math.max(1, Math.floor((nowTick.value - start) / 1000))
  if (diff < 60) return `${diff}s`
  return `${Math.floor(diff / 60)}m ${diff % 60}s`
}

function getMsgElapsed(msg: ChatMessage): string {
  return formatElapsedFrom(msg.timestamp)
}

const showLiveStageLine = computed(() => {
  if (!props.msg.isWorking) return false
  return Boolean(timelineState.value.latestFocus?.text) || !hasToolGroup(props.msg)
})

const liveStageLabel = computed(() => {
  if (timelineState.value.latestFocus?.text) {
    return timelineState.value.latestFocus.text
  }
  return getThinkingStageText(props.msg.stageDesc)
})

const liveStageElapsed = computed(() => {
  if (timelineState.value.latestFocus?.startedAt) {
    return formatElapsedFrom(timelineState.value.latestFocus.startedAt)
  }
  return getMsgElapsed(props.msg)
})

function getGroupSummaryMeta(tools?: ChatPart[]): { icon: string; text: string } {
  if (!tools || tools.length === 0) {
    return { icon: '🛠️', text: '执行步骤清单' }
  }
  let readCount = 0
  let cmdCount = 0
  let editCount = 0
  let dataCount = 0

  for (const t of tools) {
    const name = t.name || ''
    if (name === 'read_file') readCount++
    else if (isCommandToolName(name)) cmdCount++
    else if (isEditToolName(name) || isWriteToolName(name)) editCount++
    else if (name === 'execute_data_commands' || name === 'query_service_logs' || name === 'search_es_logs') dataCount++
  }

  // 1. 同时包含文件读取与命令/编辑 (如 Codex 图 2: Read files, ran commands)
  if (readCount > 0 && cmdCount > 0) {
    return {
      icon: '📖',
      text: `Read files, ran ${cmdCount} command${cmdCount > 1 ? 's' : ''}`
    }
  }
  // 2. 纯命令执行 (如 Codex 图 2: Ran commands)
  if (cmdCount > 0 && readCount === 0 && editCount === 0) {
    return {
      icon: '⚙️',
      text: `Ran ${cmdCount} command${cmdCount > 1 ? 's' : ''}`
    }
  }
  // 3. 纯文件读取与编辑
  if ((readCount > 0 || editCount > 0) && cmdCount === 0) {
    return {
      icon: '📖',
      text: `Read & edited ${readCount + editCount} file${(readCount + editCount) > 1 ? 's' : ''}`
    }
  }
  // 4. 数据查询
  if (dataCount > 0 && cmdCount === 0 && readCount === 0) {
    return {
      icon: '🗄️',
      text: `Queried ${dataCount} data / log record${dataCount > 1 ? 's' : ''}`
    }
  }

  // 通用优雅汇总
  return {
    icon: '🛠️',
    text: `已折叠 ${tools.length} 个执行步骤`
  }
}

function getToolRowMeta(part: ChatPart): { icon: string; action: string; target: string } {
  const name = part.name || ''
  let inputClean = (part.input || '').trim()
  if (inputClean.startsWith('"') && inputClean.endsWith('"') && inputClean.length > 1) {
    inputClean = inputClean.slice(1, -1)
  }

  let parsedObj: any = null
  try {
    parsedObj = JSON.parse(inputClean)
  } catch {}

  // 1. 读取文件 (Codex 风格: 📖 Read template_v2.json)
  if (name === 'read_file') {
    let filePath = parsedObj?.Path || parsedObj?.path || parsedObj?.file || inputClean
    if (filePath.includes('/')) {
      const segs = filePath.split('/')
      filePath = segs.length > 2 ? segs.slice(-2).join('/') : filePath
    }
    return {
      icon: '📖',
      action: 'Read',
      target: filePath || 'file'
    }
  }

  // 2. 编辑/写入文件 (Codex 风格: ✏️ Edit sessions_test.go)
  if (isEditToolName(name)) {
    let filePath = parsedObj?.Path || parsedObj?.path || parsedObj?.file || inputClean
    if (filePath.includes('/')) {
      const segs = filePath.split('/')
      filePath = segs.length > 2 ? segs.slice(-2).join('/') : filePath
    }
    return {
      icon: '✏️',
      action: 'Edit',
      target: filePath || 'file'
    }
  }
  if (name === 'write_file') {
    let filePath = parsedObj?.Path || parsedObj?.path || parsedObj?.file || inputClean
    if (filePath.includes('/')) {
      const segs = filePath.split('/')
      filePath = segs.length > 2 ? segs.slice(-2).join('/') : filePath
    }
    return {
      icon: '📝',
      action: 'Write',
      target: filePath || 'file'
    }
  }

  // 3. 终端命令行执行 (Codex 风格: ⚙️ go run ./scripts/...)
  if (isCommandToolName(name)) {
    let cmd = parsedObj?.CommandLine || parsedObj?.command || parsedObj?.cmd || parsedObj?.toolSummary || inputClean
    cmd = unwrapShellCommand(String(cmd))
    return {
      icon: '⚙️',
      action: '',
      target: cmd.slice(0, 85)
    }
  }

  // 4. 数据查询 / Redis / MySQL
  if (name === 'execute_data_commands') {
    let cmd = ''
    if (parsedObj?.commands) {
      cmd = Array.isArray(parsedObj.commands) ? parsedObj.commands.join('; ') : String(parsedObj.commands)
    } else if (parsedObj?.command) {
      cmd = String(parsedObj.command)
    } else {
      cmd = inputClean
    }
    cmd = cmd.replace(/[\r\n]+/g, ' ').trim()
    return {
      icon: '🗄️',
      action: 'Data',
      target: cmd.slice(0, 80)
    }
  }

  // 5. 远程物理日志
  if (name === 'query_service_logs') {
    const s = parsedObj?.service || ''
    const q = parsedObj?.keyword || parsedObj?.pattern || ''
    return {
      icon: '📋',
      action: 'RemoteLog',
      target: `${s} ${q}`.trim() || inputClean.slice(0, 70)
    }
  }

  // 6. ES 网关日志
  if (name === 'search_es_logs') {
    const q = parsedObj?.query || parsedObj?.keyword || inputClean
    return {
      icon: '📊',
      action: 'ES',
      target: String(q).slice(0, 70)
    }
  }

  // 7. 协议字典
  if (name === 'get_protocol_schema') {
    const op = parsedObj?.op || parsedObj?.command_id || ''
    return {
      icon: '📑',
      action: 'Schema',
      target: op ? `OP ${op}` : inputClean.slice(0, 60)
    }
  }

  // 8. 单接口调试
  if (name === 'send_protocol_request') {
    const op = parsedObj?.op || ''
    return {
      icon: '⚡',
      action: 'Debug',
      target: op ? `OP ${op}` : inputClean.slice(0, 60)
    }
  }

  // 9. 集成测试
  if (name === 'run_integration_tests') {
    const suite = parsedObj?.suite || parsedObj?.target || inputClean
    return {
      icon: '🧪',
      action: 'Test',
      target: String(suite).slice(0, 70)
    }
  }

  // 10. 搜索
  if (name === 'web_search' || name === 'search_web') {
    const q = parsedObj?.query || inputClean
    return {
      icon: '🔍',
      action: 'Search',
      target: String(q).slice(0, 70)
    }
  }

  // 兜底
  return {
    icon: '⚙️',
    action: formatToolName(name),
    target: formatToolBrief(part.input)
  }
}

function formatToolInputPre(input?: string): string {
  if (!input) return ''
  let trimmed = input.trim()
  if (trimmed.startsWith('"') && trimmed.endsWith('"') && trimmed.length > 1) {
    try {
      const parsed = JSON.parse(trimmed)
      if (typeof parsed === 'string') {
        trimmed = parsed
      }
    } catch {}
  }
  try {
    const obj = JSON.parse(trimmed)
    if (typeof obj === 'object' && obj !== null) {
      return JSON.stringify(obj, null, 2)
    }
  } catch {}
  return trimmed
}
function formatToolStatus(status?: string): string {
  switch (status) {
    case 'running': return '执行中...'
    case 'completed': return '已完成'
    case 'failed': return '执行失败'
    case 'interrupted': return '已中断'
    default: return ''
  }
}
function hasTextPart(msg: ChatMessage): boolean {
  return (msg.parts || []).some(p => p.kind === 'text' && !!p.text)
}
function isAuthLog(text?: string): boolean {
  if (!text) return false
  return /authentication required|please visit the url to log in|需授权登录|请访问以下链接登录/i.test(text)
}
function isErrorLog(text?: string): boolean {
  if (!text) return false
  if (text.includes('interrupted')) return false
  return /模型执行失败|failed|fatal|panic|任务异常中断/i.test(text)
}
function formatLogHtml(text?: string): string {
  if (!text) return ''
  const trimmed = text.trim()
  if (trimmed === 'error: interrupted' || trimmed === 'interrupted' || trimmed.startsWith('error: interrupted')) {
    return '<span style="color: var(--agent-text-quiet, #64748b); font-style: normal;">⏸️ 任务执行已平滑暂停，工作区现场已完整落盘</span>'
  }
  // 转义 HTML 字符
  const escaped = trimmed
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
  // 将 URL 识别为可点击链接
  return escaped.replace(/(https?:\/\/[^\s<]+)/g, '<a href="$1" target="_blank" rel="noopener noreferrer" class="log-inline-link">$1 ↗</a>')
}

function formatLogTime(logs: string[]): string {
  const steps = logs.length
  if (steps <= 3) return '12s'
  if (steps <= 10) return '45s'
  return `${Math.min(steps, 6)}m ${((steps * 7) % 60)}s`
}
async function copyAssistantContent(content?: string) {
  if (!content) return
  const copied = await copyTextToClipboard(content)
  if (copied) {
    toast.success('已复制回答内容 📋')
  } else {
    toast.info('复制失败，请长按文本复制')
  }
}
function formatMsgTime(ts?: string | Date): string {
  if (!ts) return ''
  const d = new Date(ts)
  if (isNaN(d.getTime())) return ''
  const now = new Date()
  const isToday = d.toDateString() === now.toDateString()
  const hours = String(d.getHours()).padStart(2, '0')
  const minutes = String(d.getMinutes()).padStart(2, '0')
  if (isToday) {
    return `${hours}:${minutes}`
  }
  const days = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
  return `${days[d.getDay()]} ${hours}:${minutes}`
}

</script>

<style scoped>
.message-turn-row {
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
}

.user-bubble-row {
  display: flex;
  justify-content: flex-end;
  width: 100%;
  box-sizing: border-box;
}

.user-bubble-container {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  max-width: 85%;
}

.user-bubble {
  max-width: 100%;
  background: #2563eb;
  color: #ffffff;
  padding: 10px 14px;
  border-radius: 18px 18px 4px 18px;
  font-size: 14.5px;
  line-height: 1.5;
  word-break: break-word;
  white-space: pre-wrap;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.2);
}

.user-bubble.is-orch-report {
  background: var(--agent-surface, #f8fafc);
  color: var(--agent-text, #1e293b);
  border: 1px solid rgba(99, 102, 241, 0.35);
  box-shadow: 0 2px 8px rgba(99, 102, 241, 0.08);
}

.user-bubble.is-orch-directive {
  background: #334155;
  color: #f8fafc;
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.16);
}

.orch-msg-header {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-bottom: 6px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
  background: rgba(99, 102, 241, 0.14);
  color: #6366f1;
}

.user-bubble.is-orch-directive .orch-msg-header {
  background: rgba(255, 255, 255, 0.15);
  color: #e2e8f0;
}

.user-bubble-meta-row {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 4px;
  padding-right: 2px;
  user-select: none;
}

.user-bubble-time {
  font-size: 11px;
  color: var(--agent-text-quiet, #94a3b8);
  line-height: 1;
}

.btn-user-quick-copy {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 4px;
  font-size: 11px;
  color: var(--agent-text-quiet, #94a3b8);
  cursor: pointer;
  transition: all 0.15s ease;
  line-height: 1;
  outline: none;
}

.btn-user-quick-copy:hover {
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #bfdbfe);
}

.btn-user-quick-copy.is-copied {
  color: #10b981;
  background: var(--agent-green-surface, #ecfdf5);
  border-color: var(--agent-green-border, #a7f3d0);
  font-weight: 500;
}

.user-copy-icon {
  width: 12px;
  height: 12px;
  flex-shrink: 0;
}

.user-copy-icon.icon-success {
  stroke: #10b981;
}

/* 用户气泡内图片附件：单行横滑紧凑排列 (压缩尺寸、只占一行、横向溢出滑动) */
.user-images-grid {
  display: flex;
  flex-direction: row;
  align-items: center;
  flex-wrap: nowrap;
  gap: 7px;
  margin-bottom: 8px;
  max-width: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  padding: 2px 0 6px 0;
  -webkit-overflow-scrolling: touch;
  scrollbar-width: thin;
}

.user-images-grid::-webkit-scrollbar {
  height: 3px;
}

.user-images-grid::-webkit-scrollbar-track {
  background: transparent;
}

.user-images-grid::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.35);
  border-radius: 9999px;
}

.user-img-card {
  position: relative;
  flex-shrink: 0;
  width: 58px;
  height: 58px;
  border-radius: 8px;
  overflow: hidden;
  cursor: zoom-in;
  border: 1px solid rgba(255, 255, 255, 0.4);
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.15);
  background: rgba(0, 0, 0, 0.2);
  transition: transform 0.15s ease;
}

.user-img-card:active {
  transform: scale(0.95);
}

.user-bubble-img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.user-img-overlay {
  position: absolute;
  right: 2px;
  bottom: 2px;
  background: rgba(0, 0, 0, 0.6);
  color: #ffffff;
  width: 16px;
  height: 16px;
  border-radius: 3px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 9px;
  pointer-events: none;
}

/* Agent 结构化卡片 */
.assistant-turn-block {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
}

/* A. Codex / Antigravity 极简纯文本树状工具流 (零厚重卡片贴片) */
.tool-group-container {
  display: flex;
  flex-direction: column;
  gap: 3px;
  margin: 4px 0;
  width: 100%;
}

/* 1. 折叠条：纯文本按钮，零卡片贴片 (如: Editing Data.vue 31m 57s > 或 Ran 30 steps 18m 13s ⌵) */
.tool-group-fold-bar {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: 100%;
  padding: 3px 0;
  background: transparent;
  border: none;
  cursor: pointer;
  user-select: none;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  font-size: 13px;
  color: var(--agent-text-muted, #64748b);
  align-self: flex-start;
  transition: color 0.15s ease;
  line-height: 1.4;
  outline: none;
  box-sizing: border-box;
}

.tool-group-fold-bar:hover {
  color: var(--agent-text, #1e293b);
}

.tgf-main {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  flex: 1 1 auto;
}

.tgf-title {
  font-size: 13px;
  font-weight: 400;
  color: inherit;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}

.tgf-duration {
  font-size: 12.5px;
  color: var(--agent-text-quiet, #94a3b8);
  font-weight: 400;
  flex-shrink: 0;
  white-space: nowrap;
}

.tool-group-fold-bar:hover .tgf-duration {
  color: var(--agent-text-muted, #64748b);
}

.tgf-chevron {
  font-size: 13px;
  color: var(--agent-text-quiet, #94a3b8);
  transition: transform 0.15s ease;
  display: inline-block;
  line-height: 1;
  flex-shrink: 0;
}

.tool-group-fold-bar:hover .tgf-chevron {
  color: var(--agent-text-muted, #64748b);
}

/* 2. 树状流容器：纯净缩进文本流，无左侧硬边框，限制最大高度，溢出滚动 */
.tool-tree-stream {
  display: flex;
  flex-direction: column;
  gap: 2px;
  width: 100%;
  margin-top: 2px;
  padding-left: 8px;
  box-sizing: border-box;
  max-height: 260px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
}

.tool-tree-stream::-webkit-scrollbar {
  width: 4px;
}

.tool-tree-stream::-webkit-scrollbar-thumb {
  background: var(--agent-border-strong, #cbd5e1);
  border-radius: 4px;
}

/* 3. 树状单行行内元素：零边框、零阴影、单行紧凑 */
.tool-tree-row {
  width: 100%;
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
}

.tool-line-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 3px 8px;
  border-radius: 6px;
  cursor: pointer;
  user-select: none;
  transition: background-color 0.12s ease;
  min-height: 25px;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  font-size: 13px;
  color: var(--agent-text-secondary, #52525b);
}

.tool-line-head:active {
  background-color: var(--agent-soft, #f4f4f5);
  color: var(--agent-text, #18181b);
}

@media (hover: hover) {
  .tool-line-head:hover {
    background-color: var(--agent-soft, #f4f4f5);
    color: var(--agent-text, #18181b);
  }
}

.tlh-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  flex: 1;
}

.tool-desc-text {
  display: flex;
  align-items: baseline;
  gap: 4px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
}

.tool-prefix {
  color: var(--agent-text-muted, #71717a);
  font-weight: 400;
  flex-shrink: 0;
}

@media (hover: hover) {
  .tool-line-head:hover .tool-prefix {
    color: var(--agent-text-secondary, #52525b);
  }
}

.tool-action {
  color: var(--agent-text-secondary, #3f3f46);
  font-weight: 400;
  flex-shrink: 0;
}

.tool-target {
  color: var(--agent-text-secondary, #52525b);
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tool-tree-row.status-failed .tool-desc-text,
.tool-tree-row.status-failed .tool-prefix,
.tool-tree-row.status-failed .tool-action,
.tool-tree-row.status-failed .tool-target {
  color: var(--agent-red-text, #dc2626);
}

.tlh-right {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.tool-expand-arrow {
  font-size: 12.5px;
  color: var(--agent-text-quiet, #a1a1aa);
  transition: color 0.12s ease;
}

@media (hover: hover) {
  .tool-line-head:hover .tool-expand-arrow {
    color: var(--agent-text-secondary, #52525b);
  }
}

.tool-spin-inline {
  display: inline-block;
  color: var(--agent-blue-text, #0284c7);
  font-size: 12px;
  animation: toolSpin 1.2s linear infinite;
  flex-shrink: 0;
}

@keyframes toolSpin {
  0% { transform: rotate(0deg); }
  100% { transform: rotate(360deg); }
}

/* 4. 代码抽屉（仅在用户点击具体单行时展开，极简终端代码框，限制最大高度溢出滚动） */
.tool-detail-drawer {
  margin: 3px 0 6px 16px;
  padding: 8px 10px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 6px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 240px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
}

.tool-section {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tool-sec-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.tool-sec-label {
  font-size: 10.5px;
  font-weight: 700;
  color: var(--agent-text-muted, #64748b);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}

.btn-copy-tool-output {
  background: transparent;
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 4px;
  padding: 1px 7px;
  font-size: 10.5px;
  color: var(--agent-text-muted, #64748b);
  cursor: pointer;
  transition: all 0.15s ease;
  user-select: none;
}

.btn-copy-tool-output:hover {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text, #1e293b);
  border-color: var(--agent-border-strong, #cbd5e1);
}

.copy-success-text {
  color: var(--agent-green-text, #16a34a);
  font-weight: 600;
}

.tool-code-block {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 6px;
  padding: 8px 10px;
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--agent-text, #0f172a);
  max-height: 260px;
  overflow-y: auto;
  overflow-x: auto;
  white-space: pre-wrap;
  word-break: break-all;
  margin: 0 !important;
  box-sizing: border-box;
}

/* 5. 过程诊断日志单行（无卡片边框，极简单行） */
.step-log-row {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  padding: 2px 8px;
  border-radius: 4px;
  min-height: 22px;
  transition: background-color 0.12s ease;
}

@media (hover: hover) {
  .step-log-row:hover {
    background-color: var(--agent-soft, #f4f4f5);
  }
}

.step-log-row.is-auth {
  color: var(--agent-amber-text, #92400e);
}

.step-log-row.is-error {
  color: var(--agent-red-text, #991b1b);
}

.log-text {
  flex: 1;
  min-width: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--agent-text-secondary, #475569);
  word-break: break-all;
  white-space: pre-wrap;
}

:deep(.log-inline-link) {
  color: var(--agent-blue-text, #2563eb);
  text-decoration: underline;
  word-break: break-all;
  font-weight: 500;
}

/* 6. Antigravity 原生纯文本推进状态 (如: Thinking 12s ›) */
.live-stage-capsule {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: transparent;
  border: none;
  padding: 4px 0;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  font-size: 13px;
  color: var(--agent-text-muted, #64748b);
  margin: 2px 0;
  align-self: flex-start;
  user-select: none;
}

.live-stage-pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #3b82f6;
  box-shadow: 0 0 6px rgba(59, 130, 246, 0.5);
  animation: stage-pulse 1.4s ease-in-out infinite;
  flex-shrink: 0;
}

@keyframes stage-pulse {
  0%, 100% {
    opacity: 0.35;
    transform: scale(0.85);
  }
  50% {
    opacity: 1;
    transform: scale(1.15);
  }
}

.live-stage-title {
  color: var(--agent-text-muted, #64748b);
}

.live-stage-time {
  font-size: 12.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

.live-stage-arrow {
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 13px;
}

/* 6b. Antigravity 原生任务步骤清单卡片 (update_steps) */
.part-kind-steps {
  margin: 8px 0;
}

.agent-steps-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-surface, #ffffff);
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.03);
}

.agent-step-row {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  font-size: 13px;
  line-height: 1.45;
  color: var(--agent-text-muted, #64748b);
}

.agent-step-row.is-in_progress {
  color: var(--agent-text, #0f172a);
  font-weight: 500;
}

.agent-step-row.is-done {
  color: var(--agent-text-muted, #64748b);
}

.agent-step-row.is-failed {
  color: var(--agent-red-text, #dc2626);
}

.agent-step-row.is-skipped .agent-step-title {
  text-decoration: line-through;
  opacity: 0.72;
}

.agent-step-icon {
  width: 16px;
  height: 16px;
  margin-top: 1px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.step-svg {
  width: 16px;
  height: 16px;
  display: block;
}

.step-svg-done {
  color: var(--agent-text-quiet, #94a3b8);
}

.step-svg-pending {
  color: var(--agent-border-strong, #cbd5e1);
}

.step-svg-failed {
  color: var(--agent-red-text, #ef4444);
}

.step-svg-skipped {
  color: var(--agent-text-quiet, #94a3b8);
}

.step-dots-spinner {
  width: 12px;
  height: 12px;
  display: grid;
  grid-template-columns: repeat(2, 4px);
  grid-template-rows: repeat(2, 4px);
  gap: 3px;
  align-items: center;
  justify-content: center;
  animation: stepDotsPulse 1.6s linear infinite;
}

.step-dots-spinner i {
  display: block;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--agent-text-muted, #64748b);
}

.step-dots-spinner i:nth-child(1) {
  opacity: 0.95;
}
.step-dots-spinner i:nth-child(2) {
  opacity: 0.55;
}
.step-dots-spinner i:nth-child(3) {
  opacity: 0.35;
}
.step-dots-spinner i:nth-child(4) {
  opacity: 0.75;
}

@keyframes stepDotsPulse {
  0% { transform: rotate(0deg); }
  100% { transform: rotate(360deg); }
}

.agent-step-title {
  min-width: 0;
  word-break: break-word;
}

/* Worked for 思考折叠药丸 */
.worked-pill {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 12px;
  border-radius: 16px;
  background: var(--agent-soft, #f3f4f6);
  border: 1px solid var(--agent-border, #e5e7eb);
  font-size: 12px;
  color: var(--agent-text-secondary, #4b5563);
  cursor: pointer;
  align-self: flex-start;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.worked-pill:active {
  background: var(--agent-hover, #e5e7eb);
}

.worked-left {
  display: flex;
  align-items: center;
  gap: 6px;
}

.worked-check {
  color: var(--agent-green-text, #16a34a);
  font-size: 11px;
  font-weight: 700;
}

.log-count-pill {
  font-size: 10.5px;
  background: var(--agent-hover, #e5e7eb);
  color: var(--agent-text-secondary, #4b5563);
  padding: 1px 6px;
  border-radius: 8px;
}

.worked-arrow {
  font-size: 14px;
  color: var(--agent-text-quiet, #9ca3af);
  transition: transform 0.2s ease;
}

.worked-arrow.is-open {
  transform: rotate(90deg);
}

.worked-logs-drawer {
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 8px;
  padding: 8px 10px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 11px;
  color: var(--agent-text-secondary, #475569);
  max-height: 200px;
  overflow-y: auto;
}

.log-line {
  display: flex;
  gap: 8px;
  line-height: 1.5;
}

.log-idx {
  color: var(--agent-text-quiet, #94a3b8);
  min-width: 16px;
}

.log-txt {
  word-break: break-all;
  color: var(--agent-text-secondary, #334155);
}

/* Agent Markdown 正文 (白底暗字，标准自然排版，对齐 OpenAI Codex 与 Hapi 视觉基线) */
.assistant-content {
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  font-size: 14.5px;
  line-height: 1.68;
  color: var(--agent-text, #1e293b);
  word-break: break-word;
  padding: 4px 0 2px 0;
  overflow: visible;
}

.part-text-block {
  padding-top: 4px;
  padding-bottom: 2px;
}

.assistant-content :deep(.chat-review) {
  min-width: 0;
  margin: 12px 0 6px;
  overflow: hidden;
  border: 1px solid var(--agent-border, #dbe2ec);
  border-radius: 12px;
  background: var(--agent-surface, #fff);
}

.assistant-content :deep(.chat-review-summary),
.assistant-content :deep(.chat-review-row-summary) {
  list-style: none;
  cursor: pointer;
}

.assistant-content :deep(.chat-review-summary::-webkit-details-marker),
.assistant-content :deep(.chat-review-row-summary::-webkit-details-marker) {
  display: none;
}

.assistant-content :deep(.chat-review-summary) {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  background: var(--agent-canvas, #f7f9fc);
  color: var(--agent-text-secondary, #253348);
  font-size: 13px;
  font-weight: 650;
}

.assistant-content :deep(.chat-review-row) {
  border-top: 1px solid var(--agent-border, #e9edf3);
}

.assistant-content :deep(.chat-review-row-summary) {
  display: grid;
  grid-template-columns: auto minmax(0, max-content) minmax(0, 1fr) auto;
  align-items: baseline;
  column-gap: 9px;
  padding: 9px 14px;
  font-size: 13px;
  line-height: 1.5;
}

.assistant-content :deep(.chat-review-row-summary:hover),
.assistant-content :deep(.chat-review-row[open] > .chat-review-row-summary) {
  background: var(--agent-canvas, #f7f9fc);
}

.assistant-content :deep(.chat-review-summary:focus-visible),
.assistant-content :deep(.chat-review-row-summary:focus-visible) {
  outline: 2px solid var(--agent-blue-border, #4c75ae);
  outline-offset: -2px;
}

.assistant-content :deep(.chat-review-summary::after),
.assistant-content :deep(.chat-review-row-summary::after) {
  content: '';
  width: 6px;
  height: 6px;
  border-inline-end: 1.5px solid #64748b;
  border-block-end: 1.5px solid #64748b;
  transform: rotate(-45deg);
}

.assistant-content :deep(details[open] > .chat-review-summary::after),
.assistant-content :deep(details[open] > .chat-review-row-summary::after) {
  transform: rotate(45deg);
}

.assistant-content :deep(.chat-review-row-summary::after) {
  grid-column: 4;
  grid-row: 1;
  align-self: center;
}

.assistant-content :deep(.chat-review-priority) {
  grid-column: 1;
  grid-row: 1;
  padding: 0 5px;
  border-radius: 4px;
  background: var(--agent-soft, #edf1f7);
  color: var(--agent-text-secondary, #42536a);
  font-size: 11px;
  font-weight: 650;
}

.assistant-content :deep(.chat-review-title) {
  grid-column: 2;
  grid-row: 1;
  font-weight: 600;
  overflow-wrap: anywhere;
}

.assistant-content :deep(.chat-review-location) {
  grid-column: 3;
  grid-row: 1;
  min-width: 0;
  color: var(--agent-text-muted, #59677b);
  font-size: 12px;
  overflow-wrap: anywhere;
}

.assistant-content :deep(.chat-review-description) {
  margin: 0;
  padding: 7px 14px 12px;
  color: var(--agent-text-secondary, #435166);
  font-size: 13px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 640px) {
  .assistant-content :deep(.chat-review-row-summary) {
    grid-template-columns: auto minmax(0, 1fr) auto;
    row-gap: 3px;
  }
  .assistant-content :deep(.chat-review-location) {
    grid-column: 2;
    grid-row: 2;
  }
  .assistant-content :deep(.chat-review-row-summary::after) {
    grid-column: 3;
  }
}

.assistant-content :deep(.chat-p) {
  margin: 8px 0;
  line-height: 1.68;
}

.assistant-content :deep(.chat-p:first-child) {
  margin-top: 2px;
}

.assistant-content :deep(.chat-p:last-child) {
  margin-bottom: 0;
}

.assistant-content :deep(.chat-ul),
.assistant-content :deep(.chat-ol) {
  margin: 8px 0;
  padding-left: 22px;
}

.assistant-content :deep(.chat-ul) {
  list-style-type: disc;
}

.assistant-content :deep(.chat-ol) {
  list-style-type: decimal;
}

.assistant-content :deep(.chat-ol > li::marker) {
  color: var(--agent-text-muted, #64748b);
  font-weight: 500;
  font-size: 0.95em;
}

.assistant-content :deep(.chat-ul > li::marker) {
  color: var(--agent-text-quiet, #94a3b8);
}

.assistant-content :deep(.chat-li) {
  margin: 5px 0;
  line-height: 1.68;
  font-size: 14px;
}

.assistant-content :deep(.chat-li > ul),
.assistant-content :deep(.chat-li > ol) {
  margin: 4px 0 6px 0;
  padding-left: 20px;
}

.assistant-content :deep(.chat-li > p) {
  margin: 4px 0;
}

.assistant-content :deep(.chat-heading) {
  color: var(--agent-text, #0f172a);
  letter-spacing: -0.01em;
}

.assistant-content :deep(.chat-h1) {
  font-size: 18px;
  font-weight: 700;
  margin: 20px 0 10px 0;
}

.assistant-content :deep(.chat-h2) {
  font-size: 16.5px;
  font-weight: 700;
  margin: 18px 0 8px 0;
}

.assistant-content :deep(.chat-h3) {
  font-size: 15px;
  font-weight: 650;
  margin: 14px 0 6px 0;
}

.assistant-content :deep(.chat-h4) {
  font-size: 14px;
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
  margin: 12px 0 4px 0;
}

.assistant-content :deep(.chat-heading:first-child) {
  margin-top: 0;
}

.assistant-content :deep(.chat-cn-section) {
  font-size: 15px;
  font-weight: 700;
  margin: 18px 0 8px 0;
  color: var(--agent-text, #0f172a);
  border-left: 3.5px solid #2563eb;
  padding-left: 9px;
  line-height: 1.4;
}

.assistant-content :deep(.chat-quote) {
  margin: 10px 0;
  padding: 8px 14px;
  border-left: 3.5px solid #3b82f6;
  color: var(--agent-text-secondary, #475569);
  background: var(--agent-canvas, #f8fafc);
  border-radius: 0 8px 8px 0;
  font-size: 13.5px;
  line-height: 1.6;
}

.assistant-content :deep(.chat-quote:first-child) {
  margin-top: 4px;
}

.assistant-content :deep(.chat-quote > p) {
  margin: 4px 0;
}

.assistant-content :deep(code) {
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace;
}

.assistant-content :deep(:not(pre) > code),
.assistant-content :deep(.chat-inline-code) {
  display: inline;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 5px;
  padding: 0.12em 0.44em;
  margin: 0 2px;
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace;
  font-size: 0.88em;
  font-weight: 550;
  color: var(--agent-text-secondary, #4c6a8b);
  letter-spacing: -0.01em;
  word-break: normal;
  overflow-wrap: anywhere;
  box-shadow: 0 1px 1px rgba(0, 0, 0, 0.02);
  transition: all 0.15s ease;
}

.assistant-content :deep(a.chat-link .chat-inline-code),
.assistant-content :deep(.chat-link:hover .chat-inline-code) {
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #dbeafe);
}

.assistant-content :deep(.chat-code-block) {
  margin: 12px 0;
  border-radius: 8px;
  overflow: hidden;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-canvas, #f8fafc);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.02);
}

.assistant-content :deep(.code-head) {
  background: var(--agent-soft, #f1f5f9);
  padding: 6px 12px;
  font-size: 11px;
  font-weight: 600;
  color: var(--agent-text-muted, #64748b);
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
  display: flex;
  align-items: center;
  justify-content: space-between;
  letter-spacing: 0.04em;
}

.assistant-content :deep(.btn-copy-code) {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  border-radius: 4px;
  color: var(--agent-text-secondary, #475569);
  font-size: 11px;
  font-weight: 500;
  padding: 1.5px 7px;
  cursor: pointer;
  line-height: 1.4;
  transition: all 0.15s ease;
}

.assistant-content :deep(.btn-copy-code:hover) {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text, #1e293b);
  border-color: var(--agent-border-strong, #94a3b8);
}

.assistant-content :deep(.btn-copy-code.is-copied) {
  color: var(--agent-green-text, #16a34a);
  border-color: var(--agent-green-border, #86efac);
  background: var(--agent-green-surface, #f0fdf4);
}

.assistant-content :deep(.chat-code-block pre) {
  background: transparent;
  border: none;
  border-radius: 0;
  padding: 10px 12px;
  margin: 0;
  overflow-x: auto;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--agent-text, #0f172a);
  white-space: pre;
  word-break: normal;
  overflow-wrap: normal;
  -webkit-overflow-scrolling: touch;
  touch-action: pan-y pinch-zoom;
}

.assistant-content :deep(.chat-code-block pre code) {
  font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace;
  font-size: 12.5px;
  line-height: 1.6;
  background: transparent !important;
  border: none !important;
  padding: 0 !important;
  border-radius: 0 !important;
  white-space: pre !important;
  word-break: normal !important;
  overflow-wrap: normal !important;
}

/* GitHub Light Syntax Highlighting for Code Blocks (Go, SQL, JSON, TS, Bash, etc.) */
.assistant-content :deep(.chat-code-block pre code.hljs) {
  color: var(--agent-text, #24292f);
}

.assistant-content :deep(.chat-code-block .hljs-comment),
.assistant-content :deep(.chat-code-block .hljs-quote) {
  color: var(--agent-text-muted, #6a737d);
  font-style: italic;
}

.assistant-content :deep(.chat-code-block .hljs-keyword),
.assistant-content :deep(.chat-code-block .hljs-selector-tag),
.assistant-content :deep(.chat-code-block .hljs-subst) {
  color: var(--agent-red-text, #cf222e);
  font-weight: 600;
}

.assistant-content :deep(.chat-code-block .hljs-type),
.assistant-content :deep(.chat-code-block .hljs-class) {
  color: var(--agent-amber-text, #953800);
  font-weight: 550;
}

.assistant-content :deep(.chat-code-block .hljs-string),
.assistant-content :deep(.chat-code-block .hljs-doctag),
.assistant-content :deep(.chat-code-block .hljs-template-variable) {
  color: var(--agent-blue-text, #0a3069);
}

.assistant-content :deep(.chat-code-block .hljs-title),
.assistant-content :deep(.chat-code-block .hljs-title.function_),
.assistant-content :deep(.chat-code-block .hljs-section) {
  color: var(--agent-violet-text, #8250df);
  font-weight: 550;
}

.assistant-content :deep(.chat-code-block .hljs-number),
.assistant-content :deep(.chat-code-block .hljs-literal),
.assistant-content :deep(.chat-code-block .hljs-variable.constant_) {
  color: var(--agent-blue-text, #0550ae);
}

.assistant-content :deep(.chat-code-block .hljs-built_in),
.assistant-content :deep(.chat-code-block .hljs-symbol) {
  color: var(--agent-blue-text, #0550ae);
}

.assistant-content :deep(.chat-code-block .hljs-attr),
.assistant-content :deep(.chat-code-block .hljs-attribute) {
  color: var(--agent-green-text, #116329);
}

.assistant-content :deep(.chat-code-block .hljs-operator) {
  color: var(--agent-blue-text, #0550ae);
}

.assistant-content :deep(.chat-code-block .hljs-variable),
.assistant-content :deep(.chat-code-block .hljs-params) {
  color: var(--agent-text, #24292f);
}

.assistant-content :deep(.chat-code-block .hljs-meta) {
  color: var(--agent-text-muted, #6e7781);
}

.assistant-content :deep(.chat-link) {
  color: var(--agent-blue-text, #2563eb);
  text-decoration: none;
  font-weight: 500;
  transition: color 0.15s ease;
}

.assistant-content :deep(.chat-link:hover) {
  color: var(--agent-blue-text, #1d4ed8);
  text-decoration: underline;
}

.assistant-content :deep(.chat-img-card) {
  margin: 12px 0;
  border-radius: 10px;
  border: 1px solid var(--agent-border, #e2e8f0);
  overflow: hidden;
  background: var(--agent-canvas, #f8fafc);
  display: inline-block;
  max-width: 100%;
  cursor: zoom-in;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.assistant-content :deep(.chat-img-card:hover) {
  border-color: var(--agent-border-strong, #cbd5e1);
  box-shadow: 0 4px 14px rgba(0, 0, 0, 0.06);
}

.assistant-content :deep(.chat-img-frame) {
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--agent-soft, #f1f5f9);
  max-height: 380px;
  overflow: hidden;
}

.assistant-content :deep(.chat-img) {
  display: block;
  max-width: 100%;
  max-height: 380px;
  object-fit: contain;
  transition: transform 0.2s ease;
}

.assistant-content :deep(.chat-img-card:hover .chat-img) {
  transform: scale(1.01);
}

.assistant-content :deep(.chat-img-caption) {
  display: block;
  padding: 6px 10px;
  font-size: 11.5px;
  color: var(--agent-text-muted, #64748b);
  background: var(--agent-surface, #ffffff);
  border-top: 1px solid var(--agent-border, #f1f5f9);
  text-align: center;
}

.assistant-content :deep(.chat-hr) {
  border: none;
  border-top: 1px solid var(--agent-border, #e2e8f0);
  margin: 16px 0;
}

.assistant-content :deep(.chat-table-wrapper) {
  width: 100%;
  max-width: 100%;
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  touch-action: pan-y pinch-zoom;
  margin: 10px 0;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-surface, #ffffff);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.02);
  scrollbar-width: thin;
}

.assistant-content :deep(.chat-table) {
  width: 100%;
  border-collapse: separate;
  border-spacing: 0;
  font-size: 11.5px;
  line-height: 1.45;
  white-space: normal;
  touch-action: pan-y pinch-zoom;
  word-break: break-word;
  overflow-wrap: break-word;
}

.assistant-content :deep(.chat-table th) {
  background: var(--agent-canvas, #f8fafc);
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
  font-size: 11px;
  padding: 6px 8px;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
  border-right: 1px solid var(--agent-border, #f1f5f9);
  text-align: left;
  white-space: nowrap;
}

.assistant-content :deep(.chat-table th:last-child) {
  border-right: none;
}

.assistant-content :deep(.chat-table td) {
  padding: 5px 8px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
  border-right: 1px solid var(--agent-border, #f8fafc);
  color: var(--agent-text, #1e293b);
  min-width: 60px;
  max-width: 280px;
  vertical-align: top;
}

.assistant-content :deep(.chat-table td:last-child) {
  border-right: none;
}

.assistant-content :deep(.chat-table tr:last-child td) {
  border-bottom: none;
}

.assistant-content :deep(.chat-table tr:nth-child(even) td) {
  background: var(--agent-canvas, #fbfcfd);
}

/* 提测与动作卡片 */
.stream-action-card {
  border-radius: 12px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.card-testing {
  background: var(--agent-green-surface, #f0fdf4);
  border: 1px solid var(--agent-green-border, #bbf7d0);
}

.card-mr-success {
  background: var(--agent-blue-surface, #eff6ff);
  border: 1px solid var(--agent-blue-border, #bfdbfe);
}

.card-failed {
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-left: 3px solid var(--agent-border-strong, #cbd5e1);
  padding: 10px 12px;
}

.card-failed .card-desc {
  gap: 8px;
  align-items: center;
}

.card-failed .card-icon {
  width: 18px;
  height: 18px;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--agent-amber-surface, #fff7ed);
  border: 1px solid var(--agent-amber-border, #fed7aa);
  color: var(--agent-amber-text, #c2410c);
  font-size: 11px;
  line-height: 1;
  font-weight: 700;
}

.card-failed .card-text {
  gap: 1px;
  line-height: 1.45;
  color: var(--agent-text-muted, #64748b);
}

.card-failed .card-text strong {
  color: var(--agent-text-secondary, #334155);
  font-size: 12.5px;
}

.card-desc {
  display: flex;
  gap: 10px;
  align-items: flex-start;
}

.card-icon {
  font-size: 18px;
  flex-shrink: 0;
}

.card-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12px;
  color: var(--agent-text-secondary, #4b5563);
}

.card-text strong {
  font-size: 13.5px;
  color: var(--agent-text, #111827);
}

/* 双动作按钮行 */
.stream-action-buttons {
  display: grid;
  grid-template-columns: 1fr 1.3fr;
  gap: 8px;
}

.btn-stream-action {
  padding: 9px 12px;
  border-radius: 8px;
  font-size: 12.5px;
  font-weight: 600;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  cursor: pointer;
  text-decoration: none;
  border: none;
  white-space: nowrap;
  touch-action: manipulation;
}

.btn-view-diff-action {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-blue-text, #2563eb);
  border: 1px solid var(--agent-border-strong, #d1d5db);
}

.btn-diff-stats {
  font-family: ui-monospace, SFMono-Regular, monospace;
  font-size: 10.5px;
  color: var(--agent-blue-text, #2563eb);
}

.btn-view-mr {
  background: #2563eb;
  color: #ffffff;
}

/* 居中浮动的代码变动胶囊 (复刻截图 7 & 8) */
.floating-diff-pill-wrap {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 74px;
  display: flex;
  justify-content: center;
  z-index: 26;
  pointer-events: none;
}

.floating-diff-pill {
  pointer-events: auto;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 20px;
  padding: 5px 14px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-family: ui-monospace, SFMono-Regular, monospace;
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.08);
  cursor: pointer;
  touch-action: manipulation;
  transition: transform 0.15s ease;
}

.floating-diff-pill:active {
  transform: scale(0.96);
}

.diff-pill-files {
  color: var(--agent-text-secondary, #4b5563);
}

.diff-pill-add {
  color: var(--agent-green-text, #16a34a);
  font-weight: 600;
}

.diff-pill-del {
  color: var(--agent-red-text, #dc2626);
  font-weight: 600;
}

.diff-pill-icon {
  width: 14px;
  height: 14px;
  color: var(--agent-text-secondary, #4b5563);
  flex-shrink: 0;
}

.diff-pill-arrow {
  color: var(--agent-text-quiet, #9ca3af);
  font-size: 13px;
  margin-left: 2px;
}

/* Codex 消息底栏：点赞/点踩/复制/时间戳 */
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
  width: 28px;
  height: 28px;
  color: var(--agent-text-quiet, #9ca3af);
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  touch-action: manipulation;
  transition: all 0.15s ease;
  padding: 0;
}

.btn-react:hover,
.btn-react:active {
  color: var(--agent-text, #111827);
  background: var(--agent-soft, #f1f5f9);
}

.react-svg {
  width: 15px;
  height: 15px;
}

.react-timestamp {
  font-size: 11.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

</style>
