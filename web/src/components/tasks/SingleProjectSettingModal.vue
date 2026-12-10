<template>
  <div v-if="visible" class="project-modal-overlay" @click.self="$emit('update:visible', false)">
    <div class="project-modal-content single-setting-modal-content">
      <div class="sheet-drag-handle"></div>

      <!-- 弹窗标题栏 -->
      <div class="modal-header">
        <div class="modal-title-row">
          <span class="modal-title-icon">📁</span>
          <div>
            <div class="modal-title-text">
              <span>项目设置 · {{ projectName }}</span>
              <button
                type="button"
                class="badge-custom-toggle"
                :class="{ 'is-following': isFollowing }"
                :title="isFollowing ? '已关注 (点击取消关注)' : '未关注 (点击关注项目)'"
                @click="toggleFollow"
              >
                <span class="follow-icon">{{ isFollowing ? '⭐' : '☆' }}</span>
                <span>{{ isFollowing ? '已关注' : '关注项目' }}</span>
              </button>
            </div>
            <div class="modal-title-sub">配置该项目在当前设备下的本地工作区与目标分支</div>
          </div>
        </div>
        <button type="button" class="btn-close-modal" @click="$emit('update:visible', false)">✕</button>
      </div>

      <div class="modal-body single-setting-body">
        <!-- 1. 工作区物理路径设置 -->
        <div class="setting-form-group">
          <label class="setting-form-label">
            <span>本地工作区路径 (Local Workspace Path)</span>
            <span class="label-hint">执行 Git / 单测 / 代码变更的工作目录</span>
          </label>
          <div class="input-with-clear">
            <input
              v-model="formPath"
              type="text"
              class="setting-input font-mono"
              :placeholder="`例如：~/workspace/${projectName}`"
            />
            <button v-if="formPath" type="button" class="btn-input-clear" @click="formPath = ''">✕</button>
          </div>
          <!-- 快捷填入标签 -->
          <div class="quick-fill-row">
            <span class="qf-label">快捷填入：</span>
            <button
              type="button"
              class="qf-chip font-mono"
              @click="formPath = `~/workspace/${projectName}`"
            >
              ~/workspace/{{ projectName }}
            </button>
            <button
              type="button"
              class="qf-chip font-mono"
              @click="formPath = `~/www/workspace/${projectName}`"
            >
              ~/www/workspace/{{ projectName }}
            </button>
          </div>
        </div>

        <!-- 2. 默认目标基准分支设置 -->
        <div class="setting-form-group">
          <label class="setting-form-label">
            <span>默认目标基准分支 (Base / Production Branch)</span>
            <span class="label-hint">提测与合并 GitLab MR 时的目标合入分支</span>
          </label>
          <div class="input-with-clear">
            <input
              v-model="formBaseBranch"
              type="text"
              class="setting-input font-mono"
              placeholder="例如：release, forever, main..."
            />
            <button v-if="formBaseBranch" type="button" class="btn-input-clear" @click="formBaseBranch = ''">✕</button>
          </div>
          <!-- 快捷分支标签选择 -->
          <div class="quick-fill-row">
            <span class="qf-label">常见分支：</span>
            <button
              v-for="b in commonBranches"
              :key="b"
              type="button"
              class="qf-chip branch-chip font-mono"
              :class="{ 'is-selected': formBaseBranch === b }"
              @click="formBaseBranch = b"
            >
              🌿 {{ b }}
            </button>
          </div>
        </div>
      </div>

      <!-- 底部保存栏 (移除多余的取消关注按钮，收敛于顶部标签) -->
      <div class="modal-footer">
        <div class="footer-actions-right" style="width: 100%; justify-content: flex-end;">
          <button type="button" class="btn-cancel" @click="$emit('update:visible', false)">
            取消
          </button>
          <button
            type="button"
            class="btn-save-config"
            :disabled="!formPath.trim() && !formBaseBranch.trim()"
            @click="handleSave"
          >
            ✓ 保存配置
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { toast } from '@agent/utils/toast'

const props = withDefaults(
  defineProps<{
    visible: boolean
    projectName: string
    currentPath?: string
    currentBaseBranch?: string
    isCustom?: boolean
    activeCount?: number
    archivedCount?: number
  }>(),
  {
    currentPath: '',
    currentBaseBranch: 'main',
    isCustom: false,
    activeCount: 0,
    archivedCount: 0
  }
)

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'save', payload: { projectName: string; path: string; baseBranch: string }): void
  (e: 'start-debug', projectName: string): void
  (e: 'remove-project', projectName: string): void
  (e: 'add-project', projectName: string): void
  (e: 'toggle-follow', projectName: string): void
  (e: 'clear-filter'): void
}>()

const formPath = ref('')
const formBaseBranch = ref('main')
const isFollowing = ref(false)

const commonBranches = ['main', 'master', 'develop', 'release']

watch(
  () => [props.visible, props.isCustom],
  () => {
    if (props.visible) {
      isFollowing.value = !!props.isCustom
      formPath.value = props.currentPath || `~/workspace/${props.projectName}`
      formBaseBranch.value = props.currentBaseBranch || 'main'
    }
  },
  { immediate: true }
)

function toggleFollow() {
  isFollowing.value = !isFollowing.value
  emit('toggle-follow', props.projectName)
}

