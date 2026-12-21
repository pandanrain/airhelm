<template>
  <transition name="cp-fade">
    <div
      v-if="modelValue"
      class="cp-mask"
      @click="!submitting && close()"
      @keydown.esc.prevent="!submitting && close()"
    >
      <section
        class="cp-dialog"
        :class="{ 'is-browsing': browsingPath }"
        role="dialog"
        aria-modal="true"
        :aria-label="t('project.title')"
        @click.stop
      >
        <header class="cp-header">
          <h2 class="cp-title">{{ t('project.title') }}</h2>
          <button
            type="button"
            class="cp-close-btn"
            aria-label="Close"
            :disabled="submitting"
            @click="close"
          >
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <line x1="18" y1="6" x2="6" y2="18" />
              <line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </header>

        <form class="cp-form" @submit.prevent="handleSubmit">
          <!-- Project name input with folder icon + divider (Codex style) -->
          <div class="cp-name-box" :class="{ 'is-focused': nameFocused }">
            <span class="cp-name-icon" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
              </svg>
            </span>
            <input
              ref="nameInputRef"
              v-model="projectName"
              type="text"
              class="cp-name-input"
              :placeholder="t('project.namePlaceholder')"
              autocomplete="off"
              spellcheck="false"
              maxlength="64"
              :disabled="submitting"
              @focus="nameFocused = true"
              @blur="nameFocused = false"
            />
          </div>

          <!-- Source folders section -->
          <div class="cp-section">
            <div class="cp-section-label">{{ t('project.sourceFolders') }}</div>

            <div
              class="cp-folder-card"
              :class="{
                'has-folder': !!addedPath && !editingPath && !browsingPath,
                'is-browsing': browsingPath,
              }"
            >
              <!-- State 1: Empty prompt (Codex style) -->
              <div v-if="!addedPath && !editingPath && !browsingPath" class="cp-folder-empty">
                <div class="cp-folder-device-line">
                  <span class="cp-folder-muted">{{ t('project.addFolderOn') }}</span>
                  <template v-if="selectableDevices.length > 1 && !lockDevice">
                    <select
                      v-model="targetDeviceId"
                      class="cp-device-inline-select"
                      aria-label="Target device"
                      :disabled="submitting"
                    >
                      <option
                        v-for="dev in selectableDevices"
                        :key="dev.deviceId"
                        :value="dev.deviceId"
                      >
                        {{ formatDeviceLabel(dev) }}
                      </option>
                    </select>
                  </template>
                  <strong v-else class="cp-device-inline-name">{{ currentDeviceLabel }}</strong>
                </div>

                <button
                  type="button"
                  class="cp-add-folder-pill"
                  :disabled="submitting"
                  @click="openFolderBrowser()"
                >
                  <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M12 10v6" />
                    <path d="M9 13h6" />
                    <path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z" />
                  </svg>
                  <span>{{ t('project.addBtn') }}</span>
                </button>
              </div>

              <!-- State 2: Remote Folder Browser -->
              <div v-else-if="browsingPath" class="cp-browser">
                <div class="cp-browser-head">
                  <div class="cp-browser-title-row">
                    <span class="cp-folder-muted">{{ t('project.browseOnDevice', { device: currentDeviceLabel }) }}</span>
                    <div class="cp-browser-head-actions">
                      <button
                        v-if="browseWorkspaceRoot"
                        type="button"
                        class="cp-browser-chip"
                        :class="{ 'is-active': browseCurrentPath === browseWorkspaceRoot }"
                        :disabled="browseLoading"
                        @click="loadBrowseDir(browseWorkspaceRoot)"
                      >
                        {{ t('browser.workspace') }}
                      </button>
                      <button
                        v-if="browseHome && browseHome !== browseWorkspaceRoot"
                        type="button"
                        class="cp-browser-chip"
                        :class="{ 'is-active': browseCurrentPath === browseHome }"
                        :disabled="browseLoading"
                        @click="loadBrowseDir(browseHome)"
                      >
                        {{ t('browser.home') }}
                      </button>
                      <button
                        type="button"
                        class="cp-browser-chip"
                        :disabled="browseLoading"
                        @click="switchToManualInput"
                      >
                        {{ t('project.manualPath') }}
                      </button>
                    </div>
                  </div>

                  <!-- Breadcrumb + Up button -->
                  <div class="cp-browser-nav">
                    <button
                      type="button"
                      class="cp-browser-up-btn"
                      :aria-label="t('browser.upAria')"
                      :disabled="browseLoading || !browseParent"
                      @click="browseParent && loadBrowseDir(browseParent)"
                    >
                      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="m15 18-6-6 6-6" />
                      </svg>
                      <span>{{ t('browser.up') }}</span>
                    </button>

                    <div class="cp-breadcrumbs" :title="browseCurrentPath">
                      <template v-for="(seg, idx) in pathBreadcrumbs" :key="seg.path">
                        <span v-if="idx > 0" class="cp-crumb-sep">/</span>
                        <button
                          type="button"
                          class="cp-crumb-btn"
                          :class="{ 'is-current': idx === pathBreadcrumbs.length - 1 }"
                          :disabled="browseLoading || idx === pathBreadcrumbs.length - 1"
                          @click="loadBrowseDir(seg.path)"
                        >
                          {{ seg.label }}
                        </button>
                      </template>
                    </div>
                  </div>
                </div>

                <!-- Directory entries list -->
                <div class="cp-browser-list" role="listbox" aria-label="Folders">
                  <div v-if="browseLoading" class="cp-browser-state">
                    {{ t('browser.loading') }}
                  </div>
                  <div v-else-if="browseEntries.length === 0" class="cp-browser-state">
                    {{ t('browser.empty') }}
                  </div>
                  <div
                    v-else
                    v-for="entry in browseEntries"
                    :key="entry.path"
                    class="cp-browser-row"
                    role="option"
                    @click="loadBrowseDir(entry.path)"
                  >
                    <span class="cp-browser-row-main">
                      <svg class="cp-browser-folder-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                        <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
                      </svg>
                      <span class="cp-browser-row-name">{{ entry.name }}</span>
                      <span v-if="entry.isGit" class="cp-git-badge">Git</span>
                    </span>
                    <button
                      type="button"
                      class="cp-browser-pick-btn"
                      @click.stop="selectBrowsedPath(entry.path)"
                    >
                      {{ t('browser.select') }}
                    </button>
                  </div>
                </div>

                <div class="cp-browser-foot">
                  <button
                    type="button"
                    class="cp-path-cancel-btn"
                    :disabled="submitting"
                    @click="cancelBrowsing"
                  >
                    {{ t('project.cancel') }}
                  </button>
                  <button
                    type="button"
                    class="cp-path-confirm-btn"
                    :disabled="browseLoading || !browseCurrentPath"
                    @click="selectBrowsedPath(browseCurrentPath)"
                  >
                    {{ t('browser.selectCurrent') }}
                  </button>
                </div>
              </div>

              <!-- State 3: Inline manual path editor -->
              <div v-else-if="editingPath" class="cp-folder-editor">
                <div class="cp-folder-editor-head">
                  <span class="cp-folder-muted">{{ t('project.folderOn', { device: currentDeviceLabel }) }}</span>
                  <button
                    type="button"
                    class="cp-browser-chip"
                    :disabled="submitting"
                    @click="openFolderBrowser(pathDraft.trim() || addedPath || undefined)"
                  >
                    {{ t('project.browseDir') }}
                  </button>
                </div>
                <p v-if="browseNotice" class="cp-browse-notice">{{ browseNotice }}</p>
                <div class="cp-path-input-row">
                  <input
                    ref="pathInputRef"
                    v-model="pathDraft"
                    type="text"
                    class="cp-path-input"
                    placeholder="e.g. ~/workspace/my-app"
                    autocomplete="off"
                    spellcheck="false"
                    maxlength="512"
                    :disabled="submitting"
                    @keydown.enter.prevent="confirmPathDraft"
                  />
                  <button
                    type="button"
                    class="cp-path-confirm-btn"
                    :disabled="submitting || !pathDraft.trim()"
                    @click="confirmPathDraft"
                  >
                    {{ t('project.confirm') }}
                  </button>
                  <button
                    type="button"
                    class="cp-path-cancel-btn"
                    :disabled="submitting"
                    @click="cancelPathDraft"
                  >
                    {{ t('project.cancel') }}
                  </button>
                </div>
                <p class="cp-folder-hint">
                  {{ t('project.pathHint') }}
                </p>
              </div>

              <!-- State 4: Folder added preview -->
              <div v-else class="cp-folder-added">
                <div class="cp-folder-item">
                  <svg class="cp-folder-item-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
                  </svg>
                  <div class="cp-folder-item-meta">
                    <span class="cp-folder-item-path">{{ addedPath }}</span>
                    <span class="cp-folder-item-device">{{ currentDeviceLabel }}</span>
                  </div>
                  <div class="cp-folder-item-actions">
                    <button
                      type="button"
                      class="cp-folder-mini-btn"
                      :disabled="submitting"
                      @click="openFolderBrowser(addedPath)"
                    >
                      {{ t('project.change') }}
                    </button>
                    <button
                      type="button"
                      class="cp-folder-mini-btn is-remove"
                      aria-label="Remove folder"
                      :disabled="submitting"
                      @click="removeAddedPath"
                    >
                      ×
                    </button>
                  </div>
                </div>
              </div>
            </div>

            <p v-if="!addedPath && !editingPath && !browsingPath" class="cp-default-hint">
              {{ t('project.defaultHint', { device: currentDeviceLabel }) }}
            </p>
          </div>

          <p v-if="errorMsg" role="alert" class="cp-error">{{ errorMsg }}</p>

          <footer class="cp-footer">
            <button
              type="button"
              class="cp-btn-cancel"
              :disabled="submitting"
              @click="close"
            >
              {{ t('project.cancel') }}
            </button>
            <button
              type="submit"
              class="cp-btn-submit"
              :disabled="submitting || !projectName.trim()"
            >
              {{ submitting ? t('project.creating') : t('project.create') }}
            </button>
          </footer>
        </form>
      </section>
    </div>
  </transition>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import {
  browseAgentDirs,
  initAgentProject,
  type BrowseDirEntry,
  type PairedDeviceInfo,
} from '@agent/api/agent'
import { deviceDisplayName } from '@agent/stores/agentAuth'
import { t } from '@agent/i18n'

