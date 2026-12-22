<template>
  <div v-if="modelValue" class="diff-sheet-overlay" @click.self="$emit('update:modelValue', false)">
    <div class="diff-sheet-content" :class="{ 'is-fullscreen': isDiffFullscreen }">
      <!-- 抽屉顶部抓手条 -->
      <div class="sheet-drag-handle"></div>

      <!-- 抽屉顶部 Head -->
      <div class="codex-diff-head">
        <div class="head-spacer">
          <!-- 一键回滚整轮改动 (严格仅在 Diff 审查工作台内提供，两步防误触) -->
          <button
            v-if="canMutate && diffBlocks.length > 0"
            type="button"
            class="btn-rollback-all"
            :class="{ 'is-armed': rollbackArmed }"
            :disabled="actionSubmitting || rollingBack"
            :title="rollbackArmed ? t('diff.rollbackAllArmedTitle') : t('diff.rollbackAllTitle')"
            @click.stop="handleRollbackAllClick"
          >
            {{ rollingBack ? t('diff.rollingBack') : (rollbackArmed ? t('diff.confirmRollbackAll') : t('diff.rollbackAll')) }}
          </button>
        </div>
        <div class="head-repo-stats">
          <div class="head-repo-title-row">
            <span class="head-repo-name">{{ repoName || 'workspace' }}</span>
            <span class="head-repo-chevron">▾</span>
          </div>
          <div class="head-unstaged-stats">
            <span class="unstaged-label">{{ t('diff.filesCount', { count: diffBlocks.length }) }}</span>
            <span class="stat-green font-mono">+{{ diffStats.add }}</span>
            <span class="stat-red font-mono">-{{ diffStats.del }}</span>
          </div>
        </div>
        <div class="head-actions">
          <!-- 展开/折叠全部明细 -->
          <button
            v-if="diffBlocks.length > 0"
            type="button"
            class="btn-diff-head-action"
            :title="areAllFilesExpanded ? t('diff.collapseAll') : t('diff.expandAll')"
            @click="toggleTopExpandCollapse"
          >
            <svg v-if="areAllFilesExpanded" class="head-action-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M4 14h6v6M20 10h-6V4M14 10l7-7M10 14l-7 7"/>
            </svg>
            <svg v-else class="head-action-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>
            </svg>
          </button>
          <button
            type="button"
            class="btn-diff-head-action btn-close-x"
            :title="t('diff.closeReview')"
            @click="$emit('update:modelValue', false)"
          >
            <svg class="head-action-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18"/>
              <line x1="6" y1="6" x2="18" y2="18"/>
            </svg>
          </button>
        </div>
      </div>

      <!-- Codex 风格分段选择器 (Modified vs All Files) + 移动端单手 Prev/Next 文件跳转 -->
      <div class="codex-segmented-bar">
        <div class="segmented-track">
          <button
            type="button"
            class="segmented-btn"
            :class="{ 'is-active': diffTab === 'modified' }"
            @click="diffTab = 'modified'"
          >
            {{ t('diff.tabModified') }}
          </button>
          <button
            type="button"
            class="segmented-btn"
            :class="{ 'is-active': diffTab === 'all' }"
            @click="diffTab = 'all'"
          >
            {{ t('diff.tabAllFiles', { count: diffBlocks.length }) }}
          </button>
        </div>

        <button
          v-if="diffTab === 'modified' && diffBlocks.length > 0"
          type="button"
          class="btn-wrap-toggle"
          :class="{ 'is-active': wrapLines }"
          :aria-pressed="wrapLines"
          :title="wrapLines ? t('diff.unwrapLines') : t('diff.wrapLines')"
          @click="wrapLines = !wrapLines"
        >
          {{ t('diff.wrapBtn') }}
        </button>

        <div v-if="diffTab === 'modified' && diffBlocks.length > 1" class="file-nav-bar">
          <button
            type="button"
            class="btn-file-nav"
            :disabled="activeFileIndex <= 0"
            :title="t('diff.prevFile')"
            @click="jumpRelativeFile(-1)"
          >
            ‹
          </button>
          <span class="file-nav-index font-mono">{{ activeFileIndex + 1 }}/{{ diffBlocks.length }}</span>
          <button
            type="button"
            class="btn-file-nav"
            :disabled="activeFileIndex >= diffBlocks.length - 1"
            :title="t('diff.nextFile')"
            @click="jumpRelativeFile(1)"
          >
            ›
          </button>
        </div>
      </div>

      <!-- 抽屉主体 -->
      <div class="codex-diff-body">
        <!-- 分支 A: Modified (代码变动明细与差异比对) -->
        <div v-if="diffTab === 'modified'" class="codex-files-list">
          <div v-if="diffBlocks.length === 0" class="codex-empty-diff">
            <span>{{ t('diff.emptyDiff') }}</span>
          </div>

          <!-- 文件卡片项：灰底圆角卡片，支持原地手风琴展开 diff hunks 与单文件回滚 -->
          <div
            v-for="(block, fIdx) in diffBlocks"
            :id="'file-card-' + encodeURIComponent(block.filename)"
            :key="block.filename"
            class="codex-file-card"
            :class="{ 'is-expanded': isFileExpanded(block.filename), 'is-current': fIdx === activeFileIndex }"
          >
            <!-- 文件卡片头部 (点击切换展开/折叠) -->
            <div class="file-card-header" @click="handleFileHeaderClick(block.filename, fIdx)">
              <div class="card-header-left">
                <div class="file-basename font-mono">{{ block.basename }}</div>
                <div class="file-dirpath font-mono">{{ block.dirpath || block.filename }}</div>
              </div>
              <div class="card-header-right">
                <div class="file-stats-badges font-mono">
                  <span v-if="block.add > 0" class="stat-green">+{{ block.add }}</span>
                  <span v-if="block.del > 0" class="stat-red">-{{ block.del }}</span>
                </div>
                <!-- 单文件还原按钮 (仅 Diff 工作台可见，两步防误触确认) -->
                <button
                  v-if="canMutate"
                  type="button"
                  class="btn-file-revert"
                  :class="{ 'is-armed': armedRevertFile === block.filename }"
                  :disabled="actionSubmitting || revertingFile === block.filename"
                  :title="armedRevertFile === block.filename ? t('diff.revertArmedTitle') : t('diff.revertTitle', { file: block.basename })"
                  @click.stop="handleRevertFileClick(block.filename)"
                >
                  {{ revertingFile === block.filename ? t('diff.reverting') : (armedRevertFile === block.filename ? t('diff.confirmRevert') : t('diff.revert')) }}
                </button>
                <!-- 一键复制文件路径按钮 -->
                <button
                  type="button"
                  class="btn-file-external"
                  :title="t('diff.filePathTitle')"
                  @click.stop="copyFilePath(block.filename)"
                >
                  <svg class="ext-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="9" y="9" width="13" height="13" rx="2" ry="2"/>
                    <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>
                  </svg>
                </button>
              </div>
            </div>

            <!-- 原地展开的 Hunks 内容 -->
            <div v-if="isFileExpanded(block.filename)" class="file-card-hunks">
              <div
                v-for="(hunk, hIdx) in block.hunks"
                :key="hIdx"
                class="codex-hunk-box"
              >
                <!-- Hunk 标头: ▾ Lines 38-42 +1 -1 -->
                <div
                  class="hunk-header-bar"
                  @click.stop="toggleHunk(`${block.filename}-${hIdx}`)"
                >
                  <div class="hunk-bar-left">
                    <span class="hunk-toggle-arrow">{{ isHunkCollapsed(`${block.filename}-${hIdx}`) ? '▸' : '▾' }}</span>
                    <span class="hunk-summary-text font-mono">{{ hunk.linesSummary || hunk.header }}</span>
                    <span v-if="hunk.sectionContext" class="hunk-section-context font-mono text-truncate">{{ hunk.sectionContext }}</span>
                  </div>
                  <div class="hunk-bar-right font-mono">
                    <span v-if="hunk.add > 0" class="stat-green">+{{ hunk.add }}</span>
                    <span v-if="hunk.del > 0" class="stat-red">-{{ hunk.del }}</span>
                  </div>
                </div>

                <!-- Hunk 代码行展示：默认双栏横滚，开启折行时采用行号与代码同行的软折行布局避免行号错位 -->
                <template v-if="!isHunkCollapsed(`${block.filename}-${hIdx}`)">
                  <div v-if="wrapLines" class="hunk-diff-viewer is-wrapped font-mono">
                    <div
                      v-for="(line, lIdx) in getVisibleHunkLines(hunk.lines, `${block.filename}-${hIdx}`)"
                      :key="lIdx"
                      class="diff-wrapped-row"
                      :class="['line-' + line.type]"
                    >
                      <div class="diff-wrapped-gutter">
                        <span class="num-col old-col">{{ line.oldLineNo ?? '' }}</span>
                        <span class="num-col new-col">{{ line.newLineNo ?? '' }}</span>
                        <span class="sign-col">
                          <span v-if="line.type === 'add'">+</span>
                          <span v-else-if="line.type === 'del'">-</span>
                          <span v-else>&nbsp;</span>
                        </span>
                      </div>
                      <div class="diff-code-row is-wrapped" :class="['line-' + line.type]">
                        <span v-if="line.html" v-html="line.html"></span>
                        <span v-else>{{ line.content || ' ' }}</span>
                      </div>
                    </div>
                  </div>
                  <div v-else class="hunk-diff-viewer">
                    <!-- 左侧固定行号栏 -->
                    <div class="diff-gutter-col font-mono">
                      <div
                        v-for="(line, lIdx) in getVisibleHunkLines(hunk.lines, `${block.filename}-${hIdx}`)"
                        :key="lIdx"
                        class="diff-gutter-row"
                        :class="['line-' + line.type]"
                      >
                        <span class="num-col old-col">{{ line.oldLineNo ?? '' }}</span>
                        <span class="num-col new-col">{{ line.newLineNo ?? '' }}</span>
                        <span class="sign-col">
                          <span v-if="line.type === 'add'">+</span>
                          <span v-else-if="line.type === 'del'">-</span>
                          <span v-else>&nbsp;</span>
                        </span>
                      </div>
                    </div>

                    <!-- 右侧横向滚动代码内容区 -->
                    <div class="diff-code-col font-mono">
                      <div
                        v-for="(line, lIdx) in getVisibleHunkLines(hunk.lines, `${block.filename}-${hIdx}`)"
                        :key="lIdx"
                        class="diff-code-row"
                        :class="['line-' + line.type]"
                      >
                        <span v-if="line.html" v-html="line.html"></span>
                        <span v-else>{{ line.content || ' ' }}</span>
                      </div>
                    </div>
                  </div>

                  <!-- 大 Hunk 截断展开条 -->
                  <div
                    v-if="isHunkTruncated(hunk.lines, `${block.filename}-${hIdx}`)"
                    class="hunk-expand-more-bar"
                  >
                    <button
                      type="button"
                      class="btn-expand-hunk-lines"
                      @click.stop="expandFullHunk(`${block.filename}-${hIdx}`)"
                    >
                      {{ t('diff.expandLines', { remaining: hunk.lines.length - MAX_VISIBLE_HUNK_LINES, total: hunk.lines.length }) }}
                    </button>
                  </div>
                </template>
              </div>
            </div>
          </div>
        </div>

        <!-- 分支 B: All Files (工作区改动文件清单列表与总览) -->
        <div v-else class="codex-all-files-view">
          <div v-if="diffBlocks.length === 0" class="codex-empty-diff">
            <span>{{ t('diff.emptyFiles') }}</span>
          </div>
          <div v-else class="all-files-container">
            <div class="all-files-header-meta">
              <span class="af-count">{{ t('diff.modifiedCount', { count: diffBlocks.length }) }}</span>
              <span class="af-tip">{{ t('diff.clickToJump') }}</span>
            </div>
            <div class="all-files-list">
              <div
                v-for="(block, fIdx) in diffBlocks"
                :key="block.filename"
                class="all-file-item"
                @click="goToFileDiff(block.filename, fIdx)"
              >
                <div class="afi-left">
                  <span class="afi-icon">📄</span>
                  <div class="afi-info">
                    <span class="afi-basename font-mono">{{ block.basename }}</span>
                    <span class="afi-dirpath font-mono">{{ block.dirpath || block.filename }}</span>
                  </div>
                </div>
                <div class="afi-right">
                  <div class="afi-stats font-mono">
                    <span v-if="block.add > 0" class="stat-green">+{{ block.add }}</span>
                    <span v-if="block.del > 0" class="stat-red">-{{ block.del }}</span>
                  </div>
                  <span class="afi-chevron font-mono">›</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onUnmounted } from 'vue'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'
