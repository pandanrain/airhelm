<template>
  <div
    class="session-card"
    :class="{
      'is-pinned': task.isPinned && viewMode === 'active',
      'is-running': (task.status || '').toLowerCase() === 'running'
    }"
    @click="$emit('click', task.id)"
  >
    <!-- 1. 卡片主行：状态微光点 + 清洗后的故障摘要 + 置顶徽章/MR/相对时间 -->
    <div class="card-header-row">
      <div class="card-title-group">
        <span class="session-dot" :class="['dot-' + (task.status || '').toLowerCase()]"></span>
        <span class="card-title-text" :title="task.title">
          {{ formattedTitle }}
        </span>
      </div>
      <div class="card-header-badges">
        <span v-if="task.isPinned && viewMode === 'active'" class="item-pinned-tag" :title="t('card.pinnedTitle')">📌</span>
        <span v-if="task.mrUrl" class="mr-pill font-mono" :class="{ 'is-merged': isMRMerged }">
          {{ isMRMerged ? t('card.merged') : t('card.mr') }}
        </span>
        <span class="card-time">{{ formattedTime }}</span>
      </div>
    </div>

    <!-- 2. 卡片副行：所属项目 Badge + 平台标识 + 执行阶段摘要 + 归档操作 -->
    <div class="card-meta-row">
      <div class="meta-tags-left">
        <!-- 项目 Badge (若已绑定仓库则展示，未绑定保持清爽无标签) -->
        <span v-if="task.repoName" class="card-repo-tag" :title="t('card.repoTitle', { repo: task.repoName })">
          <svg class="repo-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>
          </svg>
          <span>{{ task.repoName }}</span>
        </span>

        <!-- 平台引擎 Badge (优先使用 engine 字段，原生会话基于 ID 前缀智能推导保底) -->
        <span v-if="formattedEngine" class="card-engine-tag" :class="['engine-' + derivedEngineKey]">
          {{ formattedEngine }}
        </span>

        <!-- 最新阶段/执行产出摘要 -->
        <span v-if="(task.status || '').toLowerCase() === 'waiting_approval'" class="card-stage-pill is-approval">
          <span class="approval-dot"></span>
          <span>{{ t('card.waitingApproval') }}</span>
        </span>
        <span v-else-if="(task.status || '').toLowerCase() === 'running'" class="card-stage-pill is-running">
          <span class="pulse-dot"></span>
          <span>{{ runningStageText }}</span>
        </span>
        <span v-else-if="task.mrUrl && !isMRMerged" class="card-stage-pill is-mr">
          <span>{{ t('card.mrCreated', { label: mrLabel }) }}</span>
        </span>
        <span v-else-if="!task.mrUrl && (task.status || '').toLowerCase() === 'resolved'" class="card-stage-pill is-resolved">
          <span>{{ t('card.resolved') }}</span>
        </span>
      </div>

      <!-- 归档视图下的快捷恢复按钮 -->
      <div v-if="viewMode === 'archived'" class="meta-tags-right">
        <button type="button" class="btn-card-unarchive" :title="t('card.unarchiveTitle')" @click.stop="$emit('unarchive', task)">
          {{ t('common.restore') }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { AgentTask } from '@agent/api/agent'
import { t, formatRelativeTime } from '@agent/i18n'
import { formatRoomTaskTitle } from '@agent/utils/roomI18n'

const props = defineProps<{
  task: AgentTask
  viewMode: 'active' | 'archived'
}>()

defineEmits<{
  (e: 'click', taskId: string): void
  (e: 'unarchive', task: AgentTask): void
}>()

const formattedTitle = computed(() => {
  const task = props.task
  let title = (task.title || '').trim()

  const isGeneric =
    !title ||
    title === '请协助排查飞书群反馈问题：' ||
    title === '请协助排查飞书群反馈问题:' ||
    title === '【反馈内容】' ||
    title === '排查处理附件中的问题:' ||
    title.startsWith('请协助排查飞书群反馈问题')

  if (isGeneric) {
    const raw = (task.rawContent || task.currentPrompt || '').trim()
    if (raw) {
      // 1. 尝试从飞书富文本 JSON content 中提取真实用户描述 text
      const jsonRegex = /"text"\s*:\s*"([^"]+)"/g
      let match: RegExpExecArray | null
      while ((match = jsonRegex.exec(raw)) !== null) {
        const textVal = match[1].replace(/\\n/g, ' ').trim()
        if (textVal && textVal.length > 2 && !textVal.startsWith('@') && !textVal.includes('请协助排查')) {
          return textVal.length > 65 ? textVal.slice(0, 65) + '...' : textVal
        }
      }

      // 2. 尝试从行文本中剔除模板标记，提取第一行有意义的业务描述
      const lines = raw.split('\n').map((l: string) => l.trim()).filter(Boolean)
      for (const line of lines) {
        if (
          line.startsWith('请协助排查') ||
          line.startsWith('【') ||
          line.startsWith('- 反馈人') ||
          line.startsWith('- 发送时间') ||
          line.startsWith('- 来源群聊') ||
          line.startsWith('- 目标项目') ||
          line.startsWith('- 运行环境') ||
          line.startsWith('- 缺陷链接') ||
          line.startsWith('[附件材料]') ||
          line.startsWith('[附件文件:') ||
          line.startsWith('{') ||
          line.startsWith('```') ||
          line.startsWith('http://') ||
          line.startsWith('https://')
        ) {
          continue
        }
        if (line.length > 2) {
          return line.length > 65 ? line.slice(0, 65) + '...' : line
        }
      }
    }
  }

  if (title.startsWith('请协助排查并修复禅道缺陷')) {
    const colonIdx = title.indexOf(':')
    if (colonIdx !== -1) {
      const sub = title.slice(colonIdx + 1).trim()
      return sub.length > 65 ? sub.slice(0, 65) + '...' : sub
    }
  }

  return formatRoomTaskTitle(title) || t('tasks.defaultSessionTitle')
})

