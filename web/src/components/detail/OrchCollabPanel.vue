<template>
  <div v-if="parentTaskId || children.length > 0" class="orch-collab-wrap">
    <!-- 子会话查看页：顶部返回主控条 -->
    <div v-if="parentTaskId" class="orch-parent-bar">
      <button type="button" class="orch-parent-btn" @click="$emit('open-task', parentTaskId)">
        <span class="orch-parent-arrow">←</span>
        <span>{{ t('detail.collabBackParent') }}</span>
        <span v-if="currentRound" class="orch-round-chip">{{ t('detail.collabRound', { current: currentRound, max: currentMaxRounds || 6 }) }}</span>
      </button>
    </div>

    <!-- 主控会话：多 Agent 协作进度与结论卡片 -->
    <div v-if="children.length > 0" class="orch-collab-card" :class="{ 'is-active': runningCount > 0 || approvalCount > 0 }">
      <button type="button" class="orch-collab-head" @click="expanded = !expanded">
        <div class="orch-head-left">
          <span v-if="runningCount > 0" class="orch-live-spinner" aria-hidden="true"></span>
          <span v-else class="orch-head-icon">🤝</span>
          <span class="orch-head-title">{{ t('detail.collabTitle') }}</span>
          <span class="orch-count-pill">{{ children.length }}</span>
          <span class="orch-summary-text">{{ summaryLabel }}</span>
        </div>
        <span class="orch-chevron" :class="{ 'is-open': expanded }">▾</span>
      </button>

      <!-- 收起态下的紧凑状态药丸，方便快速跳转 -->
      <div v-if="!expanded" class="orch-compact-pills">
        <button
          v-for="child in children"
          :key="child.id"
          type="button"
          class="orch-mini-pill"
          :class="statusClass(child.status)"
          @click="$emit('open-task', child.id)"
        >
          <span class="orch-status-dot"></span>
          <span class="orch-mini-name">{{ child.orchLabel || child.engine }}</span>
          <span v-if="child.orchRound" class="orch-mini-round">{{ child.orchRound }}/{{ child.orchMaxRounds || 6 }}</span>
        </button>
      </div>

      <!-- 展开态：子 Agent 详情与结论预览 -->
      <div v-else class="orch-child-list">
        <button
          v-for="child in children"
          :key="child.id"
          type="button"
          class="orch-child-item"
          :class="statusClass(child.status)"
          @click="$emit('open-task', child.id)"
        >
          <div class="orch-child-top">
            <div class="orch-child-id-row">
              <span class="orch-status-dot"></span>
              <span class="orch-child-label">{{ child.orchLabel || child.engine }}</span>
              <span class="orch-engine-tag">{{ child.engine }}{{ child.model ? ` · ${child.model}` : '' }}</span>
              <span v-if="child.orchRound" class="orch-round-chip">{{ t('detail.collabRound', { current: child.orchRound, max: child.orchMaxRounds || 6 }) }}</span>
            </div>
            <div class="orch-child-right">
              <span class="orch-status-badge" :class="statusClass(child.status)">{{ statusText(child.status) }}</span>
              <span class="orch-time">{{ formatRelTime(child.updatedAt || child.createdAt) }}</span>
            </div>
          </div>
          <div v-if="childSnippet(child)" class="orch-child-snippet">{{ childSnippet(child) }}</div>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { AgentTask } from '@agent/api/agent'
import { t, formatRelativeTime } from '@agent/i18n'

const props = defineProps<{
  parentTaskId?: string
  currentRound?: number
  currentMaxRounds?: number
  children: AgentTask[]
}>()

defineEmits<{
  (e: 'open-task', taskId: string): void
}>()

const runningCount = computed(() =>
  props.children.filter((c) => ['RUNNING', 'QUEUED', 'TESTING', 'CLAIMED'].includes((c.status || '').toUpperCase())).length
)
const approvalCount = computed(() =>
  props.children.filter((c) => (c.status || '').toUpperCase() === 'WAITING_APPROVAL').length
)
const failedCount = computed(() =>
  props.children.filter((c) => (c.status || '').toUpperCase() === 'FAILED').length
)

const expanded = ref(runningCount.value > 0 || approvalCount.value > 0)

watch([runningCount, approvalCount], ([run, app]) => {
  if (run > 0 || app > 0) {
    expanded.value = true
  }
})

const summaryLabel = computed(() => {
  const parts: string[] = []
  if (runningCount.value > 0) parts.push(t('detail.collabRunning', { count: runningCount.value }))
  if (approvalCount.value > 0) parts.push(t('detail.collabApproval', { count: approvalCount.value }))
  if (failedCount.value > 0) parts.push(t('detail.collabFailed', { count: failedCount.value }))
  const done = props.children.length - runningCount.value - approvalCount.value - failedCount.value
  if (done > 0) parts.push(t('detail.collabDone', { count: done }))
  return parts.join(' · ') || t('detail.collabRecord')
})

