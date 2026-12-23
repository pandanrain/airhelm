<template>
  <Transition name="pwa-slide-up">
    <aside
      v-if="visible"
      class="pwa-install-card"
      role="dialog"
      aria-live="polite"
      :aria-label="cardTitle"
    >
      <div class="pwa-install-head">
        <div class="pwa-install-brand">
          <span class="pwa-install-icon" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <rect x="4" y="2" width="16" height="20" rx="3" />
              <path d="M12 18h.01" />
              <path d="M9 10l3 3 3-3" />
              <path d="M12 7v6" />
            </svg>
          </span>
          <span class="pwa-install-title">{{ cardTitle }}</span>
        </div>
        <button
          type="button"
          class="pwa-install-close"
          :aria-label="t('pwa.closeAria')"
          @click="dismissForSession"
        >
          ✕
        </button>
      </div>

      <div v-if="guideMode === 'native'" class="pwa-install-body">
        <p class="pwa-install-desc">{{ t('pwa.nativeDesc') }}</p>
        <div class="pwa-install-actions">
          <button
            type="button"
            class="pwa-btn-primary"
            :disabled="installing"
            @click="onNativeInstall"
          >
            {{ installing ? t('pwa.installingBtn') : t('pwa.installBtn') }}
          </button>
          <button type="button" class="pwa-btn-ghost" @click="dismissForSession">
            {{ t('pwa.laterBtn') }}
          </button>
          <button type="button" class="pwa-btn-link" @click="dismissPermanently">
            {{ t('pwa.dontShowAgain') }}
          </button>
        </div>
      </div>

      <div v-else-if="guideMode === 'in-app'" class="pwa-install-body">
        <p class="pwa-install-desc">{{ t('pwa.inAppDesc') }}</p>
        <div class="pwa-install-actions">
          <button type="button" class="pwa-btn-ghost" @click="dismissForSession">
            {{ t('pwa.laterBtn') }}
          </button>
          <button type="button" class="pwa-btn-link" @click="dismissPermanently">
            {{ t('pwa.dontShowAgain') }}
          </button>
        </div>
      </div>

      <div v-else-if="guideMode === 'ios'" class="pwa-install-body">
        <ol class="pwa-ios-steps">
          <li>
            <span class="pwa-step-num">1</span>
            <span>{{ t('pwa.iosStep1') }}</span>
            <span class="pwa-ios-share-icon" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M4 12v7a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-7" />
                <polyline points="16 6 12 2 8 6" />
                <line x1="12" y1="2" x2="12" y2="15" />
              </svg>
            </span>
          </li>
          <li>
            <span class="pwa-step-num">2</span>
            <span>{{ t('pwa.iosStep2') }}</span>
          </li>
        </ol>
        <p class="pwa-ios-note">{{ t('pwa.iosNote') }}</p>
        <div class="pwa-install-actions">
          <button type="button" class="pwa-btn-ghost" @click="dismissForSession">
            {{ t('pwa.laterBtn') }}
          </button>
          <button type="button" class="pwa-btn-link" @click="dismissPermanently">
            {{ t('pwa.dontShowAgain') }}
          </button>
        </div>
      </div>

      <div v-else-if="guideMode === 'android-fallback'" class="pwa-install-body">
        <p class="pwa-install-desc">{{ t('pwa.androidFallbackDesc') }}</p>
        <div class="pwa-install-actions">
          <button type="button" class="pwa-btn-ghost" @click="dismissForSession">
            {{ t('pwa.laterBtn') }}
          </button>
          <button type="button" class="pwa-btn-link" @click="dismissPermanently">
            {{ t('pwa.dontShowAgain') }}
          </button>
        </div>
      </div>
    </aside>
  </Transition>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { t } from '@agent/i18n'
import { showAgentToast } from '@agent/utils/toast'
import { usePwaInstall } from '@agent/composables/usePwaInstall'

const {
  visible,
  guideMode,
  installing,
  triggerNativeInstall,
  dismissForSession,
  dismissPermanently
} = usePwaInstall()

