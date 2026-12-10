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

    <!-- 官方原生真实 App 徽标渲染 (100% 还原官方桌面端 App 质感) -->
    <img
      v-else-if="currentLogoSrc"
      :src="currentLogoSrc"
      :alt="effectivePlatform"
      class="platform-logo-img"
      draggable="false"
    />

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
}

const props = withDefaults(defineProps<Props>(), {
  platform: 'codex',
  size: 24
})

const effectivePlatform = computed(() => {
  const p = (props.platform || '').toLowerCase().trim()
  if (p === 'antigravity' || p === 'agy') return 'antigravity'
  if (p.includes('claude') || p === 'cc') return 'claude'
  if (p.includes('deepseek') || p === 'ds') return 'deepseek'
  if (p.includes('codebuddy') || p === 'cbc') return 'codebuddy'
  return 'codex'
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
    default:
      return codexIcon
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

.agent-platform-logo-box:active .platform-logo-img,
.agent-platform-logo-box:active .platform-logo-svg {
  transform: scale(0.96);
}
</style>
