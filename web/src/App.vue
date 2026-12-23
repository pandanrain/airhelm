<template>
  <div v-if="swUpdateAvailable" class="sw-update-banner" role="status" aria-live="polite">
    <span class="sw-update-text">{{ t('app.swUpdateReady') }}</span>
    <div class="sw-update-actions">
      <button type="button" class="sw-update-btn" @click="reloadForUpdate">{{ t('app.swUpdateRefresh') }}</button>
      <button type="button" class="sw-update-dismiss" :aria-label="t('app.swUpdateDismiss')" @click="swUpdateAvailable = false">✕</button>
    </div>
  </div>
  <router-view v-slot="{ Component }">
    <keep-alive include="TasksView">
      <component :is="Component" />
    </keep-alive>
  </router-view>
  <PwaInstallPrompt />
  <div v-if="agentToastList.length > 0" class="agent-toast-stack" role="status" aria-live="polite">
    <div
      v-for="item in agentToastList"
      :key="item.id"
      class="agent-toast-pill"
      :class="`is-${item.type}`"
      @click="removeAgentToast(item.id)"
    >
      {{ item.message }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { agentToastList, removeAgentToast } from '@agent/utils/toast'
import { t } from '@agent/i18n'
import PwaInstallPrompt from '@agent/components/common/PwaInstallPrompt.vue'

const swUpdateAvailable = ref(false)

function handleSWUpdate() {
  swUpdateAvailable.value = true
}

function reloadForUpdate() {
  window.location.reload()
}

onMounted(() => {
  window.addEventListener('airhelm-sw-update', handleSWUpdate)
})

onUnmounted(() => {
  window.removeEventListener('airhelm-sw-update', handleSWUpdate)
})
</script>

<style scoped>
.sw-update-banner {
  position: fixed;
  bottom: calc(76px + env(safe-area-inset-bottom, 0px));
  left: 50%;
  transform: translateX(-50%);
  z-index: 9998;
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 7px 12px;
  border-radius: 999px;
  background: #0f172aeb;
  color: #ffffff;
  font-size: 12.5px;
  font-weight: 500;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.24);
  white-space: nowrap;
}

.sw-update-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.sw-update-btn {
  border: none;
  border-radius: 999px;
  background: #0d9488;
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  padding: 3px 10px;
  cursor: pointer;
}

.sw-update-dismiss {
  border: none;
  background: transparent;
  color: #94a3b8;
  font-size: 12px;
  cursor: pointer;
  padding: 2px 4px;
}
.agent-toast-stack {
  position: fixed;
  top: calc(14px + env(safe-area-inset-top, 0px));
  left: 50%;
  transform: translateX(-50%);
  z-index: 9999;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  width: max-content;
  max-width: calc(100vw - 32px);
  pointer-events: none;
}

.agent-toast-pill {
  padding: 8px 16px;
  border-radius: 16px;
  background: rgba(15, 23, 42, 0.92);
  color: #ffffff;
  font-size: 13px;
  font-weight: 500;
  line-height: 1.35;
  text-align: center;
  max-width: 100%;
  overflow-wrap: break-word;
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.18);
  cursor: pointer;
  pointer-events: auto;
}

.agent-toast-pill.is-error {
  background: rgba(185, 28, 28, 0.94);
}

.agent-toast-pill.is-warning {
  background: rgba(180, 83, 9, 0.94);
}

.agent-toast-pill.is-success {
  background: rgba(21, 128, 61, 0.94);
}
</style>
