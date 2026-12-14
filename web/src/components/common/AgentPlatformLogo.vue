<template>
  <div
    class="agent-platform-logo-box"
    :style="{
      width: (size || 24) + 'px',
      height: (size || 24) + 'px',
      minWidth: (size || 24) + 'px',
      minHeight: (size || 24) + 'px'
    }"
  >
    <!-- Claude Code 专属珊瑚橙星芒 SVG 徽标 -->
    <svg
      v-if="effectivePlatform === 'claude'"
      viewBox="0 0 24 24"
      class="platform-logo-svg"
      fill="none"
    >
      <rect width="24" height="24" rx="5.5" fill="#D97757" />
      <path
        d="M12 4.8L13.35 9.85L18.1 7.3L14.5 11.4L19.2 12L14.5 12.6L18.1 16.7L13.35 14.15L12 19.2L10.65 14.15L5.9 16.7L9.5 12.6L4.8 12L9.5 11.4L5.9 7.3L10.65 9.85L12 4.8Z"
        fill="#FFFFFF"
      />
    </svg>

    <!-- Gemini App 专属星芒徽标 -->
    <svg
      v-else-if="effectivePlatform === 'gemini-app' || effectivePlatform.includes('gemini')"
      viewBox="0 0 24 24"
      class="platform-logo-svg"
      fill="none"
    >
      <rect x="0.5" y="0.5" width="23" height="23" rx="5" fill="#FFFFFF" stroke="#E2E8F0" />
      <defs>
        <linearGradient id="gemini-sparkle-grad" x1="4" y1="4" x2="20" y2="20" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#4285F4" />
          <stop offset="52%" stop-color="#9B72CB" />
          <stop offset="100%" stop-color="#D96570" />
        </linearGradient>
      </defs>
      <path
        d="M12 3.8C12.35 8.15 15.85 11.65 20.2 12C15.85 12.35 12.35 15.85 12 20.2C11.65 15.85 8.15 12.35 3.8 12C8.15 11.65 11.65 8.15 12 3.8Z"
        fill="url(#gemini-sparkle-grad)"
      />
    </svg>

    <!-- 官方原生真实 App 徽标渲染 (100% 还原官方桌面端 App 质感) -->
    <img
      v-else-if="currentLogoSrc"
      :src="currentLogoSrc"
      :alt="effectivePlatform"
      class="platform-logo-img"
      draggable="false"
    />

    <!-- 自定义外部引擎图标（优先展示 manifest icon，其次首字母徽章） -->
    <div
      v-else-if="customBadgeText"
      class="platform-logo-badge"
      :class="{ 'is-emoji': Boolean(customEmoji) }"
      :style="{ fontSize: Math.max(11, Math.round(Number(size || 24) * 0.48)) + 'px' }"
    >
      {{ customBadgeText }}
    </div>

    <!-- 兜底通用 AI 标志 -->
    <svg
      v-else
      viewBox="0 0 24 24"
      class="platform-logo-svg logo-fallback"
      fill="none"
    >
      <rect width="24" height="24" rx="5.5" fill="#475569" />
      <circle cx="12" cy="12" r="4" fill="#ffffff" />
    </svg>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import codexIcon from '@agent/assets/icons/platforms/codex.png'
import antigravityIcon from '@agent/assets/icons/platforms/antigravity.png'
import deepseekIcon from '@agent/assets/icons/platforms/deepseek.png'
import codebuddyIcon from '@agent/assets/icons/platforms/codebuddy.png'

interface Props {
  platform?: string
  size?: number | string
  icon?: string
}

const props = withDefaults(defineProps<Props>(), {
  platform: 'codex',
  size: 24,
  icon: ''
})

const effectivePlatform = computed(() => {
  const p = (props.platform || '').toLowerCase().trim()
  if (!p || p === 'codex') return 'codex'
  if (p === 'antigravity' || p === 'agy') return 'antigravity'
  if (p.includes('claude') || p === 'cc') return 'claude'
  if (p.includes('deepseek') || p === 'ds') return 'deepseek'
  if (p.includes('codebuddy') || p === 'cbc') return 'codebuddy'
  return p
})

const customEmoji = computed(() => (props.icon || '').trim())

const customBadgeText = computed(() => {
  if (customEmoji.value) return customEmoji.value
  const p = effectivePlatform.value
  if (!p || p === 'claude' || p === 'codex' || p === 'antigravity' || p === 'deepseek' || p === 'codebuddy' || p === 'gemini-app' || p.includes('gemini')) {
    return ''
  }
  const letters = p.replace(/[^a-z0-9]/gi, '').slice(0, 2).toUpperCase()
  return letters || 'AI'
})

const currentLogoSrc = computed(() => {
  switch (effectivePlatform.value) {
    case 'antigravity':
      return antigravityIcon
    case 'deepseek':
      return deepseekIcon
    case 'codebuddy':
      return codebuddyIcon
    case 'codex':
      return codexIcon
    default:
      return ''
  }
})
</script>

<style scoped>
.agent-platform-logo-box {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  vertical-align: middle;
  line-height: 1;
}

.platform-logo-img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
  user-select: none;
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.08));
  transition: transform 0.15s ease;
}

.platform-logo-svg {
  width: 100%;
  height: 100%;
  display: block;
  border-radius: 22%;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.12);
  transition: transform 0.15s ease;
}

.platform-logo-badge {
  width: 100%;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 22%;
  background: linear-gradient(135deg, #334155, #1e293b);
  color: #f8fafc;
  font-weight: 700;
  letter-spacing: -0.02em;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.12);
  user-select: none;
}

.platform-logo-badge.is-emoji {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
}

.agent-platform-logo-box:active .platform-logo-img,
.agent-platform-logo-box:active .platform-logo-svg {
  transform: scale(0.96);
}
</style>
