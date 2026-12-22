<template>
  <div v-if="visible" class="project-modal-overlay" @click.self="$emit('update:visible', false)">
    <div class="project-modal-content project-mgmt-modal-content">
      <div class="sheet-drag-handle"></div>
      <div class="modal-header">
        <div class="modal-title-row">
          <span class="modal-title-icon">📁</span>
          <div>
            <span class="modal-title-text">{{ t('project.manageTitle') }}</span>
            <span class="modal-title-sub">{{ t('project.collectedCount', { count: allProjectsList.length }) }}</span>
          </div>
        </div>
        <button type="button" class="btn-close-modal" @click="$emit('update:visible', false)">✕</button>
      </div>

      <div class="modal-body project-mgmt-body">
        <!-- 1. 新增项目输入栏 -->
        <div class="mgmt-add-section">
          <div class="input-label">{{ t('project.addPrompt') }}</div>
          <div class="modal-input-row">
            <input
              ref="projectInputRef"
              v-model="newProjectInput"
              type="text"
              class="project-input"
              :placeholder="t('project.addPlaceholder')"
              @keyup.enter="handleAdd"
            />
            <button
              type="button"
              class="btn-confirm-add"
              :disabled="!newProjectInput.trim()"
              @click="handleAdd"
            >
              + {{ t('project.addBtn') }}
            </button>
          </div>

          <!-- 未添加的建议仓库快捷添加 -->
          <div v-if="unaddedSuggestedRepos.length > 0" class="suggestions-section">
            <div class="suggestions-label">{{ t('project.suggestedLabel') }}</div>
            <div class="sug-chips">
              <button
                v-for="repo in unaddedSuggestedRepos"
                :key="repo"
                type="button"
                class="sug-chip"
                @click="onSelectSuggestion(repo)"
              >
                + {{ repo }}
              </button>
            </div>
          </div>
        </div>

        <!-- 2. 已收录项目详情卡片列表 (卡片拉宽，设置改为icon置于删除左侧，关注关系改为icon) -->
        <div class="project-mgmt-list">
          <div
            v-for="p in allProjectsList"
            :key="p.name"
            class="project-detail-card"
            :class="{ 'is-selected': activeProjectFilter === p.name }"
          >
            <div class="proj-card-head">
              <div class="proj-title-left">
                <span class="proj-folder-icon">📁</span>
                <span class="proj-name">{{ p.name }}</span>
                <span v-if="p.isCustom" class="proj-fav-star" :title="t('project.starTitle')">⭐</span>
                <span class="proj-branch-badge" :title="t('project.branchTitle')">
                  🌿 {{ p.baseBranch }}
                </span>
                <span v-if="p.hasRunning" class="proj-running-badge">
                  {{ t('project.runningBadge') }}
                </span>
              </div>
              <div class="proj-actions-right">
                <button
                  type="button"
                  class="btn-icon-follow"
                  :class="{ 'is-following': p.isCustom }"
                  :title="p.isCustom ? t('project.unfollowTitle') : t('project.followTitle')"
                  @click.stop="$emit('toggle-follow', p.name)"
                >
                  <span v-if="p.isCustom" class="star-icon is-active">★</span>
                  <span v-else class="star-icon is-inactive">☆</span>
                </button>
                <button
                  type="button"
                  class="btn-icon-setting"
                  :title="t('project.settingTitle')"
                  @click.stop="$emit('open-setting', p.name); $emit('update:visible', false)"
                >
                  ⚙️
                </button>
                <button
                  type="button"
                  class="btn-remove-project"
                  :title="t('project.removeTitle')"
                  @click.stop="$emit('remove-project', p.name)"
                >
                  🗑️
                </button>
              </div>
            </div>

            <!-- 本地物理路径与会话统计 -->
            <div class="proj-card-info">
              <div class="proj-info-row font-mono" :title="p.path">
                <span class="proj-info-label">{{ t('project.workspaceLabel') }}</span>
                <span class="proj-path-text">{{ formatDisplayPath(p.path) }}</span>
              </div>
              <div class="proj-info-row">
                <span class="proj-info-label">{{ t('project.sessionsLabel') }}</span>
                <span class="proj-stats-text">
                  <strong>{{ t('project.activeCount', { count: p.activeCount }) }}</strong>
                  <template v-if="p.archivedCount > 0">
                    {{ t('project.archivedCount', { count: p.archivedCount }) }}
                  </template>
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch, nextTick } from 'vue'
import { t } from '@agent/i18n'