function statusClass(raw?: string): string {
  const s = (raw || '').toUpperCase()
  if (['RUNNING', 'QUEUED', 'TESTING', 'CLAIMED'].includes(s)) return 'is-running'
  if (s === 'WAITING_APPROVAL') return 'is-approval'
  if (s === 'FAILED') return 'is-failed'
  return 'is-done'
}

function statusText(raw?: string): string {
  const s = (raw || '').toUpperCase()
  if (s === 'RUNNING' || s === 'TESTING') return t('detail.collabStatusRunning')
  if (s === 'QUEUED' || s === 'CLAIMED') return t('detail.collabStatusQueued')
  if (s === 'WAITING_APPROVAL') return t('detail.collabStatusApproval')
  if (s === 'FAILED') return t('detail.collabStatusFailed')
  return t('detail.collabStatusDone')
}

function childSnippet(c: AgentTask): string {
  const s = (c.status || '').toUpperCase()
  if (s === 'WAITING_APPROVAL' && c.pendingApproval?.summary) {
    return c.pendingApproval.summary
  }
  if (s === 'FAILED' && c.errorMessage) {
    return c.errorMessage
  }
  if (['RUNNING', 'QUEUED', 'TESTING'].includes(s) && c.currentStage) {
    return c.currentStage
  }
  return c.resolutionComment || c.title || c.currentPrompt || ''
}

function formatRelTime(raw?: string): string {
  return formatRelativeTime(raw)
}
</script>

<style scoped>
.orch-collab-wrap {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 6px 12px;
  border-bottom: 1px solid var(--agent-border, rgba(148, 163, 184, 0.2));
  background: var(--agent-surface-soft, rgba(148, 163, 184, 0.05));
  flex-shrink: 0;
}

.orch-parent-bar {
  display: flex;
  align-items: center;
}

.orch-parent-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 999px;
  border: 1px solid var(--theme-primary-border, #c7d2fe);
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.orch-collab-card {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  overflow: hidden;
}

.orch-collab-card.is-active {
  border-color: var(--theme-primary-border, #c7d2fe);
}

.orch-collab-head {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  border: none;
  background: transparent;
  color: var(--agent-text, #0f172a);
  cursor: pointer;
  text-align: left;
}

.orch-head-left {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  flex: 1;
}

.orch-head-icon {
  font-size: 13px;
  flex-shrink: 0;
}

.orch-live-spinner {
  width: 12px;
  height: 12px;
  border: 2px solid var(--theme-primary-border, #c7d2fe);
  border-top-color: var(--theme-primary, #4f46e5);
  border-radius: 50%;
  animation: orch-spin 0.8s linear infinite;
  flex-shrink: 0;
}

@keyframes orch-spin {
  to { transform: rotate(360deg); }
}

.orch-head-title {
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.orch-count-pill {
  font-size: 10.5px;
  font-weight: 700;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
}

.orch-summary-text {
  font-size: 11.5px;
  color: var(--agent-text-muted, #64748b);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.orch-chevron {
  font-size: 12px;
  color: var(--agent-text-quiet, #94a3b8);
  transition: transform 0.15s ease;
  flex-shrink: 0;
}

.orch-chevron.is-open {
  transform: rotate(180deg);
}

.orch-compact-pills {
  display: flex;
  gap: 6px;
  padding: 0 10px 8px;
  overflow-x: auto;
}

.orch-mini-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #1e293b);
  font-size: 11.5px;
  white-space: nowrap;
  cursor: pointer;
}

.orch-child-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0 10px 10px;
  max-height: 220px;
  overflow-y: auto;
}

.orch-child-item {
  width: 100%;
  text-align: left;
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 8px;
  padding: 7px 10px;
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #0f172a);
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.orch-child-item:hover {
  border-color: var(--theme-primary-border, #c7d2fe);
  background: var(--agent-surface, #ffffff);
}

.orch-child-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.orch-child-id-row {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  flex-wrap: wrap;
}

.orch-status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #22c55e;
  flex-shrink: 0;
}

.is-running .orch-status-dot {
  background: #3b82f6;
  box-shadow: 0 0 0 3px rgba(59, 130, 246, 0.2);
}

.is-approval .orch-status-dot {
  background: #f59e0b;
  box-shadow: 0 0 0 3px rgba(245, 158, 11, 0.2);
}

.is-failed .orch-status-dot {
  background: #ef4444;
}

.orch-child-label {
  font-size: 12px;
  font-weight: 600;
}

.orch-engine-tag {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}

.orch-round-chip {
  font-size: 10.5px;
  padding: 0 5px;
  border-radius: 4px;
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #475569);
  font-variant-numeric: tabular-nums;
}

.orch-child-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.orch-status-badge {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--agent-green-surface, #ecfdf5);
  color: var(--agent-green-text, #059669);
}

.orch-status-badge.is-running {
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #2563eb);
}

.orch-status-badge.is-approval {
  background: var(--agent-amber-surface, #fffbeb);
  color: var(--agent-amber-text, #d97706);
}

.orch-status-badge.is-failed {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #dc2626);
}

.orch-time {
  font-size: 10.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

.orch-child-snippet {
  margin-top: 4px;
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--agent-text-secondary, #475569);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;
}
</style>
