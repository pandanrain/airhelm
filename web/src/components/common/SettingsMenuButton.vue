<template>
  <div
    ref="menuRef"
    class="settings-menu-wrap"
    @mouseenter="handleMouseEnter"
    @mouseleave="handleMouseLeave"
  >
    <button
      type="button"
      class="btn-settings-gear"
      :class="{ 'is-open': isOpen }"
      :title="t('nav.settings')"
      :aria-label="t('nav.settings')"
      aria-haspopup="menu"
      :aria-expanded="isOpen"
      @click.stop="toggleMenu"
    >
      <svg class="settings-gear-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
      </svg>
      <span v-if="badgeClass" class="settings-gear-dot" :class="badgeClass" aria-hidden="true"></span>
    </button>

    <transition name="settings-pop">
      <div v-if="isOpen" class="settings-popover" role="menu" @click.stop>
        <button
          type="button"
          class="settings-item"
          role="menuitem"
          @click="handleToggleTheme"
        >
          <span class="settings-item-left">
            <svg v-if="agentTheme === 'dark'" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" aria-hidden="true">
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4m0-14.2-1.4 1.4M6.3 17.7l-1.4 1.4" />
            </svg>
            <svg v-else viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M20.9 13.1A9 9 0 0 1 10.9 3a9 9 0 1 0 10 10.1Z" />
            </svg>
            <span>{{ t('settings.theme') }}</span>
          </span>
          <span class="settings-item-meta">{{ agentTheme === 'dark' ? t('settings.themeDark') : t('settings.themeLight') }}</span>
        </button>

        <button
          type="button"
          class="settings-item"
          role="menuitem"
          @click="handleToggleLocale"
        >
          <span class="settings-item-left">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="10" />
              <line x1="2" y1="12" x2="22" y2="12" />
              <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
            </svg>
            <span>{{ t('settings.language') }}</span>
          </span>
          <span class="settings-item-meta">{{ t('settings.langValue') }}</span>
        </button>

        <slot :close="closeMenu" />
      </div>
    </transition>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { agentTheme, toggleAgentTheme } from '@agent/theme'
import { t, toggleLocale } from '@agent/i18n'

withDefaults(defineProps<{
  badgeClass?: string
}>(), {
  badgeClass: '',
})

const isOpen = ref(false)
const menuRef = ref<HTMLElement | null>(null)
let hoverCloseTimer: ReturnType<typeof setTimeout> | null = null

function canHoverOpen(): boolean {
  return typeof window !== 'undefined' && Boolean(window.matchMedia?.('(hover: hover) and (pointer: fine)')?.matches)
}

function clearHoverTimer() {
  if (hoverCloseTimer) {
    clearTimeout(hoverCloseTimer)
    hoverCloseTimer = null
  }
}

function handleMouseEnter() {
  if (!canHoverOpen()) return
  clearHoverTimer()
  isOpen.value = true
}

function handleMouseLeave() {
  if (!canHoverOpen()) return
  clearHoverTimer()
  hoverCloseTimer = setTimeout(() => {
    isOpen.value = false
    hoverCloseTimer = null
  }, 180)
}

function toggleMenu() {
  clearHoverTimer()
  isOpen.value = !isOpen.value
}

function closeMenu() {
  clearHoverTimer()
  isOpen.value = false
}

function handleToggleTheme() {
  toggleAgentTheme()
  closeMenu()
}

function handleToggleLocale() {
  toggleLocale()
  closeMenu()
}

function handleOutsideClick(e: MouseEvent) {
  if (!isOpen.value) return
  const el = menuRef.value
  if (el && !el.contains(e.target as Node)) {
    closeMenu()
  }
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && isOpen.value) {
    closeMenu()
  }
}

onMounted(() => {
  document.addEventListener('click', handleOutsideClick)
  document.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  clearHoverTimer()
  document.removeEventListener('click', handleOutsideClick)
  document.removeEventListener('keydown', handleKeydown)
})
</script>

<style scoped>
.settings-menu-wrap {
  position: relative;
  display: inline-flex;
  align-items: center;
}

.btn-settings-gear {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.btn-settings-gear:hover,
.btn-settings-gear.is-open {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.settings-gear-svg {
  width: 18px;
  height: 18px;
}

.settings-gear-dot {
  position: absolute;
  top: 6px;
  right: 6px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  border: 1.5px solid var(--agent-surface, #ffffff);
  background: #9ca3af;
}

.settings-gear-dot.is-ok {
  background: #10b981;
}

.settings-gear-dot.is-warn {
  background: #f59e0b;
}

.settings-gear-dot.is-blocked {
  background: #ef4444;
}

.settings-popover {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  min-width: 196px;
  padding: 5px;
  border-radius: 12px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-surface, #ffffff);
  box-shadow: 0 12px 32px rgba(15, 23, 42, 0.14);
  z-index: 160;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.settings-popover :deep(.settings-item) {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  padding: 8px 10px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--agent-text, #111827);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  text-align: left;
  white-space: nowrap;
  transition: background-color 0.12s ease;
}

.settings-popover :deep(.settings-item:hover) {
  background: var(--agent-soft, #f3f4f6);
}

.settings-popover :deep(.settings-item-left) {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--agent-text, #111827);
}

.settings-popover :deep(.settings-item-meta) {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
  font-weight: 400;
}

.settings-pop-enter-active,
.settings-pop-leave-active {
  transition: opacity 0.14s ease, transform 0.14s ease;
}

.settings-pop-enter-from,
.settings-pop-leave-to {
  opacity: 0;
  transform: translateY(-4px) scale(0.98);
}
</style>