export interface ProjectDetailItem {
  name: string
  baseBranch: string
  path: string
  activeCount: number
  archivedCount: number
  hasRunning: boolean
  isCustom: boolean
}

const props = defineProps<{
  visible: boolean
  allProjectsList: ProjectDetailItem[]
  activeProjectFilter: string
  unaddedSuggestedRepos: string[]
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'add-project', name: string): void
  (e: 'remove-project', name: string): void
  (e: 'select-filter', name: string): void
  (e: 'start-debug', name: string): void
  (e: 'open-setting', name: string): void
  (e: 'toggle-follow', name: string): void
}>()

const newProjectInput = ref('')
const projectInputRef = ref<HTMLInputElement | null>(null)

watch(
  () => props.visible,
  (val) => {
    if (val) {
      nextTick(() => {
        projectInputRef.value?.focus()
      })
    } else {
      newProjectInput.value = ''
    }
  }
)

function handleAdd() {
  const name = newProjectInput.value.trim()
  if (!name) return
  emit('add-project', name)
  newProjectInput.value = ''
}

function onSelectSuggestion(repo: string) {
  emit('add-project', repo)
}

function formatDisplayPath(p?: string): string {
  if (!p) return ''
  return p.replace(/^\/Users\/[^/]+/, '~').replace(/^\/home\/[^/]+/, '~')
}
</script>

<style scoped>
.project-modal-overlay {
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

.project-mgmt-modal-content {
  background: #ffffff;
  border-radius: 20px 20px 0 0;
  max-height: 85vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 -4px 24px rgba(0, 0, 0, 0.12);
  animation: slideUp 0.22s cubic-bezier(0.16, 1, 0.3, 1);
  padding: 0 0 calc(env(safe-area-inset-bottom, 0px) + 12px) 0;
  width: 100%;
  max-width: 100vw;
  box-sizing: border-box;
}

.sheet-drag-handle {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: #cbd5e1;
  margin: 10px auto 4px;
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px 10px;
  border-bottom: 1px solid #f1f5f9;
}

.modal-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.modal-title-icon {
  font-size: 16px;
}

.modal-title-text {
  font-size: 15px;
  font-weight: 700;
  color: #1e293b;
}

.modal-title-sub {
  display: block;
  font-size: 11px;
  color: #64748b;
  font-weight: 400;
  margin-top: 1px;
}

.btn-close-modal {
  background: #f1f5f9;
  border: none;
  width: 28px;
  height: 28px;
  border-radius: 50%;
  color: #64748b;
  font-size: 14px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
}

.project-mgmt-body {
  flex: 1;
  overflow-y: auto;
  padding: 8px 10px 24px;
}

.mgmt-add-section {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  padding: 10px 12px;
  margin-bottom: 10px;
}

.input-label {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 6px;
  font-weight: 500;
}

.modal-input-row {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}

.project-input {
  flex: 1;
  height: 38px;
  padding: 0 12px;
  border: 1.5px solid #cbd5e1;
  border-radius: 8px;
  font-size: 13px;
  outline: none;
  background: #ffffff;
}

.project-input:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.12);
}

