<template>
  <Teleport to="body">
    <Transition name="source-drawer-fade">
      <div v-if="visible" class="source-drawer-overlay" @click.self="close">
        <div class="source-drawer-sheet" role="dialog" aria-modal="true" aria-label="Source Plugins">
          <header class="source-drawer-header">
            <div class="source-header-left">
              <span class="source-header-icon">{{ activePlugin?.icon || '🔌' }}</span>
              <div class="source-header-title-wrap">
                <h3 class="source-header-title">{{ activePlugin?.name || 'Sources' }}</h3>
                <p v-if="activePlugin?.description" class="source-header-desc">{{ activePlugin.description }}</p>
              </div>
            </div>
            <div class="source-header-actions">
              <button
                type="button"
                class="source-icon-btn"
                :disabled="loading || !activePlugin"
                title="Refresh from local plugin"
                @click="loadItems(true)"
              >
                <span :class="{ 'is-spinning': loading }">↻</span>
              </button>
              <button type="button" class="source-icon-btn" title="Close" @click="close">✕</button>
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

          <div v-if="activePlugin?.supportsQuery" class="source-query-bar">
            <input
              v-model="queryInput"
              type="text"
              class="source-query-input"
              :placeholder="activePlugin.queryPlaceholder || activePlugin.queryLabel || 'Filter query...'"
              @keydown.enter.prevent="submitQuery"
            />
            <button type="button" class="source-query-btn" :disabled="loading" @click="submitQuery">
              Fetch
            </button>
          </div>

          <div v-if="activePlugin?.supportsQuery && recentQueries.length > 0" class="source-recent-chips">
            <button
              v-for="q in recentQueries"
              :key="q"
              type="button"
              class="source-recent-chip"
              :class="{ 'is-active': q === queryInput }"
              @click="pickRecentQuery(q)"
            >
              <span>{{ shortQuery(q) }}</span>
              <span class="chip-remove" title="Remove" @click.stop="removeRecentQuery(q)">×</span>
            </button>
          </div>

          <div class="source-drawer-body">
            <div v-if="!activePlugin" class="source-empty-state">
              <p>No local source plugins installed on this device.</p>
              <p class="source-empty-hint">Add a manifest under <code>~/.airhelm/plugins/&lt;id&gt;/plugin.yaml</code>.</p>
            </div>

            <div v-else-if="loading && items.length === 0" class="source-loading-state">
              <span class="source-spinner"></span>
              <span>Fetching from {{ activePlugin.name }}...</span>
            </div>

            <div v-else-if="errorMessage" class="source-error-state">
              <p>{{ errorMessage }}</p>
              <button type="button" class="source-retry-btn" @click="loadItems(true)">Retry</button>
            </div>

            <div v-else-if="items.length === 0" class="source-empty-state">
              <p>No items returned.</p>
              <p v-if="activePlugin.supportsQuery && !queryInput" class="source-empty-hint">
                Enter {{ activePlugin.queryLabel || 'a query' }} above and click Fetch.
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
                        :title="att.name || 'Preview image'"
                        @click="openAttachmentPreview(att)"
                      >
                        <img
                          :src="resolveAttachmentUrl(att)"
                          :alt="att.name || 'attachment'"
                          class="source-thumb-img"
                          loading="lazy"
                        />
                      </button>
                    </div>
                  </div>
                </div>

                <div v-if="expandedId === item.id" class="source-item-detail">
                  <div v-if="detailLoadingId === item.id" class="source-detail-loading">Loading details...</div>
                  <pre v-else class="source-detail-body">{{ item.body || item.summary || '(No description)' }}</pre>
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
                    {{ expandedId === item.id ? 'Hide' : 'Details' }}
                  </button>
                  <button
                    type="button"
                    class="source-btn-primary"
                    @click="dispatchItems([item])"
                  >
                    Send to Agent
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
                {{ loading ? 'Loading...' : `Load more (${items.length} shown)` }}
              </button>
            </div>
          </div>

          <footer v-if="selectedItems.length > 0" class="source-drawer-footer">
            <span class="source-selected-count">{{ selectedItems.length }} selected</span>
            <div class="source-footer-btns">
              <button type="button" class="source-btn-ghost" @click="selectedIds = []">Clear</button>
              <button type="button" class="source-btn-primary" @click="dispatchItems(selectedItems)">
                Send {{ selectedItems.length }} to Agent
              </button>
            </div>
          </footer>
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

