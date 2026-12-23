<template>
  <div v-if="isVisible" :class="embedded ? 'doctor-embedded-wrap' : 'doctor-drawer-overlay'" @click.self="!embedded && close()">
    <div class="doctor-drawer-card" :class="{ 'is-embedded': embedded }">
      <div v-if="!embedded" class="drawer-drag-pill"></div>

      <!-- 顶部标题栏 -->
      <div class="doctor-header">
        <div class="doctor-header-main">
          <div class="doctor-icon-box">{{ mode === 'usage' ? '📊' : '🩺' }}</div>
          <div class="doctor-titles">
            <div class="doctor-title-row">
              <span class="doctor-title">{{ mode === 'usage' ? t('settingsPage.tabUsage') : t('doctor.title') }}</span>
              <span v-if="mode !== 'usage'" class="doctor-badge-cmd">airhelm doctor</span>
            </div>
            <div class="doctor-sub-row">
              <span class="host-pill" :class="isOnline ? 'is-online' : 'is-offline'" :title="currentHostname || t('doctor.localMac')">
                <span class="dot"></span>
                <span class="host-name-text">{{ currentHostname || t('doctor.localMac') }}</span>
              </span>
              <span v-if="mode !== 'usage' && reportVersion" class="ver-pill">v{{ reportVersion }}</span>
              <span v-if="mode !== 'usage' && formattedTime" class="time-pill">{{ t('doctor.checkedAt', { time: formattedTime }) }}</span>
            </div>
          </div>
        </div>

        <div class="doctor-header-actions">
          <button
            type="button"
            class="btn-doctor-refresh"
            :class="{ 'is-spinning': isCurrentTabBusy }"
            :disabled="isCurrentTabBusy || (activeView !== 'stats' && !isOnline)"
            :title="t('doctor.refreshTitle')"
            @click="handleRefreshActive"
          >
            <span class="refresh-icon">🔄</span>
            <span class="btn-text">{{ t('common.refresh') }}</span>
          </button>
          <button v-if="!embedded" type="button" class="btn-doctor-close" :title="t('common.close')" @click="close">✕</button>
        </div>
      </div>

      <!-- 模式切换 Tabs (体检卡片 / Worktrees / 用量周报) -->
      <div v-if="props.device && mode !== 'usage'" class="doctor-view-tabs">
        <button
          type="button"
          class="doctor-view-tab"
          :class="{ 'is-active': activeView === 'cards' }"
          @click="activeView = 'cards'"
        >
          <span>{{ t('doctor.tabCards', { count: report?.categories?.length || 5 }) }}</span>
        </button>
        <button
          v-if="isOnline"
          type="button"
          class="doctor-view-tab"
          :class="{ 'is-active': activeView === 'worktrees' }"
          @click="switchToWorktrees"
        >
          <span>{{ t('doctor.tabWorktrees') }}</span>
          <span v-if="worktreesData && worktreesData.totalCount > 0" class="tab-count-pill">
            {{ worktreesData.totalCount }}/{{ worktreesData.maxWorktrees }}
          </span>
        </button>
        <button
          v-if="mode === 'all'"
          type="button"
          class="doctor-view-tab"
          :class="{ 'is-active': activeView === 'stats' }"
          @click="switchToStats"
        >
          <span>{{ t('doctor.tabStats') }}</span>
        </button>
      </div>

      <!-- 抽屉主体内容区 (可滚动) -->
      <div class="doctor-body">
        <!-- 视图 C: 本地 Worktree 可视化治理 -->
        <div v-if="activeView === 'worktrees'" class="obs-panel">
          <div v-if="worktreesLoading && !worktreesData" class="doctor-loading-state">
            <div class="spinner-circle"></div>
            <div class="loading-label">{{ t('doctor.worktreesLoading') }}</div>
          </div>
          <div v-else-if="worktreesError && !worktreesData" class="obs-error-card">
            <div>{{ worktreesError }}</div>
            <button type="button" class="btn-footer-refresh" @click="fetchWorktrees">{{ t('common.retry') }}</button>
          </div>
          <template v-else-if="worktreesData">
            <div class="wt-summary-card">
              <div class="wt-summary-top">
                <div class="wt-quota-block">
                  <div class="wt-metric-label">{{ t('doctor.worktreesQuota') }}</div>
                  <div class="wt-metric-value">
                    <strong>{{ worktreesData.totalCount }}</strong>
                    <span class="wt-metric-sub">/ {{ worktreesData.maxWorktrees }}</span>
                  </div>
                </div>
                <div class="wt-quota-block">
                  <div class="wt-metric-label">{{ t('doctor.worktreesDisk') }}</div>
                  <div class="wt-metric-value">
                    <strong>{{ formatBytes(worktreesData.totalSizeBytes) }}</strong>
                  </div>
                </div>
                <div class="wt-prune-wrap">
                  <button
                    type="button"
                    class="btn-wt-prune"
                    :disabled="worktreesPruning || worktreesData.prunableCount === 0"
                    @click="handlePruneIdle"
                  >
                    {{ worktreesPruning ? t('doctor.worktreesPruning') : t('doctor.worktreesPruneIdle', { count: worktreesData.prunableCount }) }}
                  </button>
                </div>
              </div>
              <div class="wt-progress-track">
                <div
                  class="wt-progress-fill"
                  :class="quotaBarClass"
                  :style="{ width: `${quotaPercent}%` }"
                ></div>
              </div>
              <div class="wt-policy-meta">
                <span>{{ t('doctor.worktreesTtl', { hours: worktreesData.idleTtlHours }) }}</span>
                <span v-if="worktreesData.worktreesDir" class="font-mono wt-dir-path">{{ worktreesData.worktreesDir }}</span>
              </div>
            </div>

            <div v-if="worktreesNotice" class="wt-notice-banner" :class="worktreesNoticeError ? 'is-error' : 'is-ok'">
              {{ worktreesNotice }}
            </div>

            <div v-if="worktreesData.items.length === 0" class="obs-empty-state">
              <div class="obs-empty-title">{{ t('doctor.worktreesEmpty') }}</div>
              <div class="obs-empty-sub">{{ t('doctor.worktreesEmptyHint') }}</div>
            </div>

            <div v-else class="wt-list">
              <div
                v-for="item in worktreesData.items"
                :key="item.path"
                class="wt-row"
              >
                <div class="wt-row-main">
                  <div class="wt-row-head">
                    <span class="wt-name font-mono">{{ item.name }}</span>
                    <span v-if="item.repoName" class="wt-chip">{{ item.repoName }}</span>
                    <span v-if="item.branch" class="wt-chip is-branch font-mono">{{ item.branch }}</span>
                    <span
                      class="wt-status-pill"
                      :class="item.running ? 'is-running' : item.dirty ? 'is-dirty' : item.prunable ? 'is-prunable' : 'is-idle'"
                    >
                      {{ item.running ? t('doctor.worktreesRunning') : item.dirty ? t('doctor.worktreesDirty') : item.prunable ? t('doctor.worktreesPrunable') : t('doctor.worktreesIdle') }}
                    </span>
                  </div>
                  <div class="wt-row-sub">
                    <span v-if="item.taskTitle" class="wt-task-title">{{ item.taskTitle }}</span>
                    <span class="wt-size">{{ formatBytes(item.sizeBytes) }}</span>
                    <span v-if="!item.running && item.idleHours !== undefined" class="wt-age">
                      {{ t('doctor.worktreesIdleAge', { hours: item.idleHours }) }}
                    </span>
                  </div>
                </div>
                <div class="wt-row-actions">
                  <button
                    type="button"
                    class="btn-wt-remove"
                    :class="{ 'is-danger': item.dirty }"
                    :disabled="item.running || worktreesPruning"
                    @click="handleRemoveOneWorktree(item)"
                  >
                    {{ item.dirty ? t('doctor.worktreesRemoveDirty') : t('doctor.worktreesRemove') }}
                  </button>
                </div>
              </div>
            </div>
          </template>
        </div>

        <!-- 视图 D: 轻量 Token / 耗时周报 -->
        <div v-else-if="activeView === 'stats'" class="obs-panel">
          <div class="stats-toolbar">
            <div class="stats-segmented">
              <button
                type="button"
                class="stats-seg-btn"
                :class="{ 'is-active': statsDays === 7 }"
                @click="setStatsDays(7)"
              >
                {{ t('doctor.statsRange7d') }}
              </button>
              <button
                type="button"
                class="stats-seg-btn"
                :class="{ 'is-active': statsDays === 30 }"
                @click="setStatsDays(30)"
              >
                {{ t('doctor.statsRange30d') }}
              </button>
            </div>
            <div class="stats-segmented">
              <button
                type="button"
                class="stats-seg-btn"
                :class="{ 'is-active': statsGroupBy === 'engine' }"
                @click="statsGroupBy = 'engine'"
              >
                {{ t('doctor.statsGroupEngine') }}
              </button>
              <button
                type="button"
                class="stats-seg-btn"
                :class="{ 'is-active': statsGroupBy === 'project' }"
                @click="statsGroupBy = 'project'"
              >
                {{ t('doctor.statsGroupProject') }}
              </button>
            </div>
          </div>

          <div v-if="statsLoading && !statsData" class="doctor-loading-state">
            <div class="spinner-circle"></div>
            <div class="loading-label">{{ t('doctor.statsLoading') }}</div>
          </div>
          <div v-else-if="statsError && !statsData" class="obs-error-card">
            <div>{{ statsError }}</div>
            <button type="button" class="btn-footer-refresh" @click="fetchWeeklyStats">{{ t('common.retry') }}</button>
          </div>
          <template v-else-if="statsData">
            <div class="stats-kpi-grid">
              <div class="stats-kpi-card">
                <div class="stats-kpi-label">{{ t('doctor.statsTotalTasks') }}</div>
                <div class="stats-kpi-val">{{ statsData.totalTasks }}</div>
                <div class="stats-kpi-sub">{{ t('doctor.statsTotalTurns') }}: {{ statsData.totalTurns }}</div>
              </div>
              <div class="stats-kpi-card">
                <div class="stats-kpi-label">{{ t('doctor.statsTotalDuration') }}</div>
                <div class="stats-kpi-val">{{ formatDuration(statsData.totalDurationSec) }}</div>
                <div class="stats-kpi-sub">{{ statsDays }}d</div>
              </div>
              <div class="stats-kpi-card">
                <div class="stats-kpi-label">{{ t('doctor.statsTotalTokens') }}</div>
                <div class="stats-kpi-val">{{ formatTokens(statsData.totalTokens) }}</div>
                <div class="stats-kpi-sub">
                  {{ formatTokens(statsData.totalInputTokens) }} / {{ formatTokens(statsData.totalOutputTokens) }}
                </div>
              </div>
              <div class="stats-kpi-card">
                <div class="stats-kpi-label">{{ t('doctor.statsTotalCost') }}</div>
                <div class="stats-kpi-val">{{ formatCost(statsData.totalCostUsd) }}</div>
                <div class="stats-kpi-sub">USD</div>
              </div>
            </div>

            <div v-if="activeStatsBuckets.length === 0" class="obs-empty-state">
              <div class="obs-empty-title">{{ t('doctor.statsEmpty') }}</div>
            </div>

            <div v-else class="stats-bucket-list">
              <div
                v-for="bucket in activeStatsBuckets"
                :key="bucket.key"
                class="stats-bucket-row"
              >
                <div class="stats-bucket-top">
                  <div class="stats-bucket-name-wrap">
                    <span class="stats-bucket-name">{{ bucketLabel(bucket) }}</span>
                    <span class="stats-bucket-meta">
                      {{ t('doctor.statsTurnsCount', { tasks: bucket.tasks, turns: bucket.turns }) }}
                    </span>
                  </div>
                  <div class="stats-bucket-nums">
                    <span class="stats-num-strong">{{ formatTokens(bucket.totalTokens) }}</span>
                    <span class="stats-num-muted">{{ formatDuration(bucket.durationSec) }}</span>
                    <span v-if="bucket.costUsd > 0" class="stats-num-cost">{{ formatCost(bucket.costUsd) }}</span>
                  </div>
                </div>
                <div class="stats-bar-track">
                  <div class="stats-bar-fill" :style="{ width: `${bucketRatio(bucket)}%` }"></div>
                </div>
                <div v-if="bucket.totalTokens > 0" class="stats-bucket-foot font-mono">
                  {{ t('doctor.statsTokenDetail', { in: formatTokens(bucket.inputTokens), out: formatTokens(bucket.outputTokens), cache: formatTokens(bucket.cacheReadTokens) }) }}
                </div>
              </div>
            </div>
          </template>
        </div>

        <!-- 1. 加载中骨架 -->
        <div v-else-if="loading" class="doctor-loading-state">
          <div class="spinner-circle"></div>
          <div class="loading-label">{{ t('doctor.loading') }}</div>
        </div>

        <!-- 2. 设备离线提示 -->
        <div v-else-if="!isOnline" class="doctor-offline-state">
          <div class="offline-hero-card">
            <div class="offline-icon">⚠️</div>
            <div class="offline-title">{{ t('doctor.offlineTitle') }}</div>
            <div class="offline-desc">
              {{ t('doctor.offlineDescPrefix') }} <code>airhelm</code> {{ t('doctor.offlineDescSuffix') }}
            </div>

            <div class="offline-action-box">
              <div class="box-label">{{ t('doctor.offlineInstallHint') }}</div>
              <div class="cli-cmd-row">
                <code class="cmd-text">{{ daemonInstallCommand }}</code>
                <button
                  type="button"
                  class="btn-copy-cmd"
                  @click="copyText(daemonInstallCommand, 'daemon-cmd')"
                >
                  {{ copiedKey === 'daemon-cmd' ? t('common.copiedCheck') : t('doctor.copyCmd') }}
                </button>
              </div>
              <div class="cmd-hint" style="font-size: 11px; opacity: 0.8; margin-top: 4px; margin-bottom: 8px;">
                {{ t('doctor.offlineUpPrefix') }} <code>airhelm</code>{{ t('doctor.offlineUpSuffix') }} <code>airhelm up -d</code>
              </div>
              <div class="cli-cmd-row mt-2">
                <code class="cmd-text">airhelm doctor</code>
                <button
                  type="button"
                  class="btn-copy-cmd"
                  @click="copyText('airhelm doctor', 'doctor-cmd')"
                >
                  {{ copiedKey === 'doctor-cmd' ? t('common.copiedCheck') : t('doctor.copyCmd') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- 3. 在线且有体检结果 -->
        <div v-else-if="report" class="doctor-report-stack">
          <!-- 总体健康状态总览卡片 -->
          <div
            class="doctor-summary-banner"
            :class="`is-${report.overallStatus}`"
          >
            <div class="banner-left">
              <span class="banner-badge">
                {{ report.overallStatus === 'ok' ? t('doctor.statusOk') : report.overallStatus === 'warn' ? t('doctor.statusWarn') : t('doctor.statusError') }}
              </span>
              <span class="banner-summary-text">{{ report.summary }}</span>
            </div>
          </div>

          <!-- 视图 A: 结构化检查板块 -->
          <div v-if="activeView === 'cards'" class="doctor-categories-list">
            <div
              v-for="cat in report.categories"
              :key="cat.key"
              class="category-card"
              :class="`cat-status-${cat.status}`"
            >
              <div class="category-header">
                <div class="cat-title-wrap">
                  <span class="cat-icon">{{ cat.icon }}</span>
                  <span class="cat-title">{{ cat.title }}</span>
                </div>
                <span class="cat-status-tag" :class="`tag-${cat.status}`">
                  {{ cat.status === 'ok' ? t('doctor.catOk') : cat.status === 'warn' ? t('doctor.catWarn') : cat.status === 'error' ? t('doctor.catError') : t('doctor.catInfo') }}
                </span>
              </div>

              <div class="category-items">
                <div
                  v-for="item in cat.items"
                  :key="item.key"
                  class="check-item-row"
                  :class="`item-status-${item.status}`"
                >
                  <div class="item-left">
                    <span class="item-status-icon">
                      {{ item.status === 'ok' ? '✓' : item.status === 'warn' ? '⚠️' : item.status === 'error' ? '❌' : 'ℹ️' }}
                    </span>
                    <div class="item-content">
                      <div class="item-title">{{ item.title }}</div>
                      <div class="item-msg font-mono">{{ item.message }}</div>
                    </div>
                  </div>

                  <div v-if="item.action" class="item-right">
                    <button
                      type="button"
                      class="btn-item-action"
                      :title="t('doctor.copyFixCmd', { cmd: item.action })"
                      @click="copyText(item.action, item.key)"
                    >
                      <span class="action-cmd">{{ item.action }}</span>
                      <span class="action-btn-text">
                        {{ copiedKey === item.key ? t('common.copiedCheck') : t('common.copy') }}
                      </span>
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </div>

        </div>
        <div v-else class="doctor-loading-state">
          <div>{{ t('doctor.emptyState') }}</div>
          <button v-if="isOnline" type="button" class="btn-footer-refresh" @click="handleRefresh">{{ t('doctor.retryNow') }}</button>
        </div>
      </div>

      <!-- 底部控制栏 -->
      <div v-if="mode !== 'usage'" class="doctor-footer">
        <div class="footer-left-tip">
          <span>{{ t('doctor.footerTip') }}</span>
        </div>
        <div class="footer-actions">
          <button v-if="!embedded" type="button" class="btn-footer-close" @click="close">{{ t('common.close') }}</button>
          <button
            type="button"
            class="btn-footer-refresh"
            :disabled="isCurrentTabBusy || (activeView !== 'stats' && !isOnline)"
            @click="handleRefreshActive"
          >
            {{ isCurrentTabBusy ? t('doctor.rechecking') : t('doctor.recheck') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import {
  getAgentDoctor,
  postRefreshAgentDoctor,
  readCachedAgentDoctor,
  writeCachedAgentDoctor,
  getAgentWorktrees,
  pruneAgentWorktrees,
  getAgentWeeklyStats,
  type DoctorReport,
  type AgentDoctorResponse,
  type PairedDeviceInfo,
  type WorktreesResponse,
  type WorktreeItem,
  type WeeklyStatsResponse,
  type WeeklyStatsBucket,
} from '@agent/api/agent'
import { deviceDisplayName, useAgentAuthStore } from '@agent/stores/agentAuth'
import { buildInstallCommand } from '@agent/utils/installCommand'
import { t } from '@agent/i18n'

const props = withDefaults(defineProps<{
  visible?: boolean
  device: PairedDeviceInfo | null
  embedded?: boolean
  mode?: 'all' | 'diagnostics' | 'usage'
}>(), {
  visible: false,
  embedded: false,
  mode: 'all',
})

const isVisible = computed(() => props.embedded || props.visible)

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'refreshed'): void
}>()

const agentAuth = useAgentAuthStore()
const loading = ref(false)
const refreshing = ref(false)
const activeView = ref<'cards' | 'worktrees' | 'stats'>(props.mode === 'usage' ? 'stats' : 'cards')
const doctorData = ref<AgentDoctorResponse | null>(null)
const copiedKey = ref<string | null>(null)
let doctorRequestId = 0

// Worktrees state
const worktreesLoading = ref(false)
const worktreesPruning = ref(false)
const worktreesError = ref('')
const worktreesNotice = ref('')
const worktreesNoticeError = ref(false)
const worktreesData = ref<WorktreesResponse | null>(null)

// Weekly usage stats state
const statsLoading = ref(false)
const statsError = ref('')
const statsDays = ref<7 | 30>(7)
const statsGroupBy = ref<'engine' | 'project'>('engine')
const statsData = ref<WeeklyStatsResponse | null>(null)

const isOnline = computed(() => props.device?.online ?? false)
const currentHostname = computed(() => props.device ? deviceDisplayName(props.device) : '')
const daemonInstallCommand = computed(() => {
  return buildInstallCommand({ enrollMode: agentAuth.enrollMode, daemon: true })
})

const report = computed<DoctorReport | undefined>(() => {
  return doctorData.value?.report
})

const reportVersion = computed(() => {
  return report.value?.version || ''
})

const formattedTime = computed(() => {
  if (!report.value?.timestamp) return ''
  const d = new Date(report.value.timestamp * 1000)
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
})

const isCurrentTabBusy = computed(() => {
  if (activeView.value === 'worktrees') return worktreesLoading.value || worktreesPruning.value
  if (activeView.value === 'stats') return statsLoading.value
  return refreshing.value || loading.value
})

const quotaPercent = computed(() => {
  if (!worktreesData.value || worktreesData.value.maxWorktrees <= 0) return 0
  return Math.min(100, Math.round((worktreesData.value.totalCount / worktreesData.value.maxWorktrees) * 100))
})

const quotaBarClass = computed(() => {
  if (quotaPercent.value >= 90) return 'is-danger'
  if (quotaPercent.value >= 70) return 'is-warn'
  return 'is-ok'
})

const activeStatsBuckets = computed<WeeklyStatsBucket[]>(() => {
  if (!statsData.value) return []
  return statsGroupBy.value === 'engine' ? (statsData.value.byEngine || []) : (statsData.value.byProject || [])
})

const maxBucketMetric = computed(() => {
  const list = activeStatsBuckets.value
  if (list.length === 0) return 1
  const maxTok = Math.max(...list.map(b => b.totalTokens || 0))
  if (maxTok > 0) return maxTok
  const maxDur = Math.max(...list.map(b => b.durationSec || 0))
  if (maxDur > 0) return maxDur
  return Math.max(1, ...list.map(b => b.tasks || 0))
})

const bucketRatio = (b: WeeklyStatsBucket) => {
  const list = activeStatsBuckets.value
  const hasTok = list.some(x => (x.totalTokens || 0) > 0)
  const val = hasTok ? (b.totalTokens || 0) : ((b.durationSec || 0) > 0 ? b.durationSec : b.tasks)
  return Math.max(4, Math.min(100, Math.round((val / maxBucketMetric.value) * 100)))
}

const bucketLabel = (b: WeeklyStatsBucket) => {
  if (b.key === '_unassigned' || !b.label) {
    return t('doctor.statsUnassigned')
  }
  return b.label
}

const formatBytes = (bytes: number): string => {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 100 || idx === 0 ? Math.round(val) : val.toFixed(1)} ${units[idx]}`
}

const formatDuration = (sec: number): string => {
  if (!sec || sec <= 0) return '0s'
  const total = Math.round(sec)
  if (total < 60) return `${total}s`
  const mins = Math.floor(total / 60)
  const remSec = total % 60
  if (mins < 60) return remSec > 0 ? `${mins}m ${remSec}s` : `${mins}m`
  const hrs = Math.floor(mins / 60)
  const remMin = mins % 60
  return remMin > 0 ? `${hrs}h ${remMin}m` : `${hrs}h`
}

const formatTokens = (n: number): string => {
  if (!n || n <= 0) return '0'
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return String(n)
}

const formatCost = (usd: number): string => {
  if (!usd || usd <= 0) return '--'
  if (usd < 0.01) return `$${usd.toFixed(4)}`
  return `$${usd.toFixed(2)}`
}

const close = () => {
  emit('update:visible', false)
}

const copyText = async (text: string, key: string) => {
  try {
    if (navigator?.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
    }
    copiedKey.value = key
    setTimeout(() => {
      if (copiedKey.value === key) {
        copiedKey.value = null
      }
    }, 2000)
  } catch (err) {
    console.error('Failed to copy', err)
  }
}

const fetchWorktrees = async () => {
  const deviceId = props.device?.deviceId
  if (!deviceId || !isOnline.value) return
  worktreesLoading.value = true
  worktreesError.value = ''
  try {
    worktreesData.value = await getAgentWorktrees(deviceId)
  } catch (err: any) {
    worktreesError.value = err?.message || t('doctor.worktreesLoadError')
  } finally {
    worktreesLoading.value = false
  }
}

const handlePruneIdle = async () => {
  const deviceId = props.device?.deviceId
  if (!deviceId || !isOnline.value || worktreesPruning.value) return
  worktreesPruning.value = true
  worktreesNotice.value = ''
  worktreesNoticeError.value = false
  try {
    const res = await pruneAgentWorktrees({ deviceId, mode: 'idle' })
    if (res.snapshot) {
      worktreesData.value = res.snapshot
    }
    if (res.removedCount > 0) {
      worktreesNotice.value = t('doctor.worktreesPrunedMsg', {
        count: res.removedCount,
        size: formatBytes(res.freedBytes),
      })
    } else {
      worktreesNotice.value = res.errors?.[0] || t('doctor.worktreesNonePruned')
      worktreesNoticeError.value = Boolean(res.errors?.length)
    }
  } catch (err: any) {
    worktreesNotice.value = err?.message || t('doctor.worktreesLoadError')
    worktreesNoticeError.value = true
  } finally {
    worktreesPruning.value = false
  }
}

const handleRemoveOneWorktree = async (item: WorktreeItem) => {
  const deviceId = props.device?.deviceId
  if (!deviceId || !isOnline.value || item.running || worktreesPruning.value) return
  worktreesPruning.value = true
  worktreesNotice.value = ''
  worktreesNoticeError.value = false
  try {
    const res = await pruneAgentWorktrees({
      deviceId,
      mode: 'path',
      path: item.path,
      forceDirty: Boolean(item.dirty),
    })
    if (res.snapshot) {
      worktreesData.value = res.snapshot
    }
    if (res.removedCount > 0) {
      worktreesNotice.value = t('doctor.worktreesPrunedMsg', {
        count: res.removedCount,
        size: formatBytes(res.freedBytes),
      })
    } else if (res.errors?.length) {
      worktreesNotice.value = res.errors[0]
      worktreesNoticeError.value = true
    }
  } catch (err: any) {
    worktreesNotice.value = err?.message || t('doctor.worktreesLoadError')
    worktreesNoticeError.value = true
  } finally {
    worktreesPruning.value = false
  }
}

const fetchWeeklyStats = async () => {
  const deviceId = props.device?.deviceId
  if (!deviceId) return
  statsLoading.value = true
  statsError.value = ''
  try {
    statsData.value = await getAgentWeeklyStats(deviceId, statsDays.value)
  } catch (err: any) {
    statsError.value = err?.message || t('doctor.statsLoadError')
  } finally {
    statsLoading.value = false
  }
}

const setStatsDays = (days: 7 | 30) => {
  if (statsDays.value === days) return
  statsDays.value = days
  void fetchWeeklyStats()
}

const switchToWorktrees = () => {
  activeView.value = 'worktrees'
  if (!worktreesData.value && !worktreesLoading.value) {
    void fetchWorktrees()
  }
}

const switchToStats = () => {
  activeView.value = 'stats'
  if (!statsData.value && !statsLoading.value) {
    void fetchWeeklyStats()
  }
}

const fetchDoctorReport = async (deviceId: string, requestId: number, retryMissing = true) => {
  try {
    for (let attempt = 0; attempt < (retryMissing ? 4 : 1); attempt++) {
      const res = await getAgentDoctor(deviceId)
      if (requestId !== doctorRequestId) return
      if (res?.report || !res?.isOnline || !retryMissing || attempt === 3) {
        if (res?.report || !doctorData.value?.report) {
          doctorData.value = res
        }
        writeCachedAgentDoctor(agentAuth.sessionId, deviceId, res)
        return
      }
      await new Promise(resolve => setTimeout(resolve, 600))
      if (requestId !== doctorRequestId || !isVisible.value) return
    }
  } catch (err) {
    console.error('Failed to fetch doctor report', err)
  } finally {
    if (requestId === doctorRequestId) {
      loading.value = false
      refreshing.value = false
    }
  }
}

const handleRefresh = async () => {
  const deviceId = props.device?.deviceId
  if (!deviceId || !isOnline.value) return
  const requestId = ++doctorRequestId
  const prevTimestamp = report.value?.timestamp || 0
  refreshing.value = true
  try {
    await postRefreshAgentDoctor(deviceId)
    for (let attempt = 0; attempt < 6; attempt++) {
      await new Promise(resolve => setTimeout(resolve, 350))
      if (requestId !== doctorRequestId) return
      const res = await getAgentDoctor(deviceId)
      if (requestId !== doctorRequestId) return
      if (res?.report) {
        doctorData.value = res
        writeCachedAgentDoctor(agentAuth.sessionId, deviceId, res)
        if ((res.report.timestamp || 0) !== prevTimestamp) {
          break
        }
      }
    }
  } catch (err) {
    console.error('Failed to refresh doctor report', err)
  } finally {
    if (requestId === doctorRequestId) {
      refreshing.value = false
      loading.value = false
    }
  }
  if (requestId === doctorRequestId) emit('refreshed')
}

const handleRefreshActive = () => {
  if (activeView.value === 'worktrees') {
    void fetchWorktrees()
    return
  }
  if (activeView.value === 'stats') {
    void fetchWeeklyStats()
    return
  }
  void handleRefresh()
}

watch(
  [isVisible, () => props.device?.deviceId, isOnline, () => agentAuth.sessionId, () => props.mode],
  ([visible, deviceId, online, sessionId, mode], prev) => {
    const [prevVisible, prevDeviceId, prevOnline, prevSessionId, prevMode] = prev || []
    const sameTarget = visible && prevVisible && deviceId === prevDeviceId && online === prevOnline && sessionId === prevSessionId && mode === prevMode
    if (sameTarget) return

    if (deviceId !== prevDeviceId || sessionId !== prevSessionId || mode !== prevMode) {
      worktreesData.value = null
      worktreesError.value = ''
      worktreesNotice.value = ''
      statsData.value = null
      statsError.value = ''
      activeView.value = mode === 'usage' ? 'stats' : 'cards'
    }

    if (mode === 'usage') {
      loading.value = false
      if (visible && deviceId && sessionId) {
        void fetchWeeklyStats()
      }
      return
    }

    const requestId = ++doctorRequestId
    refreshing.value = false
    if (!visible || !deviceId || !online || !sessionId) {
      loading.value = false
      if (!online || deviceId !== prevDeviceId || sessionId !== prevSessionId) {
        doctorData.value = null
      }
      return
    }

    const cached = readCachedAgentDoctor(sessionId, deviceId)
    if (cached?.report) {
      doctorData.value = cached
      loading.value = false
    } else {
      doctorData.value = null
      loading.value = true
    }
    void fetchDoctorReport(deviceId, requestId)
  },
  { immediate: true }
)
</script>

<style scoped>
.doctor-drawer-overlay {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  z-index: 1200;
  display: flex;
  justify-content: center;
  align-items: flex-end;
}

.doctor-embedded-wrap {
  width: 100%;
}

.doctor-drawer-card {
  width: 100%;
  max-width: 760px;
  max-height: 86vh;
  max-height: 86dvh;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-bottom: none;
  border-radius: 18px 18px 0 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 -8px 30px rgba(0, 0, 0, 0.18);
  will-change: transform;
  animation: slideUp 0.18s cubic-bezier(0.16, 1, 0.3, 1);
}

.doctor-drawer-card.is-embedded {
  max-width: none;
  max-height: none;
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 14px;
  box-shadow: none;
  animation: none;
}

.doctor-drawer-card.is-embedded .doctor-body {
  overflow: visible;
  padding-bottom: 18px;
}

.doctor-drawer-card.is-embedded .doctor-footer {
  padding-bottom: 10px;
}

.drawer-drag-pill {
  width: 36px;
  height: 4px;
  border-radius: 2px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 8px auto 2px;
  flex-shrink: 0;
}

/* 顶部标题栏 */
.doctor-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
  flex-shrink: 0;
}

.doctor-header-main {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  flex: 1;
}

.doctor-icon-box {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  background: var(--agent-green-surface, #f0fdf4);
  border: 1px solid var(--agent-green-border, #bbf7d0);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 18px;
  flex-shrink: 0;
}

.doctor-titles {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  flex: 1;
}

.doctor-title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 8px;
}

.doctor-title {
  font-size: 15px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
  white-space: nowrap;
}

.doctor-badge-cmd {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #475569);
  font-family: ui-monospace, monospace;
  white-space: nowrap;
  flex-shrink: 0;
}

.doctor-sub-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 11px;
}

.host-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 2px 7px;
  border-radius: 10px;
  font-size: 11px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #64748b);
  max-width: 140px;
  white-space: nowrap;
  flex-shrink: 1;
}

.host-name-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.host-pill.is-online {
  background: var(--agent-green-surface, #e6ffec);
  color: var(--agent-green-text, #16a34a);
}

.host-pill .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #9ca3af;
  flex-shrink: 0;
}

.host-pill.is-online .dot {
  background: #16a34a;
  box-shadow: 0 0 5px #16a34a;
}

.ver-pill {
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--agent-blue-surface, #e0f2fe);
  color: var(--agent-blue-text, #0284c7);
  font-weight: 600;
}

.time-pill {
  color: var(--agent-text-quiet, #94a3b8);
}

.doctor-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.btn-doctor-refresh {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 5px 10px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  color: var(--agent-text-secondary, #334155);
  border-radius: 8px;
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s ease;
  white-space: nowrap;
}

.btn-doctor-refresh:hover:not(:disabled) {
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #93c5fd);
  color: var(--agent-blue-text, #2563eb);
}

.btn-doctor-refresh.is-spinning .refresh-icon {
  animation: spin 0.8s linear infinite;
}

.btn-doctor-close {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #e2e8f0);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text-muted, #64748b);
  font-size: 13px;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: all 0.15s ease;
}

.btn-doctor-close:hover {
  background: var(--agent-red-surface, #fee2e2);
  border-color: var(--agent-red-border, #fca5a5);
  color: var(--agent-red-text, #ef4444);
}

/* 模式 Tabs */
.doctor-view-tabs {
  display: flex;
  align-items: center;
  background: var(--agent-canvas, #f8fafc);
  padding: 0 14px;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
  gap: 4px;
  overflow-x: auto;
  white-space: nowrap;
  scrollbar-width: none;
  flex-shrink: 0;
  min-height: 40px;
  height: 40px;
  box-sizing: border-box;
}
.doctor-view-tabs::-webkit-scrollbar {
  display: none;
}

.doctor-view-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 8px 12px;
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #64748b);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  border-bottom: 2px solid transparent;
  margin-bottom: -1px;
  height: 100%;
  box-sizing: border-box;
  transition: all 0.15s ease;
}

.doctor-view-tab.is-active {
  color: var(--agent-blue-text, #2563eb);
  border-bottom-color: currentColor;
}

.tab-count-pill {
  font-size: 10.5px;
  padding: 1px 5px;
  border-radius: 999px;
  background: var(--agent-soft, #e2e8f0);
  color: var(--agent-text-secondary, #475569);
  font-family: ui-monospace, monospace;
}

/* 主体滚动区 */
.doctor-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  -webkit-overflow-scrolling: touch;
  padding: 14px 18px 30px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.doctor-report-stack,
.obs-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.obs-error-card,
.obs-empty-state {
  padding: 24px 16px;
  border: 1px dashed var(--agent-border-strong, #cbd5e1);
  border-radius: 10px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  color: var(--agent-text-muted, #64748b);
  font-size: 12.5px;
}

.obs-empty-title {
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
}

.obs-empty-sub {
  font-size: 11.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

/* Worktree 可视化面板 */
.wt-summary-card {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 12px;
  background: var(--agent-canvas, #f8fafc);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.wt-summary-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.wt-quota-block {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.wt-metric-label {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
}

.wt-metric-value {
  font-size: 16px;
  color: var(--agent-text, #0f172a);
}

.wt-metric-sub {
  font-size: 12px;
  color: var(--agent-text-muted, #64748b);
  margin-left: 3px;
}

.btn-wt-prune {
  padding: 6px 12px;
  border-radius: 8px;
  border: 1px solid var(--agent-blue-border, #93c5fd);
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #2563eb);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.btn-wt-prune:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.wt-progress-track {
  height: 6px;
  border-radius: 999px;
  background: var(--agent-border, #e2e8f0);
  overflow: hidden;
}

.wt-progress-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.2s ease;
}

.wt-progress-fill.is-ok {
  background: #22c55e;
}

.wt-progress-fill.is-warn {
  background: #f59e0b;
}

.wt-progress-fill.is-danger {
  background: #ef4444;
}

.wt-policy-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
}

.wt-dir-path {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}

.wt-notice-banner {
  padding: 8px 12px;
  border-radius: 8px;
  font-size: 12px;
  font-weight: 500;
}

.wt-notice-banner.is-ok {
  background: var(--agent-green-surface, #f0fdf4);
  border: 1px solid var(--agent-green-border, #bbf7d0);
  color: var(--agent-green-text, #15803d);
}

.wt-notice-banner.is-error {
  background: var(--agent-red-surface, #fef2f2);
  border: 1px solid var(--agent-red-border, #fecaca);
  color: var(--agent-red-text, #b91c1c);
}

.wt-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.wt-row {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  padding: 10px 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.wt-row-main {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.wt-row-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.wt-name {
  font-size: 12.5px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
}

.wt-chip {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 5px;
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #475569);
}

.wt-chip.is-branch {
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #2563eb);
}

.wt-status-pill {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
}

.wt-status-pill.is-running {
  background: var(--agent-blue-surface, #dbeafe);
  color: var(--agent-blue-text, #1d4ed8);
}

.wt-status-pill.is-dirty {
  background: var(--agent-amber-surface, #fef3c7);
  color: var(--agent-amber-text, #b45309);
}

.wt-status-pill.is-prunable {
  background: var(--agent-green-surface, #dcfce7);
  color: var(--agent-green-text, #15803d);
}

.wt-status-pill.is-idle {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-muted, #64748b);
}

.wt-row-sub {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 11.5px;
  color: var(--agent-text-muted, #64748b);
}

.wt-task-title {
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wt-size {
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
}

.btn-wt-remove {
  padding: 4px 10px;
  border-radius: 6px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text-secondary, #334155);
  font-size: 11.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
}

.btn-wt-remove.is-danger {
  border-color: var(--agent-red-border, #fca5a5);
  color: var(--agent-red-text, #dc2626);
  background: var(--agent-red-surface, #fef2f2);
}

.btn-wt-remove:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

/* 轻量 Token / 耗时周报面板 */
.stats-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.stats-segmented {
  display: inline-flex;
  padding: 2px;
  border-radius: 8px;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
}

.stats-seg-btn {
  padding: 4px 10px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--agent-text-muted, #64748b);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.stats-seg-btn.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #0f172a);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.06);
}

.stats-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}

.stats-kpi-card {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  background: var(--agent-canvas, #f8fafc);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.stats-kpi-label {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
}

.stats-kpi-val {
  font-size: 17px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
}

.stats-kpi-sub {
  font-size: 10.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

.stats-bucket-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.stats-bucket-row {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.stats-bucket-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.stats-bucket-name-wrap {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.stats-bucket-name {
  font-size: 13px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
}

.stats-bucket-meta {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
}

.stats-bucket-nums {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.stats-num-strong {
  font-weight: 700;
  color: var(--agent-text, #0f172a);
}

.stats-num-muted {
  color: var(--agent-text-muted, #64748b);
}

.stats-num-cost {
  font-weight: 600;
  color: var(--agent-blue-text, #2563eb);
}

.stats-bar-track {
  height: 5px;
  border-radius: 999px;
  background: var(--agent-soft, #f1f5f9);
  overflow: hidden;
}

.stats-bar-fill {
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, #3b82f6, #6366f1);
}

.stats-bucket-foot {
  font-size: 10.5px;
  color: var(--agent-text-quiet, #94a3b8);
}

/* Loading 状态 */
.doctor-loading-state {
  padding: 40px 20px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  color: var(--agent-text-muted, #64748b);
}

.spinner-circle {
  width: 28px;
  height: 28px;
  border: 3px solid var(--agent-border, #e2e8f0);
  border-top-color: #2563eb;
  border-radius: 50%;
  animation: spin 0.7s linear infinite;
}

/* 离线状态 */
.doctor-offline-state {
  padding: 10px 0;
}

.offline-hero-card {
  background: var(--agent-amber-surface, #fffbeb);
  border: 1px solid var(--agent-amber-border, #fde68a);
  border-radius: 12px;
  padding: 18px;
  text-align: center;
}

.offline-icon {
  font-size: 32px;
  margin-bottom: 8px;
}

.offline-title {
  font-size: 15px;
  font-weight: 700;
  color: var(--agent-amber-text, #92400e);
  margin-bottom: 6px;
}

.offline-desc {
  font-size: 12px;
  color: var(--agent-amber-text, #b45309);
  line-height: 1.6;
  max-width: 520px;
  margin: 0 auto 16px;
}

.offline-action-box {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-amber-border, #fef3c7);
  border-radius: 8px;
  padding: 12px;
  text-align: left;
}

.box-label {
  font-size: 11px;
  font-weight: 600;
  color: var(--agent-amber-text, #78350f);
  margin-bottom: 8px;
}

.cli-cmd-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 6px;
  padding: 6px 10px;
}

.cmd-text {
  font-size: 12px;
  color: var(--agent-text, #0f172a);
  font-weight: 600;
  font-family: ui-monospace, monospace;
  min-width: 0;
  overflow-x: auto;
  white-space: nowrap;
}

.btn-copy-cmd {
  font-size: 11px;
  padding: 3px 8px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-blue-text, #2563eb);
  border-radius: 4px;
  cursor: pointer;
  flex-shrink: 0;
  white-space: nowrap;
}

.btn-copy-cmd:hover {
  background: var(--agent-blue-surface, #eff6ff);
}

.mt-2 {
  margin-top: 6px;
}

/* 总结条幅 */
.doctor-summary-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  border-radius: 10px;
  font-size: 12px;
  margin-bottom: 4px;
}

.doctor-summary-banner.is-ok {
  background: var(--agent-green-surface, #f0fdf4);
  border: 1px solid var(--agent-green-border, #bbf7d0);
  color: var(--agent-green-text, #166534);
}

.doctor-summary-banner.is-warn {
  background: var(--agent-amber-surface, #fffbeb);
  border: 1px solid var(--agent-amber-border, #fde68a);
  color: var(--agent-amber-text, #92400e);
}

.doctor-summary-banner.is-error {
  background: var(--agent-red-surface, #fef2f2);
  border: 1px solid var(--agent-red-border, #fecaca);
  color: var(--agent-red-text, #991b1b);
}

.banner-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.banner-badge {
  font-weight: 700;
  padding: 2px 7px;
  border-radius: 5px;
  background: rgba(var(--agent-surface-rgb, 255, 255, 255), 0.7);
  white-space: nowrap;
  flex-shrink: 0;
}

.banner-summary-text {
  font-weight: 500;
}

/* 结构化分类卡片 */
.doctor-categories-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.category-card {
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  overflow: hidden;
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03);
}

.category-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  background: var(--agent-canvas, #f8fafc);
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
}

.cat-title-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cat-icon {
  font-size: 15px;
}

.cat-title {
  font-size: 13px;
  font-weight: 700;
  color: var(--agent-text, #1e293b);
}

.cat-status-tag {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
}

.tag-ok {
  background: var(--agent-green-surface, #dcfce7);
  color: var(--agent-green-text, #15803d);
}

.tag-warn {
  background: var(--agent-amber-surface, #fef3c7);
  color: var(--agent-amber-text, #b45309);
}

.tag-error {
  background: var(--agent-red-surface, #fee2e2);
  color: var(--agent-red-text, #b91c1c);
}

.tag-info {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-muted, #64748b);
}

.category-items {
  padding: 4px 12px;
  display: flex;
  flex-direction: column;
}

.check-item-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px dashed var(--agent-border, #f1f5f9);
}

.check-item-row:last-child {
  border-bottom: none;
}

.item-left {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  flex: 1;
  min-width: 0;
}

.item-status-icon {
  font-size: 12px;
  line-height: 1.5;
  flex-shrink: 0;
}

.item-right {
  flex-shrink: 0;
}

.item-status-ok .item-status-icon {
  color: var(--agent-green-text, #16a34a);
}

.item-status-warn .item-status-icon {
  color: var(--agent-amber-text, #d97706);
}

.item-status-error .item-status-icon {
  color: var(--agent-red-text, #dc2626);
}

.item-status-info .item-status-icon {
  color: var(--agent-text-muted, #64748b);
}

.item-content {
  flex: 1;
  min-width: 0;
}

.item-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
}

.item-msg {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
  overflow-wrap: anywhere;
  word-break: normal;
  margin-top: 2px;
  line-height: 1.45;
}

.btn-item-action {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-blue-text, #2563eb);
  border-radius: 6px;
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
}

.btn-item-action:hover {
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #93c5fd);
}

.action-cmd {
  font-family: ui-monospace, monospace;
  max-width: 130px;
  overflow: hidden;
  text-overflow: ellipsis;
}

.action-btn-text {
  font-weight: 600;
}

/* 终端输出视图 */
.doctor-terminal-wrap {
  border-radius: 10px;
  overflow: hidden;
  background: #0f172a;
  border: 1px solid #1e293b;
}

.terminal-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  background: #1e293b;
  border-bottom: 1px solid #334155;
}

.terminal-dots {
  display: flex;
  gap: 5px;
}

.t-dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
}

.t-red {
  background: #ef4444;
}

.t-yellow {
  background: #eab308;
}

.t-green {
  background: #22c55e;
}

.terminal-title {
  font-size: 11px;
  color: var(--agent-text-quiet, #94a3b8);
  font-weight: 600;
}

.btn-copy-raw {
  font-size: 11px;
  padding: 2px 7px;
  border: 1px solid #475569;
  background: transparent;
  color: #cbd5e1;
  border-radius: 4px;
  cursor: pointer;
}

.btn-copy-raw:hover {
  background: #334155;
  color: #ffffff;
}

.doctor-terminal-box {
  margin: 0;
  padding: 12px 14px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  line-height: 1.5;
  color: #e2e8f0;
  background: #0f172a;
  overflow-x: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: normal;
}

/* 底部操作 */
.doctor-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 18px;
  padding-bottom: max(10px, env(safe-area-inset-bottom, 10px));
  border-top: 1px solid var(--agent-border, #f1f5f9);
  background: var(--agent-surface, #ffffff);
  flex-shrink: 0;
}

.footer-left-tip {
  font-size: 11px;
  color: var(--agent-text-quiet, #94a3b8);
}

.footer-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.btn-footer-close {
  padding: 7px 14px;
  border: 1px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #475569);
  border-radius: 8px;
  font-size: 12px;
  cursor: pointer;
}

.btn-footer-close:hover {
  background: var(--agent-canvas, #f8fafc);
}

.btn-footer-refresh {
  padding: 7px 16px;
  background: #2563eb;
  color: #ffffff;
  border: none;
  border-radius: 8px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.btn-footer-refresh:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.btn-footer-refresh:hover:not(:disabled) {
  background: #1d4ed8;
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

@keyframes spin {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

@keyframes slideUp {
  from {
    transform: translateY(100%);
  }
  to {
    transform: translateY(0);
  }
}

@media (max-width: 560px) {
  .stats-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 480px) {
  .doctor-drawer-card {
    border-radius: 16px 16px 0 0;
    max-height: 90vh;
    max-height: 90dvh;
  }
  .doctor-header {
    padding: 10px 14px;
  }
  .doctor-title {
    font-size: 14px;
  }
  .host-pill {
    max-width: 120px;
  }
  .btn-doctor-refresh .btn-text {
    display: none;
  }
  .btn-doctor-refresh {
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 8px;
  }
  .doctor-view-tab {
    padding: 8px 10px;
    font-size: 12px;
  }
  .doctor-body {
    padding: 12px 14px 28px;
  }
  .check-item-row {
    flex-direction: column;
    align-items: stretch;
    gap: 6px;
  }
  .item-right {
    padding-left: 20px;
  }
  .wt-row {
    flex-direction: column;
    align-items: stretch;
  }
  .wt-row-actions {
    display: flex;
    justify-content: flex-end;
  }
  .footer-left-tip {
    display: none;
  }
  .doctor-footer {
    justify-content: flex-end;
    padding: 8px 14px max(10px, env(safe-area-inset-bottom, 10px));
  }
}
</style>