function handleSave() {
  const p = formPath.value.trim()
  const b = formBaseBranch.value.trim() || 'main'
  emit('save', {
    projectName: props.projectName,
    path: p,
    baseBranch: b
  })
  emit('update:visible', false)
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

.single-setting-modal-content {
  background: #ffffff;
  border-radius: 20px 20px 0 0;
  max-height: 85vh;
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
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 15px;
  font-weight: 700;
  color: #1e293b;
}

.badge-custom-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border-radius: 9999px;
  padding: 2px 9px;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid #fde68a;
  background: #fef3c7;
  color: #b45309;
  transition: all 0.15s ease;
  user-select: none;
  touch-action: manipulation;
}

.badge-custom-toggle:hover {
  background: #fde68a;
  border-color: #f59e0b;
}

.badge-custom-toggle:not(.is-following) {
  background: #f1f5f9;
  border-color: #cbd5e1;
  color: #64748b;
}

.badge-custom-toggle:not(.is-following):hover {
  background: #e2e8f0;
  border-color: #94a3b8;
  color: #1e293b;
}

.follow-icon {
  font-size: 11px;
}

.modal-title-sub {
  font-size: 11px;
  color: #64748b;
  margin-top: 2px;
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

.single-setting-body {
  flex: 1;
  overflow-y: auto;
  padding: 14px 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

/* 概览卡片 */
.setting-summary-card {
  padding: 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ssc-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.ssc-title-wrap {
  display: flex;
  align-items: center;
  gap: 6px;
}

.ssc-folder {
  font-size: 14px;
}

.ssc-name {
  font-size: 14px;
  font-weight: 700;
  color: #0f172a;
}

.ssc-counts {
  display: flex;
  gap: 6px;
}

.badge-active-count {
  font-size: 11px;
  background: #eff6ff;
  color: #1d4ed8;
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 600;
}

.badge-archived-count {
  font-size: 11px;
  background: #fef3c7;
  color: #92400e;
  padding: 1px 6px;
  border-radius: 4px;
}

.ssc-tip {
  font-size: 11px;
  color: #64748b;
  line-height: 1.4;
}

/* 表单组 */
.setting-form-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.setting-form-label {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}

.label-hint {
  font-size: 11px;
  font-weight: 400;
  color: #94a3b8;
}

.input-with-clear {
  position: relative;
  display: flex;
  align-items: center;
}

.setting-input {
  width: 100%;
  height: 38px;
  padding: 0 32px 0 10px;
  border: 1.5px solid #cbd5e1;
  border-radius: 8px;
  font-size: 12.5px;
  color: #1e293b;
  outline: none;
  background: #ffffff;
  box-sizing: border-box;
}

.setting-input:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.12);
}

.btn-input-clear {
  position: absolute;
  right: 8px;
  background: none;
  border: none;
  color: #94a3b8;
  font-size: 12px;
  cursor: pointer;
  padding: 2px 4px;
}

.quick-fill-row {
  display: flex;
  align-items: center;
  flex-wrap: nowrap;
  overflow-x: auto;
  gap: 6px;
  scrollbar-width: none;
  -webkit-overflow-scrolling: touch;
  padding: 3px 0;
}

.quick-fill-row::-webkit-scrollbar {
  display: none;
}

.qf-label {
  font-size: 11px;
  color: #64748b;
  flex-shrink: 0;
}

.qf-chip {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  border-radius: 4px;
  padding: 2.5px 8px;
  font-size: 11px;
  color: #334155;
  cursor: pointer;
  flex-shrink: 0;
  white-space: nowrap;
  transition: all 0.15s ease;
}

.qf-chip:hover {
  background: #eff6ff;
  border-color: #93c5fd;
  color: #2563eb;
}

.branch-chip.is-selected {
  background: #f0fdf4;
  border-color: #86efac;
  color: #166534;
  font-weight: 600;
}

/* 快捷操作 */
.setting-actions-card {
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.sac-label {
  font-size: 11.5px;
  font-weight: 600;
  color: #475569;
}

.sac-buttons-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.btn-sac {
  padding: 6px 10px;
  border-radius: 6px;
  font-size: 12px;
  cursor: pointer;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-sac.btn-debug {
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  color: #1d4ed8;
  font-weight: 500;
}

.btn-sac.btn-debug:hover {
  background: #dbeafe;
}

.btn-sac.btn-clear {
  background: #ffffff;
  border: 1px solid #cbd5e1;
  color: #475569;
}

.btn-sac.btn-clear:hover {
  background: #f1f5f9;
}

.btn-sac.btn-remove {
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #dc2626;
}

.btn-sac.btn-remove:hover {
  background: #fee2e2;
}

/* 底部操作 */
.modal-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 18px 0;
  border-top: 1px solid #f1f5f9;
}

.footer-actions-right {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}

.btn-unfollow {
  padding: 8px 12px;
  border: 1px solid #fecaca;
  background: #fff5f5;
  color: #dc2626;
  border-radius: 8px;
  font-size: 12px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.btn-unfollow:hover {
  background: #fee2e2;
}

.btn-cancel {
  padding: 8px 14px;
  border: 1px solid #cbd5e1;
  background: #ffffff;
  color: #475569;
  border-radius: 8px;
  font-size: 13px;
  cursor: pointer;
}

.btn-cancel:hover {
  background: #f1f5f9;
}

.btn-save-config {
  padding: 8px 18px;
  background: #2563eb;
  color: #ffffff;
  border: none;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  box-shadow: 0 1px 3px rgba(37, 99, 235, 0.25);
}

.btn-save-config:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.btn-save-config:hover:not(:disabled) {
  background: #1d4ed8;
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
