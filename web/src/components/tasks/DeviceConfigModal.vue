<template>
  <transition :name="embedded ? '' : 'dc-fade'">
    <div
      v-if="isOpen"
      :class="embedded ? 'dc-embedded-wrap' : 'dc-mask'"
      @click="!embedded && !saving && close()"
      @keydown.esc.prevent="!embedded && !saving && close()"
    >
      <section
        class="dc-dialog"
        :class="{ 'is-embedded': embedded }"
        :role="embedded ? undefined : 'dialog'"
        :aria-modal="embedded ? undefined : 'true'"
        :aria-label="t('config.title')"
        @click.stop
      >
        <div v-if="!embedded" class="dc-drag-handle" aria-hidden="true"></div>
        <header class="dc-header">
          <div class="dc-header-left">
            <h2 class="dc-title">{{ section === 'webhooks' ? t('config.webhooks') : t('config.title') }}</h2>
            <select
              v-if="ownedDevices.length > 1"
              v-model="targetDeviceId"
              class="dc-device-select"
              :aria-label="t('config.targetDeviceAria')"
              :disabled="loading || saving"
            >
              <option
                v-for="dev in ownedDevices"
                :key="dev.deviceId"
                :value="dev.deviceId"
              >
                {{ deviceDisplayName(dev) }}{{ dev.online ? '' : ` (${t('common.offline')})` }}
              </option>
            </select>
            <span v-else class="dc-device-pill">{{ currentDeviceLabel }}</span>
          </div>

          <button
            v-if="section === 'webhooks'"
            type="button"
            class="dc-mini-btn"
            :disabled="loading || saving || form.webhooks.length >= 20"
            @click="addWebhook"
          >
            {{ t('config.addWebhook') }}
          </button>
          <button
            v-else-if="!embedded"
            type="button"
            class="dc-close-btn"
            :aria-label="t('config.cancel')"
            :disabled="saving"
            @click="close"
          >
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <line x1="18" y1="6" x2="6" y2="18" />
              <line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </header>

        <div v-if="loading" class="dc-loading-state">
          {{ t('config.loading') }}
        </div>

        <form v-else class="dc-form" @submit.prevent="handleSave">
          <div class="dc-body">
            <p v-if="loadError" role="alert" class="dc-alert is-error">{{ loadError }}</p>

          <template v-if="section !== 'webhooks'">
          <!-- 1. 工作区扫描目录 -->
          <div class="dc-section">
            <div class="dc-field-head">
              <label class="dc-label" for="dc-workspace-root">{{ t('config.workspaceRoot') }}</label>
              <button
                type="button"
                class="dc-mini-btn"
                :disabled="saving"
                @click="toggleBrowser"
              >
                {{ browsing ? t('config.collapseBrowser') : t('config.browse') }}
              </button>
            </div>
            <input
              id="dc-workspace-root"
              v-model="form.workspaceRoot"
              type="text"
              class="dc-input is-mono"
              :placeholder="t('config.workspacePlaceholder')"
              autocomplete="off"
              spellcheck="false"
              maxlength="512"
              :disabled="saving"
            />
            <p class="dc-hint">{{ t('config.workspaceHint') }}</p>

            <!-- 内联远程目录浏览器 -->
            <div v-if="browsing" class="dc-browser">
              <div class="dc-browser-bar">
                <button
                  type="button"
                  class="dc-mini-btn"
                  :disabled="browseLoading || !browseParent"
                  @click="browseParent && loadBrowseDir(browseParent)"
                >
                  ← {{ t('browser.up') }}
                </button>
                <div class="dc-breadcrumbs" :title="browseCurrentPath">
                  <template v-for="(seg, idx) in pathBreadcrumbs" :key="seg.path">
                    <span v-if="idx > 0" class="dc-crumb-sep">/</span>
                    <button
                      type="button"
                      class="dc-crumb-btn"
                      :class="{ 'is-current': idx === pathBreadcrumbs.length - 1 }"
                      :disabled="browseLoading || idx === pathBreadcrumbs.length - 1"
                      @click="loadBrowseDir(seg.path)"
                    >
                      {{ seg.label }}
                    </button>
                  </template>
                </div>
                <button
                  v-if="browseHome"
                  type="button"
                  class="dc-mini-btn"
                  :disabled="browseLoading"
                  @click="loadBrowseDir(browseHome)"
                >
                  {{ t('browser.home') }}
                </button>
              </div>

              <p v-if="browseError" class="dc-hint is-warn">{{ browseError }}</p>

              <div class="dc-browser-list">
                <div v-if="browseLoading" class="dc-browser-empty">{{ t('browser.loading') }}</div>
                <div v-else-if="browseEntries.length === 0" class="dc-browser-empty">{{ t('browser.empty') }}</div>
                <div
                  v-else
                  v-for="entry in browseEntries"
                  :key="entry.path"
                  class="dc-browser-row"
                  @click="loadBrowseDir(entry.path)"
                >
                  <span class="dc-browser-row-left">
                    <svg class="dc-folder-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" />
                    </svg>
                    <span class="dc-browser-name">{{ entry.name }}</span>
                    <span v-if="entry.isGit" class="dc-git-tag">Git</span>
                  </span>
                  <button
                    type="button"
                    class="dc-mini-btn"
                    @click.stop="pickWorkspacePath(entry.path)"
                  >
                    {{ t('browser.select') }}
                  </button>
                </div>
              </div>

              <div class="dc-browser-foot">
                <button
                  type="button"
                  class="dc-mini-btn is-primary"
                  :disabled="browseLoading || !browseCurrentPath"
                  @click="pickWorkspacePath(browseCurrentPath)"
                >
                  {{ t('browser.useCurrent') }}
                </button>
              </div>
            </div>
          </div>

          <!-- 2. 默认引擎与审批模式 -->
          <div class="dc-grid-2">
            <div class="dc-field">
              <label class="dc-label" for="dc-default-engine">{{ t('config.defaultEngine') }}</label>
              <select
                id="dc-default-engine"
                v-model="form.defaultEngine"
                class="dc-select"
                :disabled="saving"
              >
                <option v-for="opt in engineChoices" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </option>
              </select>
            </div>

            <div class="dc-field">
              <label class="dc-label" for="dc-approval-mode">{{ t('config.approvalMode') }}</label>
              <select
                id="dc-approval-mode"
                v-model="form.approvalMode"
                class="dc-select"
                :disabled="saving"
              >
                <option value="">{{ t('config.approvalDefault') }}</option>
                <option value="auto">{{ t('config.approvalAuto') }}</option>
                <option value="ask">{{ t('config.approvalAsk') }}</option>
                <option value="read-only">{{ t('config.approvalReadOnly') }}</option>
              </select>
            </div>
          </div>

          <!-- 3. 执行超时与并发/工作区配额 -->
          <div class="dc-grid-2">
            <div class="dc-field">
              <label class="dc-label" for="dc-timeout">{{ t('config.timeout') }}</label>
              <input
                id="dc-timeout"
                v-model.number="form.headlessTimeoutSec"
                type="number"
                min="60"
                max="7200"
                step="30"
                class="dc-input"
                :disabled="saving"
              />
            </div>

            <div class="dc-field">
              <label class="dc-label" for="dc-slots">{{ t('config.maxSlots') }}</label>
              <input
                id="dc-slots"
                v-model.number="form.maxConcurrentSlots"
                type="number"
                min="1"
                max="32"
                class="dc-input"
                :disabled="saving"
              />
            </div>

            <div class="dc-field">
              <label class="dc-label" for="dc-worktrees">{{ t('config.maxWorktrees') }}</label>
              <input
                id="dc-worktrees"
                v-model.number="form.maxWorktrees"
                type="number"
                min="1"
                max="100"
                class="dc-input"
                :disabled="saving"
              />
            </div>

            <div class="dc-field">
              <label class="dc-label" for="dc-idle-ttl">{{ t('config.worktreeTtl') }}</label>
              <input
                id="dc-idle-ttl"
                v-model.number="form.worktreeIdleTtlHours"
                type="number"
                min="1"
                max="2160"
                class="dc-input"
                :disabled="saving"
              />
            </div>
          </div>

          </template>

          <!-- 4. Webhook 通知 -->
          <div v-if="section !== 'workspace'" class="dc-section">
            <div v-if="section !== 'webhooks'" class="dc-field-head">
              <span class="dc-label">{{ t('config.webhooks') }}</span>
              <button
                type="button"
                class="dc-mini-btn"
                :disabled="saving || form.webhooks.length >= 20"
                @click="addWebhook"
              >
                {{ t('config.addWebhook') }}
              </button>
            </div>

            <div v-if="form.webhooks.length === 0" class="dc-empty-webhooks">
              {{ t('config.webhooksHint') }}
            </div>

            <div v-else class="dc-webhooks-list">
              <div
                v-for="(wh, idx) in form.webhooks"
                :key="idx"
                class="dc-webhook-card"
              >
                <div class="dc-webhook-top">
                  <input
                    v-model="wh.name"
                    type="text"
                    class="dc-input dc-wh-name"
                    :placeholder="t('config.webhookNamePlaceholder')"
                    maxlength="40"
                    :disabled="saving"
                  />
                  <select v-model="wh.type" class="dc-select dc-wh-type" :disabled="saving">
                    <option value="">{{ t('config.webhookTypeAuto') }}</option>
                    <option value="feishu">{{ t('config.webhookTypeFeishu') }}</option>
                    <option value="slack">Slack</option>
                    <option value="discord">Discord</option>
                    <option value="webhook">{{ t('config.webhookTypeGeneric') }}</option>
                  </select>
                  <label class="dc-wh-enable">
                    <input v-model="wh.enabled" type="checkbox" :disabled="saving" />
                    <span>{{ t('config.webhookEnabled') }}</span>
                  </label>
                  <button
                    type="button"
                    class="dc-wh-remove"
                    :aria-label="t('config.webhookRemoveAria')"
                    :disabled="saving"
                    @click="removeWebhook(idx)"
                  >
                    ×
                  </button>
                </div>

                <input
                  v-model="wh.url"
                  type="url"
                  class="dc-input is-mono"
                  placeholder="https://open.feishu.cn/open-apis/bot/v2/hook/..."
                  autocomplete="off"
                  spellcheck="false"
                  :disabled="saving"
                />

                <div class="dc-webhook-bottom">
                  <input
                    v-model="wh.secret"
                    type="password"
                    class="dc-input dc-wh-secret"
                    :placeholder="wh.hasSecret ? t('config.webhookSecretConfigured') : t('config.webhookSecretPlaceholder')"
                    autocomplete="new-password"
                    :disabled="saving"
                  />
                  <div class="dc-wh-events">
                    <label v-for="ev in webhookEventOptions" :key="ev.value" class="dc-ev-chip">
                      <input
                        type="checkbox"
                        :checked="hasWebhookEvent(wh, ev.value)"
                        :disabled="saving"
                        @change="toggleWebhookEvent(wh, ev.value)"
                      />
                      <span>{{ ev.label }}</span>
                    </label>
                  </div>
                </div>
              </div>
            </div>
          </div>

          </div>

          <div class="dc-footer-wrap">
            <p v-if="saveError" role="alert" class="dc-alert is-error">{{ saveError }}</p>
            <footer class="dc-footer">
              <button v-if="!embedded" type="button" class="dc-btn-cancel" :disabled="saving" @click="close">
                {{ t('config.cancel') }}
              </button>
              <button type="submit" class="dc-btn-save" :class="{ 'is-saving': saving }" :disabled="saving || !!loadError">
                {{ showSavingLabel ? t('config.saving') : t('config.save') }}
              </button>
            </footer>
          </div>
        </form>
      </section>
    </div>
  </transition>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import {
  browseAgentDirs,
  getAgentDeviceConfig,
  updateAgentDeviceConfig,
  type BrowseDirEntry,
  type DeviceConfig,
  type DeviceWebhookConfig,
  type EngineInfo,
  type PairedDeviceInfo,
} from '@agent/api/agent'
import { deviceDisplayName } from '@agent/stores/agentAuth'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'

