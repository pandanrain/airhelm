<template>
  <Teleport to="body">
    <Transition name="fade-lightbox">
      <div
        v-if="imageUrl"
        class="chat-image-lightbox"
        @click="$emit('close')"
      >
        <!-- 顶部工具栏 -->
        <div class="lightbox-head" @click.stop>
          <div class="lightbox-title text-truncate">
            {{ title || t('lightbox.previewTitle') }}
          </div>
          <div class="lightbox-actions">
            <!-- 缩小按钮 -->
            <button
              type="button"
              class="btn-lightbox-action"
              :title="t('lightbox.zoomOutTitle')"
              :disabled="zoomLevel <= 0.6"
              @click="zoomOut"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" class="lightbox-svg">
                <circle cx="11" cy="11" r="7"></circle>
                <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
                <line x1="8" y1="11" x2="14" y2="11"></line>
              </svg>
            </button>

            <!-- 缩放比率与复位 -->
            <button
              type="button"
              class="btn-lightbox-action btn-zoom-ratio font-mono"
              :title="t('lightbox.zoomRatioTitle', { pct: Math.round(zoomLevel * 100) })"
              @click="resetZoom"
            >
              {{ Math.round(zoomLevel * 100) }}%
            </button>

            <!-- 放大按钮 -->
            <button
              type="button"
              class="btn-lightbox-action"
              :title="t('lightbox.zoomInTitle')"
              :disabled="zoomLevel >= 3.5"
              @click="zoomIn"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" class="lightbox-svg">
                <circle cx="11" cy="11" r="7"></circle>
                <line x1="21" y1="21" x2="16.65" y2="16.65"></line>
                <line x1="11" y1="8" x2="11" y2="14"></line>
                <line x1="8" y1="11" x2="14" y2="11"></line>
              </svg>
            </button>

            <!-- 在新窗口查看/下载 -->
            <a
              :href="imageUrl"
              :download="title || 'image.png'"
              target="_blank"
              class="btn-lightbox-action"
              :title="t('lightbox.downloadTitle')"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="lightbox-svg">
                <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>
                <polyline points="7 10 12 15 17 10"/>
                <line x1="12" y1="15" x2="12" y2="3"/>
              </svg>
            </a>

            <!-- 关闭 -->
            <button
              type="button"
              class="btn-lightbox-close"
              :title="t('lightbox.closeTitle')"
              @click="$emit('close')"
            >
              ✕
            </button>
          </div>
        </div>

        <!-- 图片展示主体 (点击背景关闭，双击/轻点图片切换放大) -->
        <div class="lightbox-body" @click.self="$emit('close')">
          <div class="lightbox-stage" :class="{ 'is-zoomed': zoomLevel > 1 }">
            <img
              :src="imageUrl"
              :alt="title || t('lightbox.previewAlt')"
              class="lightbox-img"
              :style="{ transform: `scale(${zoomLevel})` }"
              :title="zoomLevel === 1 ? t('lightbox.zoomInClick') : t('lightbox.zoomResetClick')"
              @click.stop="toggleZoom"
            />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, watch, onMounted, onUnmounted } from 'vue'
import { t } from '@agent/i18n'

const props = defineProps<{
  imageUrl: string
  title?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const zoomLevel = ref(1)

watch(
  () => props.imageUrl,
  () => {
    zoomLevel.value = 1
  }
)

function zoomIn() {
  zoomLevel.value = Math.min(3.5, Number((zoomLevel.value + 0.35).toFixed(2)))
}

function zoomOut() {
  zoomLevel.value = Math.max(0.6, Number((zoomLevel.value - 0.35).toFixed(2)))
}

function resetZoom() {
  zoomLevel.value = 1
}

function toggleZoom() {
  if (zoomLevel.value > 1.05) {
    zoomLevel.value = 1
  } else {
    zoomLevel.value = 2.0
  }
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<style scoped>
.chat-image-lightbox {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background: rgba(15, 23, 42, 0.94);
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  z-index: 9999;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  user-select: none;
  touch-action: manipulation;
}

.lightbox-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: calc(env(safe-area-inset-top, 0px) + 12px) 16px 12px;
  background: linear-gradient(180deg, rgba(0, 0, 0, 0.75) 0%, transparent 100%);
  color: #ffffff;
  z-index: 10;
  flex-shrink: 0;
}

.lightbox-title {
  font-size: 14px;
  font-weight: 500;
  color: #f1f5f9;
  max-width: 45%;
}

.lightbox-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.btn-lightbox-action {
  background: rgba(255, 255, 255, 0.16);
  border: none;
  color: #ffffff;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: all 0.15s ease;
  text-decoration: none;
  padding: 0;
}

.btn-lightbox-action:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.28);
}

.btn-lightbox-action:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.btn-zoom-ratio {
  width: auto;
  min-width: 42px;
  border-radius: 16px;
  padding: 0 8px;
  font-size: 11px;
  font-weight: 600;
}

.lightbox-svg {
  width: 16px;
  height: 16px;
}

.btn-lightbox-close {
  background: rgba(255, 255, 255, 0.16);
  border: none;
  color: #ffffff;
  width: 32px;
  height: 32px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  font-size: 14px;
  transition: background 0.15s ease;
  margin-left: 4px;
}

.btn-lightbox-close:hover {
  background: rgba(239, 68, 68, 0.6);
}

.lightbox-body {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  overflow: auto;
  -webkit-overflow-scrolling: touch;
}

.lightbox-stage {
  display: flex;
  align-items: center;
  justify-content: center;
  min-width: 100%;
  min-height: 100%;
}

.lightbox-stage.is-zoomed {
  align-items: flex-start;
  justify-content: flex-start;
  padding: 24px;
}

.lightbox-img {
  max-width: 95vw;
  max-height: 85vh;
  object-fit: contain;
  border-radius: 6px;
  box-shadow: 0 10px 40px rgba(0, 0, 0, 0.6);
  cursor: zoom-in;
  transition: transform 0.2s cubic-bezier(0.16, 1, 0.3, 1);
  transform-origin: center center;
}

.lightbox-stage.is-zoomed .lightbox-img {
  cursor: zoom-out;
  max-width: none;
  max-height: none;
}

.fade-lightbox-enter-active,
.fade-lightbox-leave-active {
  transition: opacity 0.2s ease;
}

.fade-lightbox-enter-from,
.fade-lightbox-leave-to {
  opacity: 0;
}
</style>
