<template>
  <button
    type="button"
    class="agent-locale-toggle"
    :aria-label="t('settings.switchLanguageAria')"
    :title="t('settings.switchLanguageTitle')"
    @click="toggleLocale"
  >
    <span class="locale-badge">{{ locale === 'zh' ? 'EN' : '中' }}</span>
  </button>
</template>

<script setup lang="ts">
import { locale, toggleLocale, t } from '@agent/i18n'
</script>

<style scoped>
.agent-locale-toggle {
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

.agent-locale-toggle:hover,
.agent-locale-toggle:active {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.agent-locale-toggle:focus-visible {
  outline: 2px solid var(--agent-blue-text, #2563eb);
  outline-offset: 1px;
}

.locale-badge {
  font-size: 12px;
  font-weight: 700;
  line-height: 1;
  letter-spacing: -0.01em;
}
</style>
