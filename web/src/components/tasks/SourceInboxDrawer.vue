<template>
  <Teleport to="body">
    <Transition name="source-drawer-slide">
      <div v-if="visible" class="source-drawer-overlay" @click.self="close">
        <div class="source-drawer-sheet" role="dialog" aria-modal="true" :aria-label="t('sources.dialogAria')">
          <div class="sheet-drag-handle"></div>
          <header class="source-drawer-header">
            <div class="source-header-left">
              <span class="source-header-icon">{{ activePlugin?.icon || '🔌' }}</span>
              <div class="source-header-title-wrap">
                <h3 class="source-header-title">{{ activePlugin?.name || t('sources.defaultTitle') }}</h3>
                <p v-if="activePlugin?.description" class="source-header-desc">{{ activePlugin.description }}</p>
              </div>
            </div>
            <div class="source-header-actions">
              <button
                type="button"
                class="source-icon-btn"
                :disabled="loading || uiLoading || !activePlugin"
                :title="t('sources.refreshTitle')"
                @click="refreshActive"
              >
                <span :class="{ 'is-spinning': loading || uiLoading }">↻</span>
              </button>
              <button type="button" class="source-icon-btn" :title="t('common.close')" @click="close">✕</button>
            </div>
          </header>

          <nav v-if="plugins.length > 1" class="source-plugin-tabs" role="tablist">
            <button
              v-for="p in plugins"
              :key="p.id"
              type="button"
              role="tab"
              class="source-plugin-tab"
              :class="{ 'is-active': p.id === activePluginId }"
              :aria-selected="p.id === activePluginId"
              @click="selectPlugin(p.id)"
            >
              <span>{{ p.icon || '🔌' }}</span>
              <span>{{ p.name }}</span>
              <span v-if="p.itemCount" class="source-tab-count">{{ p.itemCount }}</span>
            </button>
          </nav>

          <PluginUiSandbox
            v-if="activePlugin?.hasUI"
            ref="sandboxRef"
            :plugin="activePlugin"
            :device-id="deviceId"
            :render-prompt="renderPrompt"
            @loading-change="uiLoading = $event"
            @dispatch="emit('dispatch', $event)"
            @preview-image="(url, title) => emit('preview-image', url, title)"
            @close="close"
          />

          <template v-else>
          <div v-if="hasFields" class="source-fields-form">
            <div class="source-fields-grid">
              <label v-for="field in activePlugin!.fields" :key="field.key" class="source-field-item">
                <span v-if="field.label" class="source-field-label">{{ field.label }}</span>
                <input
                  v-model="paramValues[field.key]"
                  type="text"
                  class="source-query-input"
                  :placeholder="field.placeholder || field.label || field.key"
                  @keydown.enter.prevent="submitQuery"
                />
              </label>
            </div>
            <button type="button" class="source-query-btn" :disabled="loading" @click="submitQuery">
              {{ t('sources.fetchBtn') }}
            </button>
          </div>

          <div v-else-if="activePlugin?.supportsQuery" class="source-query-bar">
            <input
              v-model="queryInput"
              type="text"
              class="source-query-input"
              :placeholder="activePlugin.queryPlaceholder || activePlugin.queryLabel || t('sources.filterPlaceholder')"
              @keydown.enter.prevent="submitQuery"
            />
            <button type="button" class="source-query-btn" :disabled="loading" @click="submitQuery">
              {{ t('sources.fetchBtn') }}
            </button>
          </div>

          <div v-if="(hasFields || activePlugin?.supportsQuery) && recentPresets.length > 0" class="source-recent-chips">
            <button
              v-for="(preset, idx) in recentPresets"
              :key="preset.id || idx"
              type="button"
              class="source-recent-chip"
              :class="{ 'is-active': isPresetActive(preset) }"
              @click="pickRecentPreset(preset)"
            >
              <span>{{ preset.label }}</span>
              <span class="chip-remove" :title="t('sources.removePreset')" @click.stop="removeRecentPreset(preset.id)">×</span>
            </button>
          </div>

          <div class="source-drawer-body">
            <div v-if="!activePlugin" class="source-empty-state">
              <p>{{ t('sources.noPlugins') }}</p>
              <p class="source-empty-hint">{{ t('sources.noPluginsHintPrefix') }}<code>~/.airhelm/plugins/&lt;id&gt;/plugin.yaml</code>.</p>
            </div>

            <div v-else-if="loading && items.length === 0" class="source-loading-state">
              <span class="source-spinner"></span>
              <span>{{ t('sources.fetching', { name: activePlugin.name }) }}</span>
            </div>

            <div v-else-if="errorMessage" class="source-error-state">
              <p>{{ errorMessage }}</p>
              <button type="button" class="source-retry-btn" @click="loadItems(true)">{{ t('common.retry') }}</button>
            </div>

            <div v-else-if="items.length === 0" class="source-empty-state">
              <p>{{ t('sources.noItems') }}</p>
              <p v-if="(hasFields || activePlugin.supportsQuery) && !hasQueryInput" class="source-empty-hint">
                {{ t('sources.noItemsHint', { label: activePlugin.queryLabel || t('sources.defaultQueryLabel') }) }}
              </p>
            </div>

            <ul v-else class="source-item-list">
              <li
                v-for="item in items"
                :key="item.id"
                class="source-item-card"
                :class="{ 'is-selected': selectedIds.includes(item.id) }"
              >
                <div class="source-item-top">
                  <label class="source-item-check" @click.stop>
                    <input
                      type="checkbox"
                      :checked="selectedIds.includes(item.id)"
                      @change="toggleSelect(item.id)"
                    />
                  </label>
                  <div class="source-item-main" @click="toggleExpand(item)">
                    <div class="source-item-title-row">
                      <span v-if="item.severity" class="source-pill is-severity">{{ item.severity }}</span>
                      <span v-if="item.status" class="source-pill is-status">{{ item.status }}</span>
                      <span class="source-item-title">{{ item.title }}</span>
                    </div>
                    <div class="source-item-meta">
                      <span v-if="item.id" class="source-meta-id">#{{ item.id }}</span>
                      <span v-if="item.author">{{ item.author }}</span>
                      <span v-if="item.updatedAt || item.createdAt">{{ formatTime(item.updatedAt || item.createdAt) }}</span>
                      <a
                        v-if="item.url"
                        :href="item.url"
                        target="_blank"
                        rel="noopener noreferrer"
                        class="source-meta-link"
                        @click.stop
                      >
                        Link ↗
                      </a>
                    </div>
                    <p v-if="item.summary && expandedId !== item.id" class="source-item-summary">
                      {{ item.summary }}
                    </p>
                    <div v-if="item.attachments && item.attachments.length > 0" class="source-item-thumbs" @click.stop>
                      <button
                        v-for="(att, idx) in item.attachments"
                        :key="att.key || att.url || idx"
                        type="button"
                        class="source-thumb-btn"
                        :title="att.name || t('sources.previewAlt')"
                        @click="openAttachmentPreview(att)"
                      >
                        <img
                          :src="resolveAttachmentUrl(att)"
                          :alt="att.name || t('chat.attachmentAlt')"
                          class="source-thumb-img"
                          loading="lazy"
                        />
                      </button>
                    </div>
                  </div>
                </div>

                <div v-if="expandedId === item.id" class="source-item-detail">
                  <div v-if="detailLoadingId === item.id" class="source-detail-loading">{{ t('sources.loadDetails') }}</div>
                  <pre v-else class="source-detail-body">{{ item.body || item.summary || t('sources.noDesc') }}</pre>
                  <div v-if="item.tags && item.tags.length > 0" class="source-item-tags">
                    <span v-for="t in item.tags" :key="t" class="source-tag">{{ t }}</span>
                  </div>
                </div>

                <div class="source-item-actions">
                  <button
                    v-if="activePlugin.hasDetail || item.body || item.summary"
                    type="button"
                    class="source-btn-ghost"
                    @click="toggleExpand(item)"
                  >
                    {{ expandedId === item.id ? t('sources.hideBtn') : t('sources.detailsBtn') }}
                  </button>
                  <button
                    type="button"
                    class="source-btn-primary"
                    @click="dispatchItems([item])"
                  >
                    {{ t('sources.sendToAgent') }}
                  </button>
                </div>
              </li>
            </ul>

            <div v-if="canLoadMore" class="source-load-more">
              <button
                type="button"
                class="source-load-more-btn"
                :disabled="loading"
                @click="loadMore"
              >
                <span v-if="loading" class="source-spinner is-small"></span>
                <span>{{ loading ? t('common.loading') : (items.length ? t('sources.loadMoreShown', { count: items.length }) : t('sources.loadEarlier')) }}</span>
              </button>
            </div>
          </div>

          <footer v-if="selectedItems.length > 0" class="source-drawer-footer">
            <span class="source-selected-count">{{ t('sources.selectedCount', { count: selectedItems.length }) }}</span>
            <div class="source-footer-btns">
              <button type="button" class="source-btn-ghost" @click="selectedIds = []">{{ t('sources.clearBtn') }}</button>
              <button type="button" class="source-btn-primary" @click="dispatchItems(selectedItems)">
                {{ t('sources.sendSelected', { count: selectedItems.length }) }}
              </button>
            </div>
          </footer>
          </template>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  getAgentSourceItems,
  getAgentSourceDetail,
  type SourcePluginDescriptor,
  type SourceAttachment,
  type SourceItem
} from '@agent/api/agent'
import { resolveAssetUrl } from '@agent/utils/assetUrl'
import PluginUiSandbox from '@agent/components/tasks/PluginUiSandbox.vue'
import { t } from '@agent/i18n'