import { parseDiffStats, parseDiffBlocks, type DiffFileBlock, type DiffLine } from '@agent/utils/agentChat'

const MAX_VISIBLE_HUNK_LINES = 120

const props = defineProps<{
  modelValue: boolean
  repoName?: string
  diffSummary?: string
  mrUrl?: string
  actionSubmitting?: boolean
  initialTab?: 'modified' | 'all'
  canMutate?: boolean
  revertingFile?: string
  rollingBack?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'revertFile', filename: string): void
  (e: 'rollbackRound'): void
}>()

const diffTab = ref<'modified' | 'all'>(props.initialTab || 'modified')
watch(
  () => [props.modelValue, props.initialTab] as const,
  ([open, tab]) => {
    if (open && tab) {
      diffTab.value = tab
    }
    if (!open) {
      armedRevertFile.value = ''
      rollbackArmed.value = false
    }
  }
)

const isDiffFullscreen = ref(false)
const wrapLines = ref(false)
const expandedDiffFiles = ref<Record<string, boolean>>({})
const collapsedHunks = ref<Record<string, boolean>>({})
const expandedLargeHunks = ref<Record<string, boolean>>({})
const activeFileIndex = ref(0)

const armedRevertFile = ref('')
const rollbackArmed = ref(false)
let armedTimer: ReturnType<typeof setTimeout> | null = null
let scrollTimer: ReturnType<typeof setTimeout> | null = null