const props = withDefaults(defineProps<{
  modelValue?: boolean
  deviceId?: string
  devices?: PairedDeviceInfo[]
  engines?: EngineInfo[]
  embedded?: boolean
  section?: 'all' | 'workspace' | 'webhooks'
}>(), {
  modelValue: false,
  deviceId: '',
  devices: () => [],
  engines: () => [],
  embedded: false,
  section: 'all',
})

const isOpen = computed(() => props.embedded || props.modelValue)

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'saved', payload: { deviceId: string; config: DeviceConfig }): void
}>()

const targetDeviceId = ref('')
const loading = ref(false)
const saving = ref(false)
const showSavingLabel = ref(false)
const loadError = ref('')
const saveError = ref('')

const browsing = ref(false)
const browseLoading = ref(false)
const browseError = ref('')
const browseCurrentPath = ref('')
const browseParent = ref('')
const browseHome = ref('')
const browseEntries = ref<BrowseDirEntry[]>([])
let browseSeq = 0

const form = reactive<DeviceConfig>({
  workspaceRoot: '',
  defaultEngine: 'antigravity',
  approvalMode: '',
  headlessTimeoutSec: 600,
  maxConcurrentSlots: 3,
  maxWorktrees: 9,
  worktreeIdleTtlHours: 72,
  webhooks: [],
})