const props = withDefaults(defineProps<{
  modelValue: boolean
  deviceId?: string
  devices?: PairedDeviceInfo[]
  lockDevice?: boolean
}>(), {
  deviceId: '',
  devices: () => [],
  lockDevice: false,
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'created', payload: { project: string; path?: string; deviceId: string; projects?: string[] }): void
}>()

const projectName = ref('')
const addedPath = ref('')
const pathDraft = ref('')
const editingPath = ref(false)
const browsingPath = ref(false)
const browseLoading = ref(false)
const browseNotice = ref('')
const browseCurrentPath = ref('')
const browseParent = ref('')
const browseHome = ref('')
const browseWorkspaceRoot = ref('')
const browseEntries = ref<BrowseDirEntry[]>([])

const nameFocused = ref(false)
const submitting = ref(false)
const errorMsg = ref('')
const targetDeviceId = ref('')

let browseReqSeq = 0

const nameInputRef = ref<HTMLInputElement | null>(null)
const pathInputRef = ref<HTMLInputElement | null>(null)

const selectableDevices = computed(() =>
  (props.devices || []).filter((d) => !d.grant || d.grant.role !== 'share')
)

const currentDevice = computed(() => {
  const id = targetDeviceId.value || props.deviceId
  return selectableDevices.value.find((d) => d.deviceId === id) || selectableDevices.value[0] || null
})

