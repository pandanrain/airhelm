<template>
  <nav class="ws-mode-switcher" :aria-label="t('nav.modeSwitcherAria')">
    <!-- 桌面端：双段式切换器（控制台 | 群聊） -->
    <div class="ws-mode-segmented" role="group" :aria-label="t('nav.modeSwitcherAria')">
      <button
        type="button"
        class="ws-mode-seg-btn"
        :class="{ 'is-active': activeMode === 'console' }"
        :aria-current="activeMode === 'console' ? 'page' : undefined"
        :title="t('nav.switchToConsole')"
        @click="switchMode('console')"
      >
        <svg class="ws-mode-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <rect x="3" y="4" width="18" height="16" rx="3"></rect>
          <polyline points="8 9 11 12 8 15"></polyline>
          <line x1="13" y1="15" x2="16" y2="15"></line>
        </svg>
        <span>{{ t('nav.modeConsole') }}</span>
      </button>

      <button
        type="button"
        class="ws-mode-seg-btn"
        :class="{ 'is-active': activeMode === 'rooms' }"
        :aria-current="activeMode === 'rooms' ? 'page' : undefined"
        :title="t('nav.switchToRooms')"
        @click="switchMode('rooms')"
      >
        <svg class="ws-mode-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M14 10a2 2 0 0 1-2 2H6l-4 4V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2z" />
          <path d="M14 8h6a2 2 0 0 1 2 2v11l-4-4h-6a2 2 0 0 1-2-2v-3" />
        </svg>
        <span>{{ t('nav.modeRooms') }}</span>
      </button>
    </div>

    <!-- 移动端：紧凑文字胶囊，直接展示目标模式避免挤占中间标题 -->
    <button
      type="button"
      class="ws-mode-pill"
      :title="activeMode === 'console' ? t('nav.switchToRooms') : t('nav.switchToConsole')"
      :aria-label="activeMode === 'console' ? t('nav.switchToRooms') : t('nav.switchToConsole')"
      @click="switchMode(activeMode === 'console' ? 'rooms' : 'console')"
    >
      <svg
        v-if="activeMode === 'console'"
        class="ws-mode-svg"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.85"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <path d="M14 10a2 2 0 0 1-2 2H6l-4 4V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2z" />
        <path d="M14 8h6a2 2 0 0 1 2 2v11l-4-4h-6a2 2 0 0 1-2-2v-3" />
      </svg>
      <svg
        v-else
        class="ws-mode-svg"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.9"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <rect x="3" y="4" width="18" height="16" rx="3"></rect>
        <polyline points="8 9 11 12 8 15"></polyline>
        <line x1="13" y1="15" x2="16" y2="15"></line>
      </svg>
      <span>{{ activeMode === 'console' ? t('nav.modeRooms') : t('nav.modeConsole') }}</span>
    </button>
  </nav>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'
import { t } from '@agent/i18n'
import { saveWorkspaceModePreference, type WorkspaceMode } from '@agent/utils/workspaceMode'

const props = defineProps<{
  activeMode: WorkspaceMode
}>()

const router = useRouter()

function switchMode(target: WorkspaceMode) {
  saveWorkspaceModePreference(target)
  if (target === props.activeMode) return
  void router.push(target === 'rooms' ? '/rooms' : '/')
}
</script>

<style scoped>
.ws-mode-switcher {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
}

.ws-mode-segmented {
  display: none;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border-radius: var(--agent-radius-sm, 8px);
  background: var(--agent-soft, #f1f2f4);
  border: 1px solid var(--agent-border, #e4e4e7);
}

.ws-mode-seg-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 28px;
  padding: 0 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--agent-text-muted, #71717a);
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.3;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, box-shadow 0.15s ease;
}

.ws-mode-seg-btn:hover:not(.is-active) {
  color: var(--agent-text, #111827);
}

.ws-mode-seg-btn.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  font-weight: 600;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}

.ws-mode-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 30px;
  padding: 0 10px;
  border-radius: var(--agent-radius-pill, 999px);
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-soft, #f1f2f4);
  color: var(--agent-text-secondary, #3f3f46);
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.3;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.ws-mode-pill:hover,
.ws-mode-pill:active {
  background: var(--agent-hover, #e5e7eb);
  color: var(--agent-text, #111827);
}

.ws-mode-svg {
  width: 14px;
  height: 14px;
  flex-shrink: 0;
  display: block;
}

@media (min-width: 768px) {
  .ws-mode-segmented {
    display: inline-flex;
  }

  .ws-mode-pill {
    display: none;
  }
}
</style>