const webhookEventOptions = computed(() => [
  { value: 'completed', label: t('config.webhookEventCompleted') },
  { value: 'failed', label: t('config.webhookEventFailed') },
  { value: 'waiting_approval', label: t('config.webhookEventApproval') },
])

const ownedDevices = computed(() =>
  (props.devices || []).filter((d) => !d.grant || d.grant.role !== 'share')
)

const currentDevice = computed(() => {
  const id = targetDeviceId.value || props.deviceId
  return ownedDevices.value.find((d) => d.deviceId === id) || ownedDevices.value[0] || null
})

const currentDeviceLabel = computed(() =>
  currentDevice.value ? deviceDisplayName(currentDevice.value) : t('common.currentDevice')
)

const engineChoices = computed(() => {
  const defaults = [
    { value: 'antigravity', label: 'Antigravity' },
    { value: 'codex', label: 'Codex' },
    { value: 'claude', label: 'Claude Code' },
    { value: 'deepseek', label: 'DeepSeek' },
    { value: 'codebuddy', label: 'CodeBuddy' },
  ]
  const seen = new Set(defaults.map((d) => d.value))
  const list = [...defaults]
  for (const e of props.engines || []) {
    if (e.value && !seen.has(e.value)) {
      seen.add(e.value)
      list.push({ value: e.value, label: e.label || e.value })
    }
  }
  if (form.defaultEngine && !seen.has(form.defaultEngine)) {
    list.push({ value: form.defaultEngine, label: form.defaultEngine })
  }
  return list
})