const props = defineProps<{
  visible: boolean
  plugins: SourcePluginDescriptor[]
  initialPluginId?: string
  deviceId?: string
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'dispatch', payload: { plugin: SourcePluginDescriptor; items: SourceItem[]; prompt: string }): void
  (e: 'preview-image', url: string, title?: string): void
}>()

interface QueryPreset {
  id: string
  label: string
  query?: string
  params?: Record<string, string>
}

const activePluginId = ref('')
const items = ref<SourceItem[]>([])
const loading = ref(false)
const errorMessage = ref('')
const queryInput = ref('')
const paramValues = ref<Record<string, string>>({})
const PAGE_SIZE = 10
const currentLimit = ref(PAGE_SIZE)
// 加载更多后数量未增长，说明已到底
const exhausted = ref(false)
const recentPresets = ref<QueryPreset[]>([])
const selectedIds = ref<string[]>([])
const expandedId = ref<string | null>(null)
const detailLoadingId = ref<string | null>(null)
const itemCache = new Map<string, SourceItem[]>()

const sandboxRef = ref<InstanceType<typeof PluginUiSandbox> | null>(null)
const uiLoading = ref(false)

const MAX_LIMIT = 50

const activePlugin = computed<SourcePluginDescriptor | undefined>(() =>
  props.plugins.find(p => p.id === activePluginId.value) || props.plugins[0]
)

