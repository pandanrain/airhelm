<template>
  <div class="settings-menu-wrap">
    <button
      type="button"
      class="btn-settings-gear"
      :title="t('nav.settings')"
      :aria-label="t('nav.settings')"
      @click="openSettings"
    >
      <svg class="settings-gear-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="12" cy="12" r="3" />
        <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
      </svg>
      <span v-if="badgeClass" class="settings-gear-dot" :class="badgeClass" aria-hidden="true"></span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { useRouter } from 'vue-router'
import { t } from '@agent/i18n'

const props = withDefaults(defineProps<{
  badgeClass?: string
  tab?: string
}>(), {
  badgeClass: '',
  tab: '',
})

const router = useRouter()

function openSettings() {
  if (props.tab) {
    void router.push({ path: '/settings', query: { tab: props.tab } })
  } else {
    void router.push('/settings')
  }
}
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

.btn-settings-gear:hover {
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
</style>
