<template>
  <div class="chat-input-bar">
    <!-- 悬浮在输入栏上层外部区域的浮标/贴片槽位 (不占用输入框内部高度、不顶开上方提示文案) -->
    <div v-if="$slots['floating-top']" class="chat-input-floating-top">
      <slot name="floating-top"></slot>
    </div>

    <div class="chat-input-inner">
      <!-- 贴在输入框上方的槽位 (如原生状态提示、仓库选型贴片) -->
      <slot name="top"></slot>

      <!-- 统一的复合输入卡片 (与列表页完全对齐，内部底栏放附件与模型) -->
      <div class="chat-compose-card" :class="{ 'is-focused': isFocused }">
        <!-- 1. Antigravity 风格附件方块预览区 (若有已选文件) -->
        <div v-if="files && files.length > 0" class="attached-media-row">
          <div
            v-for="(file, idx) in files"
            :key="file.id || idx"
            class="media-tile-card"
            :class="{
              'is-uploading': file.status === 'uploading',
              'is-error': file.status === 'error',
              'is-done': file.status === 'done' || !file.status
            }"
            :title="file.status === 'error' ? (file.errorMessage || t('composer.uploadFailedTitle')) : t('composer.previewTileTitle', { name: file.name })"
            @click="handleTileClick(file)"
          >
            <!-- 图片预览 -->
            <img
              v-if="file.previewUrl || file.url || (file.type && file.type.startsWith('image/'))"
              :src="file.previewUrl || file.url"
              class="tile-img"
              :alt="file.name"
            />
            <!-- 文本/日志等非图片文件 -->
            <div v-else class="tile-non-img">
              <span class="non-img-ext font-mono">{{ getFileExt(file.name) }}</span>
              <span class="non-img-icon">📄</span>
            </div>

            <!-- 上传中遮罩与微型 Spinner -->
            <div v-if="file.status === 'uploading'" class="tile-status-overlay uploading" :title="t('composer.uploadingMask')">
              <span class="mini-spinner"></span>
            </div>

            <!-- 上传失败遮罩与重试提示 -->
            <div v-else-if="file.status === 'error'" class="tile-status-overlay error">
              <span class="error-icon">!</span>
              <span class="error-text">{{ t('common.retry') }}</span>
            </div>

            <!-- 右上角圆形删除按钮 -->
            <button
              type="button"
              class="btn-remove-tile"
              :title="t('composer.removeAttachment')"
              @click.stop="handleRemoveFile(idx)"
            >
              <svg viewBox="0 0 16 16" width="10" height="10" fill="currentColor">
                <path d="M4.646 4.646a.5.5 0 0 1 .708 0L8 7.293l2.646-2.647a.5.5 0 0 1 .708.708L8.707 8l2.647 2.646a.5.5 0 0 1-.708.708L8 8.707l-2.646 2.647a.5.5 0 0 1-.708-.708L7.293 8 4.646 5.354a.5.5 0 0 1 0-.708z"/>
              </svg>
            </button>
          </div>
        </div>

        <!-- 2. 2 行高度输入框 (自适应拉高，内容超出自动撑开，附带右上角放大按钮) -->
        <div class="compose-textarea-wrap" :class="{ 'is-expanded': isExpandedMode }">
          <textarea
            ref="textareaRef"
            :value="modelValue"
            rows="2"
            :placeholder="placeholder || (repoName ? t('composer.workOn', { repo: repoName }) : t('composer.workOnCodebase'))"
            class="chat-compose-textarea"
            @focus="isFocused = true"
            @blur="isFocused = false"
            @input="onInput"
            @paste="onPaste"
            @keydown.enter.exact="handleEnterKey"
          ></textarea>

          <!-- 快捷放大/展开按钮 (对齐 OpenAI Codex 原生 ⤢ 展开图标) -->
          <button
            v-if="modelValue.trim().length > 0 || isExpandedMode"
            type="button"
            class="btn-expand-textarea"
            :class="{ 'is-active': isExpandedMode }"
            :title="isExpandedMode ? t('composer.collapseEditor') : t('composer.expandEditor')"
            @click="toggleExpandMode"
          >
            <svg v-if="!isExpandedMode" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <polyline points="15 3 21 3 21 9"></polyline>
              <polyline points="9 21 3 21 3 15"></polyline>
              <line x1="21" y1="3" x2="14" y2="10"></line>
              <line x1="3" y1="21" x2="10" y2="14"></line>
            </svg>
            <svg v-else viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <polyline points="4 14 10 14 10 20"></polyline>
              <polyline points="20 10 14 10 14 4"></polyline>
              <line x1="14" y1="10" x2="21" y2="3"></line>
              <line x1="3" y1="21" x2="10" y2="14"></line>
            </svg>
          </button>
        </div>

        <!-- 语音实时转写预览条 (仅在录音识别中显示) -->
        <div v-if="voice.isListening.value" class="voice-live-strip" role="status" aria-live="polite">
          <span class="voice-live-dot"></span>
          <span class="voice-live-text">
            {{ voice.interimTranscript.value || t('composer.voiceListening') }}
          </span>
          <button type="button" class="voice-live-stop" @click="voice.stop()">{{ t('composer.voiceDone') }}</button>
        </div>

        <!-- 3. 底部操作工具栏 (左侧：加号、模型选择，右侧：Steer、语音、发送/停止按钮) -->
        <div class="compose-bottom-toolbar">
          <div class="toolbar-left">
            <button
              type="button"
              class="btn-compose-attach"
              :title="t('composer.attachFiles')"
              @click="triggerFileInput"
            >
              <span>+</span>
            </button>

            <button
              type="button"
              class="btn-compose-model-pill"
              :title="t('composer.selectEngineModel')"
              @click="$emit('openEngineSelector')"
            >
              <span class="pill-model-text">{{ engineLabel || t('composer.modelPlaceholder') }}</span>
            </button>
          </div>

          <div class="toolbar-right">
            <button
              v-if="canSteer && hasInputContent"
              type="button"
              class="btn-compose-model-pill"
              :disabled="actionSubmitting || blocked"
              @click="$emit('steer')"
            >{{ t('composer.steer') }}</button>
            <div v-if="voice.isSupported.value" class="voice-controls">
              <button
                type="button"
                class="btn-compose-voice-lang"
                :title="t('composer.voiceLangToggleTitle', { lang: voice.voiceLang.value === 'zh-CN' ? t('composer.voiceLangZh') : 'English' })"
                :disabled="blocked"
                @click="voice.toggleVoiceLang()"
              >{{ voice.voiceLang.value === 'zh-CN' ? t('composer.voiceLangZh') : t('composer.voiceLangEn') }}</button>
              <button
                type="button"
                class="btn-compose-voice"
                :class="{ 'is-listening': voice.isListening.value }"
                :title="voice.isListening.value ? t('composer.voiceStop') : t('composer.voiceStartWithLang', { lang: voice.voiceLang.value === 'zh-CN' ? t('composer.voiceLangZh') : 'English' })"
                :aria-pressed="voice.isListening.value"
                :disabled="blocked"
                @click="voice.toggle()"
              >
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M12 1a3 3 0 0 0-3 3v8a3 3 0 0 0 6 0V4a3 3 0 0 0-3-3z"></path>
                  <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
                  <line x1="12" y1="19" x2="12" y2="23"></line>
                  <line x1="8" y1="23" x2="16" y2="23"></line>
                </svg>
              </button>
            </div>
            <!-- 统一动作圆钮: 执行中且无输入时为 [■ 停止]，有输入且上传完毕时为 [↑ 发送/排队]，空闲无输入或图片上传中时为置灰 [↑] -->
            <button
              type="button"
              class="btn-compose-send"
              :class="{
                'is-stop': showStop,
                'is-active': hasInputContent && !actionDisabled,
                'is-uploading': isUploadingFiles,
                'is-disabled': actionDisabled,
                'is-submitting': actionSubmitting
              }"
              :title="actionBtnTitle"
              :disabled="actionDisabled"
              @click="handleActionBtnClick"
            >
              <span v-if="actionSubmitting" class="btn-spinner-icon"></span>
              <!-- 暂停/停止按钮对齐之前版本: 方块 Stop 图标 -->
              <svg v-else-if="showStop" class="stop-rect-svg" viewBox="0 0 24 24" fill="currentColor">
                <rect x="7" y="7" width="10" height="10" rx="2" />
              </svg>
              <svg v-else class="send-arrow-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round">
                <line x1="12" y1="19" x2="12" y2="5"></line>
                <polyline points="5 12 12 5 19 12"></polyline>
              </svg>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 隐藏的文件上传 input -->
    <input
      ref="fileInputRef"
      type="file"
      accept="image/*,text/*,.log,.json,.txt"
      multiple
      style="display: none"
      @change="onFilesSelected"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, nextTick } from 'vue'
