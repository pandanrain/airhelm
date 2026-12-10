<template>
  <transition name="receipt-fade">
    <div v-if="receipt" class="action-receipt-banner" :class="'receipt-' + receipt.status">
      <div class="receipt-inner">
        <span class="receipt-icon">
          <span v-if="receipt.status === 'delivering' || receipt.status === 'received'" class="receipt-spin">⟳</span>
          <span v-else-if="receipt.status === 'completed'" class="receipt-check">✓</span>
          <span v-else-if="receipt.status === 'failed'" class="receipt-fail">✕</span>
        </span>
        <div class="receipt-text-group">
          <span class="receipt-title">{{ receipt.title }}</span>
          <span v-if="receipt.detail" class="receipt-separator">·</span>
          <span v-if="receipt.detail" class="receipt-detail" :title="receipt.detail">{{ receipt.detail }}</span>
        </div>
        <button
          v-if="receipt.status === 'completed' || receipt.status === 'failed'"
          type="button"
          class="btn-close-receipt"
          @click="$emit('dismiss')"
        >✕</button>
      </div>
    </div>
  </transition>
</template>

<script setup lang="ts">
export interface ActionReceiptState {
  type: string
  actionId?: string
  title: string
  detail?: string
  status: 'delivering' | 'received' | 'completed' | 'failed'
  timer?: any
}

defineProps<{
  receipt: ActionReceiptState | null
}>()

defineEmits<{
  (e: 'dismiss'): void
}>()
</script>

<style scoped>
.action-receipt-banner {
  padding: 5px 12px;
  font-size: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-bottom: 1px solid transparent;
  transition: all 0.25s ease;
  z-index: 20;
  overflow: hidden;
  white-space: nowrap;
}

.action-receipt-banner.receipt-delivering,
.action-receipt-banner.receipt-received {
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #1d4ed8);
  border-bottom-color: var(--agent-blue-border, #bfdbfe);
}

.action-receipt-banner.receipt-completed {
  background: var(--agent-green-surface, #f0fdf4);
  color: var(--agent-green-text, #15803d);
  border-bottom-color: var(--agent-green-border, #bbf7d0);
}

.action-receipt-banner.receipt-failed {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #b91c1c);
  border-bottom-color: var(--agent-red-border, #fecaca);
}

.receipt-inner {
  display: flex;
  align-items: center;
  gap: 8px;
  max-width: 100%;
  overflow: hidden;
}

.receipt-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  line-height: 1;
}

.receipt-spin {
  display: inline-block;
  animation: receipt-rot 1s linear infinite;
}

@keyframes receipt-rot {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.receipt-check {
  font-weight: 700;
  color: var(--agent-green-text, #16a34a);
}

.receipt-fail {
  font-weight: 700;
  color: var(--agent-red-text, #dc2626);
}

.receipt-text-group {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.receipt-title {
  font-weight: 600;
  flex-shrink: 0;
}

.receipt-separator {
  opacity: 0.5;
}

.receipt-detail {
  color: inherit;
  opacity: 0.85;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.btn-close-receipt {
  background: transparent;
  border: none;
  font-size: 11px;
  cursor: pointer;
  padding: 0 4px;
  opacity: 0.6;
  color: inherit;
  margin-left: 4px;
}

.btn-close-receipt:hover {
  opacity: 1;
}

.receipt-fade-enter-active,
.receipt-fade-leave-active {
  transition: all 0.2s ease;
  max-height: 32px;
}

.receipt-fade-enter-from,
.receipt-fade-leave-to {
  opacity: 0;
  max-height: 0;
  padding-top: 0;
  padding-bottom: 0;
  transform: translateY(-4px);
}
</style>