const hasFields = computed(() =>
  Boolean(activePlugin.value?.fields && activePlugin.value.fields.length > 0)
)

const hasQueryInput = computed(() => {
  if (hasFields.value) {
    return Object.values(paramValues.value).some(v => v && v.trim() !== '')
  }
  return queryInput.value.trim() !== ''
})

function pageSizeOf(plugin?: SourcePluginDescriptor): number {
  return plugin?.defaultLimit || PAGE_SIZE
}

// 首页即使不满一页也允许再往前翻一次（如飞书首页只看最近 24h）
const canLoadMore = computed(() =>
  !exhausted.value &&
  currentLimit.value < MAX_LIMIT &&
  !errorMessage.value &&
  Boolean(activePlugin.value) &&
  (items.value.length >= currentLimit.value || currentLimit.value === pageSizeOf(activePlugin.value))
)

const selectedItems = computed<SourceItem[]>(() =>
  items.value.filter(i => selectedIds.value.includes(i.id))
)

function recentKey(pluginId: string): string {
  return `airhelm_source_queries_${pluginId}`
}

function resolveAttachmentUrl(att: SourceAttachment): string {
  return resolveAssetUrl(att)
}

function openAttachmentPreview(att: SourceAttachment) {
  const url = resolveAttachmentUrl(att)
  if (!url) return
  emit('preview-image', url, att.name || t('sources.previewAlt'))
}