const activePluginId = ref('')
const items = ref<SourceItem[]>([])
const loading = ref(false)
const errorMessage = ref('')
const queryInput = ref('')
const currentLimit = ref(15)
const recentQueries = ref<string[]>([])
const selectedIds = ref<string[]>([])
const expandedId = ref<string | null>(null)
const detailLoadingId = ref<string | null>(null)
const itemCache = new Map<string, SourceItem[]>()

const MAX_LIMIT = 50

const activePlugin = computed<SourcePluginDescriptor | undefined>(() =>
  props.plugins.find(p => p.id === activePluginId.value) || props.plugins[0]
)

const canLoadMore = computed(() =>
  items.value.length >= currentLimit.value && currentLimit.value < MAX_LIMIT
)

const selectedItems = computed<SourceItem[]>(() =>
  items.value.filter(i => selectedIds.value.includes(i.id))
)

function recentKey(pluginId: string): string {
  return `airhelm_source_queries_${pluginId}`
}

function resolveAttachmentUrl(att: SourceAttachment): string {
  if (att.previewUrl) return att.previewUrl
  if (att.url) return att.url
  if (att.key) return `/api/agent/assets/view?key=${encodeURIComponent(att.key)}`
  return ''
}

function openAttachmentPreview(att: SourceAttachment) {
  const url = resolveAttachmentUrl(att)
  if (!url) return
  emit('preview-image', url, att.name || '图片预览')
}

function loadRecentQueries(pluginId: string): string[] {
  try {
    const raw = localStorage.getItem(recentKey(pluginId))
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed.filter((s): s is string => typeof s === 'string' && s.trim() !== '') : []
  } catch {
    return []
  }
}

function saveRecentQuery(pluginId: string, query: string) {
  const clean = query.trim()
  if (!clean) return
  const next = [clean, ...recentQueries.value.filter(q => q !== clean)].slice(0, 8)
  recentQueries.value = next
  try {
    localStorage.setItem(recentKey(pluginId), JSON.stringify(next))
  } catch {}
}

function removeRecentQuery(query: string) {
  if (!activePlugin.value) return
  recentQueries.value = recentQueries.value.filter(q => q !== query)
  try {
    localStorage.setItem(recentKey(activePlugin.value.id), JSON.stringify(recentQueries.value))
  } catch {}
}

function shortQuery(q: string): string {
  const spaceIdx = q.indexOf(' ')
  if (spaceIdx > 16) {
    const head = q.slice(0, 8) + '…' + q.slice(spaceIdx - 4, spaceIdx)
    return `${head} ${q.slice(spaceIdx + 1)}`
  }
  if (q.length <= 22) return q
  return q.slice(0, 10) + '…' + q.slice(-6)
}

function cacheKey(pluginId: string, query: string, limit: number): string {
  return `${props.deviceId || ''}::${pluginId}::${query.trim()}::${limit}`
}

function close() {
  emit('update:visible', false)
}

function selectPlugin(pluginId: string) {
  if (activePluginId.value === pluginId) return
  activePluginId.value = pluginId
  selectedIds.value = []
  expandedId.value = null
  errorMessage.value = ''
  recentQueries.value = loadRecentQueries(pluginId)
  queryInput.value = recentQueries.value[0] || ''
  const targetPlugin = props.plugins.find(p => p.id === pluginId)
  currentLimit.value = targetPlugin?.defaultLimit || 15
  void loadItems(false)
}

