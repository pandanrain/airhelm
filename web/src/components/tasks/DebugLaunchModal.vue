<template>
  <div>
    <!-- 3. 排障启动配置弹窗 (选择项目、环境、模型并自动派发) -->
    <div v-if="visible" class="project-modal-overlay" @click.self="$emit('update:visible', false)">
      <div class="project-modal-content debug-modal-content">
        <div class="sheet-drag-handle"></div>
        <div class="modal-header">
          <div class="modal-title-row">
            <span class="modal-title-icon">🛠️</span>
            <span class="modal-title-text">发起模型排障调度</span>
          </div>
          <button type="button" class="btn-close-modal" @click="$emit('update:visible', false)">✕</button>
        </div>

        <div class="modal-body debug-modal-body">
          <!-- 上下文摘要小条 -->
          <div class="debug-context-card">
            <span class="context-type-badge">{{ sourceType === 'zentao' ? '禅道缺陷' : '飞书反馈' }}</span>
            <span class="context-title-text">{{ cleanContextTitle }}</span>
          </div>

          <!-- 1. 选择目标代码仓库 (点击唤起抽屉) -->
          <div class="debug-form-group">
            <label class="debug-form-label">
              <span>目标代码仓库 (Project / Repo)</span>
              <span class="label-hint">请手动选择目标仓库</span>
            </label>
            <div class="repo-picker-trigger" @click="showRepoPickerSheet = true">
              <div class="repo-trigger-info">
                <div class="repo-trigger-main">
                  <span class="folder-mini-icon">📁</span>
                  <span class="repo-trigger-name">{{ targetRepo || '请选择目标仓库' }}</span>
                  <span v-if="targetRepo && getBaseBranch(targetRepo)" class="project-branch-badge font-mono">
                    <svg class="branch-icon-svg" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                      <line x1="6" y1="3" x2="6" y2="15"></line>
                      <circle cx="18" cy="6" r="3"></circle>
                      <circle cx="6" cy="18" r="3"></circle>
                      <path d="M18 9a9 9 0 0 1-9 9"></path>
                    </svg>
                    <span>{{ getBaseBranch(targetRepo) }}</span>
                  </span>
                </div>
                <div class="repo-trigger-sub font-mono text-truncate">
                  {{ targetRepo ? formatDisplayPath(repoDetails[targetRepo]?.path || `~/www/workspace/${targetRepo}`) : '点击选择代码仓库目录' }}
                </div>
              </div>
              <span class="repo-trigger-arrow">›</span>
            </div>
          </div>

          <!-- 2. 选择目标运行环境 -->
          <div class="debug-form-group">
            <label class="debug-form-label">
              <span>目标运行环境 (Environment)</span>
            </label>
            <div class="env-toggle-pills">
              <button
                type="button"
                class="env-pill"
                :class="{ 'is-active': env === 'test' }"
                @click="$emit('update:env', 'test')"
              >
                🌿 test (测试环境 · 推荐)
              </button>
              <button
                type="button"
                class="env-pill"
                :class="{ 'is-active': env === 'prod' }"
                @click="$emit('update:env', 'prod')"
              >
                🔥 prod (生产环境)
              </button>
            </div>
          </div>

          <!-- 3. 选择驱动模型引擎 -->
          <div class="debug-form-group">
            <label class="debug-form-label">
              <span>驱动模型引擎 (Engine / Model)</span>
            </label>
            <div class="engine-pills-grid">
              <button
                v-for="eng in availableEngines"
                :key="eng.id"
                type="button"
                class="engine-select-pill"
                :class="{ 'is-active': engine === eng.id }"
                @click="$emit('update:engine', eng.id)"
              >
                <span class="engine-pill-name">{{ eng.name }}</span>
                <span class="engine-pill-tag">{{ eng.tag }}</span>
              </button>
            </div>
          </div>

          <!-- 4. 自动生成的排障提示词 (可微调) -->
          <div class="debug-form-group">
            <label class="debug-form-label">
              <span>排障指令与现场提示词 (Prompt)</span>
              <span class="label-hint">精炼模式 · 模型自主调取缺陷详情</span>
            </label>
            <textarea
              :value="prompt"
              rows="6"
              class="debug-prompt-textarea"
              placeholder="请输入或微调排障提示词..."
              @input="$emit('update:prompt', ($event.target as HTMLTextAreaElement).value)"
            ></textarea>
          </div>

          <!-- 关联图片附件展示 (合并所有选中消息的材料) -->
          <div v-if="attachments && attachments.length > 0" class="debug-form-group">
            <label class="debug-form-label">
              <span>关联图片附件 ({{ attachments.length }})</span>
              <span class="label-hint">已自动带入工作区任务材料</span>
            </label>
            <div class="debug-attachments-row">
              <div
                v-for="(att, idx) in attachments"
                :key="idx"
                class="debug-att-badge"
                title="点击查看高清大图"
                @click="$emit('preview-image', getAttachmentViewUrl(att), att.name || ('附件图片 ' + (idx + 1)))"
              >
                <img :src="getAttachmentViewUrl(att)" :alt="att.name" class="debug-att-preview-img" />
                <span class="debug-att-preview-name">{{ att.name }}</span>
                <span class="debug-att-zoom-hint">🔍 查看</span>
              </div>
            </div>
          </div>
        </div>

        <!-- 底部固定确认操作栏 (始终吸底常驻，安全避让 iOS 底部手势条，杜绝遮挡) -->
        <div class="debug-footer-actions">
          <button type="button" class="btn-cancel-debug" @click="$emit('update:visible', false)">
            取消
          </button>
          <button
            type="button"
            class="btn-confirm-launch"
            :disabled="isLaunching || !prompt.trim() || !targetRepo"
            @click="$emit('confirm')"
          >
            <span v-if="isLaunching" class="btn-spinner"></span>
            <span>{{ isLaunching ? '正在派发调度...' : '🚀 发起排障并流式调度' }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- 4. 目标项目仓库选择抽屉 (复用 RepoSelectorSheet 统一组件) -->
    <RepoSelectorSheet
      v-model="showRepoPickerSheet"
      :current-repo="targetRepo"
      :all-repos="allRepos"
      :repo-details="repoDetails"
      :allow-unspecified="false"
      @select="$emit('update:targetRepo', $event)"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { resolveAssetUrl } from '@agent/utils/agentChat'
import RepoSelectorSheet from '@agent/components/common/RepoSelectorSheet.vue'

const props = defineProps<{
  visible: boolean
  sourceType: string
  contextTitle: string
  targetRepo: string
  env: string
  engine: string
  prompt: string
  attachments: any[]
  isLaunching: boolean
  availableEngines: any[]
  allRepos: string[]
  repoDetails: Record<string, any>
}>()

const cleanContextTitle = computed(() => {
  return (props.contextTitle || '').replace(/^来自\s+.*?\s+的反馈[:：]\s*/, '').trim() || props.contextTitle
})

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'update:targetRepo', val: string): void
  (e: 'update:env', val: string): void
  (e: 'update:engine', val: string): void
  (e: 'update:prompt', val: string): void
  (e: 'confirm'): void
  (e: 'preview-image', url: string, title: string): void
}>()