function formatDeviceLabel(dev: PairedDeviceInfo): string {
  const label = deviceDisplayName(dev)
  return dev.online ? label : `${label} (${t('common.offline')})`
}

const currentDeviceLabel = computed(() => {
  if (currentDevice.value) return deviceDisplayName(currentDevice.value)
  return t('common.currentDevice')
})

const effectiveDeviceId = computed(() => {
  return (props.lockDevice ? props.deviceId : targetDeviceId.value) || props.deviceId || undefined
})

const pathBreadcrumbs = computed(() => {
  const p = browseCurrentPath.value
  if (!p) return []
  const normalized = p.replace(/\\/g, '/')
  if (normalized === '/') {
    return [{ label: '/', path: '/' }]
  }
  const parts = normalized.split('/').filter(Boolean)
  const crumbs: { label: string; path: string }[] = []
  if (normalized.startsWith('/')) {
    crumbs.push({ label: '/', path: '/' })
    let acc = ''
    for (const part of parts) {
      acc += '/' + part
      crumbs.push({ label: part, path: acc })
    }
  } else {
    let acc = ''
    for (let i = 0; i < parts.length; i++) {
      acc = i === 0 ? parts[i] : `${acc}/${parts[i]}`
      crumbs.push({ label: parts[i], path: acc })
    }
  }
  return crumbs
})

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    projectName.value = ''
    addedPath.value = ''
    pathDraft.value = ''
    editingPath.value = false
    browsingPath.value = false
    browseLoading.value = false
    browseNotice.value = ''
    browseCurrentPath.value = ''
    browseParent.value = ''
    browseHome.value = ''
    browseWorkspaceRoot.value = ''
    browseEntries.value = []
    errorMsg.value = ''
    targetDeviceId.value = props.deviceId || selectableDevices.value[0]?.deviceId || ''
    nextTick(() => {
      nameInputRef.value?.focus()
    })
  }
)