import { uploadAgentAsset } from '@agent/api/agent'
import { toast } from '@agent/utils/toast'
import { useVoiceInput } from '@agent/composables/useVoiceInput'
import { t } from '@agent/i18n'

export interface AttachedFile {
  id?: string
  name: string
  size: number
  type: string
  previewUrl?: string
  content?: string
  key?: string
  url?: string
  status?: 'uploading' | 'done' | 'error'
  errorMessage?: string
  rawFile?: File
}

const props = withDefaults(
  defineProps<{
    modelValue: string
    taskId?: string
    repoName?: string
    placeholder?: string
    isTaskRunning: boolean
    actionSubmitting: boolean
    engineLabel: string
    files?: AttachedFile[]
    nativeSession?: boolean
    sendDisabled?: boolean
    stopDisabled?: boolean
    blocked?: boolean
    canSteer?: boolean
  }>(),
  {
    files: () => []
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', val: string): void
  (e: 'send'): void
  (e: 'stop'): void
  (e: 'steer'): void
  (e: 'openEngineSelector'): void
  (e: 'filesAdded', files: AttachedFile[]): void
  (e: 'removeFile', idx: number): void
  (e: 'previewImage', url: string, name?: string): void
}>()

const COLLAPSE_STORAGE_KEY = 'airhelm_detail_strip_collapsed'
const isStripCollapsed = ref(localStorage.getItem(COLLAPSE_STORAGE_KEY) === '1')

function toggleCollapse() {
  isStripCollapsed.value = !isStripCollapsed.value
  try {
    localStorage.setItem(COLLAPSE_STORAGE_KEY, isStripCollapsed.value ? '1' : '0')
  } catch {}
}

const isFocused = ref(false)
const textareaRef = ref<HTMLTextAreaElement | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const isExpandedMode = ref(false)

const voice = useVoiceInput({
  onTranscript: (chunk) => {
    const existing = props.modelValue || ''
    const sep = existing && !/[\s\n]$/.test(existing) ? ' ' : ''
    emit('update:modelValue', `${existing}${sep}${chunk}`)
    nextTick(() => {
      adjustTextareaHeight()
      textareaRef.value?.focus()
    })
  },
  onError: (msg) => {
    if (msg) toast.warning(msg)
  },
})

function adjustTextareaHeight() {
  const el = textareaRef.value
  if (!el) return
  if (isExpandedMode.value) {
    el.style.height = '240px'
    el.style.overflowY = 'auto'
    return
  }
  // 先重置为 auto 以便准确获取最新的真实 scrollHeight
  el.style.height = 'auto'
  const minHeight = 44 // 默认 2 行高度 (line-height 20px * 2 + 4px padding)
  const maxHeight = 220 // 最大自适应撑开高度 (容纳约 10 行，避免遮盖整个视口)
  const scrollH = el.scrollHeight
  if (scrollH <= minHeight) {
    el.style.height = `${minHeight}px`
    el.style.overflowY = 'hidden'
  } else if (scrollH >= maxHeight) {
    el.style.height = `${maxHeight}px`
    el.style.overflowY = 'auto'
  } else {
    el.style.height = `${scrollH}px`
    el.style.overflowY = 'hidden'
  }
}

function toggleExpandMode() {
  isExpandedMode.value = !isExpandedMode.value
  nextTick(() => {
    adjustTextareaHeight()
    textareaRef.value?.focus()
  })
}

const activeUploadingCount = ref(0)

const hasInputContent = computed(() => {
  return props.modelValue.trim().length > 0 || (props.files && props.files.length > 0)
})

const isUploadingFiles = computed(() => {
  if (activeUploadingCount.value > 0) return true
  return Boolean(props.files && props.files.some(f => f.status === 'uploading'))
})

const showStop = computed(() => props.isTaskRunning && !hasInputContent.value && !props.stopDisabled)
const actionDisabled = computed(() => props.actionSubmitting || props.blocked || isUploadingFiles.value ||
  (hasInputContent.value ? props.sendDisabled : !showStop.value))

const actionBtnTitle = computed(() => {
  if (props.actionSubmitting) return t('composer.submitting')
  if (isUploadingFiles.value) return t('composer.uploadingWait')
  if (showStop.value) return t('composer.stopRound')
  if (props.isTaskRunning && hasInputContent.value) return t('composer.queueSend')
  if (hasInputContent.value) return t('composer.sendPrompt')
  return t('composer.enterPrompt')
})

function onInput(e: Event) {
  const target = e.target as HTMLTextAreaElement
  emit('update:modelValue', target.value)
  adjustTextareaHeight()
}

watch(
  () => props.modelValue,
  (val) => {
    if (!val || !val.trim()) {
      isExpandedMode.value = false
    }
    nextTick(() => {
      adjustTextareaHeight()
    })
  }
)

onMounted(() => {
  nextTick(() => {
    adjustTextareaHeight()
  })
})

function handleEnterKey(e: KeyboardEvent) {
  // 中文输入法拼音组词选字时，禁止回车误发
  if (e.isComposing || e.keyCode === 229) {
    return
  }
  e.preventDefault()
  if (isUploadingFiles.value) {
    toast.info(t('composer.uploadingWait'))
    return
  }
  if (hasInputContent.value && !props.actionSubmitting) {
    trySend()
  }
}

function handleActionBtnClick() {
  if (actionDisabled.value) return
  if (showStop.value) {
    emit('stop')
  } else if (hasInputContent.value) {
    if (isUploadingFiles.value) {
      toast.info(t('composer.uploadingWait'))
      return
    }
    trySend()
  }
}

let isSubmittingSend = false

async function trySend() {
  if (isSubmittingSend || actionDisabled.value || !hasInputContent.value) return
  isSubmittingSend = true
  try {
    if (props.files && props.files.length > 0) {
      const hasUploading = props.files.some(f => f.status === 'uploading')
      if (hasUploading) {
        toast.info(t('composer.uploadingWait'))
        const start = Date.now()
        while (props.files.some(f => f.status === 'uploading') && Date.now() - start < 5000) {
          await new Promise(r => setTimeout(r, 200))
        }
      }
      const hasError = props.files.find(f => f.status === 'error')
      if (hasError) {
        toast.warning(t('composer.attachmentUploadError', { name: hasError.name }))
        return
      }
    }
    isExpandedMode.value = false
    emit('send')
    nextTick(() => {
      adjustTextareaHeight()
    })
  } finally {
    setTimeout(() => {
      isSubmittingSend = false
    }, 150)
  }
}

function triggerFileInput() {
  fileInputRef.value?.click()
}

async function onFilesSelected(e: Event) {
  const input = e.target as HTMLInputElement
  if (!input.files || input.files.length === 0) return
  const files = Array.from(input.files)
  input.value = ''
  await processAndAddFiles(files)
}

async function onPaste(e: ClipboardEvent) {
  const items = e.clipboardData?.items
  if (!items || items.length === 0) return

  const imageFiles: File[] = []
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (item.kind === 'file' && item.type.startsWith('image/')) {
      const file = item.getAsFile()
      if (file) {
        imageFiles.push(file)
      }
    }
  }

  if (imageFiles.length > 0) {
    e.preventDefault()
    await processAndAddFiles(imageFiles)
  }
}

