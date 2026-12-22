<template>
  <div v-if="visible" class="doctor-drawer-overlay" @click.self="close">
    <div class="doctor-drawer-card">
      <div class="drawer-drag-pill"></div>

      <!-- 顶部标题栏 -->
      <div class="doctor-header">
        <div class="doctor-header-main">
          <div class="doctor-icon-box">🩺</div>
          <div class="doctor-titles">
            <div class="doctor-title-row">
              <span class="doctor-title">{{ t('doctor.title') }}</span>
              <span class="doctor-badge-cmd">airhelm doctor</span>
            </div>
            <div class="doctor-sub-row">
              <span class="host-pill" :class="isOnline ? 'is-online' : 'is-offline'" :title="currentHostname || t('doctor.localMac')">
                <span class="dot"></span>
                <span class="host-name-text">{{ currentHostname || t('doctor.localMac') }}</span>
              </span>
              <span v-if="reportVersion" class="ver-pill">v{{ reportVersion }}</span>
              <span v-if="formattedTime" class="time-pill">{{ t('doctor.checkedAt', { time: formattedTime }) }}</span>
            </div>
          </div>
        </div>

        <div class="doctor-header-actions">
          <button
            type="button"
            class="btn-doctor-refresh"
            :class="{ 'is-spinning': refreshing || loading }"
            :disabled="refreshing || loading || !isOnline"
            :title="t('doctor.refreshTitle')"
            @click="handleRefresh"
          >
            <span class="refresh-icon">🔄</span>
            <span class="btn-text">{{ t('common.refresh') }}</span>
          </button>
          <button type="button" class="btn-doctor-close" :title="t('common.close')" @click="close">✕</button>
        </div>
      </div>

      <!-- 模式切换 Tabs (结构化体检卡片 vs 终端原始输出) -->
      <div v-if="!loading && isOnline && report" class="doctor-view-tabs">
        <button
          type="button"
          class="doctor-view-tab"
          :class="{ 'is-active': activeView === 'cards' }"
          @click="activeView = 'cards'"
        >
          <span>{{ t('doctor.tabCards', { count: report.categories?.length || 5 }) }}</span>
        </button>
        <button
          type="button"
          class="doctor-view-tab"
          :class="{ 'is-active': activeView === 'terminal' }"
          @click="activeView = 'terminal'"
        >
          <span>{{ t('doctor.tabTerminal') }}</span>
        </button>
      </div>

      <!-- 抽屉主体内容区 (可滚动) -->
      <div class="doctor-body">
        <!-- 1. 加载中骨架 -->
        <div v-if="loading" class="doctor-loading-state">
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

          <!-- 视图 A: 结构化 6 大检查板块 -->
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

          <!-- 视图 B: 终端控制台原始输出 (Raw Output) -->
          <div v-else class="doctor-terminal-wrap">
            <div class="terminal-toolbar">
              <span class="terminal-dots">
                <span class="t-dot t-red"></span>
                <span class="t-dot t-yellow"></span>
                <span class="t-dot t-green"></span>
              </span>
              <span class="terminal-title">{{ t('doctor.rawLogsTitle') }}</span>
              <button
                type="button"
                class="btn-copy-raw"
                @click="copyText(report.rawOutput || '', 'raw-output')"
              >
                {{ copiedKey === 'raw-output' ? t('common.copiedCheck') : t('doctor.copyAllLogs') }}
              </button>
            </div>
            <pre class="doctor-terminal-box"><code>{{ report.rawOutput }}</code></pre>
          </div>
        </div>
        <div v-else class="doctor-loading-state">
          <div>{{ t('doctor.emptyState') }}</div>
          <button v-if="isOnline" type="button" class="btn-footer-refresh" @click="handleRefresh">{{ t('doctor.retryNow') }}</button>
        </div>
      </div>

      <!-- 底部控制栏 -->
      <div class="doctor-footer">
        <div class="footer-left-tip">
          <span>{{ t('doctor.footerTip') }}</span>
        </div>
        <div class="footer-actions">
          <button type="button" class="btn-footer-close" @click="close">{{ t('common.close') }}</button>
          <button
            type="button"
            class="btn-footer-refresh"
            :disabled="refreshing || loading || !isOnline"
            @click="handleRefresh"
          >
            {{ refreshing ? t('doctor.rechecking') : t('doctor.recheck') }}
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
  type DoctorReport,
  type AgentDoctorResponse,
  type PairedDeviceInfo
} from '@agent/api/agent'
import { deviceDisplayName, useAgentAuthStore } from '@agent/stores/agentAuth'
import { buildInstallCommand } from '@agent/utils/installCommand'
import { t } from '@agent/i18n'

const props = defineProps<{
  visible: boolean
  device: PairedDeviceInfo | null
}>()

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'refreshed'): void
}>()

const agentAuth = useAgentAuthStore()
const loading = ref(false)
const refreshing = ref(false)
const activeView = ref<'cards' | 'terminal'>('cards')
const doctorData = ref<AgentDoctorResponse | null>(null)
const copiedKey = ref<string | null>(null)
let doctorRequestId = 0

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
      if (requestId !== doctorRequestId || !props.visible) return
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

watch(
  [() => props.visible, () => props.device?.deviceId, isOnline, () => agentAuth.sessionId],
  ([visible, deviceId, online, sessionId], prev) => {
    const [prevVisible, prevDeviceId, prevOnline, prevSessionId] = prev || []
    const sameTarget = visible && prevVisible && deviceId === prevDeviceId && online === prevOnline && sessionId === prevSessionId
    if (sameTarget) return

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

/* 模式 Tabs (加 flex-shrink 保护，杜绝遮挡) */
.doctor-view-tabs {
  display: flex;
  align-items: center;
  background: var(--agent-canvas, #f8fafc);
  padding: 0 14px;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
  gap: 6px;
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
  padding: 8px 14px;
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

.doctor-report-stack {
  display: flex;
  flex-direction: column;
  gap: 12px;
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

@keyframes fadeIn {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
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
  .footer-left-tip {
    display: none;
  }
  .doctor-footer {
    justify-content: flex-end;
    padding: 8px 14px max(10px, env(safe-area-inset-bottom, 10px));
  }
}
</style>