watch(
  () => props.deviceId,
  (nextId) => {
    if (props.modelValue && nextId && props.lockDevice) {
      targetDeviceId.value = nextId
    }
  }
)

function close() {
  if (submitting.value) return
  emit('update:modelValue', false)
}

function autoFillProjectNameFromPath(path: string) {
  if (projectName.value.trim()) return
  const trimmedSlash = path.replace(/[\\/]+$/, '')
  const base = trimmedSlash.split(/[\\/]/).pop() || ''
  if (base && /^[a-zA-Z0-9_.\-]+$/.test(base) && base !== '.' && base !== '..') {
    projectName.value = base
  }
}

async function openFolderBrowser(initialPath?: string) {
  errorMsg.value = ''
  browseNotice.value = ''
  editingPath.value = false
  browsingPath.value = true
  await loadBrowseDir(initialPath || addedPath.value || '')
}

async function loadBrowseDir(path?: string) {
  const seq = ++browseReqSeq
  browseLoading.value = true
  errorMsg.value = ''
  try {
    const res = await browseAgentDirs(effectiveDeviceId.value, path || undefined)
    if (seq !== browseReqSeq) return
    browseCurrentPath.value = res.path || ''
    browseParent.value = res.parent || ''
    browseHome.value = res.home || ''
    browseWorkspaceRoot.value = res.workspaceRoot || ''
    browseEntries.value = Array.isArray(res.entries) ? res.entries : []
  } catch (err: any) {
    if (seq !== browseReqSeq) return
    const msg = err?.message || t('project.browseFailed')
    browsingPath.value = false
    editingPath.value = true
    pathDraft.value = path || addedPath.value || ''
    browseNotice.value = t('project.browseSwitchedManual', { msg })
    nextTick(() => {
      pathInputRef.value?.focus()
    })
  } finally {
    if (seq === browseReqSeq) {
      browseLoading.value = false
    }
  }
}

function selectBrowsedPath(path: string) {
  const cleaned = path.trim()
  if (!cleaned) return
  addedPath.value = cleaned
  pathDraft.value = cleaned
  browsingPath.value = false
  editingPath.value = false
  browseNotice.value = ''
  autoFillProjectNameFromPath(cleaned)
}

function cancelBrowsing() {
  browseReqSeq++
  browsingPath.value = false
  browseLoading.value = false
}

