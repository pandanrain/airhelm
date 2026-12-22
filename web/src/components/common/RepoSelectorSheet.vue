<template>
  <div v-if="modelValue" class="engine-sheet-overlay repo-sheet-overlay" @click.self="$emit('update:modelValue', false)">
    <div class="engine-sheet-content repo-sheet-content">
      <div class="sheet-drag-handle"></div>
      <div class="sheet-head">
        <span class="sheet-head-title">{{ t('repoSheet.title') }}</span>
        <button type="button" class="btn-close-sheet" @click="$emit('update:modelValue', false)">✕</button>
      </div>

      <div class="repo-sheet-body">
        <!-- 未指定仓库 (自由研讨) 选项 -->
        <button
          v-if="allowUnspecified"
          type="button"
          class="repo-option-row is-unspecified"
          :class="{ 'is-selected': !currentRepo }"
          @click="onSelectRepo('')"
        >
          <div class="repo-option-left">
            <div class="repo-option-name-row">
              <span class="folder-mini-icon">🌐</span>
              <span class="repo-option-name">{{ t('repoSheet.unspecifiedName') }}</span>
            </div>
            <div class="repo-option-sub text-truncate">
              {{ t('repoSheet.unspecifiedDesc') }}
            </div>
          </div>
          <span v-if="!currentRepo" class="engine-check-icon">✓</span>
        </button>

        <!-- 具体仓库列表 -->
        <button
          v-for="repo in allRepos"
          :key="repo"
          type="button"
          class="repo-option-row"
          :class="{ 'is-selected': currentRepo === repo }"
          @click="onSelectRepo(repo)"
        >
          <div class="repo-option-left">
            <div class="repo-option-name-row">
              <span class="folder-mini-icon">📁</span>
              <span class="repo-option-name">{{ repo }}</span>
              <span v-if="getBaseBranch(repo)" class="project-branch-badge font-mono">
                <svg class="branch-icon-svg" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                  <line x1="6" y1="3" x2="6" y2="15"></line>
                  <circle cx="18" cy="6" r="3"></circle>
                  <circle cx="6" cy="18" r="3"></circle>
                  <path d="M18 9a9 9 0 0 1-9 9"></path>
                </svg>
                <span>{{ getBaseBranch(repo) }}</span>
              </span>
            </div>
            <div class="repo-option-path font-mono text-truncate">
              {{ formatDisplayPath(repoDetails[repo]?.path || `~/www/workspace/${repo}`) }}
            </div>
          </div>
          <span v-if="currentRepo === repo" class="engine-check-icon">✓</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { t } from '@agent/i18n'
const props = withDefaults(
  defineProps<{
    modelValue: boolean
    currentRepo?: string
    allRepos: string[]
    repoDetails?: Record<string, any>
    allowUnspecified?: boolean
  }>(),
  {
    currentRepo: '',
    repoDetails: () => ({}),
    allowUnspecified: true
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'select', repo: string): void
}>()

function onSelectRepo(repo: string) {
  emit('select', repo)
  emit('update:modelValue', false)
}

function getBaseBranch(repo: string): string {
  return props.repoDetails[repo]?.baseBranch || 'main'
}

function formatDisplayPath(p?: string): string {
  if (!p) return ''
  return p.replace(/^\/Users\/[^/]+/, '~').replace(/^\/home\/[^/]+/, '~')
}
</script>

<style scoped>
.repo-sheet-overlay {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.55);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  z-index: 1000;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
}

.repo-sheet-content {
  background: var(--agent-surface, #ffffff);
  border-radius: 20px 20px 0 0;
  max-height: 80vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 -4px 24px rgba(0, 0, 0, 0.12);
  animation: slideUp 0.22s cubic-bezier(0.16, 1, 0.3, 1);
  padding-bottom: calc(env(safe-area-inset-bottom, 0px) + 12px);
}

.sheet-drag-handle {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 10px auto 4px;
}

.sheet-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 18px 12px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
}

.sheet-head-title {
  font-size: 15px;
  font-weight: 700;
  color: var(--agent-text, #1e293b);
}

.btn-close-sheet {
  background: var(--agent-soft, #f1f5f9);
  border: none;
  width: 28px;
  height: 28px;
  border-radius: 50%;
  color: var(--agent-text-muted, #64748b);
  font-size: 14px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
}

.repo-sheet-body {
  padding: 12px 16px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.repo-option-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  border-radius: 12px;
  border: 1.5px solid var(--agent-border, #e2e8f0);
  background: var(--agent-surface, #ffffff);
  cursor: pointer;
  text-align: left;
  transition: all 0.15s ease;
  touch-action: manipulation;
}

.repo-option-row:hover {
  border-color: var(--agent-border-strong, #cbd5e1);
  background: var(--agent-canvas, #f8fafc);
}

.repo-option-row.is-selected {
  border-color: #2563eb;
  background: var(--agent-blue-surface, #eff6ff);
}

.repo-option-left {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  flex: 1;
}

.repo-option-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.folder-mini-icon {
  font-size: 14px;
}

.repo-option-name {
  font-size: 14px;
  font-weight: 700;
  color: var(--agent-text, #1e293b);
}

.repo-option-row.is-selected .repo-option-name {
  color: var(--agent-blue-text, #1d4ed8);
}

.repo-option-sub {
  font-size: 11.5px;
  color: var(--agent-text-muted, #64748b);
  line-height: 1.4;
}

.repo-option-path {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
}

.project-branch-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 6px;
  background: var(--agent-green-surface, #f0fdf4);
  border: 1px solid var(--agent-green-border, #bbf7d0);
  border-radius: 4px;
  font-size: 11px;
  color: var(--agent-green-text, #166534);
  font-weight: 600;
  line-height: 1.3;
}

.branch-icon-svg {
  width: 12px;
  height: 12px;
  min-width: 12px;
  min-height: 12px;
  flex-shrink: 0;
  display: inline-block;
}

.engine-check-icon {
  font-size: 15px;
  color: var(--agent-blue-text, #2563eb);
  font-weight: 700;
  margin-left: 8px;
  flex-shrink: 0;
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.text-truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@keyframes slideUp {
  from {
    transform: translateY(100%);
  }
  to {
    transform: translateY(0);
  }
}
</style>