const formattedTime = computed(() => {
  return formatRelativeTime(props.task.updatedAt || props.task.createdAt)
})

const derivedEngineKey = computed(() => {
  let engine = (props.task.engine || '').toLowerCase()
  if (!engine) {
    const id = (props.task.id || '').toLowerCase()
    if (id.startsWith('agy:')) engine = 'antigravity'
    else if (id.startsWith('claude:') || id.startsWith('cc:')) engine = 'claude'
    else if (id.startsWith('codex:')) engine = 'codex'
    else if (id.startsWith('codebuddy:')) engine = 'codebuddy'
  }
  if (engine === 'agy') return 'antigravity'
  return engine
})

const formattedEngine = computed(() => {
  const key = derivedEngineKey.value
  if (!key) return ''
  if (key === 'antigravity') return 'Antigravity'
  if (key === 'codex') return 'Codex'
  if (key === 'codebuddy') return 'CodeBuddy'
  if (key === 'claude') return 'Claude'
  return key.charAt(0).toUpperCase() + key.slice(1)
})

const runningStageText = computed(() => {
  const stage = props.task.currentStage
  if (stage) {
    let s = stage.trim()
    if (s.length > 25) s = s.slice(0, 25) + '...'
    return s
  }
  return t('card.runningFallback')
})

const mrLabel = computed(() => {
  const { mrIid, mrUrl } = props.task
  if (mrIid) return `!${mrIid}`
  if (mrUrl) {
    const m = mrUrl.match(/merge_requests\/(\d+)/)
    if (m) return `!${m[1]}`
  }
  return ''
})

const isMRMerged = computed(() => {
  return !!((props.task as any)?.mrMerged || (props.task as any)?.mrStatus === 'merged')
})
</script>

<style scoped>
.session-card {
  display: flex;
  flex-direction: column;
  padding: 13px 15px;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 14px;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.03), 0 1px 2px rgba(0, 0, 0, 0.02);
  cursor: pointer;
  user-select: none;
  touch-action: manipulation;
  transition: all 0.18s cubic-bezier(0.4, 0, 0.2, 1);
  position: relative;
}