function clearArmedTimer() {
  if (armedTimer) {
    clearTimeout(armedTimer)
    armedTimer = null
  }
}

function clearScrollTimer() {
  if (scrollTimer) {
    clearTimeout(scrollTimer)
    scrollTimer = null
  }
}

onUnmounted(() => {
  clearArmedTimer()
  clearScrollTimer()
})

const diffStats = computed(() => parseDiffStats(props.diffSummary))
const diffBlocks = computed<DiffFileBlock[]>(() => parseDiffBlocks(props.diffSummary))

watch(
  () => diffBlocks.value.length,
  (len) => {
    if (activeFileIndex.value >= len) {
      activeFileIndex.value = Math.max(0, len - 1)
    }
  }
)

function isFileExpanded(filename: string): boolean {
  if (expandedDiffFiles.value[filename] !== undefined) {
    return expandedDiffFiles.value[filename]
  }
  const blocks = diffBlocks.value
  if (blocks.length > 0 && blocks[0].filename === filename) {
    return true
  }
  return false
}

function handleFileHeaderClick(filename: string, idx: number) {
  activeFileIndex.value = idx
  const current = isFileExpanded(filename)
  expandedDiffFiles.value[filename] = !current
}

function goToFileDiff(filename: string, idx?: number) {
  diffTab.value = 'modified'
  expandedDiffFiles.value[filename] = true
  if (typeof idx === 'number') {
    activeFileIndex.value = idx
  } else {
    const found = diffBlocks.value.findIndex((b) => b.filename === filename)
    if (found >= 0) activeFileIndex.value = found
  }
  clearScrollTimer()
  scrollTimer = setTimeout(() => {
    scrollTimer = null
    if (typeof document === 'undefined') return
    const el = document.getElementById(`file-card-${encodeURIComponent(filename)}`)
    el?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }, 60)
}