function shortToken(val: string): string {
  const s = val.trim()
  if (s.length <= 18) return s
  return s.slice(0, 8) + '…' + s.slice(-5)
}

function normalizedParams(plugin?: SourcePluginDescriptor): Record<string, string> {
  const out: Record<string, string> = {}
  if (!plugin?.fields) return out
  for (const f of plugin.fields) {
    const val = (paramValues.value[f.key] || '').trim()
    if (val) out[f.key] = val
  }
  return out
}

function formatPresetLabel(plugin: SourcePluginDescriptor, q: string, params: Record<string, string>): string {
  if (plugin.fields && plugin.fields.length > 0) {
    const parts = plugin.fields
      .map(f => (params[f.key] || '').trim())
      .filter(Boolean)
      .map(shortToken)
    return parts.join(' · ')
  }
  const spaceIdx = q.indexOf(' ')
  if (spaceIdx > 16) {
    return `${shortToken(q.slice(0, spaceIdx))} ${q.slice(spaceIdx + 1)}`
  }
  return shortToken(q)
}

function loadRecentPresets(plugin: SourcePluginDescriptor): QueryPreset[] {
  try {
    const raw = localStorage.getItem(recentKey(plugin.id))
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const out: QueryPreset[] = []
    for (const entry of parsed) {
      if (typeof entry === 'string' && entry.trim()) {
        // Migrate legacy string history cleanly
        const q = entry.trim()
        if (plugin.fields && plugin.fields.length > 0) {
          const params: Record<string, string> = { [plugin.fields[0].key]: q }
          out.push({ id: JSON.stringify(params), label: formatPresetLabel(plugin, '', params), params })
        } else {
          out.push({ id: q, label: formatPresetLabel(plugin, q, {}), query: q })
        }
      } else if (entry && typeof entry === 'object' && typeof entry.id === 'string') {
        out.push(entry as QueryPreset)
      }
    }
    return out
  } catch {
    return []
  }
}

function saveRecentPreset(plugin: SourcePluginDescriptor, q: string, params: Record<string, string>) {
  const isFields = Boolean(plugin.fields && plugin.fields.length > 0)
  const id = isFields ? JSON.stringify(params) : q.trim()
  if (!id || id === '{}') return
  const label = formatPresetLabel(plugin, q, params)
  if (!label) return
  const preset: QueryPreset = isFields ? { id, label, params } : { id, label, query: q.trim() }
  const next = [preset, ...recentPresets.value.filter(p => p.id !== id)].slice(0, 8)
  recentPresets.value = next
  try {
    localStorage.setItem(recentKey(plugin.id), JSON.stringify(next))
  } catch {}
}

function removeRecentPreset(id: string) {
  if (!activePlugin.value) return
  recentPresets.value = recentPresets.value.filter(p => p.id !== id)
  try {
    localStorage.setItem(recentKey(activePlugin.value.id), JSON.stringify(recentPresets.value))
  } catch {}
}

function isPresetActive(preset: QueryPreset): boolean {
  const plugin = activePlugin.value
  if (!plugin) return false
  if (plugin.fields && plugin.fields.length > 0) {
    return JSON.stringify(normalizedParams(plugin)) === preset.id
  }
  return queryInput.value.trim() === (preset.query || preset.id)
}

function initPluginInputs(plugin?: SourcePluginDescriptor) {
  if (!plugin) return
  recentPresets.value = loadRecentPresets(plugin)
  if (plugin.fields && plugin.fields.length > 0) {
    const next: Record<string, string> = {}
    const firstPreset = recentPresets.value[0]?.params || {}
    for (const f of plugin.fields) {
      next[f.key] = firstPreset[f.key] ?? f.default ?? ''
    }
    paramValues.value = next
    queryInput.value = ''
  } else {
    paramValues.value = {}
    queryInput.value = recentPresets.value[0]?.query || ''
  }
}