.session-card:hover {
  border-color: #cbd5e1;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.05), 0 2px 4px rgba(0, 0, 0, 0.03);
  transform: translateY(-1px);
}

.session-card:active {
  transform: scale(0.995);
}

.session-card.is-pinned {
  background: #ffffff;
  border-color: #e2e8f0;
}

.session-card.is-running {
  border-color: #93c5fd;
  box-shadow: 0 0 0 1px rgba(59, 130, 246, 0.15);
}

.card-header-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 9px;
}

.card-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.session-dot {
  width: 7.5px;
  height: 7.5px;
  border-radius: 50%;
  flex-shrink: 0;
}

.dot-pending,
.dot-idle {
  background: #cbd5e1;
}

.dot-running {
  background: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.2);
  animation: pulse-ring 1.8s infinite;
}

.dot-resolved,
.dot-finished,
.dot-completed {
  background: #10b981;
}

.dot-failed,
.dot-error {
  background: #ef4444;
}

@keyframes pulse-ring {
  0% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(37, 99, 235, 0.4); }
  70% { transform: scale(1); box-shadow: 0 0 0 5px rgba(37, 99, 235, 0); }
  100% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(37, 99, 235, 0); }
}

.card-title-text {
  font-size: 14px;
  font-weight: 600;
  color: #1e293b;
  line-height: 1.4;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  letter-spacing: -0.01em;
}

.card-header-badges {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.item-pinned-tag {
  font-size: 11px;
}

.mr-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 5px;
  background: #dcfce7;
  color: #15803d;
  font-size: 10px;
  font-weight: 700;
  border-radius: 4px;
  border: 1px solid #bbf7d0;
}

.mr-pill.is-merged {
  background: #f3e8ff;
  color: #7e22ce;
  border-color: #e9d5ff;
}

.card-time {
  font-size: 11.5px;
  color: #94a3b8;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.card-meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.meta-tags-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
}

.card-repo-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1.5px 7px;
  background: #f1f5f9;
  border: 1px solid #e2e8f0;
  border-radius: 5px;
  font-size: 11px;
  font-weight: 500;
  color: #334155;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, monospace;
}

.card-repo-tag .repo-svg {
  width: 11px;
  height: 11px;
  color: #64748b;
  flex-shrink: 0;
}

.card-engine-tag {
  display: inline-flex;
  align-items: center;
  padding: 1.5px 6px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  font-size: 10.5px;
  color: #64748b;
}

.card-engine-tag.engine-antigravity {
  color: #4f46e5;
  background: #eef2ff;
  border-color: #e0e7ff;
}

.card-engine-tag.engine-codex {
  color: #0f766e;
  background: #f0fdfa;
  border-color: #ccfbf1;
}

.card-engine-tag.engine-claude {
  color: #c2410c;
  background: #fff7ed;
  border-color: #fed7aa;
}

.card-stage-pill.is-approval {
  color: #b45309;
  font-weight: 600;
}

.approval-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #f59e0b;
  display: inline-block;
}

.card-stage-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  color: #64748b;
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.card-stage-pill.is-running {
  color: #2563eb;
  font-weight: 500;
}

.card-stage-pill.is-mr {
  color: #15803d;
  font-weight: 500;
}

.card-stage-pill.is-mr.is-merged {
  color: #7e22ce;
}

.card-stage-pill.is-diff {
  color: #0284c7;
  font-weight: 500;
}

.card-stage-pill.is-resolved {
  color: #64748b;
}

.pulse-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #2563eb;
  display: inline-block;
  animation: pulse-op 1.2s infinite ease-in-out;
}

@keyframes pulse-op {
  0%, 100% { opacity: 0.3; }
  50% { opacity: 1; }
}

.meta-tags-right {
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.btn-card-unarchive {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: 4px;
  background: #f1f5f9;
  border: 1px solid #cbd5e1;
  color: #475569;
  cursor: pointer;
  transition: all 0.15s ease;
}

.btn-card-unarchive:hover {
  background: #e2e8f0;
  color: #1e293b;
}
</style>