function jumpRelativeFile(delta: number) {
  const blocks = diffBlocks.value
  if (blocks.length === 0) return
  const nextIdx = Math.min(blocks.length - 1, Math.max(0, activeFileIndex.value + delta))
  activeFileIndex.value = nextIdx
  const target = blocks[nextIdx]
  if (target) {
    goToFileDiff(target.filename, nextIdx)
  }
}

function handleRevertFileClick(filename: string) {
  if (armedRevertFile.value === filename) {
    clearArmedTimer()
    armedRevertFile.value = ''
    emit('revertFile', filename)
    return
  }
  rollbackArmed.value = false
  armedRevertFile.value = filename
  clearArmedTimer()
  armedTimer = setTimeout(() => {
    armedRevertFile.value = ''
  }, 4000)
}

function handleRollbackAllClick() {
  if (rollbackArmed.value) {
    clearArmedTimer()
    rollbackArmed.value = false
    emit('rollbackRound')
    return
  }
  armedRevertFile.value = ''
  rollbackArmed.value = true
  clearArmedTimer()
  armedTimer = setTimeout(() => {
    rollbackArmed.value = false
  }, 4000)
}

const areAllFilesExpanded = computed(() => {
  if (diffBlocks.value.length === 0) return false
  return diffBlocks.value.every(b => isFileExpanded(b.filename))
})