function cacheKey(pluginId: string, query: string, params: Record<string, string>, limit: number): string {
  return `${props.deviceId || ''}::${pluginId}::${query.trim()}::${JSON.stringify(params)}::${limit}`
}

function close() {
  emit('update:visible', false)
}

function refreshActive() {
  const plugin = activePlugin.value
  if (!plugin) return
  if (plugin.hasUI) {
    sandboxRef.value?.refresh()
    return
  }
  void loadItems(true)
}

function selectPlugin(pluginId: string) {
  if (activePluginId.value === pluginId) return
  activePluginId.value = pluginId
  selectedIds.value = []
  expandedId.value = null
  errorMessage.value = ''
  const targetPlugin = props.plugins.find(p => p.id === pluginId)
  if (targetPlugin?.hasUI) return
  initPluginInputs(targetPlugin)
  currentLimit.value = pageSizeOf(targetPlugin)
  exhausted.value = false
  void loadItems(false)
}

function submitQuery() {
  const plugin = activePlugin.value
  if (!plugin) return
  const params = normalizedParams(plugin)
  saveRecentPreset(plugin, queryInput.value, params)
  currentLimit.value = pageSizeOf(plugin)
  exhausted.value = false
  void loadItems(true)
}

async function loadMore() {
  const before = items.value.length
  const keepSelected = [...selectedIds.value]
  currentLimit.value = Math.min(currentLimit.value + pageSizeOf(activePlugin.value), MAX_LIMIT)
  await loadItems(true)
  if (!errorMessage.value && items.value.length <= before) exhausted.value = true
  selectedIds.value = keepSelected.filter(id => items.value.some(i => i.id === id))
}

function pickRecentPreset(preset: QueryPreset) {
  const plugin = activePlugin.value
  if (!plugin) return
  if (plugin.fields && plugin.fields.length > 0) {
    const next: Record<string, string> = {}
    for (const f of plugin.fields) {
      next[f.key] = preset.params?.[f.key] ?? f.default ?? ''
    }
    paramValues.value = next
  } else {
    queryInput.value = preset.query || ''
  }
  currentLimit.value = pageSizeOf(plugin)
  exhausted.value = false
  void loadItems(true)
}

async function loadItems(refresh: boolean) {
  const plugin = activePlugin.value
  if (!plugin) return
  const useFields = Boolean(plugin.fields && plugin.fields.length > 0)
  const params = useFields ? normalizedParams(plugin) : {}
  const q = (!useFields && plugin.supportsQuery) ? queryInput.value.trim() : ''
  const lim = currentLimit.value || pageSizeOf(plugin)
  const key = cacheKey(plugin.id, q, params, lim)
  if (!refresh && itemCache.has(key)) {
    items.value = itemCache.get(key) || []
    errorMessage.value = ''
    return
  }

  loading.value = true
  errorMessage.value = ''
  try {
    const res = await getAgentSourceItems(plugin.id, {
      query: q || undefined,
      params: Object.keys(params).length > 0 ? params : undefined,
      limit: lim,
      refresh,
      deviceId: props.deviceId || undefined
    })
    const list = Array.isArray(res?.items) ? res.items : []
    items.value = list
    itemCache.set(key, list)
    selectedIds.value = []
    expandedId.value = null
  } catch (err: any) {
    errorMessage.value = err?.response?.data?.error || err?.response?.data?.message || err?.message || t('sources.fetchFailed')
    if (refresh) items.value = []
  } finally {
    loading.value = false
  }
}

async function toggleExpand(item: SourceItem) {
  if (expandedId.value === item.id) {
    expandedId.value = null
    return
  }
  expandedId.value = item.id
  const plugin = activePlugin.value
  if (!plugin?.hasDetail || item.body) return

  detailLoadingId.value = item.id
  try {
    const res = await getAgentSourceDetail(plugin.id, item.id, props.deviceId || undefined)
    if (res?.item) {
      const idx = items.value.findIndex(x => x.id === item.id)
      if (idx >= 0) {
        items.value[idx] = { ...items.value[idx], ...res.item }
      }
    }
  } catch {
    // Keep existing summary when detail fetch fails
  } finally {
    if (detailLoadingId.value === item.id) detailLoadingId.value = null
  }
}