async function processAndAddFiles(files: File[]) {
  const newFiles: AttachedFile[] = []
  for (const file of files) {
    const isImage = file.type.startsWith('image/') || /\.(png|jpe?g|gif|webp|bmp|heic|heif)$/i.test(file.name)
    const mimeType = file.type || (/\.png$/i.test(file.name) ? 'image/png' : 'image/jpeg')
    const fileId = `att_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`

    if (isImage) {
      activeUploadingCount.value++
      // 0ms 瞬间创建本地对象 URL 乐观上屏显示
      const previewUrl = URL.createObjectURL(file)
      const item: AttachedFile = reactive({
        id: fileId,
        name: file.name || `screenshot_${Date.now()}.png`,
        size: file.size,
        type: mimeType,
        previewUrl,
        status: 'uploading',
        rawFile: file
      })
      newFiles.push(item)
      // 后台静默并发上传，不阻塞用户操作
      silentUpload(item)
    } else {
      const item: AttachedFile = {
        id: fileId,
        name: file.name,
        size: file.size,
        type: file.type || 'text/plain',
        status: 'done',
        rawFile: file
      }
      if (file.size < 512 * 1024) {
        readFileAsText(file).then(text => {
          item.content = text
        })
      }
      newFiles.push(item)
    }
  }

  if (newFiles.length > 0) {
    emit('filesAdded', newFiles)
  }
}

