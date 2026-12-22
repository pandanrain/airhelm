<template>
  <button
    type="button"
    class="agent-theme-toggle"
    :aria-label="t('settings.themeDarkModeAria')"
    :aria-pressed="agentTheme === 'dark'"
    :title="agentTheme === 'dark' ? t('settings.switchToLight') : t('settings.switchToDark')"
    @click="toggleAgentTheme"
  >
    <svg v-if="agentTheme === 'dark'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true">
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4m0-14.2-1.4 1.4M6.3 17.7l-1.4 1.4" />
    </svg>
    <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      <path d="M20.9 13.1A9 9 0 0 1 10.9 3a9 9 0 1 0 10 10.1Z" />
    </svg>
  </button>
</template>

<script setup lang="ts">
import { agentTheme, toggleAgentTheme } from '@agent/theme'
import { t } from '@agent/i18n'
</script>

<style scoped>
.agent-theme-toggle {
  display: inline-grid;
  place-items: center;
  flex: 0 0 auto;
  width: 34px;
  height: 34px;
  padding: 0;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--agent-text-muted, #4b5563);
  cursor: pointer;
}

.agent-theme-toggle:hover,
.agent-theme-toggle:active {
  background: var(--agent-soft, #f3f4f6);
}

.agent-theme-toggle:focus-visible {
  outline: 2px solid var(--agent-blue-text, #2563eb);
  outline-offset: 1px;
}

.agent-theme-toggle svg {
  width: 18px;
  height: 18px;
}
</style>