const showRepoPickerSheet = ref(false)

function getBaseBranch(repo: string): string {
  return props.repoDetails[repo]?.baseBranch || 'main'
}

function formatDisplayPath(p?: string): string {
  if (!p) return ''
  return p.replace(/^\/Users\/[^/]+/, '~').replace(/^\/home\/[^/]+/, '~')
}

function getAttachmentViewUrl(att: any): string {
  if (!att) return ''
  return resolveAssetUrl(att)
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

.debug-launch-modal-content {
  background: #ffffff;
  border-radius: 20px 20px 0 0;
  max-height: 88vh;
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
  background: #cbd5e1;
  margin: 10px auto 4px;
}

.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 18px 12px;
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

.debug-launch-body {
  padding: 14px 18px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.debug-source-context-card {
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  display: flex;
  align-items: flex-start;
  gap: 8px;
}

.ds-type-tag {
  font-size: 10.5px;
  font-weight: 600;
  padding: 2px 6px;
  border-radius: 4px;
  background: #eff6ff;
  color: #2563eb;
  flex-shrink: 0;
}

.ds-title {
  font-size: 12.5px;
  color: #334155;
  line-height: 1.4;
  word-break: break-all;
}

.debug-form-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.debug-form-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}

.label-hint {
  font-size: 11px;
  font-weight: normal;
  color: #94a3b8;
}

.repo-picker-trigger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  border: 1.5px solid #e2e8f0;
  border-radius: 10px;
  background: #ffffff;
  cursor: pointer;
  transition: border-color 0.15s ease;
}