async function silentUpload(item: AttachedFile) {
  if (!item.rawFile) return
  item.status = 'uploading'
  item.errorMessage = ''
  try {
    const res = await uploadAgentAsset(item.rawFile, props.taskId)
    item.key = res.key
    item.url = res.url || res.previewUrl
    item.previewUrl = res.previewUrl || item.previewUrl
    item.status = 'done'
    if (props.files) {
      const match = props.files.find(f => f.id === item.id)
      if (match) {
        match.key = res.key
        match.url = item.url
        match.previewUrl = item.previewUrl
        match.status = 'done'
      }
    }
  } catch (err: any) {
    console.warn('[silentUpload] 附件上传异常:', err)
    item.status = 'error'
    item.errorMessage = err?.message || t('common.networkError')
    if (props.files) {
      const match = props.files.find(f => f.id === item.id)
      if (match) {
        match.status = 'error'
        match.errorMessage = item.errorMessage
      }
    }
  } finally {
    activeUploadingCount.value = Math.max(0, activeUploadingCount.value - 1)
  }
}

function retryUpload(item: AttachedFile) {
  if (!item.rawFile) return
  silentUpload(item)
}

function handleTileClick(item: AttachedFile) {
  if (item.status === 'error') {
    retryUpload(item)
    return
  }
  const url = item.url || item.previewUrl
  if (url) {
    emit('previewImage', url, item.name)
  }
}