const pathBreadcrumbs = computed(() => {
  const p = browseCurrentPath.value
  if (!p) return []
  const normalized = p.replace(/\\/g, '/')
  if (normalized === '/') return [{ label: '/', path: '/' }]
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

function applyConfigToForm(cfg: DeviceConfig) {
  form.workspaceRoot = cfg.workspaceRoot || ''
  form.defaultEngine = cfg.defaultEngine || 'antigravity'
  form.approvalMode = cfg.approvalMode || ''
  form.headlessTimeoutSec = cfg.headlessTimeoutSec || 600
  form.maxConcurrentSlots = cfg.maxConcurrentSlots || 3
  form.maxWorktrees = cfg.maxWorktrees || 9
  form.worktreeIdleTtlHours = cfg.worktreeIdleTtlHours || 72
  form.webhooks = (cfg.webhooks || []).map((w) => ({
    name: w.name || '',
    url: w.url || '',
    type: w.type || '',
    events: Array.isArray(w.events) ? [...w.events] : [],
    secret: '',
    hasSecret: !!w.hasSecret,
    enabled: w.enabled !== false,
  }))
}

async function fetchConfig() {
  loading.value = true
  loadError.value = ''
  saveError.value = ''
  browsing.value = false
  try {
    const devId = targetDeviceId.value || props.deviceId || undefined
    const res = await getAgentDeviceConfig(devId)
    if (res?.config) {
      applyConfigToForm(res.config)
    }
  } catch (err: any) {
    loadError.value = err?.message || t('config.loadError')
  } finally {
    loading.value = false
  }
}

watch(
  isOpen,
  (open) => {
    if (!open) return
    targetDeviceId.value = props.deviceId || ownedDevices.value[0]?.deviceId || ''
    void fetchConfig()
  },
  { immediate: true }
)

watch(targetDeviceId, (next, prev) => {
  if (isOpen.value && next && next !== prev) {
    void fetchConfig()
  }
})

function close() {
  if (saving.value) return
  emit('update:modelValue', false)
}

async function toggleBrowser() {
  if (browsing.value) {
    browsing.value = false
    return
  }
  browsing.value = true
  await loadBrowseDir(form.workspaceRoot.trim() || undefined)
}

async function loadBrowseDir(path?: string) {
  const seq = ++browseSeq
  browseLoading.value = true
  browseError.value = ''
  try {
    const devId = targetDeviceId.value || props.deviceId || undefined
    const res = await browseAgentDirs(devId, path)
    if (seq !== browseSeq) return
    browseCurrentPath.value = res.path || ''
    browseParent.value = res.parent || ''
    browseHome.value = res.home || ''
    browseEntries.value = Array.isArray(res.entries) ? res.entries : []
  } catch (err: any) {
    if (seq !== browseSeq) return
    browseError.value = err?.message || t('browser.loadFailedFallback')
  } finally {
    if (seq === browseSeq) {
      browseLoading.value = false
    }
  }
}

function pickWorkspacePath(path: string) {
  form.workspaceRoot = path
  browsing.value = false
}

function addWebhook() {
  form.webhooks.push({
    name: '',
    url: '',
    type: '',
    events: [],
    secret: '',
    hasSecret: false,
    enabled: true,
  })
}

function removeWebhook(idx: number) {
  form.webhooks.splice(idx, 1)
}

function hasWebhookEvent(wh: DeviceWebhookConfig, ev: string): boolean {
  return Array.isArray(wh.events) && wh.events.includes(ev)
}

function toggleWebhookEvent(wh: DeviceWebhookConfig, ev: string) {
  if (!Array.isArray(wh.events)) {
    wh.events = []
  }
  const idx = wh.events.indexOf(ev)
  if (idx >= 0) {
    wh.events.splice(idx, 1)
  } else {
    wh.events.push(ev)
  }
}

async function handleSave() {
  if (saving.value) return
  saving.value = true
  showSavingLabel.value = false
  const labelTimer = window.setTimeout(() => {
    if (saving.value) showSavingLabel.value = true
  }, 150)
  saveError.value = ''
  try {
    const devId = targetDeviceId.value || props.deviceId || undefined
    const payload: DeviceConfig = {
      workspaceRoot: form.workspaceRoot.trim(),
      defaultEngine: form.defaultEngine,
      approvalMode: form.approvalMode,
      headlessTimeoutSec: Number(form.headlessTimeoutSec) || 600,
      maxConcurrentSlots: Number(form.maxConcurrentSlots) || 3,
      maxWorktrees: Number(form.maxWorktrees) || 9,
      worktreeIdleTtlHours: Number(form.worktreeIdleTtlHours) || 72,
      webhooks: form.webhooks
        .filter((w) => w.url.trim() !== '')
        .map((w) => ({
          name: (w.name || '').trim(),
          url: w.url.trim(),
          type: w.type || '',
          events: Array.isArray(w.events) ? [...w.events] : [],
          secret: (w.secret || '').trim(),
          hasSecret: !!w.hasSecret,
          enabled: w.enabled !== false,
        })),
    }
    const res = await updateAgentDeviceConfig(payload, devId)
    if (res?.config) {
      applyConfigToForm(res.config)
    }
    toast.success(t('config.savedToast'))
    emit('saved', { deviceId: res?.deviceId || devId || '', config: res?.config || payload })
    if (!props.embedded) {
      emit('update:modelValue', false)
    }
  } catch (err: any) {
    saveError.value = err?.message || t('config.saveError')
  } finally {
    window.clearTimeout(labelTimer)
    saving.value = false
    showSavingLabel.value = false
  }
}
</script>

<style scoped>
.dc-mask {
  position: fixed;
  inset: 0;
  z-index: 1200;
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  display: flex;
  align-items: flex-end;
  justify-content: center;
}

.dc-embedded-wrap {
  width: 100%;
}

.dc-dialog {
  width: 100%;
  max-width: 760px;
  max-height: 86vh;
  max-height: 86dvh;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-bottom: none;
  border-radius: 18px 18px 0 0;
  box-shadow: 0 -8px 30px rgba(0, 0, 0, 0.18);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-sizing: border-box;
}

.dc-dialog.is-embedded {
  max-width: none;
  max-height: none;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  box-shadow: none;
}

.dc-dialog.is-embedded .dc-body {
  overflow: visible;
}

.dc-dialog.is-embedded .dc-footer-wrap {
  padding: 12px 20px;
  border-radius: 0 0 14px 14px;
}

.dc-drag-handle {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 10px auto 2px;
  flex-shrink: 0;
}

.dc-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 20px 12px;
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
  flex-shrink: 0;
}

.dc-header-left {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex-wrap: wrap;
}

.dc-title {
  margin: 0;
  font-size: 18px;
  font-weight: 650;
  letter-spacing: -0.02em;
}

.dc-device-pill {
  font-size: 12px;
  font-weight: 500;
  color: var(--agent-text-muted, #6b7280);
  background: var(--agent-soft, #f3f4f6);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 999px;
  padding: 2px 9px;
}

.dc-device-select {
  height: 26px;
  padding: 0 8px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
  font-size: 12px;
  font-weight: 500;
  outline: none;
}

.dc-close-btn {
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 999px;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  display: grid;
  place-items: center;
  cursor: pointer;
}

.dc-close-btn:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.dc-loading-state {
  padding: 44px 20px calc(env(safe-area-inset-bottom, 0px) + 44px);
  text-align: center;
  font-size: 13.5px;
  color: var(--agent-text-muted, #6b7280);
}

.dc-form {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  overflow: hidden;
}

.dc-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 16px 20px 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.dc-section,
.dc-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.dc-field-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.dc-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #374151);
}

.dc-input,
.dc-select {
  height: 36px;
  border: 1px solid var(--agent-border-strong, #d1d5db);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  font-size: 13px;
  padding: 0 10px;
  outline: none;
  box-sizing: border-box;
  width: 100%;
}

.dc-input.is-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12.5px;
}

.dc-input:focus,
.dc-select:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.14);
}

.dc-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.45;
  color: var(--agent-text-muted, #71717a);
}

.dc-hint.is-warn {
  color: #b45309;
}

.dc-grid-2 {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 12px;
}

.dc-mini-btn {
  height: 28px;
  padding: 0 10px;
  border-radius: var(--agent-radius-sm, 8px);
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #3f3f46);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.dc-mini-btn:hover:not(:disabled) {
  background: var(--agent-soft, #f1f2f4);
}

.dc-mini-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.dc-mini-btn.is-primary {
  border: none;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
}

.dc-mini-btn.is-primary:hover:not(:disabled) {
  background: var(--agent-cta-bg-hover, #27272a);
  color: var(--agent-cta-text, #ffffff);
}

/* Inline browser */
.dc-browser {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 12px;
  background: var(--agent-canvas, #fafafa);
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.dc-browser-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.dc-breadcrumbs {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
  overflow-x: auto;
  white-space: nowrap;
  padding: 3px 8px;
  border-radius: var(--agent-radius-sm, 8px);
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-surface, #ffffff);
  font-size: 12px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.dc-crumb-sep {
  color: var(--agent-text-quiet, #9ca3af);
}

.dc-crumb-btn {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-family: inherit;
  font-size: inherit;
  padding: 1px 3px;
  border-radius: 4px;
  cursor: pointer;
}

.dc-crumb-btn.is-current {
  color: var(--agent-text, #111827);
  font-weight: 600;
  cursor: default;
}

.dc-browser-list {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 8px;
  background: var(--agent-surface, #ffffff);
  max-height: 180px;
  overflow-y: auto;
}

.dc-browser-empty {
  padding: 24px 10px;
  text-align: center;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.dc-browser-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 9px;
  cursor: pointer;
  border-bottom: 1px solid var(--agent-border-subtle, rgba(229, 231, 235, 0.55));
}

.dc-browser-row:last-child {
  border-bottom: none;
}

.dc-browser-row:hover {
  background: var(--agent-soft, #f3f4f6);
}

.dc-browser-row-left {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1;
}

.dc-folder-icon {
  flex-shrink: 0;
  color: #3b82f6;
}

.dc-browser-name {
  font-size: 12.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dc-git-tag {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 7px;
  border-radius: var(--agent-radius-pill, 999px);
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
  flex-shrink: 0;
}

.dc-browser-foot {
  display: flex;
  justify-content: flex-end;
}

/* Webhooks */
.dc-empty-webhooks {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
  background: var(--agent-canvas, #fafafa);
  border: 1px dashed var(--agent-border, #d1d5db);
  border-radius: 10px;
  padding: 12px;
  text-align: center;
}

.dc-webhooks-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.dc-webhook-card {
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 12px;
  background: var(--agent-canvas, #fafafa);
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.dc-webhook-top {
  display: flex;
  align-items: center;
  gap: 6px;
}

.dc-wh-name {
  flex: 1;
  min-width: 0;
  height: 32px;
}

.dc-wh-type {
  width: 112px;
  flex-shrink: 0;
  height: 32px;
}

.dc-wh-enable {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--agent-text-secondary, #374151);
  white-space: nowrap;
  cursor: pointer;
}

.dc-wh-remove {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-muted, #6b7280);
  cursor: pointer;
  flex-shrink: 0;
}

.dc-wh-remove:hover {
  color: #dc2626;
  border-color: #fca5a5;
}

.dc-webhook-bottom {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.dc-wh-secret {
  flex: 1;
  min-width: 160px;
  height: 32px;
}

.dc-wh-events {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.dc-ev-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--agent-text-secondary, #3f3f46);
  cursor: pointer;
}

.dc-alert.is-error {
  margin: 0;
  font-size: 12.5px;
  color: var(--agent-red-text, #dc2626);
  background: rgba(239, 68, 68, 0.08);
  border: 1px solid rgba(239, 68, 68, 0.25);
  border-radius: 10px;
  padding: 8px 12px;
}

.dc-footer-wrap {
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 20px calc(env(safe-area-inset-bottom, 0px) + 14px);
  border-top: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-surface, #ffffff);
}

.dc-footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
}

.dc-btn-cancel {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-size: 13.5px;
  font-weight: 500;
  padding: 8px 14px;
  border-radius: 10px;
  cursor: pointer;
}

.dc-btn-cancel:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.dc-btn-save {
  border: none;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
  font-size: 13.5px;
  font-weight: 600;
  min-width: 112px;
  text-align: center;
  padding: 9px 18px;
  border-radius: var(--agent-radius-sm, 8px);
  cursor: pointer;
  transition: background-color 0.15s ease;
  -webkit-tap-highlight-color: transparent;
}

.dc-btn-save:hover:not(:disabled) {
  background: var(--agent-cta-bg-hover, #27272a);
}

.dc-btn-save:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.dc-btn-save.is-saving:disabled {
  opacity: 0.85;
  cursor: progress;
}

.dc-fade-enter-active,
.dc-fade-leave-active {
  transition: opacity 0.2s ease;
}

.dc-fade-enter-active .dc-dialog,
.dc-fade-leave-active .dc-dialog {
  transition: transform 0.22s cubic-bezier(0.16, 1, 0.3, 1);
}

.dc-fade-enter-from,
.dc-fade-leave-to {
  opacity: 0;
}

.dc-fade-enter-from .dc-dialog,
.dc-fade-leave-to .dc-dialog {
  transform: translateY(100%);
}

@media (max-width: 520px) {
  .dc-dialog {
    max-height: 90dvh;
    border-radius: 18px 18px 0 0;
  }
  .dc-header {
    padding: 8px 16px 10px;
  }
  .dc-body {
    padding: 14px 16px 16px;
  }
  .dc-footer-wrap {
    padding: 10px 16px calc(env(safe-area-inset-bottom, 0px) + 12px);
  }
  .dc-grid-2 {
    grid-template-columns: 1fr;
  }
  .dc-webhook-top {
    flex-wrap: wrap;
  }
}
</style>
