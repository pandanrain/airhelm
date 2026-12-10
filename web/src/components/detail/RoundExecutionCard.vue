<template>
  <div
    v-if="!msg.isWorking && msg.diffStats && msg.diffStats.files > 0"
    class="round-summary-wrap"
  >
    <!-- 有代码变更 (极简 Codex 卡片) -->
    <div class="round-compact-card">
      <div class="rc-main-row" @click="$emit('openDiff')">
        <div class="rc-left">
          <span class="rc-stat font-mono">{{ msg.diffStats.files }} files changed</span>
          <span class="rc-delta rc-add font-mono">+{{ msg.diffStats.add }}</span>
          <span class="rc-delta rc-del font-mono">-{{ msg.diffStats.del }}</span>
          <span class="rc-chevron">›</span>
        </div>
        <button
          type="button"
          class="btn-rc-diff"
          title="审查代码变更 Diff"
          @click.stop="$emit('openDiff')"
        >
          <svg class="rc-review-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"></path>
            <polyline points="14 2 14 8 20 8"></polyline>
            <line x1="16" y1="13" x2="8" y2="13"></line>
            <line x1="16" y1="17" x2="8" y2="17"></line>
          </svg>
          <span class="rc-review-text">Review</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { ChatMessage } from '@agent/utils/agentChat'

defineProps<{
  msg: ChatMessage
}>()

defineEmits<{
  (e: 'openDiff'): void
}>()
</script>

<style scoped>
.round-summary-wrap {
  margin: 6px 0 4px 0;
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
}

/* 情况 A: 有代码变更紧凑卡片 */
.round-compact-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 9px;
  padding: 6px 10px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.rc-main-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  cursor: pointer;
  user-select: none;
}

.rc-left {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}

.rc-icon {
  font-size: 13px;
}

.rc-stat {
  font-weight: 600;
  color: var(--agent-text, #1e293b);
}

.rc-delta {
  font-size: 11.5px;
  font-weight: 600;
}

.rc-add {
  color: var(--agent-green-text, #16a34a);
}

.rc-del {
  color: var(--agent-red-text, #dc2626);
}

.rc-chevron {
  font-size: 13px;
  color: var(--agent-text-quiet, #94a3b8);
  margin-left: 2px;
}

.btn-rc-diff {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 26px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  color: var(--agent-text-secondary, #475569);
  border-radius: 6px;
  cursor: pointer;
  padding: 0 8px;
  font-size: 12px;
  font-weight: 500;
  transition: all 0.15s ease;
  flex-shrink: 0;
}

.btn-rc-diff:hover {
  background: var(--agent-soft, #f1f5f9);
  border-color: var(--agent-border-strong, #cbd5e1);
  color: var(--agent-text, #0f172a);
}

.rc-review-icon {
  width: 12px;
  height: 12px;
  color: var(--agent-text-muted, #64748b);
}

.rc-review-text {
  line-height: 1;
}

.rc-test-row {
  display: flex;
  align-items: center;
}

.rc-test-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 4px;
}

.rc-test-chip.is-pass {
  background: var(--agent-green-surface, #f0fdf4);
  color: var(--agent-green-text, #166534);
  border: 1px solid var(--agent-green-border, #bbf7d0);
}

.rc-test-chip.is-fail {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #991b1b);
  border: 1px solid var(--agent-red-border, #fecaca);
}

.rc-test-icon {
  font-weight: bold;
}

/* 情况 B: 无代码修改极简微胶囊 (高度仅 24px) */
.round-readonly-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #edf2f7);
  border-radius: 6px;
  padding: 3px 8px;
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
}

.round-readonly-pill.has-code-evidence {
  background: var(--agent-green-surface, #f0fdf4);
  border-color: var(--agent-green-border, #dcfce7);
  color: var(--agent-green-text, #166534);
}

.ro-icon {
  font-size: 11px;
}

.ro-text {
  font-weight: 400;
}

.ro-test-badge {
  font-size: 10px;
  padding: 0 5px;
  border-radius: 3px;
  font-weight: 500;
}

.ro-test-badge.is-pass {
  background: var(--agent-green-surface, #f0fdf4);
  color: var(--agent-green-text, #166534);
  border: 1px solid var(--agent-green-border, #bbf7d0);
}

.ro-test-badge.is-fail {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #991b1b);
  border: 1px solid var(--agent-red-border, #fecaca);
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}
</style>