.repo-picker-trigger:hover {
  border-color: #cbd5e1;
}

.repo-trigger-info {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.repo-trigger-main {
  display: flex;
  align-items: center;
  gap: 6px;
}

.folder-mini-icon {
  font-size: 14px;
}

.repo-trigger-name {
  font-size: 13.5px;
  font-weight: 700;
  color: #1e293b;
}

.project-branch-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 6px;
  background: #f0fdf4;
  border: 1px solid #bbf7d0;
  border-radius: 4px;
  font-size: 11px;
  color: #166534;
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

.repo-trigger-sub {
  font-size: 11px;
  color: #64748b;
}

.repo-trigger-arrow {
  font-size: 16px;
  color: #94a3b8;
}

.env-toggle-pills {
  display: flex;
  gap: 8px;
}

.env-pill {
  flex: 1;
  padding: 8px 12px;
  border: 1.5px solid #e2e8f0;
  border-radius: 8px;
  background: #ffffff;
  font-size: 13px;
  color: #64748b;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  transition: all 0.15s ease;
}

.env-pill.is-active {
  border-color: #2563eb;
  background: #eff6ff;
  color: #1d4ed8;
  font-weight: 600;
}

.env-pill-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #94a3b8;
}

.env-pill.is-active .env-pill-dot {
  background: #2563eb;
}

.engine-select-trigger {
  padding: 10px 12px;
  border: 1.5px solid #e2e8f0;
  border-radius: 10px;
  background: #ffffff;
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.engine-trigger-name {
  font-size: 13.5px;
  font-weight: 600;
  color: #1e293b;
}

.engine-trigger-meta {
  font-size: 11.5px;
  color: #64748b;
}

.engine-trigger-arrow {
  color: #94a3b8;
  font-size: 12px;
}

.debug-textarea {
  width: 100%;
  box-sizing: border-box;
  padding: 10px 12px;
  border: 1.5px solid #e2e8f0;
  border-radius: 10px;
  font-size: 13px;
  line-height: 1.5;
  color: #1e293b;
  resize: vertical;
  outline: none;
  font-family: inherit;
}

.debug-textarea:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.1);
}

.debug-attachments-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.debug-att-thumb-wrap {
  width: 56px;
  height: 56px;
  border-radius: 8px;
  overflow: hidden;
  border: 1px solid #e2e8f0;
  cursor: pointer;
}

.debug-att-thumb {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.debug-footer-actions {
  margin-top: 4px;
}

.btn-confirm-launch {
  width: 100%;
  padding: 12px;
  border: none;
  border-radius: 10px;
  background: #2563eb;
  color: #ffffff;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.25);
  transition: background 0.15s ease;
}

.btn-confirm-launch:hover:not(:disabled) {
  background: #1d4ed8;
}

.btn-confirm-launch:disabled {
  opacity: 0.6;
  cursor: not-allowed;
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
