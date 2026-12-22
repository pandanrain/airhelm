<template>
  <div v-if="validQueuedPrompts.length > 0" class="queued-prompts-stream">
    <div
      v-for="(qp, qIdx) in validQueuedPrompts"
      :key="qp.id || qIdx"
      class="queued-prompt-unit"
      :class="{ 'is-active-menu': activeMenuId === (qp.id || `q-${qIdx}`) }"
    >
      <!-- 1. 顶部 Queued 状态与操作栏 (对齐图 2：↳ Queued ···) -->
      <div class="queued-status-row" @click="toggleMenu(qp.id || `q-${qIdx}`)">
        <svg class="queued-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <polyline points="9 10 4 15 9 20" />
          <path d="M20 4v7a4 4 0 0 1-4 4H4" />
        </svg>
        <span class="queued-text">{{ t('detail.queuedLabel') }}</span>
        <button
          type="button"
          class="btn-queued-more"
          :title="t('detail.queuedMoreTitle')"
          @click.stop="toggleMenu(qp.id || `q-${qIdx}`)"
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="currentColor">
            <circle cx="5" cy="12" r="2" />
            <circle cx="12" cy="12" r="2" />
            <circle cx="19" cy="12" r="2" />
          </svg>
        </button>
      </div>

      <!-- 2. 排队气泡主体 (对齐图 2：纯净白底带边框气泡，右贴齐) -->
      <div class="queued-bubble-wrap">
        <div
          class="queued-message-bubble"
          :class="{ 'is-active-menu': activeMenuId === (qp.id || `q-${qIdx}`) }"
          @click="toggleMenu(qp.id || `q-${qIdx}`)"
        >
          <!-- 附件预览 (若有) -->
          <div v-if="qp.attachments && qp.attachments.length > 0" class="queued-attachments-row">
            <div
              v-for="(att, aIdx) in qp.attachments"
              :key="aIdx"
              class="queued-att-thumb"
              :title="att.name ? t('detail.queuedPreviewNameTap', { name: att.name }) : t('detail.queuedPreviewTap')"
              @click.stop="handleAttachmentClick(att)"
            >
              <img
                v-if="getAttachmentUrl(att)"
                :src="getAttachmentUrl(att)"
                :alt="att.name || t('chat.attachmentAlt')"
                @error="onImageLoadError(att)"
              />
              <span v-else class="att-fallback-file">📎 {{ att.name || t('chat.attachmentFallback') }}</span>
              <div class="queued-img-overlay">
                <span class="queued-zoom-icon">🔍</span>
              </div>
            </div>
          </div>

          <div v-if="cleanQueuedPrompt(qp.prompt)" class="queued-prompt-text">
            {{ cleanQueuedPrompt(qp.prompt) }}
          </div>
        </div>

        <!-- 3. Codex 原生卡片式弹出菜单 (对齐图 2) -->
        <transition name="popover-fade">
          <div
            v-if="activeMenuId === (qp.id || `q-${qIdx}`)"
            class="queued-action-popover"
            @click.stop
          >
            <!-- 顶部小字预览 -->
            <div class="popover-preview-header">
              <span class="preview-text">{{ cleanQueuedPrompt(qp.prompt) }}</span>
            </div>

            <div class="popover-menu-list">
              <!-- A. Edit message (编辑指令并重新填回输入框) -->
              <div
                class="popover-menu-item"
                :class="{ 'is-disabled': actionSubmitting }"
                @click="handleEdit(qp)"
              >
                <span class="item-label">{{ t('detail.queuedEditMsg') }}</span>
                <svg class="item-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path>
                  <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"></path>
                </svg>
              </div>

              <!-- B. Steer instead (立即插话/引导执行，打断当前) -->
              <div
                v-if="canSendNow"
                class="popover-menu-item"
                :class="{ 'is-disabled': actionSubmitting }"
                @click="handleSteer(qp)"
              >
                <span class="item-label">{{ nativeQueue ? t('detail.queuedRunNow') : t('detail.queuedSteerInstead') }}</span>
                <svg class="item-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                  <polyline points="9 10 4 15 9 20"></polyline>
                  <path d="M20 4v7a4 4 0 0 1-4 4H4"></path>
                </svg>
              </div>

              <div class="popover-separator"></div>

              <!-- C. Cancel message (撤回排队消息) -->
              <div
                class="popover-menu-item is-danger"
                :class="{ 'is-disabled': actionSubmitting }"
                @click="handleCancel(qp)"
              >
                <span class="item-label">{{ t('detail.queuedCancelMsg') }}</span>
                <svg class="item-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <polyline points="3 6 5 6 21 6"></polyline>
                  <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
                </svg>
              </div>
            </div>
          </div>
        </transition>
      </div>

      <!-- 全局蒙层监听关闭 -->
      <div
        v-if="activeMenuId === (qp.id || `q-${qIdx}`)"
        class="popover-backdrop"
        @click="activeMenuId = null"
      ></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { resolveAssetUrl } from '@agent/utils/agentChat'