function toggleSelect(id: string) {
  const idx = selectedIds.value.indexOf(id)
  if (idx >= 0) {
    selectedIds.value.splice(idx, 1)
  } else {
    selectedIds.value.push(id)
  }
}

function renderPrompt(plugin: SourcePluginDescriptor, selected: SourceItem[]): string {
  const renderOne = (item: SourceItem): string => {
    const body = (item.body || item.summary || '').trim()
    if (plugin.promptTemplate) {
      return plugin.promptTemplate
        .replace(/\{\{\s*id\s*\}\}/g, item.id || '')
        .replace(/\{\{\s*title\s*\}\}/g, item.title || '')
        .replace(/\{\{\s*summary\s*\}\}/g, item.summary || '')
        .replace(/\{\{\s*body\s*\}\}/g, body)
        .replace(/\{\{\s*author\s*\}\}/g, item.author || '')
        .replace(/\{\{\s*status\s*\}\}/g, item.status || '')
        .replace(/\{\{\s*severity\s*\}\}/g, item.severity || '')
        .replace(/\{\{\s*url\s*\}\}/g, item.url || '')
        .replace(/\{\{\s*plugin\s*\}\}/g, plugin.name || plugin.id)
        .trim()
    }
    const lines = [
      `[${plugin.name}] #${item.id}: ${item.title}`
    ]
    if (item.url) lines.push(`URL: ${item.url}`)
    if (item.author) lines.push(`Author: ${item.author}`)
    if (body) lines.push('', body)
    lines.push('', 'Please investigate this item in the selected repository and propose a fix.')
    return lines.join('\n')
  }

  if (selected.length === 1) {
    return renderOne(selected[0])
  }
  return selected
    .map((item, idx) => `--- [${plugin.name} #${idx + 1}] ---\n${renderOne(item)}`)
    .join('\n\n')
}

function dispatchItems(selected: SourceItem[]) {
  const plugin = activePlugin.value
  if (!plugin || selected.length === 0) return
  const prompt = renderPrompt(plugin, selected)
  emit('dispatch', { plugin, items: selected, prompt })
  close()
}

function formatTime(raw?: string): string {
  if (!raw) return ''
  const d = new Date(raw)
  if (isNaN(d.getTime())) return raw.slice(0, 16)
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

watch(
  () => props.visible,
  (open) => {
    if (!open) return
    const targetId =
      (props.initialPluginId && props.plugins.some(p => p.id === props.initialPluginId))
        ? props.initialPluginId
        : (activePluginId.value && props.plugins.some(p => p.id === activePluginId.value))
          ? activePluginId.value
          : (props.plugins[0]?.id || '')
    activePluginId.value = targetId
    if (targetId) {
      const targetPlugin = props.plugins.find(p => p.id === targetId)
      if (targetPlugin?.hasUI) return
      initPluginInputs(targetPlugin)
      currentLimit.value = pageSizeOf(targetPlugin)
      exhausted.value = false
      void loadItems(false)
    }
  }
)
</script>

<style scoped>
.source-drawer-overlay {
  position: fixed;
  inset: 0;
  z-index: 1200;
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  display: flex;
  justify-content: center;
  align-items: flex-end;
}

.source-drawer-sheet {
  width: 100%;
  max-width: 760px;
  height: 86vh;
  max-height: 86vh;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #0f172a);
  border-radius: 18px 18px 0 0;
  box-shadow: 0 -8px 30px rgba(15, 23, 42, 0.22);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding-bottom: env(safe-area-inset-bottom, 0px);
}

.sheet-drag-handle {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 10px auto 2px;
  flex-shrink: 0;
}

.source-drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px 12px;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
  gap: 12px;
  flex-shrink: 0;
}

.source-header-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.source-header-icon {
  font-size: 20px;
  flex-shrink: 0;
}

.source-header-title-wrap {
  min-width: 0;
}