function handleRemoveFile(idx: number) {
  const target = props.files?.[idx]
  if (target?.status === 'uploading') {
    activeUploadingCount.value = Math.max(0, activeUploadingCount.value - 1)
  }
  if (target?.previewUrl && target.previewUrl.startsWith('blob:')) {
    try {
      URL.revokeObjectURL(target.previewUrl)
    } catch {}
  }
  emit('removeFile', idx)
}

function getFileExt(filename: string): string {
  if (!filename) return 'FILE'
  const parts = filename.split('.')
  if (parts.length > 1) {
    return parts.pop()!.slice(0, 4).toUpperCase()
  }
  return 'FILE'
}

function readFileAsText(file: File): Promise<string> {
  return new Promise((resolve) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = () => resolve('')
    reader.readAsText(file)
  })
}

defineExpose({
  focus: () => {
    textareaRef.value?.focus()
  },
  textareaRef
})
</script>

<style scoped>
.chat-input-bar {
  position: sticky;
  bottom: 0;
  left: 0;
  right: 0;
  z-index: 90;
  flex-shrink: 0;
  background: rgba(var(--agent-surface-rgb, 255, 255, 255), 0.94);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  border-top: 1px solid var(--agent-border, #edf2f7);
  padding: 8px 0 calc(8px + env(safe-area-inset-bottom, 0px));
  box-sizing: border-box;
  width: 100%;
}

.chat-input-floating-top {
  position: absolute;
  left: 0;
  right: 0;
  bottom: calc(100% + 10px);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 0 16px;
  box-sizing: border-box;
  pointer-events: none;
  z-index: 95;
}

.chat-input-inner {
  width: 100%;
  max-width: 960px;
  margin: 0 auto;
  padding: 0 16px;
  box-sizing: border-box;
}

/* 复合输入卡片 (与列表页完全对齐，聚焦无双重边框) */
.chat-compose-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 16px;
  padding: 8px 12px 6px;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.04);
  display: flex;
  flex-direction: column;
  gap: 4px;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
  box-sizing: border-box;
  width: 100%;
}

.chat-compose-card:focus-within,
.chat-compose-card.is-focused {
  border-color: #2563eb;
  box-shadow: 0 2px 10px rgba(37, 99, 235, 0.1);
}

/* Antigravity 风格附件方块预览区 */
.attached-media-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 4px 2px 8px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
  margin-bottom: 4px;
}

