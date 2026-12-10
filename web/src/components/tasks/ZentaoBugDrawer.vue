<template>
  <div v-if="visible" class="project-modal-overlay" @click.self="$emit('update:visible', false)">
    <div class="project-modal-content sources-drawer-content">
      <div class="sheet-drag-handle"></div>
      <div class="modal-header">
        <div class="modal-title-row">
          <span class="modal-title-icon">🐛</span>
          <span class="modal-title-text">禅道待办缺陷 (Assigned to Me)</span>
          <span v-if="bugs.length > 0" class="modal-count-badge">{{ bugs.length }}</span>
          <span v-if="lastRefreshTime > 0" class="modal-refresh-time" :title="'上次刷新时间: ' + formatRefreshTime(lastRefreshTime)">
            {{ formatRefreshTime(lastRefreshTime) }}
          </span>
        </div>
        <div class="modal-header-actions">
          <button
            type="button"
            class="btn-refresh-sources"
            :disabled="loading"
            :title="loading ? '正在从禅道获取最新缺陷...' : '刷新缺陷列表'"
            @click="fetchBugs(true)"
          >
            <span :class="{ 'is-spinning': loading }">🔄</span>
          </button>
          <button type="button" class="btn-close-modal" @click="$emit('update:visible', false)">✕</button>
        </div>
      </div>

      <div class="zentao-filter-bar">
        <span class="filter-bar-hint">
          {{ filterDays === 7 ? '仅展示最近 7 天内指派的缺陷' : '展示全部待办缺陷' }}
        </span>
        <div class="filter-days-tabs" role="tablist" aria-label="缺陷时间范围">
          <button
            type="button"
            class="filter-day-tab"
            :class="{ 'is-active': filterDays === 7 }"
            @click="switchDays(7)"
          >近 7 天</button>
          <button
            type="button"
            class="filter-day-tab"
            :class="{ 'is-active': filterDays === 0 }"
            @click="switchDays(0)"
          >全部{{ totalCount > 0 ? ` (${totalCount})` : '' }}</button>
        </div>
      </div>

      <div class="modal-body sources-drawer-body">
        <div v-if="loading && bugs.length === 0" class="sources-loading-state">
          <div class="sources-spinner"></div>
          <span>正在拉取禅道指派给我的缺陷...</span>
        </div>
        <div v-else-if="bugs.length === 0" class="sources-empty-state">
          <span>{{ filterDays === 7 ? '🎉 最近 7 天没有指派给你的待办缺陷' : '🎉 当前没有指派给你的待办缺陷' }}</span>
          <button
            v-if="filterDays === 7 && totalCount > 0"
            type="button"
            class="btn-show-all-bugs"
            @click="switchDays(0)"
          >
            查看全部 {{ totalCount }} 条历史缺陷
          </button>
        </div>
        <div v-else class="zentao-bug-list">
          <div
            v-for="bug in bugs"
            :key="bug.id"
            class="zentao-bug-card"
            :class="{ 'is-selected': selectedBug?.id === bug.id }"
            @click="selectBug(bug)"
          >
            <div class="bug-card-head">
              <span class="bug-id-tag">#{{ bug.id }}</span>
              <span class="bug-sev-badge" :class="'sev-' + bug.severity">
                {{ formatSeverity(bug.severity) }}
              </span>
              <span class="bug-pri-tag">P{{ bug.pri }}</span>
              <span v-if="bug.productName" class="bug-product-tag">{{ bug.productName }}</span>
              <span class="bug-date">{{ formatDate(bug.assignedDate) }}</span>
            </div>
            <div class="bug-card-title">{{ bug.title }}</div>

            <!-- 展开的缺陷详情与操作区 -->
            <div v-if="selectedBug?.id === bug.id" class="bug-detail-expand">
              <div v-if="bug.steps" class="bug-steps-preview">
                <div class="preview-label">重现步骤与现象:</div>
                <div class="steps-content-text">{{ cleanHtml(bug.steps) }}</div>
              </div>
              <div class="bug-actions-row">
                <a v-if="bug.url" :href="bug.url" target="_blank" rel="noopener noreferrer" class="btn-open-zentao" @click.stop>
                  禅道详情 ↗
                </a>
                <button type="button" class="btn-start-debug" @click.stop="$emit('open-debug', bug)">
                  🛠️ 开始排障 (Debug)
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import type { ZentaoBugItem } from '@agent/api/agent'
import { getAgentZentaoBugs } from '@agent/api/agent'
import { toast } from '@agent/utils/toast'
import { useAgentAuthStore } from '@agent/stores/agentAuth'