.btn-confirm-add {
  padding: 0 16px;
  height: 38px;
  background: #2563eb;
  color: #ffffff;
  border: none;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.btn-confirm-add:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.suggestions-section {
  padding-top: 4px;
}

.suggestions-label {
  font-size: 11.5px;
  color: #64748b;
  margin-bottom: 6px;
}

.sug-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.sug-chip {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  padding: 3px 8px;
  color: #334155;
  font-size: 11.5px;
  cursor: pointer;
}

.sug-chip:hover {
  background: #eff6ff;
  border-color: #93c5fd;
  color: #2563eb;
}

.project-mgmt-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.project-detail-card {
  background: #ffffff;
  border: 1.5px solid #e2e8f0;
  border-radius: 12px;
  padding: 11px 12px;
  transition: all 0.15s ease;
  width: 100%;
  box-sizing: border-box;
}

.project-detail-card.is-selected {
  border-color: #2563eb;
  background: #f8fbff;
}

.proj-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.proj-title-left {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: nowrap;
  overflow: hidden;
  min-width: 0;
}

.proj-folder-icon {
  font-size: 14px;
  flex-shrink: 0;
}

.proj-name {
  font-size: 13.5px;
  font-weight: 700;
  color: #0f172a;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.proj-fav-star {
  font-size: 11px;
  flex-shrink: 0;
}

.proj-branch-badge {
  background: #f0fdf4;
  border: 1px solid #bbf7d0;
  color: #166534;
  font-size: 10.5px;
  padding: 1px 5px;
  border-radius: 4px;
  font-weight: 500;
  flex-shrink: 0;
}

.proj-running-badge {
  background: #ecfdf5;
  border: 1px solid #a7f3d0;
  color: #059669;
  font-size: 10.5px;
  padding: 1px 5px;
  border-radius: 4px;
  font-weight: 600;
  flex-shrink: 0;
}

.proj-actions-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.btn-icon-follow {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  color: #94a3b8;
  font-size: 14px;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all 0.15s ease;
  line-height: 1;
  padding: 0;
}

.btn-icon-follow:hover {
  background: #f1f5f9;
  border-color: #94a3b8;
}

.btn-icon-follow.is-following {
  background: #fffbeb;
  border-color: #fde68a;
  color: #f59e0b;
}

.btn-icon-follow.is-following:hover {
  background: #fef3c7;
  border-color: #fcd34d;
}

.star-icon {
  display: inline-block;
  line-height: 1;
}

.star-icon.is-active {
  color: #f59e0b;
  transform: translateY(-0.5px);
}

.star-icon.is-inactive {
  color: #94a3b8;
  transform: translateY(-0.5px);
}

.btn-icon-setting {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  color: #475569;
  font-size: 13px;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all 0.15s ease;
}

.btn-icon-setting:hover {
  background: #f1f5f9;
  border-color: #94a3b8;
}

.btn-remove-project {
  background: #fff5f5;
  border: 1px solid #fecaca;
  color: #dc2626;
  font-size: 12px;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all 0.15s ease;
}

.btn-remove-project:hover {
  background: #fee2e2;
  border-color: #f87171;
}

.proj-card-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 12px;
  color: #475569;
  margin-bottom: 10px;
}

.proj-info-row {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow: hidden;
}

.proj-info-label {
  color: #94a3b8;
  font-size: 11px;
  flex-shrink: 0;
}

.proj-path-text {
  color: #334155;
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.proj-stats-text {
  font-size: 12px;
  color: #1e293b;
}

.proj-card-footer {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 8px;
  border-top: 1px dashed #e2e8f0;
}

.btn-proj-filter {
  flex: 1;
  background: #f1f5f9;
  border: 1px solid #cbd5e1;
  color: #334155;
  font-size: 12px;
  font-weight: 500;
  padding: 6px 10px;
  border-radius: 6px;
  cursor: pointer;
  text-align: center;
}

.btn-proj-setting {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  color: #334155;
  font-size: 12px;
  font-weight: 500;
  padding: 6px 10px;
  border-radius: 6px;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.15s ease;
}

.btn-proj-setting:hover {
  background: #f1f5f9;
  border-color: #94a3b8;
}

.btn-proj-filter.is-active {
  background: #dbeafe;
  color: #1d4ed8;
  border-color: #93c5fd;
  font-weight: 600;
}

.btn-proj-start-debug {
  flex: 1;
  background: linear-gradient(135deg, #2563eb, #1d4ed8);
  border: none;
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  padding: 6px 10px;
  border-radius: 6px;
  cursor: pointer;
  text-align: center;
  box-shadow: 0 1px 3px rgba(37, 99, 235, 0.25);
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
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