.media-tile-card {
  position: relative;
  width: 44px;
  height: 44px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-canvas, #f8fafc);
  display: flex;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  flex-shrink: 0;
  cursor: pointer;
  transition: transform 0.15s ease, border-color 0.15s ease, box-shadow 0.15s ease;
  user-select: none;
}

.media-tile-card:hover {
  border-color: var(--agent-border-strong, #cbd5e1);
}

.media-tile-card.is-error {
  border-color: var(--agent-red-border, #f87171);
  background: var(--agent-red-surface, #fef2f2);
  cursor: pointer;
}

.tile-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: 7px;
  display: block;
}

.tile-non-img {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  padding: 2px;
  border-radius: 7px;
}

.non-img-ext {
  font-size: 9px;
  font-weight: 700;
  color: var(--agent-text-secondary, #475569);
  text-transform: uppercase;
  max-width: 38px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.non-img-icon {
  font-size: 14px;
  line-height: 1;
}

/* 上传状态遮罩与微型指示器 */
.tile-status-overlay {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  border-radius: 7px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  z-index: 2;
}

.tile-status-overlay.uploading {
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(1px);
}

.tile-status-overlay.error {
  background: rgba(239, 68, 68, 0.85);
  color: #ffffff;
  gap: 1px;
}

.mini-spinner {
  width: 16px;
  height: 16px;
  border: 2px solid rgba(255, 255, 255, 0.35);
  border-top-color: #ffffff;
  border-radius: 50%;
  animation: tile-spin 0.75s linear infinite;
}

@keyframes tile-spin {
  to {
    transform: rotate(360deg);
  }
}

.error-icon {
  font-size: 12px;
  font-weight: 900;
  line-height: 1;
}

.error-text {
  font-size: 8px;
  font-weight: 600;
  line-height: 1;
}

/* Antigravity 风格右上角圆形删除按钮 */
.btn-remove-tile {
  position: absolute;
  top: -5px;
  right: -5px;
  width: 17px;
  height: 17px;
  border-radius: 50%;
  background: rgba(30, 41, 59, 0.88);
  color: #ffffff;
  border: 1.5px solid #ffffff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  padding: 0;
  z-index: 3;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.2);
  transition: background 0.15s ease, transform 0.15s ease;
}

.btn-remove-tile:hover {
  background: #ef4444;
  transform: scale(1.1);
}

/* 2行舒适文本输入框 (绝对杜绝双重边框，支持自适应拉高与右上角展开按钮) */
.compose-textarea-wrap {
  width: 100%;
  position: relative;
  display: flex;
  align-items: flex-start;
}

.chat-compose-textarea {
  width: 100%;
  border: none !important;
  outline: none !important;
  box-shadow: none !important;
  background: transparent;
  font-size: 14.5px;
  line-height: 20px;
  min-height: 44px;
  height: 44px;
  max-height: 220px;
  resize: none;
  padding: 2px 26px 2px 0;
  color: var(--agent-text, #0f172a);
  box-sizing: border-box;
  font-family: inherit;
  -webkit-tap-highlight-color: transparent;
  -webkit-appearance: none;
  overflow-y: hidden;
  transition: height 0.12s ease;
}

.chat-compose-textarea:focus,
.chat-compose-textarea:focus-visible {
  border: none !important;
  outline: none !important;
  outline-offset: 0 !important;
  box-shadow: none !important;
}

.chat-compose-textarea::placeholder {
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 13.5px;
}

/* 右上角放大/收起小按钮 (对齐 OpenAI Codex 原生 ⤢ 展开图标) */
.btn-expand-textarea {
  position: absolute;
  top: 2px;
  right: 0;
  width: 22px;
  height: 22px;
  border-radius: 4px;
  border: none;
  background: transparent;
  color: var(--agent-text-quiet, #94a3b8);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  padding: 0;
  transition: all 0.15s ease;
  z-index: 2;
}

.btn-expand-textarea:hover,
.btn-expand-textarea.is-active {
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
}

/* 底部操作工具栏 */
.compose-bottom-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 4px;
  border-top: 1px solid var(--agent-border, #f8fafc);
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
}

.btn-compose-attach {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
  color: var(--agent-text-secondary, #475569);
  font-size: 16px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  touch-action: manipulation;
  transition: all 0.15s ease;
}
.btn-compose-attach:hover {
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-text, #0f172a);
}

.voice-controls {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.btn-compose-voice-lang {
  height: 24px;
  padding: 0 7px;
  border-radius: 999px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  color: var(--agent-text-secondary, #475569);
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-compose-voice-lang:hover:not(:disabled) {
  background: var(--agent-soft, #f1f5f9);
  border-color: var(--agent-border-strong, #cbd5e1);
  color: var(--agent-text, #0f172a);
}

.btn-compose-voice-lang:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.btn-compose-voice {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
  color: var(--agent-text-secondary, #475569);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  touch-action: manipulation;
  transition: all 0.15s ease;
}
.btn-compose-voice:hover:not(:disabled) {
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-text, #0f172a);
}
.btn-compose-voice:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.btn-compose-voice.is-listening {
  background: #fee2e2;
  border-color: #ef4444;
  color: #dc2626;
  animation: voice-pulse 1.2s ease-in-out infinite;
}

.voice-live-strip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 10px;
  border-radius: 10px;
  background: rgba(239, 68, 68, 0.08);
  border: 1px solid rgba(239, 68, 68, 0.22);
  font-size: 12px;
  color: var(--agent-text, #0f172a);
}
.voice-live-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #ef4444;
  flex-shrink: 0;
  animation: voice-pulse 1s ease-in-out infinite;
}
.voice-live-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--agent-text-secondary, #334155);
}
.voice-live-stop {
  border: none;
  background: #ef4444;
  color: #ffffff;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  cursor: pointer;
  flex-shrink: 0;
}
@keyframes voice-pulse {
  0%, 100% { box-shadow: 0 0 0 0 rgba(239, 68, 68, 0.35); }
  50% { box-shadow: 0 0 0 5px rgba(239, 68, 68, 0); }
}

/* 模型引擎切换胶囊 (居于底部) */
.btn-compose-model-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 6px;
  font-size: 11px;
  color: var(--agent-text-secondary, #334155);
  cursor: pointer;
  touch-action: manipulation;
  transition: all 0.15s ease;
  white-space: nowrap;
  max-width: 100%;
  min-width: 0;
  flex-shrink: 1;
  line-height: 1.2;
}
.btn-compose-model-pill:hover {
  background: var(--agent-soft, #f1f5f9);
  border-color: var(--agent-border-strong, #cbd5e1);
}
.pill-robot-icon {
  font-size: 11px;
  flex-shrink: 0;
}
.pill-model-text {
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.pill-arrow {
  font-size: 9px;
  color: var(--agent-text-quiet, #94a3b8);
  flex-shrink: 0;
}

/* 右侧操作圆钮 */
.toolbar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.btn-compose-send {
  width: 30px;
  height: 30px;
  border-radius: 50%;
  border: none;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-text-quiet, #94a3b8);
  touch-action: manipulation;
  transition: all 0.15s ease;
}

.btn-compose-send:disabled,
.btn-compose-send.is-uploading,
.btn-compose-send.is-disabled {
  background: var(--agent-soft, #f1f5f9) !important;
  color: #cbd5e1 !important;
  cursor: not-allowed !important;
  box-shadow: none !important;
  opacity: 0.65;
}

.btn-compose-send.is-active {
  background: #2563eb;
  color: #ffffff;
  box-shadow: 0 2px 6px rgba(37, 99, 235, 0.3);
}
.btn-compose-send.is-active:hover {
  background: #1d4ed8;
}

/* 暂停/停止态对齐之前版本: 深黑/深色底 + 白色圆角停止方块 */
.btn-compose-send.is-stop {
  background: #0f172a !important;
  color: #ffffff !important;
  box-shadow: 0 2px 6px rgba(15, 23, 42, 0.3) !important;
  cursor: pointer !important;
}
.btn-compose-send.is-stop:active {
  background: #1e293b !important;
  transform: scale(0.92);
}

.stop-rect-svg {
  width: 12px;
  height: 12px;
}

.send-arrow-svg {
  width: 14px;
  height: 14px;
}

.btn-spinner-icon {
  width: 13px;
  height: 13px;
  border: 2px solid rgba(255, 255, 255, 0.4);
  border-top-color: #ffffff;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
</style>