const props = defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'open-debug', bug: ZentaoBugItem): void
  (e: 'count-change', count: number): void
}>()

const agentAuth = useAgentAuthStore()
const loading = ref(false)
const bugs = ref<ZentaoBugItem[]>([])
const totalCount = ref(0)
const filterDays = ref<number>(7)
const selectedBug = ref<ZentaoBugItem | null>(null)
const lastRefreshTime = ref<number>(0)

function formatRefreshTime(ts: number): string {
  if (!ts) return ''
  const d = new Date(ts)
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

watch(
  () => [agentAuth.sessionId, agentAuth.authenticated, agentAuth.devices.length],
  ([newSid, authed], [oldSid]) => {
    if (newSid !== oldSid || !authed) {
      bugs.value = []
      selectedBug.value = null
      lastRefreshTime.value = 0
      if (authed) {
        fetchBugs(false)
      } else {
        emit('count-change', 0)
      }
    }
  }
)

async function fetchBugs(refresh = false) {
  if (!agentAuth.authenticated) {
    bugs.value = []
    totalCount.value = 0
    emit('count-change', 0)
    return
  }
  loading.value = true
  const startTime = Date.now()
  try {
    const res = await getAgentZentaoBugs(refresh, filterDays.value)
    if (res && Array.isArray(res.bugs)) {
      bugs.value = res.bugs
      totalCount.value = typeof res.totalCount === 'number' ? res.totalCount : res.bugs.length
      emit('count-change', res.bugs.length)
    } else {
      bugs.value = []
      totalCount.value = 0
      emit('count-change', 0)
    }
    lastRefreshTime.value = Date.now()

    if (refresh) {
      // 保持至少 350ms 的旋转视觉反馈，确保用户能清晰感知刷新触发与完成
      const elapsed = Date.now() - startTime
      if (elapsed < 350) {
        await new Promise(resolve => setTimeout(resolve, 350 - elapsed))
      }
      const scopeText = filterDays.value === 7 ? '近7天' : '全部'
      toast.success(bugs.value.length > 0 ? `已刷新禅道${scopeText}待办缺陷 (共 ${bugs.value.length} 条)` : `禅道${scopeText}待办缺陷已刷新，当前无待办`)
    }
  } catch (err: any) {
    bugs.value = []
    totalCount.value = 0
    emit('count-change', 0)
    if (refresh) {
      toast.error(err?.response?.data?.message || err?.message || '拉取禅道缺陷失败')
    }
  } finally {
    loading.value = false
  }
}

function switchDays(days: number) {
  if (filterDays.value === days) return
  filterDays.value = days
  selectedBug.value = null
  fetchBugs(false)
}

function selectBug(bug: ZentaoBugItem) {
  if (selectedBug.value?.id === bug.id) {
    selectedBug.value = null
  } else {
    selectedBug.value = bug
  }
}

function formatSeverity(sev: number): string {
  switch (sev) {
    case 1: return '🔴 致命'
    case 2: return '🟠 严重'
    case 3: return '🟡 一般'
    case 4: return '⚪ 轻微'
    default: return `S${sev}`
  }
}

function formatDate(dateStr?: string): string {
  if (!dateStr) return ''
  const m = dateStr.match(/^\d{4}-(\d{2}-\d{2}\s+\d{2}:\d{2})/)
  return m ? m[1] : dateStr
}

function cleanHtml(html?: string): string {
  if (!html) return ''
  return html
    .replace(/<br\s*\/?>/gi, '\n')
    .replace(/<\/p>/gi, '\n')
    .replace(/<p[^>]*>/gi, '')
    .replace(/&nbsp;/gi, ' ')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&amp;/gi, '&')
    .replace(/<[^>]+>/gi, '')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
}

// 暴露给外部刷新
defineExpose({
  fetchBugs,
  bugs
})

// 初始化静默拉取
fetchBugs(false)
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
  max-height: 85vh;
  display: flex;
  flex-direction: column;
}

.sources-drawer-body {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  max-width: 100%;
  box-sizing: border-box;
  padding: 14px 16px 24px;
}

.modal-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.btn-refresh-sources {
  background: none;
  border: none;
  font-size: 15px;
  cursor: pointer;
  padding: 4px;
  border-radius: 6px;
  touch-action: manipulation;
}