function switchToManualInput() {
  browseReqSeq++
  browsingPath.value = false
  browseLoading.value = false
  browseNotice.value = ''
  pathDraft.value = browseCurrentPath.value || addedPath.value
  editingPath.value = true
  nextTick(() => {
    pathInputRef.value?.focus()
  })
}

function confirmPathDraft() {
  const cleaned = pathDraft.value.trim()
  if (!cleaned) return
  addedPath.value = cleaned
  editingPath.value = false
  browseNotice.value = ''
  autoFillProjectNameFromPath(cleaned)
}

function cancelPathDraft() {
  pathDraft.value = addedPath.value
  editingPath.value = false
  browseNotice.value = ''
}

function removeAddedPath() {
  addedPath.value = ''
  pathDraft.value = ''
  editingPath.value = false
  browsingPath.value = false
  browseNotice.value = ''
}

async function handleSubmit() {
  const name = projectName.value.trim()
  if (!name || submitting.value) return
  if (!/^[a-zA-Z0-9_.\-]+$/.test(name) || name === '.' || name === '..' || name.includes('..')) {
    errorMsg.value = t('project.invalidName')
    return
  }

  const resolvedPath = (
    editingPath.value
      ? pathDraft.value
      : browsingPath.value
        ? browseCurrentPath.value
        : addedPath.value
  ).trim()
  if (resolvedPath.length > 512 || /[\r\n\t\0]/.test(resolvedPath)) {
    errorMsg.value = t('project.invalidPath')
    return
  }

  submitting.value = true
  errorMsg.value = ''
  try {
    const devId = effectiveDeviceId.value
    const res = await initAgentProject(name, devId, resolvedPath || undefined)
    emit('created', {
      project: res?.project || name,
      path: res?.path || resolvedPath || undefined,
      deviceId: res?.deviceId || devId || '',
      projects: Array.isArray(res?.projects) ? res.projects : undefined,
    })
    emit('update:modelValue', false)
  } catch (err: any) {
    errorMsg.value = err?.message || t('project.createFailed')
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.cp-mask {
  position: fixed;
  inset: 0;
  z-index: 120;
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(6px);
  -webkit-backdrop-filter: blur(6px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.cp-dialog {
  width: min(500px, 100%);
  max-height: calc(100dvh - 32px);
  overflow-y: auto;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 22px;
  box-shadow: 0 24px 60px rgba(15, 23, 42, 0.22);
  padding: 22px 24px 20px;
  box-sizing: border-box;
  transition: width 0.18s ease;
}

.cp-dialog.is-browsing {
  width: min(560px, 100%);
}

.cp-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.cp-title {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
  letter-spacing: -0.02em;
  color: var(--agent-text, #111827);
}

.cp-close-btn {
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 999px;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  display: grid;
  place-items: center;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.cp-close-btn:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.cp-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.cp-name-box {
  display: flex;
  align-items: stretch;
  border: 1.5px solid var(--agent-border-strong, #d1d5db);
  border-radius: 12px;
  background: var(--agent-surface, #ffffff);
  overflow: hidden;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.cp-name-box.is-focused {
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.14);
}

.cp-name-icon {
  width: 44px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  color: var(--agent-text-secondary, #374151);
  border-right: 1px solid var(--agent-border, #e5e7eb);
}

.cp-name-input {
  flex: 1;
  min-width: 0;
  height: 44px;
  border: none;
  background: transparent;
  color: var(--agent-text, #111827);
  font-size: 15px;
  padding: 0 13px;
  outline: none;
}

.cp-name-input::placeholder {
  color: var(--agent-text-quiet, #9ca3af);
}

.cp-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.cp-section-label {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--agent-text, #111827);
}

.cp-folder-card {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  background: var(--agent-canvas, #fafafa);
  min-height: 126px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  box-sizing: border-box;
}

.cp-folder-card.has-folder {
  min-height: 74px;
  padding: 12px 14px;
}

.cp-folder-card.is-browsing {
  min-height: 260px;
  padding: 12px;
  justify-content: flex-start;
}

.cp-folder-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  text-align: center;
}

.cp-folder-device-line {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-wrap: wrap;
  gap: 5px;
  font-size: 14px;
}

.cp-folder-muted {
  color: var(--agent-text-muted, #6b7280);
}

.cp-device-inline-name {
  font-weight: 600;
  color: var(--agent-text, #111827);
}

.cp-device-inline-select {
  -webkit-appearance: none;
  appearance: none;
  border: none;
  background-color: transparent;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='13' height='13' viewBox='0 0 24 24' fill='none' stroke='%236b7280' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 2px center;
  padding: 2px 18px 2px 4px;
  font-size: 14px;
  font-weight: 600;
  color: var(--agent-text, #111827);
  cursor: pointer;
  outline: none;
  max-width: 240px;
  text-overflow: ellipsis;
}

.cp-add-folder-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 15px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
  font-size: 13.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.cp-add-folder-pill:hover {
  background: var(--agent-border, #e5e7eb);
}

/* Remote Folder Browser */
.cp-browser {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}

.cp-browser-head {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.cp-browser-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12.5px;
}

.cp-browser-head-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.cp-browser-chip {
  height: 24px;
  padding: 0 9px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.cp-browser-chip:hover:not(:disabled) {
  background: var(--agent-soft, #f3f4f6);
}

.cp-browser-chip.is-active {
  border-color: #2563eb;
  color: #2563eb;
  background: rgba(37, 99, 235, 0.08);
}

.cp-browser-nav {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.cp-browser-up-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 28px;
  padding: 0 8px 0 6px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  flex-shrink: 0;
}

.cp-browser-up-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.cp-breadcrumbs {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
  overflow-x: auto;
  white-space: nowrap;
  padding: 3px 8px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-surface, #ffffff);
  font-size: 12px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.cp-crumb-sep {
  color: var(--agent-text-quiet, #9ca3af);
  user-select: none;
}

.cp-crumb-btn {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-family: inherit;
  font-size: inherit;
  padding: 1px 3px;
  border-radius: 4px;
  cursor: pointer;
}

.cp-crumb-btn:hover:not(:disabled) {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.cp-crumb-btn.is-current {
  color: var(--agent-text, #111827);
  font-weight: 600;
  cursor: default;
}

.cp-browser-list {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  max-height: 220px;
  min-height: 128px;
  overflow-y: auto;
}

.cp-browser-state {
  padding: 36px 12px;
  text-align: center;
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
}

.cp-browser-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  cursor: pointer;
  border-bottom: 1px solid var(--agent-border-subtle, rgba(229, 231, 235, 0.55));
  transition: background-color 0.12s ease;
}

.cp-browser-row:last-child {
  border-bottom: none;
}

.cp-browser-row:hover {
  background: var(--agent-soft, #f3f4f6);
}

.cp-browser-row-main {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.cp-browser-folder-icon {
  flex-shrink: 0;
  color: #3b82f6;
}

.cp-browser-row-name {
  font-size: 13px;
  color: var(--agent-text, #111827);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cp-git-badge {
  flex-shrink: 0;
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1;
  padding: 3px 6px;
  border-radius: 999px;
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}

.cp-browser-pick-btn {
  flex-shrink: 0;
  height: 24px;
  padding: 0 9px;
  border-radius: 6px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
}

.cp-browser-pick-btn:hover {
  border-color: #2563eb;
  color: #2563eb;
  background: rgba(37, 99, 235, 0.06);
}

.cp-browser-foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.cp-folder-editor {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.cp-folder-editor-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12.5px;
}

.cp-browse-notice {
  margin: 0;
  font-size: 12px;
  line-height: 1.4;
  color: #b45309;
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.25);
  border-radius: 8px;
  padding: 6px 9px;
}

.cp-path-input-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.cp-path-input {
  flex: 1;
  min-width: 0;
  height: 36px;
  border: 1px solid var(--agent-border-strong, #d1d5db);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  font-size: 13px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  padding: 0 10px;
  outline: none;
}

.cp-path-input:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.12);
}

.cp-path-confirm-btn,
.cp-path-cancel-btn {
  height: 34px;
  padding: 0 12px;
  border-radius: 10px;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.cp-path-confirm-btn {
  border: none;
  background: #111827;
  color: #ffffff;
}

.cp-path-confirm-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.cp-path-cancel-btn {
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-muted, #6b7280);
}

.cp-folder-hint,
.cp-default-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.45;
  color: var(--agent-text-muted, #6b7280);
}

.cp-folder-added {
  width: 100%;
}

.cp-folder-item {
  display: flex;
  align-items: center;
  gap: 10px;
}

.cp-folder-item-icon {
  flex-shrink: 0;
  color: var(--agent-text-secondary, #374151);
}

.cp-folder-item-meta {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.cp-folder-item-path {
  font-size: 13px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: var(--agent-text, #111827);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cp-folder-item-device {
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
}

.cp-folder-item-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.cp-folder-mini-btn {
  height: 28px;
  padding: 0 9px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  font-size: 12px;
  cursor: pointer;
}

.cp-folder-mini-btn.is-remove {
  width: 28px;
  padding: 0;
  font-size: 15px;
  color: var(--agent-text-muted, #6b7280);
}

.cp-folder-mini-btn.is-remove:hover {
  color: #dc2626;
  border-color: #fca5a5;
}

.cp-error {
  margin: 0;
  font-size: 12.5px;
  color: var(--agent-red-text, #dc2626);
  background: rgba(239, 68, 68, 0.08);
  border: 1px solid rgba(239, 68, 68, 0.25);
  border-radius: 10px;
  padding: 8px 12px;
}

.cp-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  margin-top: 4px;
}

.cp-btn-cancel {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-size: 14px;
  font-weight: 500;
  padding: 9px 14px;
  border-radius: 12px;
  cursor: pointer;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.cp-btn-cancel:hover {
  color: var(--agent-text, #111827);
  background: var(--agent-soft, #f3f4f6);
}

.cp-btn-submit {
  border: none;
  background: #111827;
  color: #ffffff;
  font-size: 14px;
  font-weight: 600;
  padding: 10px 20px;
  border-radius: 12px;
  cursor: pointer;
  transition: opacity 0.15s ease, transform 0.1s ease;
}

.cp-btn-submit:hover:not(:disabled) {
  opacity: 0.92;
}

.cp-btn-submit:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

:global([data-agent-theme='dark']) .cp-btn-submit,
:global([data-agent-theme='dark']) .cp-path-confirm-btn {
  background: #f8fafc;
  color: #0f172a;
}

:global([data-agent-theme='dark']) .cp-name-box.is-focused {
  border-color: #60a5fa;
  box-shadow: 0 0 0 3px rgba(96, 165, 250, 0.18);
}

:global([data-agent-theme='dark']) .cp-git-badge {
  background: rgba(16, 185, 129, 0.18);
  color: #34d399;
}

:global([data-agent-theme='dark']) .cp-browse-notice {
  color: #fbbf24;
  background: rgba(245, 158, 11, 0.14);
  border-color: rgba(245, 158, 11, 0.3);
}

.cp-fade-enter-active,
.cp-fade-leave-active {
  transition: opacity 0.18s ease;
}

.cp-fade-enter-active .cp-dialog,
.cp-fade-leave-active .cp-dialog {
  transition: transform 0.2s cubic-bezier(0.22, 1, 0.36, 1), opacity 0.18s ease;
}

.cp-fade-enter-from,
.cp-fade-leave-to {
  opacity: 0;
}

.cp-fade-enter-from .cp-dialog,
.cp-fade-leave-to .cp-dialog {
  transform: translateY(12px) scale(0.98);
  opacity: 0;
}

@media (max-width: 520px) {
  .cp-dialog {
    padding: 18px 18px 16px;
    border-radius: 18px;
  }
  .cp-path-input-row {
    flex-wrap: wrap;
  }
  .cp-path-input {
    width: 100%;
    flex-basis: 100%;
  }
}
</style>