import type { QueuedPromptItem } from '@agent/api/agent'
import { t } from '@agent/i18n'

const props = defineProps<{
  queuedPrompts: QueuedPromptItem[]
  actionSubmitting?: boolean
  nativeQueue?: boolean
  canSendNow?: boolean
}>()

const validQueuedPrompts = computed(() => {
  return (props.queuedPrompts || []).filter(qp => {
    const hasText = !!(qp.prompt && qp.prompt.trim())
    const hasAtts = Array.isArray(qp.attachments) && qp.attachments.length > 0
    return hasText || hasAtts
  })
})

const emit = defineEmits<{
  (e: 'sendNow', item: QueuedPromptItem): void
  (e: 'recall', item: QueuedPromptItem): void
  (e: 'edit', item: QueuedPromptItem): void
  (e: 'openImage', url: string, name?: string): void
}>()

const failedImageUrls = ref<Record<string, boolean>>({})

function getAttachmentUrl(att: any): string {
  if (!att) return ''
  const url = resolveAssetUrl(att)
  if (url && failedImageUrls.value[url]) {
    return ''
  }
  return url || ''
}

function onImageLoadError(att: any) {
  const url = att?.url || att?.downloadUrl || att?.previewUrl || (att?.key ? `/api/agent/assets/view?key=${encodeURIComponent(att.key)}` : '')
  if (url) {
    failedImageUrls.value[url] = true
  }
}

function handleAttachmentClick(att: any) {
  const url = getAttachmentUrl(att)
  if (url) {
    emit('openImage', url, att.name || t('detail.queuedAttachment'))
  }
}

const activeMenuId = ref<string | null>(null)

function toggleMenu(id: string) {
  if (activeMenuId.value === id) {
    activeMenuId.value = null
  } else {
    activeMenuId.value = id
  }
}

function cleanQueuedPrompt(prompt?: string): string {
  if (!prompt) return ''
  return prompt
    .replace(/<environment_context>[\s\S]*?<\/environment_context>/gi, '')
    .replace(/\n*\[附件材料\]:?[\s\S]*/g, '')
    .replace(/\n*\[附件文件:\s*[^,\]]+,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*[^\]]+\]/g, '')
    .trim()
}

function handleEdit(qp: QueuedPromptItem) {
  activeMenuId.value = null
  emit('edit', { ...qp, prompt: cleanQueuedPrompt(qp.prompt) })
}

function handleSteer(qp: QueuedPromptItem) {
  activeMenuId.value = null
  emit('sendNow', qp)
}

function handleCancel(qp: QueuedPromptItem) {
  activeMenuId.value = null
  emit('recall', qp)
}
</script>

<style scoped>
.queued-prompts-stream {
  display: flex;
  flex-direction: column;
  gap: 14px;
  margin: 12px 0 8px;
  width: 100%;
}

.queued-prompt-unit {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  position: relative;
  width: 100%;
}

.queued-prompt-unit.is-active-menu {
  z-index: 90;
}

/* 1. Queued 状态指示栏 */
.queued-status-row {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--agent-text-muted, #64748b);
  font-size: 13px;
  font-weight: 500;
  margin-bottom: 5px;
  cursor: pointer;
  user-select: none;
  padding-right: 2px;
  transition: color 0.15s ease;
}