.btn-refresh-sources:hover {
  background: var(--agent-soft, #f1f5f9);
}

.is-spinning {
  display: inline-block;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.modal-count-badge {
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #2563eb);
  font-size: 11.5px;
  font-weight: 700;
  padding: 2px 8px;
  border-radius: 12px;
  border: 1px solid var(--agent-blue-border, #bfdbfe);
}

.modal-refresh-time {
  font-size: 11px;
  color: var(--agent-text-quiet, #94a3b8);
  font-weight: 500;
  margin-left: 6px;
  background: var(--agent-canvas, #f8fafc);
  padding: 1px 6px;
  border-radius: 4px;
  border: 1px solid var(--agent-border, #e2e8f0);
}

.zentao-filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 18px;
  background: var(--agent-canvas, #f8fafc);
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
}

.filter-bar-hint {
  font-size: 11.5px;
  color: var(--agent-text-muted, #64748b);
}

.filter-days-tabs {
  display: inline-flex;
  align-items: center;
  padding: 2px;
  border-radius: 8px;
  background: var(--agent-hover, #e2e8f0);
  gap: 2px;
  flex-shrink: 0;
}

.filter-day-tab {
  border: none;
  background: transparent;
  color: var(--agent-text-secondary, #475569);
  font-size: 11.5px;
  font-weight: 500;
  padding: 3px 9px;
  border-radius: 6px;
  cursor: pointer;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.filter-day-tab.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-blue-text, #1d4ed8);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}

.btn-show-all-bugs {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-blue-text, #2563eb);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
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
  border-top-color: #2563eb;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

.zentao-bug-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.zentao-bug-card {
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  padding: 12px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.zentao-bug-card:hover,
.zentao-bug-card.is-selected {
  border-color: #3b82f6;
  background: var(--agent-surface, #ffffff);
  box-shadow: 0 2px 8px rgba(59, 130, 246, 0.08);
}

.bug-card-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-bottom: 6px;
  font-size: 11.5px;
}

.bug-id-tag {
  font-family: ui-monospace, SFMono-Regular, monospace;
  font-weight: 700;
  color: var(--agent-blue-text, #2563eb);
}

.bug-sev-badge {
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
}

.sev-1 {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #dc2626);
  border: 1px solid var(--agent-red-border, #fecaca);
}

.sev-2 {
  background: var(--agent-amber-surface, #fff7ed);
  color: var(--agent-amber-text, #ea580c);
  border: 1px solid var(--agent-amber-border, #fed7aa);
}

.sev-3 {
  background: var(--agent-amber-surface, #fefce8);
  color: var(--agent-amber-text, #ca8a04);
  border: 1px solid var(--agent-amber-border, #fef08a);
}

.sev-4 {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #475569);
  border: 1px solid var(--agent-border, #e2e8f0);
}

.bug-pri-tag {
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #1d4ed8);
  padding: 1px 5px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
}

.bug-product-tag {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-secondary, #374151);
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
}

.bug-date {
  margin-left: auto;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 11px;
}

.bug-card-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--agent-text, #1e293b);
  line-height: 1.45;
}

.bug-detail-expand {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed var(--agent-border, #e2e8f0);
}

.bug-steps-preview {
  background: var(--agent-soft, #f1f5f9);
  border-radius: 6px;
  padding: 10px;
  margin-bottom: 10px;
  max-height: 220px;
  overflow-y: auto;
}

.preview-label {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #475569);
  margin-bottom: 4px;
}

.steps-content-text {
  font-size: 12px;
  color: var(--agent-text-secondary, #334155);
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.bug-actions-row {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  align-items: center;
  margin-top: 8px;
}

.btn-open-zentao {
  padding: 6px 10px;
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  border-radius: 6px;
  text-decoration: none;
  font-weight: 500;
}

.btn-start-debug {
  padding: 7px 14px;
  font-size: 12.5px;
  font-weight: 600;
  color: #ffffff;
  background: linear-gradient(135deg, #2563eb, #1d4ed8);
  border: none;
  border-radius: 7px;
  cursor: pointer;
  touch-action: manipulation;
  box-shadow: 0 1px 3px rgba(37, 99, 235, 0.25);
  transition: transform 0.1s;
}

.btn-start-debug:active {
  transform: scale(0.97);
}

@keyframes slideUp {
  from {
    transform: translateY(100%);
  }
  to {
    transform: translateY(0);
  }
}
</style>