function submitQuery() {
  if (!activePlugin.value) return
  if (queryInput.value.trim()) {
    saveRecentQuery(activePlugin.value.id, queryInput.value)
  }
  currentLimit.value = activePlugin.value.defaultLimit || 15
  void loadItems(true)
}

function loadMore() {
  currentLimit.value = Math.min(currentLimit.value + 15, MAX_LIMIT)
  void loadItems(true)
}

function pickRecentQuery(q: string) {
  queryInput.value = q
  currentLimit.value = activePlugin.value?.defaultLimit || 15
  void loadItems(true)
}

async function loadItems(refresh: boolean) {
  const plugin = activePlugin.value
  if (!plugin) return
  const q = plugin.supportsQuery ? queryInput.value.trim() : ''
  const lim = currentLimit.value || plugin.defaultLimit || 15
  const key = cacheKey(plugin.id, q, lim)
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
    errorMessage.value = err?.response?.data?.error || err?.response?.data?.message || err?.message || 'Failed to fetch source items'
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
      recentQueries.value = loadRecentQueries(targetId)
      if (!queryInput.value && recentQueries.value[0]) {
        queryInput.value = recentQueries.value[0]
      }
      const targetPlugin = props.plugins.find(p => p.id === targetId)
      currentLimit.value = targetPlugin?.defaultLimit || 15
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
  display: flex;
  justify-content: flex-end;
  align-items: flex-end;
}

.source-drawer-sheet {
  width: 100%;
  max-width: 520px;
  height: 85vh;
  max-height: 760px;
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #0f172a);
  border-radius: 18px 18px 0 0;
  box-shadow: 0 -10px 35px rgba(15, 23, 42, 0.2);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

@media (min-width: 720px) {
  .source-drawer-overlay {
    align-items: stretch;
  }
  .source-drawer-sheet {
    height: 100vh;
    max-height: none;
    border-radius: 16px 0 0 16px;
  }
}

.source-drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
  gap: 12px;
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
  background: var(--agent-accent, #0f172a);
  color: #ffffff;
  border-color: transparent;
}

.source-tab-count {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(148, 163, 184, 0.25);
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
  background: var(--agent-bg, #f1f5f9);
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
  padding: 8px 18px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #cbd5e1);
  background: var(--agent-surface, #ffffff);
  color: inherit;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
}

.source-load-more-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.source-query-input {
  flex: 1;
  min-width: 0;
  height: 36px;
  padding: 0 12px;
  border-radius: 10px;
  border: 1px solid var(--agent-border, #cbd5e1);
  background: var(--agent-bg, #f8fafc);
  color: inherit;
  font-size: 13px;
}

.source-query-btn {
  height: 36px;
  padding: 0 14px;
  border-radius: 10px;
  border: none;
  background: var(--agent-accent, #0f172a);
  color: #ffffff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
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
  background: var(--agent-bg, #f8fafc);
  color: var(--agent-text-muted, #475569);
  font-size: 11px;
  cursor: pointer;
}

.source-recent-chip.is-active {
  border-color: var(--agent-accent, #2563eb);
  color: var(--agent-accent, #2563eb);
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
  border-color: var(--agent-accent, #2563eb);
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
  background: rgba(37, 99, 235, 0.12);
  color: #2563eb;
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
  color: var(--agent-accent, #2563eb);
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
  background: var(--agent-bg, #f1f5f9);
  color: var(--agent-text-muted, #475569);
}

.source-item-actions {
  margin-top: 10px;
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.source-btn-ghost {
  padding: 5px 10px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: transparent;
  color: inherit;
  font-size: 12px;
  cursor: pointer;
}

.source-btn-primary {
  padding: 5px 12px;
  border-radius: 8px;
  border: none;
  background: var(--agent-accent, #0f172a);
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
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

.source-drawer-fade-enter-active,
.source-drawer-fade-leave-active {
  transition: opacity 0.18s ease;
}

.source-drawer-fade-enter-from,
.source-drawer-fade-leave-to {
  opacity: 0;
}
</style>
