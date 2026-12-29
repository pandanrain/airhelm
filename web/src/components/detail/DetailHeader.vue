<template>
  <header class="chat-header">
    <div class="chat-header-inner">
      <button type="button" class="btn-chat-back" :title="t('detail.backToSessions')" @click.stop="$emit('back')">
        <svg class="back-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round">
          <polyline points="15 18 9 12 15 6"/>
        </svg>
      </button>

      <div class="header-titles">
        <div class="chat-main-title" :title="displayHeaderTitle">
          <span class="title-text">{{ displayHeaderTitle }}</span>
          <span v-if="isPinned" class="pinned-badge" :title="t('detail.pinnedSession')">📌</span>
          <span v-if="task?.isArchived" class="archived-badge" :title="t('detail.archivedSession')">{{ t('detail.statusArchived') }}</span>
        </div>
        <div class="chat-sub-title">
          <span class="sub-host" :class="isClientOnline ? 'is-online' : 'is-offline'" :title="t('detail.deviceTooltip', { host: clientHostname, status: isClientOnline ? t('common.online') : t('common.offline'), time: formatSyncTime(lastSyncTime) })">
            <span class="host-dot"></span>
            <span>{{ displayClientHost }}</span>
          </span>
          <span class="sub-sep">·</span>
          <span class="sub-repo is-clickable" :title="task?.repoName ? t('detail.repoTooltipSwitch', { repo: task.repoName }) : t('detail.repoTooltipAttach')" @click.stop="$emit('selectRepo')">
            {{ task?.repoName || t('detail.noRepo') }}
          </span>
          <template v-if="task?.status">
            <span class="sub-sep">·</span>
            <span
              class="sub-status-pill"
              :class="hasRunningChild && effectiveStatusClass !== 'running' ? 'status-running' : ('status-' + effectiveStatusClass)"
            >
              <span class="sub-status-dot"></span>
              <span>{{ hasRunningChild && effectiveStatusClass !== 'running' ? t('detail.collaborating') : effectiveStatusLabel }}</span>
            </span>
            <span v-if="isRepoQueued" class="sub-queued-pill" :title="t('detail.queuedPillTitle')">
              {{ t('detail.queuedPill') }}
            </span>
            <span v-else-if="liveMetricsLabel" class="sub-metrics-pill font-mono" :title="t('detail.metricsTitle')">
              {{ liveMetricsLabel }}
            </span>
          </template>
        </div>
      </div>

      <div class="header-more-wrap">
        <button
          type="button"
          class="btn-header-edit"
          :title="t('detail.newSession')"
          @click.stop="$emit('newChat')"
        >
          <svg class="edit-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/>
            <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"/>
          </svg>
        </button>

        <button
          type="button"
          class="btn-header-more"
          :title="t('detail.moreActions')"
          @click.stop="toggleHeaderMenu"
        >
          <svg class="more-svg" viewBox="0 0 24 24" fill="currentColor">
            <circle cx="5" cy="12" r="2"/>
            <circle cx="12" cy="12" r="2"/>
            <circle cx="19" cy="12" r="2"/>
          </svg>
        </button>

        <!-- Codex 风格浮动快捷卡片 (无需重复显示Title) -->
        <div v-if="isMenuOpen" class="codex-menu-card" @click.stop>
          <div class="menu-items-group">
            <!-- Pin -->
            <button type="button" class="codex-menu-row" @click.stop="triggerAction('togglePin')">
              <span class="row-label">{{ isPinned ? t('detail.unpin') : t('detail.pin') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <line x1="12" y1="17" x2="12" y2="22"/>
                <path d="M5 17h14v-2l-3-3V5a2 2 0 0 0-2-2h-4a2 2 0 0 0-2 2v7l-3 3v2z"/>
              </svg>
            </button>

            <!-- Rename -->
            <button type="button" class="codex-menu-row" @click.stop="triggerAction('rename')">
              <span class="row-label">{{ t('detail.rename') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 20h9"/>
                <path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"/>
              </svg>
            </button>

            <!-- Copy thread ID -->
            <button type="button" class="codex-menu-row" @click.stop="triggerAction('copyThreadId')">
              <span class="row-label">{{ t('detail.copyThreadId') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <rect x="9" y="9" width="13" height="13" rx="2" ry="2"/>
                <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>
              </svg>
            </button>

            <!-- Appearance / Theme -->
            <button type="button" class="codex-menu-row" data-action="toggleTheme" @click.stop="handleToggleThemeFromMenu">
              <span class="row-label">{{ t('settings.theme') }} · {{ agentTheme === 'dark' ? t('settings.themeDark') : t('settings.themeLight') }}</span>
              <svg v-if="agentTheme === 'dark'" class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round">
                <circle cx="12" cy="12" r="4"/>
                <path d="M12 2v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4m0-14.2-1.4 1.4M6.3 17.7l-1.4 1.4"/>
              </svg>
              <svg v-else class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M20.9 13.1A9 9 0 0 1 10.9 3a9 9 0 1 0 10 10.1Z"/>
              </svg>
            </button>

            <!-- Language -->
            <button type="button" class="codex-menu-row" @click.stop="handleToggleLocaleFromMenu">
              <span class="row-label">{{ t('settings.language') }} · {{ t('settings.langValue') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="12" cy="12" r="10"/>
                <line x1="2" y1="12" x2="22" y2="12"/>
                <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>
              </svg>
            </button>

            <div class="codex-menu-divider"></div>

            <!-- Changes (Diff) -->
            <button type="button" class="codex-menu-row" @click.stop="triggerAction('openChanges')">
              <span class="row-label">{{ t('detail.changes') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="18" cy="18" r="3"/>
                <circle cx="6" cy="6" r="3"/>
                <path d="M6 9v12"/>
                <path d="M18 9a9 9 0 0 1-9 9"/>
              </svg>
            </button>

            <!-- Files -->
            <button type="button" class="codex-menu-row" @click.stop="triggerAction('openFiles')">
              <span class="row-label">{{ t('detail.files') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>
              </svg>
            </button>

            <div class="codex-menu-divider"></div>

            <!-- Archive -->
            <button type="button" class="codex-menu-row" @click.stop="triggerAction('toggleArchive')">
              <span class="row-label">{{ task?.isArchived ? t('detail.unarchive') : t('detail.archive') }}</span>
              <svg class="row-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <polyline points="21 8 21 21 3 21 3 8"/>
                <rect x="1" y="3" width="22" height="5"/>
                <line x1="10" y1="12" x2="14" y2="12"/>
              </svg>
            </button>

            <!-- Delete -->
            <button v-if="canDelete !== false" type="button" class="codex-menu-row is-danger" @click.stop="triggerAction('promptDelete')">
              <span class="row-label danger-text">{{ task?.isExternalMirror ? t('detail.removeFromConsole') : t('detail.delete') }}</span>
              <svg class="row-svg danger-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <polyline points="3 6 5 6 21 6"/>
                <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>
                <line x1="10" y1="11" x2="10" y2="17"/>
                <line x1="14" y1="11" x2="14" y2="17"/>
              </svg>
            </button>
          </div>
        </div>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { agentTheme, toggleAgentTheme } from '@agent/theme'
import { toggleLocale, t } from '@agent/i18n'
import type { AgentTask } from '@agent/api/agent'
import { formatRoomTaskTitle } from '@agent/utils/roomI18n'

const props = defineProps<{
  task: AgentTask | null
  isPinned: boolean
  isClientOnline: boolean
  lastSyncTime: Date
  showActionMenu?: boolean
  hasRunningChild?: boolean
  isBusy?: boolean
  canDelete?: boolean
  runningElapsedSec?: number
  currentRoundToolSteps?: number
  isRepoQueued?: boolean
}>()

const emit = defineEmits<{
  (e: 'back'): void
  (e: 'newChat'): void
  (e: 'selectRepo'): void
  (e: 'toggleMenu'): void
  (e: 'togglePin'): void
  (e: 'rename'): void
  (e: 'copyThreadId'): void
  (e: 'openChanges'): void
  (e: 'openFiles'): void
  (e: 'toggleArchive'): void
  (e: 'promptDelete'): void
}>()

const internalShowMenu = ref(false)
const isMenuOpen = computed(() => props.showActionMenu !== undefined ? props.showActionMenu : internalShowMenu.value)
function toggleHeaderMenu() {
  if (props.showActionMenu !== undefined) {
    emit('toggleMenu')
  } else {
    internalShowMenu.value = !internalShowMenu.value
  }
}

const displayHeaderTitle = computed(() => {
  if (props.task?.title) return formatRoomTaskTitle(props.task.title)
  const tid = props.task?.id || ''
  if (tid.startsWith('codex:')) return t('detail.codexSession')
  if (tid.startsWith('claude:')) return t('detail.claudeSession')
  if (tid.startsWith('agy:')) return t('detail.agySession')
  if (tid.startsWith('cb:')) return t('detail.cbSession')
  return t('detail.sessionDetail')
})

const clientHostname = computed(() => {
  return props.task?.clientHostname || (props.task as any)?.assignedHost || t('common.localDevice')
})

const displayClientHost = computed(() => {
  const host = clientHostname.value
  if (!host || host === t('common.localDevice')) return t('common.local')
  if (host.includes('-Air')) return host.replace('-Air', '')
  if (host.length > 14) return host.slice(0, 12) + '..'
  return host
})

function formatSyncTime(d: Date): string {
  if (!d) return t('common.justNow')
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function normalizeStatusClass(s?: string): string {
  const low = (s || '').toLowerCase()
  if (low === 'testing' || low === 'finished' || low === 'completed' || low === 'resolved' || low === 'mr_created') {
    return 'completed'
  }
  if (low === 'interrupted') return 'paused'
  if (low === 'queued') return 'running'
  return low
}

function formatTaskStatus(s?: string): string {
  if (!s) return t('detail.statusReady')
  const map: Record<string, string> = {
    running: t('detail.statusRunning'),
    queued: t('detail.statusQueued'),
    paused: t('detail.statusPaused'),
    interrupted: t('detail.statusPaused'),
    testing: t('detail.statusCompleted'),
    mr_created: t('detail.statusMrCreated'),
    completed: t('detail.statusCompleted'),
    finished: t('detail.statusCompleted'),
    resolved: t('detail.statusResolved'),
    failed: t('detail.statusFailed')
  }
  return map[s.toLowerCase()] || s
}

const effectiveStatusClass = computed(() => {
  const cls = normalizeStatusClass(props.task?.status)
  if (props.isBusy && cls !== 'waiting_approval' && cls !== 'running') return 'running'
  return cls
})

const effectiveStatusLabel = computed(() => {
  const cls = normalizeStatusClass(props.task?.status)
  if (props.isBusy && cls !== 'waiting_approval' && cls !== 'running') {
    return t('detail.statusRunning')
  }
  return formatTaskStatus(props.task?.status)
})

const liveMetricsLabel = computed(() => {
  if (!props.isBusy && effectiveStatusClass.value !== 'running') return ''
  const parts: string[] = []
  const sec = props.runningElapsedSec || 0
  if (sec > 0) {
    const mm = Math.floor(sec / 60)
    const ss = sec % 60
    parts.push(`${String(mm).padStart(2, '0')}:${String(ss).padStart(2, '0')}`)
  }
  const steps = props.currentRoundToolSteps || 0
  if (steps > 0) {
    parts.push(t('detail.stepSuffix', { count: steps }))
  }
  return parts.join(' · ')
})

function handleToggleThemeFromMenu() {
  toggleAgentTheme()
  if (props.showActionMenu !== undefined && props.showActionMenu) {
    emit('toggleMenu')
  } else {
    internalShowMenu.value = false
  }
}

function handleToggleLocaleFromMenu() {
  toggleLocale()
  if (props.showActionMenu !== undefined && props.showActionMenu) {
    emit('toggleMenu')
  } else {
    internalShowMenu.value = false
  }
}

function triggerAction(actionName: 'togglePin' | 'rename' | 'copyThreadId' | 'openChanges' | 'openFiles' | 'toggleArchive' | 'promptDelete') {
  if (props.showActionMenu !== undefined && props.showActionMenu) {
    emit('toggleMenu')
  } else {
    internalShowMenu.value = false
  }
  if (actionName === 'togglePin') emit('togglePin')
  else if (actionName === 'rename') emit('rename')
  else if (actionName === 'copyThreadId') emit('copyThreadId')
  else if (actionName === 'openChanges') emit('openChanges')
  else if (actionName === 'openFiles') emit('openFiles')
  else if (actionName === 'toggleArchive') emit('toggleArchive')
  else if (actionName === 'promptDelete') emit('promptDelete')
}
</script>

<style scoped>
.chat-header {
  box-sizing: border-box;
  width: 100%;
  padding-top: calc(env(safe-area-inset-top, 0px) + 8px);
  padding-bottom: 9px;
  padding-left: calc(env(safe-area-inset-left, 0px) + 12px);
  padding-right: calc(env(safe-area-inset-right, 0px) + 12px);
  background: var(--agent-surface, #ffffff);
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
  flex-shrink: 0;
  position: sticky;
  top: 0;
  z-index: 1000;
  overflow: visible !important;
}

.chat-header-inner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  max-width: 960px;
  margin: 0 auto;
  gap: 8px;
}

.btn-chat-back {
  background: transparent;
  border: none;
  padding: 8px 10px;
  margin-left: -4px;
  color: var(--agent-text-secondary, #374151);
  cursor: pointer;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
  touch-action: manipulation;
  -webkit-tap-highlight-color: transparent;
}

.btn-chat-back:hover,
.btn-chat-back:active {
  background: var(--agent-soft, #f3f4f6);
  transform: scale(0.96);
}

.back-svg {
  width: 20px;
  height: 20px;
}

.header-titles {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.chat-main-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 15px;
  font-weight: 700;
  color: var(--agent-text, #111827);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}

.title-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
  flex-shrink: 1;
}

.pinned-badge {
  font-size: 11px;
  flex-shrink: 0;
}

.archived-badge {
  font-size: 11px;
  background: var(--agent-amber-surface, #fef3c7);
  color: var(--agent-amber-text, #b45309);
  padding: 1px 6px;
  border-radius: 4px;
  flex-shrink: 0;
}

.chat-sub-title {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
  margin-top: 1px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  min-width: 0;
}

.sub-repo {
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 140px;
  flex-shrink: 1;
}

.sub-host {
  display: flex;
  align-items: center;
  gap: 4px;
}

.host-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #10b981;
}

.sub-host.is-offline .host-dot {
  background: #9ca3af;
}

.sub-sep {
  color: #d1d5db;
}

.sub-repo {
  color: var(--agent-blue-text, #2563eb);
  font-weight: 500;
}

.sub-status-pill {
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 10.5px;
  font-weight: 500;
}

.sub-status-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
}

.status-running {
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #2563eb);
}
.status-running .sub-status-dot {
  background: #3b82f6;
}

.status-completed {
  background: var(--agent-green-surface, #f0fdf4);
  color: var(--agent-green-text, #16a34a);
}
.status-completed .sub-status-dot {
  background: #22c55e;
}

.status-failed {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #dc2626);
}
.status-failed .sub-status-dot {
  background: #ef4444;
}

.status-paused {
  background: var(--agent-amber-surface, #fefce8);
  color: var(--agent-amber-text, #ca8a04);
}
.status-paused .sub-status-dot {
  background: #eab308;
}

.header-more-wrap {
  position: relative;
  display: flex;
  align-items: center;
  gap: 4px;
}

.btn-header-edit,
.btn-header-more {
  background: transparent;
  border: none;
  padding: 6px;
  color: var(--agent-text-muted, #6b7280);
  cursor: pointer;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.btn-header-edit:hover,
.btn-header-more:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.edit-svg,
.more-svg {
  width: 18px;
  height: 18px;
}

.codex-menu-card {
  position: absolute;
  top: 100%;
  right: 0;
  margin-top: 6px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 12px;
  box-shadow: 0 10px 25px rgba(0, 0, 0, 0.1);
  width: 220px;
  z-index: 100;
  overflow: hidden;
}

.menu-title-header {
  padding: 10px 14px;
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-text-secondary, #374151);
  background: var(--agent-canvas, #f9fafb);
  border-bottom: 1px solid var(--agent-border, #f3f4f6);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.menu-items-group {
  padding: 4px;
  display: flex;
  flex-direction: column;
}

.codex-menu-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-radius: 6px;
  background: transparent;
  border: none;
  font-size: 13px;
  color: var(--agent-text-secondary, #374151);
  cursor: pointer;
  text-align: left;
}

.codex-menu-row:hover {
  background: var(--agent-soft, #f3f4f6);
}

.codex-menu-row.is-danger:hover {
  background: var(--agent-red-surface, #fef2f2);
}

.danger-text {
  color: var(--agent-red-text, #dc2626);
}

.danger-svg {
  color: var(--agent-red-text, #dc2626);
}

.row-svg {
  width: 15px;
  height: 15px;
  color: var(--agent-text-quiet, #9ca3af);
}

.codex-menu-divider {
  height: 1px;
  background: var(--agent-soft, #f3f4f6);
  margin: 4px 0;
}

.sub-metrics-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 10.5px;
  font-weight: 500;
  color: var(--agent-text-muted, #64748b);
  background: var(--agent-soft, #f1f5f9);
  flex-shrink: 0;
}

.sub-queued-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 10.5px;
  font-weight: 600;
  color: var(--agent-amber-text, #b45309);
  background: var(--agent-amber-surface, #fef3c7);
  flex-shrink: 0;
}
</style>