const cardTitle = computed(() =>
  guideMode.value === 'in-app' ? t('pwa.inAppTitle') : t('pwa.title')
)

async function onNativeInstall() {
  const outcome = await triggerNativeInstall()
  if (outcome === 'accepted') {
    showAgentToast(t('pwa.installedToast'), 'success')
  }
}
</script>

<style scoped>
.pwa-install-card {
  position: fixed;
  left: 12px;
  right: 12px;
  bottom: calc(16px + env(safe-area-inset-bottom, 0px));
  max-width: 440px;
  margin: 0 auto;
  z-index: 9997;
  padding: 14px 16px;
  border-radius: 16px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #0f172a);
  border: 1px solid var(--agent-border, #e2e8f0);
  box-shadow: 0 12px 32px rgba(15, 23, 42, 0.16);
}

:global(:root[data-agent-theme="dark"]) .pwa-install-card {
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.48);
}

.pwa-install-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.pwa-install-brand {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.pwa-install-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 8px;
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text, #0f172a);
  flex-shrink: 0;
}

.pwa-install-icon svg {
  width: 16px;
  height: 16px;
}

.pwa-install-title {
  font-size: 14px;
  font-weight: 600;
  line-height: 1.3;
  color: var(--agent-text, #0f172a);
}

.pwa-install-close {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #64748b);
  font-size: 14px;
  line-height: 1;
  padding: 4px 6px;
  border-radius: 6px;
  cursor: pointer;
}

.pwa-install-close:hover {
  background: var(--agent-hover, #f1f5f9);
}

.pwa-install-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pwa-install-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--agent-text-secondary, #475569);
}

.pwa-ios-steps {
  margin: 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12.5px;
  line-height: 1.45;
  color: var(--agent-text-secondary, #334155);
}

.pwa-ios-steps li {
  display: flex;
  align-items: center;
  gap: 8px;
}

.pwa-step-num {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  border-radius: 999px;
  background: var(--agent-soft, #eef2ff);
  color: var(--agent-text, #1e293b);
  font-size: 11px;
  font-weight: 600;
  flex-shrink: 0;
}

.pwa-ios-share-icon {
  display: inline-flex;
  align-items: center;
  color: var(--theme-primary, #4f46e5);
  flex-shrink: 0;
}

.pwa-ios-share-icon svg {
  width: 15px;
  height: 15px;
}

.pwa-ios-note {
  margin: 0;
  padding: 7px 10px;
  border-radius: 10px;
  background: var(--agent-soft, #f8fafc);
  color: var(--agent-text-muted, #64748b);
  font-size: 11.5px;
  line-height: 1.45;
}

.pwa-install-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 2px;
}

.pwa-btn-primary {
  border: none;
  border-radius: 10px;
  padding: 7px 14px;
  font-size: 12.5px;
  font-weight: 600;
  background: #0f172a;
  color: #ffffff;
  cursor: pointer;
}

:global(:root[data-agent-theme="dark"]) .pwa-btn-primary {
  background: #e2e8f0;
  color: #0f172a;
}

.pwa-btn-primary:disabled {
  opacity: 0.65;
  cursor: default;
}

.pwa-btn-ghost {
  border: 1px solid var(--agent-border, #cbd5e1);
  border-radius: 10px;
  padding: 6px 12px;
  font-size: 12.5px;
  font-weight: 500;
  background: transparent;
  color: var(--agent-text-secondary, #334155);
  cursor: pointer;
}

.pwa-btn-link {
  margin-left: auto;
  border: none;
  background: transparent;
  padding: 6px 4px;
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
  cursor: pointer;
}

.pwa-slide-up-enter-active,
.pwa-slide-up-leave-active {
  transition: opacity 0.22s ease, transform 0.22s ease;
}

.pwa-slide-up-enter-from,
.pwa-slide-up-leave-to {
  opacity: 0;
  transform: translateY(16px);
}
</style>