.source-header-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.source-header-desc {
  margin: 2px 0 0;
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.source-header-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.source-icon-btn {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: transparent;
  color: inherit;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 15px;
}

.source-icon-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.is-spinning {
  display: inline-block;
  animation: source-spin 0.9s linear infinite;
}

@keyframes source-spin {
  to { transform: rotate(360deg); }
}

.source-plugin-tabs {
  display: flex;
  flex-shrink: 0;
  gap: 6px;
  padding: 10px 16px;
  overflow-x: auto;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
}

.source-plugin-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: transparent;
  color: var(--agent-text-muted, #64748b);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.source-plugin-tab.is-active {
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
  border-color: var(--theme-primary-border, #c7d2fe);
}

.source-tab-count {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.25);
}

.source-fields-form {
  display: flex;
  gap: 8px;
  align-items: flex-end;
  padding: 12px 16px 6px;
}

.source-fields-form .source-query-btn {
  flex-shrink: 0;
}

.source-fields-grid {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(130px, 1fr));
  gap: 8px;
}

.source-field-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.source-field-label {
  font-size: 11px;
  font-weight: 500;
  color: var(--agent-text-muted, #64748b);
}

.source-query-bar {
  display: flex;
  gap: 8px;
  padding: 10px 16px 6px;
}

.source-item-thumbs {
  margin-top: 8px;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.source-thumb-btn {
  padding: 0;
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 8px;
  overflow: hidden;
  background: var(--agent-soft, #f1f5f9);
  cursor: pointer;
  width: 64px;
  height: 64px;
}

.source-thumb-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.source-load-more {
  margin-top: 14px;
  display: flex;
  justify-content: center;
}

.source-load-more-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 18px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #475569);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background 0.15s ease;
}

.source-load-more-btn:hover:not(:disabled) {
  border-color: var(--theme-primary-border, #c7d2fe);
  color: var(--theme-primary-text, #4338ca);
  background: var(--theme-primary-light, #eef2ff);
}

.source-spinner {
  display: inline-block;
  width: 16px;
  height: 16px;
  border: 2px solid var(--agent-border, #e2e8f0);
  border-top-color: var(--theme-primary, #4f46e5);
  border-radius: 50%;
  animation: source-spin 0.8s linear infinite;
  vertical-align: middle;
  margin-right: 6px;
}

.source-spinner.is-small {
  width: 12px;
  height: 12px;
  margin-right: 0;
}

.source-load-more-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.source-query-input {
  -webkit-appearance: none;
  appearance: none;
  flex: 0 0 auto;
  min-width: 0;
  width: 100%;
  height: 36px;
  margin: 0;
  padding: 0 12px;
  box-sizing: border-box;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-surface, #ffffff);
  color: inherit;
  font-size: 13px;
  line-height: 34px;
  outline: none;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.source-query-bar .source-query-input {
  flex: 1 1 0%;
}

.source-query-input::placeholder {
  color: var(--agent-text-quiet, #94a3b8);
}

.source-query-input:focus {
  border-color: var(--theme-primary, #4f46e5);
  box-shadow: 0 0 0 3px var(--theme-primary-focus, rgba(79, 70, 229, 0.12));
}

.source-query-btn {
  flex-shrink: 0;
  height: 36px;
  min-width: 72px;
  margin: 0;
  padding: 0 16px;
  box-sizing: border-box;
  border-radius: 8px;
  border: none;
  background: var(--theme-primary, #4f46e5);
  color: #ffffff;
  font-size: 13px;
  font-weight: 600;
  line-height: 36px;
  cursor: pointer;
  transition: background 0.15s ease;
}

.source-query-btn:hover:not(:disabled) {
  background: var(--theme-primary-hover, #4338ca);
}

.source-query-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.source-recent-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 4px 16px 8px;
}

.source-recent-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-soft, #f8fafc);
  color: var(--agent-text-muted, #475569);
  font-size: 11px;
  cursor: pointer;
}

.source-recent-chip.is-active {
  border-color: var(--theme-primary-border, #c7d2fe);
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
}

.chip-remove {
  opacity: 0.6;
  font-weight: 700;
}

.source-drawer-body {
  flex: 1;
  overflow-y: auto;
  padding: 12px 16px 20px;
}

.source-loading-state,
.source-empty-state,
.source-error-state {
  padding: 40px 16px;
  text-align: center;
  color: var(--agent-text-muted, #64748b);
  font-size: 13px;
}

.source-empty-hint {
  margin-top: 6px;
  font-size: 12px;
  opacity: 0.85;
}

.source-retry-btn {
  margin-top: 10px;
  padding: 6px 14px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #cbd5e1);
  background: transparent;
  color: inherit;
  cursor: pointer;
}

.source-item-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.source-item-card {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 12px;
  padding: 12px;
  background: var(--agent-surface-elevated, var(--agent-surface, #ffffff));
}

.source-item-card.is-selected {
  border-color: var(--theme-primary-border, #c7d2fe);
  box-shadow: 0 0 0 1px var(--theme-primary-border, #c7d2fe);
}

.source-item-check input {
  accent-color: var(--theme-primary, #4f46e5);
}

.source-item-top {
  display: flex;
  gap: 10px;
  align-items: flex-start;
}

.source-item-check {
  padding-top: 2px;
  cursor: pointer;
}

.source-item-main {
  flex: 1;
  min-width: 0;
  cursor: pointer;
}

.source-item-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.source-item-title {
  font-size: 14px;
  font-weight: 600;
  line-height: 1.4;
  word-break: break-word;
}

.source-pill {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 6px;
  font-weight: 600;
}

.source-pill.is-severity {
  background: rgba(234, 88, 12, 0.12);
  color: #ea580c;
}

.source-pill.is-status {
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
}

.source-item-meta {
  margin-top: 4px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
}

.source-meta-id {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}

.source-meta-link {
  color: var(--theme-primary-text, #4338ca);
  text-decoration: none;
}

.source-item-summary {
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.45;
  color: var(--agent-text-muted, #475569);
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.source-item-detail {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed var(--agent-border, #e2e8f0);
}

.source-detail-loading {
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
}

.source-detail-body {
  margin: 0;
  font-family: inherit;
  font-size: 12.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 240px;
  overflow-y: auto;
}

.source-item-tags {
  margin-top: 8px;
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.source-tag {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: 6px;
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-muted, #475569);
}

.source-item-actions {
  margin-top: 10px;
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.source-btn-ghost {
  height: 30px;
  padding: 0 12px;
  box-sizing: border-box;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: transparent;
  color: var(--agent-text-secondary, #475569);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
}

.source-btn-ghost:hover {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text, #0f172a);
}

.source-btn-primary {
  height: 30px;
  padding: 0 12px;
  box-sizing: border-box;
  border-radius: 8px;
  border: 1px solid var(--theme-primary-border, #c7d2fe);
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.source-btn-primary:hover {
  background: var(--theme-primary, #4f46e5);
  border-color: var(--theme-primary, #4f46e5);
  color: #ffffff;
}

.source-drawer-footer .source-btn-primary {
  background: var(--theme-primary, #4f46e5);
  border-color: var(--theme-primary, #4f46e5);
  color: #ffffff;
}

.source-drawer-footer .source-btn-primary:hover {
  background: var(--theme-primary-hover, #4338ca);
}

.source-drawer-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  border-top: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-surface, #ffffff);
}

.source-selected-count {
  font-size: 13px;
  font-weight: 600;
}

.source-footer-btns {
  display: flex;
  gap: 8px;
}

.source-drawer-slide-enter-active,
.source-drawer-slide-leave-active {
  transition: opacity 0.2s ease;
}

.source-drawer-slide-enter-active .source-drawer-sheet,
.source-drawer-slide-leave-active .source-drawer-sheet {
  transition: transform 0.24s cubic-bezier(0.16, 1, 0.3, 1);
}

.source-drawer-slide-enter-from,
.source-drawer-slide-leave-to {
  opacity: 0;
}

.source-drawer-slide-enter-from .source-drawer-sheet,
.source-drawer-slide-leave-to .source-drawer-sheet {
  transform: translateY(100%);
}
</style>