function toggleTopExpandCollapse() {
  const target = !areAllFilesExpanded.value
  for (const b of diffBlocks.value) {
    expandedDiffFiles.value[b.filename] = target
  }
  isDiffFullscreen.value = target
  if (target && diffTab.value === 'all') {
    diffTab.value = 'modified'
  }
}

function isHunkCollapsed(key: string): boolean {
  return !!collapsedHunks.value[key]
}

function toggleHunk(key: string) {
  collapsedHunks.value[key] = !collapsedHunks.value[key]
}

function isHunkTruncated(lines: DiffLine[], key: string): boolean {
  return lines.length > MAX_VISIBLE_HUNK_LINES && !expandedLargeHunks.value[key]
}

function getVisibleHunkLines(lines: DiffLine[], key: string): DiffLine[] {
  if (!isHunkTruncated(lines, key)) return lines
  return lines.slice(0, MAX_VISIBLE_HUNK_LINES)
}

function expandFullHunk(key: string) {
  expandedLargeHunks.value[key] = true
}

async function copyFilePath(filename: string) {
  if (!filename) return
  let copied = false
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(filename)
      copied = true
    }
  } catch {
    // Fallback below
  }
  if (!copied && typeof document !== 'undefined') {
    try {
      const ta = document.createElement('textarea')
      ta.value = filename
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      copied = document.execCommand('copy')
      document.body.removeChild(ta)
    } catch {
      copied = false
    }
  }
  if (copied) {
    toast.success(t('diff.pathCopied', { path: filename }))
  } else {
    toast.info(t('diff.pathToast', { path: filename }))
  }
}
</script>

<style scoped>
.diff-sheet-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.45);
  backdrop-filter: blur(4px);
  z-index: 2000;
  display: flex;
  justify-content: flex-end;
  flex-direction: column;
}

