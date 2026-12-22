<template>
  <div
    v-if="!msg.isWorking && (hasDiff || hasMetrics)"
    class="round-summary-wrap"
  >
    <!-- 情况 A: 有代码变更 (极简 Codex 卡片 + 轻量执行指标) -->
    <div v-if="hasDiff" class="round-compact-card">
      <div class="rc-main-row" @click="$emit('openDiff')">
        <div class="rc-left">
          <span class="rc-stat font-mono">{{ t('detail.roundFilesChanged', { count: msg.diffStats!.files }) }}</span>
          <span class="rc-delta rc-add font-mono">+{{ msg.diffStats!.add }}</span>
          <span class="rc-delta rc-del font-mono">-{{ msg.diffStats!.del }}</span>
          <span class="rc-chevron">›</span>
        </div>
        <button
          type="button"
          class="btn-rc-diff"
          :title="t('detail.roundReviewTitle')"
          @click.stop="$emit('openDiff')"
        >
          <svg class="rc-review-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"></path>
            <polyline points="14 2 14 8 20 8"></polyline>
            <line x1="16" y1="13" x2="8" y2="13"></line>
            <line x1="16" y1="17" x2="8" y2="17"></line>
          </svg>
          <span class="rc-review-text">{{ t('detail.roundReview') }}</span>
        </button>
      </div>
      <div v-if="hasMetrics" class="rc-metrics-row font-mono">
        <span v-if="toolStepsCount > 0" class="rc-metric-chip">{{ t('detail.roundSteps', { count: toolStepsCount }) }}</span>
        <span v-if="formattedTokens" class="rc-metric-chip" :title="tokenTooltip">{{ formattedTokens }}</span>
        <span v-if="formattedCost" class="rc-metric-chip is-cost">{{ formattedCost }}</span>
      </div>
    </div>

    <!-- 情况 B: 无代码改动但有 Token/步数消耗时，展示单行极简指标胶囊 -->
    <div v-else class="round-readonly-pill font-mono">
      <span v-if="toolStepsCount > 0" class="rc-metric-chip">{{ t('detail.roundSteps', { count: toolStepsCount }) }}</span>
      <span v-if="formattedTokens" class="rc-metric-chip" :title="tokenTooltip">{{ formattedTokens }}</span>
      <span v-if="formattedCost" class="rc-metric-chip is-cost">{{ formattedCost }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ChatMessage } from '@agent/utils/agentChat'
import { t } from '@agent/i18n'

const props = defineProps<{
  msg: ChatMessage
}>()

defineEmits<{
  (e: 'openDiff'): void
}>()

const hasDiff = computed(() => Boolean(props.msg.diffStats && props.msg.diffStats.files > 0))

const toolStepsCount = computed(() => {
  if (!Array.isArray(props.msg.parts)) return 0
  return props.msg.parts.filter((p) => p.kind === 'tool').length
})

const formattedTokens = computed(() => {
  const u = props.msg.usage
  if (!u) return ''
  const total = u.totalTokens || ((u.inputTokens || 0) + (u.outputTokens || 0) + (u.cacheReadTokens || 0))
  if (!total || total <= 0) return ''
  if (total >= 1000000) return `${(total / 1000000).toFixed(2)}M tok`
  if (total >= 1000) return `${(total / 1000).toFixed(1)}k tok`
  return `${total} tok`
})

const tokenTooltip = computed(() => {
  const u = props.msg.usage
  if (!u) return ''
  const parts: string[] = []
  if (u.inputTokens) parts.push(t('detail.roundTokenIn', { val: u.inputTokens.toLocaleString() }))
  if (u.outputTokens) parts.push(t('detail.roundTokenOut', { val: u.outputTokens.toLocaleString() }))
  if (u.cacheReadTokens) parts.push(t('detail.roundTokenCache', { val: u.cacheReadTokens.toLocaleString() }))
  return parts.join(' · ')
})

const formattedCost = computed(() => {
  const cost = props.msg.usage?.costUsd
  if (!cost || cost <= 0) return ''
  return cost < 0.01 ? `$${cost.toFixed(4)}` : `$${cost.toFixed(2)}`
})

const hasMetrics = computed(() => Boolean(formattedTokens.value || formattedCost.value || (hasDiff.value && toolStepsCount.value > 0)))
</script>

<style scoped>
.round-summary-wrap {
  margin: 6px 0 4px 0;
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
}

.round-compact-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 9px;
  padding: 6px 10px;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03);
  display: flex;
  flex-direction: column;
  gap: 5px;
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

.rc-metrics-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding-top: 4px;
  border-top: 1px dashed var(--agent-border, #e2e8f0);
}

.rc-metric-chip {
  display: inline-flex;
  align-items: center;
  font-size: 10.5px;
  color: var(--agent-text-muted, #64748b);
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 4px;
  padding: 1px 6px;
  line-height: 1.4;
}

.rc-metric-chip.is-cost {
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #bfdbfe);
}

.round-readonly-pill {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}
</style>