.queued-status-row:active {
  color: var(--agent-text-secondary, #334155);
}

.queued-icon {
  width: 13px;
  height: 13px;
}

.queued-text {
  letter-spacing: -0.2px;
}

.btn-queued-more {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border: none;
  color: var(--agent-text-muted, #64748b);
  cursor: pointer;
  padding: 2px 4px;
  border-radius: 4px;
  line-height: 1;
  transition: background 0.15s ease;
}

.btn-queued-more:hover {
  background: rgba(0, 0, 0, 0.04);
}

/* 2. 排队气泡主体 */
.queued-bubble-wrap {
  position: relative;
  max-width: 82%;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
}

.queued-message-bubble {
  background: var(--agent-surface, #ffffff);
  border: 1px solid rgba(0, 0, 0, 0.08);
  border-radius: 18px 18px 4px 18px;
  padding: 9px 14px;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.03);
  cursor: pointer;
  user-select: none;
  transition: all 0.15s ease;
}

.queued-message-bubble:active,
.queued-message-bubble.is-active-menu {
  background: var(--agent-canvas, #f8fafc);
  border-color: rgba(0, 0, 0, 0.15);
}

.queued-prompt-text {
  font-size: 15px;
  line-height: 1.45;
  color: var(--agent-text, #0f172a);
  word-break: break-word;
  white-space: pre-wrap;
  letter-spacing: -0.2px;
}

/* 附件预览 */
.queued-attachments-row {
  display: flex;
  flex-direction: row;
  align-items: center;
  flex-wrap: nowrap;
  gap: 7px;
  margin-bottom: 8px;
  max-width: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  padding: 2px 0 4px 0;
  -webkit-overflow-scrolling: touch;
  scrollbar-width: thin;
}

.queued-attachments-row::-webkit-scrollbar {
  height: 3px;
}

.queued-attachments-row::-webkit-scrollbar-thumb {
  background: rgba(0, 0, 0, 0.15);
  border-radius: 9999px;
}

.queued-att-thumb {
  flex-shrink: 0;
  width: 58px;
  height: 58px;
  border-radius: 8px;
  overflow: hidden;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
  cursor: pointer;
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.06);
  transition: transform 0.15s ease, border-color 0.15s ease;
}

.queued-att-thumb:active {
  transform: scale(0.95);
}

.queued-att-thumb img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.queued-img-overlay {
  position: absolute;
  right: 2px;
  bottom: 2px;
  background: rgba(0, 0, 0, 0.55);
  color: #ffffff;
  border-radius: 4px;
  padding: 1px 3px;
  line-height: 1;
  pointer-events: none;
}

.queued-zoom-icon {
  font-size: 9px;
  display: block;
}

.att-fallback-file {
  font-size: 11px;
  padding: 4px;
  color: var(--agent-text-muted, #64748b);
}

/* 3. 弹出操作菜单 (点击往上弹出，叠在上层，不占竖向空间) */
.queued-action-popover {
  position: absolute;
  bottom: calc(100% + 8px);
  top: auto;
  right: 0;
  min-width: 200px;
  max-width: 260px;
  background: var(--agent-surface, #ffffff);
  border-radius: 14px;
  box-shadow: 0 12px 36px rgba(0, 0, 0, 0.16), 0 2px 10px rgba(0, 0, 0, 0.06);
  border: 1px solid rgba(0, 0, 0, 0.08);
  padding: 4px 0;
  z-index: 100;
  overflow: hidden;
  transform-origin: bottom right;
  animation: popover-in-up 0.16s cubic-bezier(0.16, 1, 0.3, 1);
}

@keyframes popover-in-up {
  from {
    opacity: 0;
    transform: scale(0.94) translateY(6px);
  }
  to {
    opacity: 1;
    transform: scale(1) translateY(0);
  }
}

.popover-preview-header {
  padding: 8px 14px 6px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
}

.preview-text {
  font-size: 11.5px;
  color: var(--agent-text-quiet, #94a3b8);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  display: block;
  max-width: 100%;
}

.popover-menu-list {
  display: flex;
  flex-direction: column;
}

.popover-menu-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  cursor: pointer;
  user-select: none;
  transition: background 0.12s ease;
}

.popover-menu-item:active {
  background: var(--agent-canvas, #f8fafc);
}

.popover-menu-item.is-disabled {
  opacity: 0.5;
  pointer-events: none;
}

.item-label {
  font-size: 14px;
  color: var(--agent-text, #0f172a);
  font-weight: 450;
  letter-spacing: -0.2px;
}

.item-icon {
  width: 16px;
  height: 16px;
  color: var(--agent-text, #0f172a);
  flex-shrink: 0;
}

.popover-separator {
  height: 1px;
  background: var(--agent-soft, #f1f5f9);
  margin: 3px 0;
}

.popover-menu-item.is-danger .item-label {
  color: var(--agent-red-text, #ef4444);
}

.popover-menu-item.is-danger .item-icon {
  color: var(--agent-red-text, #ef4444);
}

.popover-menu-item.is-danger:active {
  background: var(--agent-red-surface, #fef2f2);
}

/* 蒙层 */
.popover-backdrop {
  position: fixed;
  inset: 0;
  z-index: 80;
  background: transparent;
}

/* 动效 */
.popover-fade-enter-active,
.popover-fade-leave-active {
  transition: all 0.15s ease;
  transform-origin: bottom right;
}

.popover-fade-enter-from,
.popover-fade-leave-to {
  opacity: 0;
  transform: scale(0.95) translateY(4px);
}
</style>