.diff-sheet-content {
  background: var(--agent-surface, #ffffff);
  border-radius: 16px 16px 0 0;
  border-top: 1px solid var(--agent-border, #e5e7eb);
  height: 82vh;
  max-height: calc(100dvh - env(safe-area-inset-top, 0px) - 24px);
  display: flex;
  flex-direction: column;
  transition: height 0.22s cubic-bezier(0.16, 1, 0.3, 1);
  box-sizing: border-box;
  overflow: hidden;
  padding-bottom: env(safe-area-inset-bottom, 0px);
}

@media (min-width: 768px) {
  .diff-sheet-content {
    max-width: 1080px;
    margin: 0 auto;
    width: 100%;
    border-left: 1px solid var(--agent-border, #e5e7eb);
    border-right: 1px solid var(--agent-border, #e5e7eb);
    box-shadow: 0 0 40px rgba(0, 0, 0, 0.12);
  }
}

.diff-sheet-content.is-fullscreen {
  height: 100dvh !important;
  max-height: 100dvh !important;
  border-radius: 0 !important;
  padding-top: max(14px, env(safe-area-inset-top, 0px));
}

.diff-sheet-content.is-fullscreen .sheet-drag-handle {
  display: none;
}

.sheet-drag-handle {
  width: 36px;
  height: 4px;
  background: var(--agent-border-strong, #d4d4d8);
  border-radius: 2px;
  margin: 8px auto 4px auto;
  flex-shrink: 0;
}

.codex-diff-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 16px;
  background: var(--agent-surface, #ffffff);
  flex-shrink: 0;
  gap: 8px;
}

.head-spacer {
  min-width: 76px;
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.btn-rollback-all {
  padding: 4px 10px;
  border-radius: 8px;
  border: 1px solid var(--agent-red-border, #fecaca);
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #dc2626);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-rollback-all.is-armed {
  background: #dc2626;
  border-color: #b91c1c;
  color: #ffffff;
}

.btn-rollback-all:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.head-repo-stats {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  flex: 1;
  min-width: 0;
}

.head-repo-title-row {
  display: flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
}

.head-repo-name {
  font-size: 16.5px;
  font-weight: 700;
  color: var(--agent-text, #18181b);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.head-repo-chevron {
  font-size: 14px;
  color: var(--agent-text-muted, #71717a);
}

.head-unstaged-stats {
  font-size: 12px;
  color: var(--agent-text-muted, #71717a);
  font-weight: 500;
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 1px;
}

.unstaged-label {
  color: var(--agent-text-muted, #71717a);
}

.head-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 76px;
  justify-content: flex-end;
  flex-shrink: 0;
}

.btn-diff-head-action {
  background: transparent;
  border: none;
  border-radius: 6px;
  color: var(--agent-text-muted, #71717a);
  width: 32px;
  height: 32px;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  touch-action: manipulation;
}

.btn-diff-head-action:hover,
.btn-diff-head-action:active {
  background: var(--agent-soft, #f4f4f5);
  color: var(--agent-text, #18181b);
}

.head-action-svg {
  width: 19px;
  height: 19px;
}

.codex-segmented-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 16px 10px 16px;
  background: var(--agent-surface, #ffffff);
  flex-shrink: 0;
}

.segmented-track {
  display: flex;
  flex: 1;
  background: var(--agent-soft, #f4f4f5);
  border-radius: 9px;
  padding: 2.5px;
}

.segmented-btn {
  flex: 1;
  padding: 6.5px 0;
  border-radius: 7px;
  background: transparent;
  border: none;
  color: var(--agent-text-muted, #71717a);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.segmented-btn.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #18181b);
  font-weight: 600;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.08);
}

.btn-wrap-toggle {
  height: 31px;
  padding: 0 9px;
  border-radius: 9px;
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-soft, #f4f4f5);
  color: var(--agent-text-secondary, #52525b);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  flex-shrink: 0;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-wrap-toggle.is-active {
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #93c5fd);
  color: var(--agent-blue-text, #2563eb);
}

.file-nav-bar {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  background: var(--agent-soft, #f4f4f5);
  border-radius: 9px;
  padding: 2.5px 4px;
  flex-shrink: 0;
}

.btn-file-nav {
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: none;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #18181b);
  font-size: 16px;
  font-weight: 600;
  line-height: 1;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  touch-action: manipulation;
}

.btn-file-nav:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.file-nav-index {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #475569);
  padding: 0 4px;
}

.codex-diff-body {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  max-width: 100%;
  box-sizing: border-box;
  padding: 0 16px 20px 16px;
  background: var(--agent-surface, #ffffff);
}

.codex-files-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.codex-empty-diff {
  padding: 40px 0;
  text-align: center;
  color: var(--agent-text-quiet, #9ca3af);
  font-size: 13px;
}

.codex-file-card {
  background: var(--agent-soft, #f4f4f5);
  border: 1px solid var(--agent-border, #e4e4e7);
  border-radius: 12px;
  overflow: clip;
  transition: all 0.15s ease;
}

.codex-file-card.is-expanded {
  border-color: var(--agent-border-strong, #d4d4d8);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
}

.codex-file-card.is-current {
  border-color: var(--agent-blue-border, #93c5fd);
}

.file-card-header {
  position: sticky;
  top: 0;
  z-index: 4;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px;
  background: var(--agent-soft, #f4f4f5);
  cursor: pointer;
  touch-action: manipulation;
  user-select: none;
}

.file-card-header:active {
  background: rgba(0, 0, 0, 0.02);
}

.card-header-left {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}

.file-basename {
  font-size: 14.5px;
  font-weight: 700;
  color: var(--agent-text, #18181b);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.file-dirpath {
  font-size: 11.5px;
  color: var(--agent-text-muted, #71717a);
  margin-top: 2px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.card-header-right {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: 10px;
  flex-shrink: 0;
}

.file-stats-badges {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 12.5px;
  font-weight: 600;
}

.btn-file-revert {
  padding: 3px 8px;
  border-radius: 6px;
  border: 1px solid var(--agent-red-border, #fecaca);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-red-text, #dc2626);
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-file-revert.is-armed {
  background: #dc2626;
  border-color: #b91c1c;
  color: #ffffff;
}

.btn-file-revert:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.btn-file-external {
  background: none;
  border: none;
  color: var(--agent-text-muted, #71717a);
  padding: 4px;
  border-radius: 6px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  touch-action: manipulation;
}

.btn-file-external:active {
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
}

.ext-svg {
  width: 15px;
  height: 15px;
}

.file-card-hunks {
  border-top: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-surface, #ffffff);
}

.codex-hunk-box {
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
}

.codex-hunk-box:last-child {
  border-bottom: none;
}

.hunk-header-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  padding: 7px 12px;
  background: var(--agent-canvas, #f8fafc);
  border: none;
  border-top: 1px solid var(--agent-border, #f1f5f9);
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
  cursor: pointer;
  text-align: left;
  touch-action: manipulation;
}

.hunk-header-bar:active {
  background: var(--agent-soft, #f1f5f9);
}

.hunk-bar-left {
  display: flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
}

.hunk-toggle-arrow {
  color: var(--agent-blue-text, #2563eb);
  font-size: 12px;
}

.hunk-summary-text {
  font-size: 11.5px;
  color: var(--agent-text-secondary, #4b5563);
  font-weight: 600;
}

.hunk-section-context {
  font-size: 11px;
  color: var(--agent-text-secondary, #475569);
  background: var(--agent-hover, #e2e8f0);
  padding: 1px 6px;
  border-radius: 4px;
  margin-left: 6px;
  max-width: 180px;
}

.hunk-bar-right {
  display: flex;
  gap: 6px;
  font-size: 11px;
  flex-shrink: 0;
}

.hunk-diff-viewer {
  display: flex;
  width: 100%;
  max-width: 100%;
  background: var(--agent-surface, #ffffff);
  overflow: hidden;
  position: relative;
}

.hunk-diff-viewer.is-wrapped {
  flex-direction: column;
}

.diff-wrapped-row {
  display: flex;
  align-items: stretch;
  width: 100%;
  background: var(--agent-surface, #ffffff);
}

.diff-wrapped-row.line-add {
  background: var(--agent-green-surface, #e6ffec);
}

.diff-wrapped-row.line-del {
  background: var(--agent-red-surface, #ffebe9);
}

.diff-wrapped-gutter {
  width: 72px;
  min-width: 72px;
  max-width: 72px;
  flex-shrink: 0;
  display: flex;
  align-items: flex-start;
  padding: 2px 4px;
  box-sizing: border-box;
  font-size: 10.5px;
  line-height: 18px;
  background: var(--agent-canvas, #f8fafc);
  border-right: 1px solid var(--agent-border, #e5e7eb);
  border-left: 3px solid transparent;
  user-select: none;
}

.diff-wrapped-row.line-add .diff-wrapped-gutter {
  background: var(--agent-green-surface, #dafbe1);
  border-left-color: #22c55e;
}

.diff-wrapped-row.line-del .diff-wrapped-gutter {
  background: var(--agent-red-surface, #ffd7d5);
  border-left-color: #ef4444;
}

.diff-code-row.is-wrapped {
  height: auto;
  min-height: 22px;
  width: auto;
  min-width: 0;
  flex: 1;
  white-space: pre-wrap;
  word-break: break-word;
  overflow-wrap: anywhere;
  padding: 1px 8px;
  line-height: 20px;
}

.hunk-expand-more-bar {
  padding: 8px 12px;
  background: var(--agent-canvas, #f8fafc);
  border-top: 1px dashed var(--agent-border, #e2e8f0);
  text-align: center;
}

.btn-expand-hunk-lines {
  padding: 5px 14px;
  border-radius: 999px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-blue-text, #2563eb);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  touch-action: manipulation;
}

.diff-gutter-col {
  width: 72px;
  min-width: 72px;
  max-width: 72px;
  flex-shrink: 0;
  background: var(--agent-canvas, #f8fafc);
  border-right: 1px solid var(--agent-border, #e5e7eb);
  user-select: none;
  z-index: 2;
  box-shadow: 1px 0 3px rgba(0, 0, 0, 0.04);
}

.diff-gutter-row {
  height: 22px;
  line-height: 22px;
  display: flex;
  align-items: center;
  padding: 0 4px;
  box-sizing: border-box;
  font-size: 10.5px;
  border-left: 3px solid transparent;
  background: var(--agent-canvas, #f8fafc);
}

.num-col {
  width: 27px;
  min-width: 27px;
  text-align: right;
  padding-right: 4px;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 10px;
  display: inline-block;
  box-sizing: border-box;
}

.sign-col {
  width: 14px;
  min-width: 14px;
  text-align: center;
  font-weight: bold;
  display: inline-block;
}

.diff-code-col {
  flex: 1;
  min-width: 0;
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  background: var(--agent-surface, #ffffff);
}

.diff-code-row {
  height: 22px;
  line-height: 22px;
  padding: 0 8px;
  white-space: pre;
  word-break: normal;
  tab-size: 4;
  -moz-tab-size: 4;
  box-sizing: border-box;
  font-size: 11.5px;
  width: max-content;
  min-width: 100%;
  background: var(--agent-surface, #ffffff);
}

.diff-gutter-row.line-add {
  background: var(--agent-green-surface, #dafbe1);
  border-left-color: #2da44e;
}

.diff-gutter-row.line-add .sign-col,
.diff-gutter-row.line-add .num-col.new-col {
  color: var(--agent-green-text, #1a7f37);
  font-weight: bold;
}

.diff-code-row.line-add {
  background: var(--agent-green-surface, #e6ffec);
  color: var(--agent-green-text, #1a7f37);
}

.diff-gutter-row.line-del {
  background: var(--agent-red-surface, #ffdce0);
  border-left-color: #cf222e;
}

.diff-gutter-row.line-del .sign-col,
.diff-gutter-row.line-del .num-col.old-col {
  color: var(--agent-red-text, #cf222e);
  font-weight: bold;
}

.diff-code-row.line-del {
  background: var(--agent-red-surface, #ffebe9);
  color: var(--agent-red-text, #cf222e);
}

:deep(.diff-word-del),
.diff-word-del {
  background: rgba(207, 34, 46, 0.22);
  color: inherit;
  border-radius: 2px;
  padding: 0 2px;
}

:deep(.diff-word-add),
.diff-word-add {
  background: rgba(46, 160, 67, 0.26);
  color: inherit;
  border-radius: 2px;
  padding: 0 2px;
}

.stat-green {
  color: var(--agent-green-text, #16a34a);
}

.stat-red {
  color: var(--agent-red-text, #dc2626);
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.text-truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.codex-all-files-view {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.all-files-header-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 2px;
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
}

.af-count {
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
}

.af-tip {
  font-size: 11px;
  color: var(--agent-text-quiet, #94a3b8);
}

.all-files-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.all-file-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  cursor: pointer;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.all-file-item:hover {
  background: var(--agent-surface, #ffffff);
  border-color: var(--agent-border-strong, #cbd5e1);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.04);
}

.all-file-item:active {
  background: var(--agent-soft, #f1f5f9);
}

.afi-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.afi-icon {
  font-size: 14px;
  flex-shrink: 0;
}

.afi-info {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}

.afi-basename {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--agent-text, #1e293b);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.afi-dirpath {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.afi-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
  margin-left: 10px;
}

.afi-stats {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  font-weight: 600;
}

.afi-chevron {
  color: var(--agent-text-quiet, #a1a1aa);
  font-size: 15px;
  margin-left: 4px;
  font-weight: 600;
  line-height: 1;
}
</style>
