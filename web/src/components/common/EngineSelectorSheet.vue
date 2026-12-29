<template>
  <div v-if="modelValue" class="model-picker-overlay" @click.self="close">
    <div class="model-picker-popover" @click.stop>
      <!-- ========================================== -->
      <!-- 视图 1: 引擎与强度主面板 (Level 1)          -->
      <!-- ========================================== -->
      <div v-if="currentStep === 'engine'" class="popover-view">
        <div class="popover-header">
          <div class="header-left">
            <span class="popover-title">{{ t('engine.pickerTitle') }}</span>
          </div>
          <button type="button" class="btn-popover-close" @click="close">✕</button>
        </div>

        <div class="view-content-scroll">
          <!-- 1. 当前选中配置与强度调节滑轨 (直接内嵌) -->
          <div class="current-config-card">
            <div class="current-config-top">
              <div class="config-title-row">
                <span class="config-lightning-icon">⚡</span>
                <span class="config-badge-label">{{ t('engine.currentConfig') }}</span>
              </div>
              <div class="config-summary-text">
                {{ formatCompactModelLabel(activeEngine, activeModel, effectiveEffort, engineOptions) }}
              </div>
            </div>

            <!-- Codex 风格水平滑轨 (嵌入在当前配置下方，仅当前模型支持思考档位时展示) -->
            <div v-if="effortStops.length > 0" class="effort-slider-wrap">
              <div class="effort-slider-track" @click="handleTrackClick">
                <div class="effort-slider-fill" :style="{ width: fillWidthStyle }"></div>

                <div
                  v-for="(stop, idx) in effortStops"
                  :key="stop.value"
                  class="slider-snap-dot"
                  :class="{ 'is-passed': idx <= activeEffortIndex }"
                  :style="{ left: dotLeftStyle(idx) }"
                  @click.stop="setEffort(stop.value)"
                ></div>

                <!-- 白色圆形悬浮滑块 Knob -->
                <div
                  class="slider-thumb-knob"
                  :style="{ left: knobLeftStyle }"
                ></div>
              </div>

              <!-- 底部档位标签 -->
              <div class="effort-scale-labels">
                <span
                  v-for="stop in effortStops"
                  :key="stop.value"
                  class="scale-label"
                  :class="{ 'is-active': effectiveEffort === stop.value }"
                  @click="setEffort(stop.value)"
                >
                  {{ stop.shortLabel }}
                </span>
              </div>
            </div>
          </div>

          <!-- 2. 切换引擎平台列表 -->
          <div class="section-title-row">
            <span class="section-title">{{ t('engine.selectPlatform') }}</span>
            <button type="button" class="engine-refresh-button" :disabled="refreshing" @click="emit('refresh')">
              {{ refreshing ? t('engine.checking') : t('engine.refreshStatus') }}
            </button>
          </div>

          <div class="engine-select-list">
            <div
              v-for="eng in visibleEngineOptions"
              :key="eng.value"
              class="engine-card-item"
              :class="{ 'is-active': activeEngine === eng.value }"
              @click="openModelSelection(eng.value)"
            >
              <div class="card-main-info">
                <span class="engine-title">{{ eng.label }}</span>
                <span v-if="eng.value !== 'codebuddy'" class="engine-quota-pill" :class="eng.balanceType || 'warning'">
                  {{ cleanBalance(eng) }}
                </span>
                <a v-else class="engine-quota-link" :href="quotaLinks.codebuddy.href" target="_blank" rel="noopener noreferrer" @click.stop>
                  {{ quotaLinks.codebuddy.label }} ↗
                </a>
              </div>
              <div class="card-action-col">
                <span v-if="activeEngine === eng.value" class="card-check">✓</span>
                <span class="card-chevron">›</span>
              </div>
            </div>
          </div>
          <div v-if="statusMessage || latestCheckedAt" class="engine-checked-at" role="status">
            {{ statusMessage || t('engine.lastChecked', { time: latestCheckedAt }) }}
          </div>
        </div>
      </div>

      <!-- ========================================== -->
      <!-- 视图 2: 纯净型号选择 (Level 2，极简无说明)  -->
      <!-- ========================================== -->
      <div v-else-if="currentStep === 'model'" class="popover-view">
        <div class="popover-header">
          <div class="header-left">
            <button v-if="!modelsOnly" type="button" class="btn-popover-back" @click="currentStep = 'engine'">
              ‹ {{ t('common.back') }}
            </button>
            <span class="popover-title">{{ t('engine.selectModelTitle', { engine: getEngineDisplayLabel(browsingEngine) }) }}</span>
          </div>
          <button type="button" class="btn-popover-close" @click="close">✕</button>
        </div>

        <div class="view-content-scroll">
          <!-- 思考档位 / 强度滑轨 (根据所选模型实际支持的档位动态展示) -->
          <div v-if="effortStops.length > 0" class="model-view-effort-card">
            <div class="effort-card-header">
              <span class="effort-card-title">{{ t('engine.effortTitle') }}</span>
              <span class="effort-card-badge">{{ formatEffortDisplayName(effectiveEffort) }}</span>
            </div>
            <div class="effort-slider-wrap">
              <div class="effort-slider-track" @click="handleTrackClick">
                <div class="effort-slider-fill" :style="{ width: fillWidthStyle }"></div>

                <div
                  v-for="(stop, idx) in effortStops"
                  :key="stop.value"
                  class="slider-snap-dot"
                  :class="{ 'is-passed': idx <= activeEffortIndex }"
                  :style="{ left: dotLeftStyle(idx) }"
                  @click.stop="setEffort(stop.value)"
                ></div>

                <!-- 白色圆形悬浮滑块 Knob -->
                <div
                  class="slider-thumb-knob"
                  :style="{ left: knobLeftStyle }"
                ></div>
              </div>

              <!-- 底部档位标签 -->
              <div class="effort-scale-labels">
                <span
                  v-for="stop in effortStops"
                  :key="stop.value"
                  class="scale-label"
                  :class="{ 'is-active': effectiveEffort === stop.value }"
                  @click="setEffort(stop.value)"
                >
                  {{ stop.shortLabel }}
                </span>
              </div>
            </div>
          </div>

          <section v-if="browsingEngineInfo" class="model-quota-info" aria-labelledby="model-quota-title">
            <div class="model-quota-header">
              <span id="model-quota-title" class="model-quota-title">{{ t('engine.remainingQuota') }}</span>
              <div class="model-quota-actions">
                <a v-if="browsingQuotaLink" class="model-quota-action" :href="browsingQuotaLink.href" target="_blank" rel="noopener noreferrer">
                  {{ browsingQuotaLink.label }} <span aria-hidden="true">↗</span>
                </a>
                <button v-if="browsingEngineInfo?.scopedQuotaRefresh || ['antigravity', 'codex', 'deepseek'].includes(browsingEngine)" type="button" class="model-quota-action" :disabled="refreshing" @click="emit('refresh', browsingEngine)">
                  {{ browsingEngineRefreshing ? t('engine.checking') : t('common.refresh') }}
                </button>
              </div>
            </div>
            <ul v-if="browsingQuota.metrics.length" class="model-quota-list">
              <li v-for="(metric, index) in browsingQuota.metrics" :key="index" class="model-quota-row">
                <span class="quota-row-info">
                  <span class="quota-metric-label">{{ metric.label }}</span>
                  <span v-if="metric.note" class="quota-metric-note">{{ metric.note }}</span>
                </span>
                <strong class="quota-metric-value" :class="{ 'quota-exhausted': metric.remaining === 0 }">{{ metric.value }}</strong>
              </li>
            </ul>
            <div v-else-if="cleanBalance(browsingEngineInfo) !== browsingQuotaLink?.label" class="model-quota-details">
              {{ cleanBalance(browsingEngineInfo) }}
            </div>
            <div v-if="browsingQuota.note" class="model-quota-details">{{ browsingQuota.note }}</div>
            <div v-if="statusMessage" class="model-quota-details" role="status">{{ statusMessage }}</div>
          </section>

          <div class="models-menu-list">
            <div
              v-for="m in browsingEngineCleanModels"
              :key="m.value"
              class="model-row-item"
              :class="{ 'is-active': isCurrentModelActive(browsingEngine, m.value) }"
              @click="onSelectModel(browsingEngine, m.value)"
            >
              <span class="model-name-text">{{ m.cleanLabel }}</span>
              <div class="model-row-action">
                <span v-if="isCurrentModelActive(browsingEngine, m.value)" class="model-check">✓</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import type { EngineInfo, EngineModelOption } from '@agent/api/agent'
import { BUILTIN_PLATFORMS } from '@agent/composables/tasks/useTasksStorage'
import { t } from '@agent/i18n'
import {
  localizeEngineBalance,
  localizeEngineQuotaNote,
  localizeModelLabel,
  localizeQuotaWindowLabel
} from '@agent/utils/engineI18n'
import {
  buildSelectedModelValue,
  formatCompactModelLabel,
  formatEffortDisplayName,
  formatEffortScaleLabel,
  getSupportedEffortsForModel,
  legacyEffortFromModel,
  normalizeModelValue,
  resolveEffortForModel,
  resolveValidModelForEngine,
  stripRedundantEffortSuffixFromLabel
} from '@agent/composables/useAgentEngines'

const props = withDefaults(defineProps<{
  modelValue: boolean
  currentEngine: string
  currentModel?: string
  engineOptions: EngineInfo[]
  selectedModelsMap?: Record<string, string>
  modelsOnly?: boolean
  refreshingEngine?: string | null
  statusMessage?: string
}>(), {
  modelsOnly: false
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'select-engine', engine: string): void
  (e: 'select-model', engine: string, model: string): void
  (e: 'refresh', engine?: string): void
}>()

// 视图导航：'engine' (主页面) | 'model' (具体型号列表)
const currentStep = ref<'engine' | 'model'>('engine')

// 正在查看型号的引擎 (默认恢复用户上次偏好的引擎或 antigravity)
const browsingEngine = ref(
  (typeof window !== 'undefined'
    ? localStorage.getItem('airhelm_preferred_engine') || localStorage.getItem('airhelm_platform_filter')
    : '') || 'antigravity'
)
const refreshing = computed(() => props.refreshingEngine != null)
const browsingEngineRefreshing = computed(() => props.refreshingEngine === '' || props.refreshingEngine === browsingEngine.value)

// 本地主导的实时响应式状态，杜绝由于父组件异步 Prop 导致的未即时刷新
const activeEngine = ref(
  props.currentEngine ||
  (typeof window !== 'undefined'
    ? localStorage.getItem('airhelm_preferred_engine') || localStorage.getItem('airhelm_platform_filter')
    : '') ||
  'antigravity'
)
type EffortLevel = string

const activeModel = ref('')
const activeEffort = ref<EffortLevel>('high')

function cleanBalance(engine: EngineInfo): string {
  const balance = engine.balance || ''
  if (!engine.balanceSource && (balance.includes('周 95%') || balance.includes('5小时 83%'))) {
    return t('engine.pendingCheck')
  }
  return localizeEngineBalance(balance)
}

const quotaLinks = computed(() => ({
  codex: { href: 'https://chatgpt.com/codex/settings/usage', label: t('engine.quotaLinkCodex') },
  deepseek: { href: 'https://platform.deepseek.com/usage', label: t('engine.quotaLinkDeepseek') },
  codebuddy: { href: 'https://www.codebuddy.cn/profile/usage', label: t('engine.quotaLinkCodebuddy') }
}))
const visibleEngineOptions = computed(() => {
  const list = props.engineOptions || []
  const hasAvailability = list.some(e => typeof e.available === 'boolean')
  if (!hasAvailability) return list
  return list.filter(e => {
    const val = (e.value || '').trim().toLowerCase()
    return e.available === true || (Boolean(val) && !BUILTIN_PLATFORMS.has(val))
  })
})
const browsingEngineInfo = computed(() => props.engineOptions.find(engine => engine.value === browsingEngine.value))
const browsingQuotaLink = computed(() => quotaLinks.value[browsingEngine.value as keyof typeof quotaLinks.value])

type QuotaMetric = {
  label: string
  value: string
  remaining?: number
  note?: string
}

const browsingQuota = computed(() => {
  const metrics: QuotaMetric[] = []
  const notes: string[] = []
  const engine = browsingEngineInfo.value
  if (!engine) return { metrics, note: '' }

  // The agent includes formatted details in its quota snapshot.
  for (const rawLine of (engine.quotaDetails || '').split('\n')) {
    const line = rawLine.trim()
    if (!line) continue

    const window = line.match(/^(.+) 剩余 (\d{1,3})%(?: · (.+) 重置)?$/)
    if (window && Number(window[2]) <= 100) {
      metrics.push({
        label: localizeQuotaWindowLabel(window[1]),
        value: `${window[2]}%`,
        remaining: Number(window[2]),
        note: window[3] && t('engine.windowReset', { window: window[3] })
      })
      continue
    }

    const balance = line.match(/^API 余额 ([¥$]\S+)(?: · 充值 (\S+) · 赠送 (\S+))?$/)
    if (balance) {
      metrics.push({
        label: balance[1].startsWith('¥') ? t('engine.apiBalanceCNY') : t('engine.apiBalanceUSD'),
        value: balance[1],
        note: balance[2] && t('engine.apiBalanceNote', { topup: balance[2], bonus: balance[3] })
      })
      continue
    }

    const creditBalance = line.match(/^积分余额 (.+)$/)
    if (creditBalance || line === '积分不限量') {
      metrics.push({ label: t('engine.creditBalance'), value: creditBalance?.[1] || t('engine.unlimited') })
    } else if (line !== engine.balance) {
      notes.push(localizeEngineQuotaNote(line))
    }
  }

  return { metrics, note: notes.join('\n') }
})

const latestCheckedAt = computed(() => {
  const timestamps = (props.engineOptions || [])
    .map(eng => eng.checkedAt ? new Date(eng.checkedAt).getTime() : 0)
    .filter(ts => Number.isFinite(ts) && ts > 0)
  if (timestamps.length === 0) return ''
  return new Date(Math.max(...timestamps)).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
})

// 读取持久化档位
function getPersistedEffort(engine: string, modelVal?: string): EffortLevel {
  const targetModel = modelVal || getSelectedModel(engine)
  const fromModel = legacyEffortFromModel(engine, targetModel)
  const saved = localStorage.getItem(`airhelm_preferred_effort_${engine}`) || ''
  return resolveEffortForModel(props.engineOptions, engine, targetModel, saved || fromModel || 'high')
}

function getSelectedModel(engine: string): string {
  if (activeEngine.value === engine && activeModel.value) {
    return resolveValidModelForEngine(props.engineOptions, engine, activeModel.value)
  }
  const fromProps = props.selectedModelsMap?.[engine]
  const fromStorage = localStorage.getItem(`airhelm_preferred_model_${engine}`) || localStorage.getItem(`airhelm_model_${engine}`) || ''
  const preferred = (fromProps && fromProps !== 'default') ? fromProps : fromStorage
  return resolveValidModelForEngine(props.engineOptions, engine, preferred)
}

// 初始化弹窗状态
watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      if (props.modelsOnly) {
        currentStep.value = 'model'
        const targetEng = props.currentEngine || 'antigravity'
        browsingEngine.value = targetEng
        activeEngine.value = targetEng
        const preferred = props.currentModel && props.currentModel !== 'default' ? props.currentModel : getSelectedModel(targetEng)
        activeModel.value = resolveValidModelForEngine(props.engineOptions, targetEng, preferred)
        activeEffort.value = getPersistedEffort(targetEng, activeModel.value)
        return
      }
      currentStep.value = 'engine'
      const initEngine = props.currentEngine && props.currentEngine !== 'codebuddy'
        ? props.currentEngine
        : (localStorage.getItem('airhelm_preferred_engine') !== 'codebuddy' ? localStorage.getItem('airhelm_preferred_engine') : '') || 'antigravity'
      activeEngine.value = initEngine
      const preferred = props.currentModel && props.currentModel !== 'default' ? props.currentModel : getSelectedModel(activeEngine.value)
      activeModel.value = resolveValidModelForEngine(props.engineOptions, activeEngine.value, preferred)
      activeEffort.value = getPersistedEffort(activeEngine.value, activeModel.value)
      browsingEngine.value = activeEngine.value
    }
  },
  { immediate: true }
)

// 当端侧动态模型列表刷新后，若当前指向已下线/旧缓存模型则自动对齐到真实有效模型
watch(
  () => props.engineOptions,
  () => {
    if (!props.modelValue) return
    const nextModel = resolveValidModelForEngine(props.engineOptions, activeEngine.value, activeModel.value)
    if (nextModel && nextModel !== activeModel.value) {
      activeModel.value = nextModel
      activeEffort.value = getPersistedEffort(activeEngine.value, nextModel)
    }
  },
  { deep: true }
)

// 引擎显示名称
function getEngineDisplayLabel(engKey: string): string {
  const found = (props.engineOptions || []).find(o => o.value === engKey)
  return found?.label || engKey || 'Antigravity'
}

const effortTargetEngine = computed(() => {
  return currentStep.value === 'model' && browsingEngine.value ? browsingEngine.value : (activeEngine.value || 'antigravity')
})

const effortTargetModel = computed(() => {
  const eng = effortTargetEngine.value
  return activeEngine.value === eng && activeModel.value
    ? activeModel.value
    : getSelectedModel(eng)
})

const effortStops = computed<Array<{ value: EffortLevel; shortLabel: string }>>(() => {
  const supported = getSupportedEffortsForModel(props.engineOptions, effortTargetEngine.value, effortTargetModel.value)
  return supported.map(value => ({
    value,
    shortLabel: formatEffortScaleLabel(value)
  }))
})

const effectiveEffort = computed<EffortLevel>(() => {
  return resolveEffortForModel(
    props.engineOptions,
    effortTargetEngine.value,
    effortTargetModel.value,
    activeEffort.value
  )
})

const activeEffortIndex = computed(() => {
  const idx = effortStops.value.findIndex(s => s.value === effectiveEffort.value)
  return idx >= 0 ? idx : Math.max(0, effortStops.value.length - 1)
})

function dotLeftStyle(idx: number): string {
  const count = effortStops.value.length
  if (idx <= 0 || count <= 1) return '18px'
  if (idx >= count - 1) return 'calc(100% - 18px)'
  const pct = (idx / (count - 1)) * 100
  return `calc(18px + (100% - 36px) * ${pct / 100})`
}

// 滑块位置与填充进度
const knobLeftStyle = computed(() => dotLeftStyle(activeEffortIndex.value))

const fillWidthStyle = computed(() => {
  const count = effortStops.value.length
  const idx = activeEffortIndex.value
  if (idx <= 0) return '38px'
  if (idx >= count - 1) return '100%'
  const ratio = idx / (count - 1)
  return `calc(33px + (100% - 36px) * ${ratio})`
})

// 直接在主页或型号页调节强度
function setEffort(effort: EffortLevel) {
  const engine = effortTargetEngine.value
  const raw = effortTargetModel.value
  const resolved = buildSelectedModelValue(props.engineOptions, engine, raw, effort)
  activeEffort.value = resolved.effort
  activeEngine.value = engine
  if (resolved.effort) {
    localStorage.setItem(`airhelm_preferred_effort_${engine}`, resolved.effort)
  }
  activeModel.value = resolved.model
  localStorage.setItem(`airhelm_preferred_model_${engine}`, resolved.model)
  localStorage.setItem(`airhelm_model_${engine}`, resolved.model)
  emit('select-model', engine, resolved.model)
}

function handleTrackClick(e: MouseEvent) {
  const stops = effortStops.value
  if (stops.length === 0) return
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const clickX = e.clientX - rect.left
  const ratio = Math.max(0, Math.min(1, clickX / rect.width))
  const idx = Math.min(stops.length - 1, Math.floor(ratio * stops.length))
  setEffort(stops[idx].value)
}

// 打开型号选择页 (Level 2)
function openModelSelection(engine: string) {
  browsingEngine.value = engine
  currentStep.value = 'model'
}

// 直接基于后端/端侧下发的真实模型列表构建纯净选项
const browsingEngineCleanModels = computed(() => {
  const eng = (props.engineOptions || []).find(o => o.value === browsingEngine.value)
  const rawModels: EngineModelOption[] = eng?.models || []

  const seen = new Map<string, { value: string; cleanLabel: string }>()
  for (const m of rawModels) {
    const rawVal = (m.value || '').trim()
    if (!rawVal) continue
    const baseVal = m.effortMode === 'none'
      ? rawVal
      : normalizeModelValue(browsingEngine.value, rawVal)
    const cleanLabel = localizeModelLabel(
      m.effortMode === 'none'
        ? (m.label || rawVal).trim()
        : (stripRedundantEffortSuffixFromLabel(m.label || rawVal) || m.label || rawVal)
    )
    const key = baseVal.toLowerCase()
    if (!seen.has(key)) {
      seen.set(key, { value: baseVal, cleanLabel })
    }
  }
  return Array.from(seen.values())
})

function isCurrentModelActive(engine: string, modelVal: string): boolean {
  if (activeEngine.value !== engine) return false
  const cur = (activeModel.value || '').trim()
  if (!cur) return false
  if (cur.toLowerCase() === modelVal.toLowerCase()) return true
  return normalizeModelValue(engine, cur).toLowerCase() === normalizeModelValue(engine, modelVal).toLowerCase()
}

// 选中型号后，立即同步本地状态并结束回到 1 级主页面
function onSelectModel(engine: string, baseModel: string) {
  const preferredEffort = activeEffort.value || getPersistedEffort(engine, baseModel)
  const resolved = buildSelectedModelValue(props.engineOptions, engine, baseModel, preferredEffort)

  // 1. 立即同步本地响应式变量，使 1 级顶部的当前配置瞬间更新！
  activeEngine.value = engine
  activeModel.value = resolved.model
  activeEffort.value = resolved.effort

  // 2. 持久化存储
  localStorage.setItem('airhelm_preferred_engine', engine)
  localStorage.setItem(`airhelm_preferred_model_${engine}`, resolved.model)
  localStorage.setItem(`airhelm_model_${engine}`, resolved.model)
  if (resolved.effort) {
    localStorage.setItem(`airhelm_preferred_effort_${engine}`, resolved.effort)
  } else {
    localStorage.removeItem(`airhelm_preferred_effort_${engine}`)
  }
  const mappedPlatform = (engine.includes('claude') || engine === 'cc') ? 'claude' : (engine.includes('deepseek') || engine === 'ds' ? 'deepseek' : (engine.includes('codebuddy') || engine === 'cbc' ? 'codebuddy' : (engine.includes('codex') ? 'codex' : 'antigravity')))
  localStorage.setItem('airhelm_platform_filter', mappedPlatform)

  // 3. 触发上层变更
  emit('select-model', engine, resolved.model)
  emit('select-engine', engine)

  if (props.modelsOnly) {
    close()
    return
  }

  // 4. 结束并返回 1 级主页面
  currentStep.value = 'engine'
}

function close() {
  emit('update:modelValue', false)
}
</script>

<style scoped>
.model-picker-overlay {
  position: fixed;
  inset: 0;
  z-index: 2200;
  background: rgba(0, 0, 0, 0.25);
  backdrop-filter: blur(2px);
  display: flex;
  align-items: flex-end;
  justify-content: flex-start;
  padding: 0 16px max(70px, calc(env(safe-area-inset-bottom, 16px) + 64px)) 16px;
}

.model-picker-popover {
  width: 100%;
  max-width: 375px;
  background: var(--agent-surface, #ffffff);
  border-radius: 18px;
  box-shadow: 0 20px 48px -8px rgba(0, 0, 0, 0.24), 0 0 0 1px rgba(0, 0, 0, 0.08);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  max-height: min(520px, 75vh);
  animation: popover-fade-in 0.18s cubic-bezier(0.16, 1, 0.3, 1);
}

@keyframes popover-fade-in {
  from {
    opacity: 0;
    transform: translateY(10px) scale(0.97);
  }
  to {
    opacity: 1;
    transform: translateY(0) scale(1);
  }
}

.popover-view {
  display: flex;
  flex-direction: column;
  flex: 1;
  overflow: hidden;
}

/* 顶部头部 */
.popover-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 13px 16px 11px 16px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
}

.header-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.popover-title {
  font-size: 14px;
  font-weight: 700;
  color: var(--agent-text, #1e293b);
}

.btn-popover-back {
  background: none;
  border: none;
  font-size: 13px;
  font-weight: 600;
  color: var(--agent-blue-text, #2563eb);
  cursor: pointer;
  padding: 2px 6px;
  border-radius: 4px;
  display: inline-flex;
  align-items: center;
}

.btn-popover-back:hover {
  background: var(--agent-blue-surface, #eff6ff);
}

.btn-popover-close {
  background: none;
  border: none;
  font-size: 15px;
  color: var(--agent-text-quiet, #94a3b8);
  cursor: pointer;
  padding: 4px 6px;
}

.btn-popover-close:hover {
  color: var(--agent-text-secondary, #334155);
}

/* 滚动区 */
.view-content-scroll {
  flex: 1;
  overflow-y: auto;
  -webkit-overflow-scrolling: touch;
  padding: 12px 14px 16px 14px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

/* 1. 当前配置与直接内嵌滑轨卡片 */
.current-config-card {
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 14px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.current-config-top {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.config-title-row {
  display: flex;
  align-items: center;
  gap: 5px;
}

.config-lightning-icon {
  font-size: 13px;
  color: var(--agent-blue-text, #2563eb);
}

.config-badge-label {
  font-size: 11px;
  font-weight: 700;
  color: var(--agent-text-muted, #64748b);
  text-transform: uppercase;
  letter-spacing: 0.3px;
}

.config-summary-text {
  font-size: 15px;
  font-weight: 800;
  color: var(--agent-text, #1e293b);
  line-height: 1.2;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 型号页强度调节卡片 */
.model-view-effort-card {
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 12px;
  padding: 12px 14px 10px;
}

.effort-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
}

.effort-card-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--agent-text-secondary, #334155);
}

.effort-card-badge {
  font-size: 12px;
  font-weight: 600;
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
  border: 1px solid var(--agent-blue-border, #dbeafe);
  padding: 2px 8px;
  border-radius: 6px;
}

/* 内嵌水平滑轨 (Codex 范式) */
.effort-slider-wrap {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.effort-slider-track {
  position: relative;
  height: 36px;
  background: var(--agent-hover, #e2e8f0);
  border-radius: 9999px;
  cursor: pointer;
  display: flex;
  align-items: center;
  overflow: visible;
  touch-action: manipulation;
}

.effort-slider-fill {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  background: #2563eb;
  border-radius: 9999px;
  transition: width 0.18s cubic-bezier(0.2, 0, 0, 1);
  pointer-events: none;
}

.slider-snap-dot {
  position: absolute;
  top: 50%;
  transform: translate(-50%, -50%);
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #94a3b8;
  z-index: 2;
  transition: background 0.18s ease;
}

.slider-snap-dot.dot-low {
  left: 18px;
}

.slider-snap-dot.dot-medium {
  left: 50%;
}

.slider-snap-dot.dot-high {
  left: calc(100% - 18px);
}

.slider-snap-dot.is-passed {
  background: rgba(var(--agent-surface-rgb, 255, 255, 255), 0.7);
}

.slider-thumb-knob {
  position: absolute;
  top: 50%;
  width: 30px;
  height: 30px;
  border-radius: 50%;
  background: var(--agent-surface, #ffffff);
  box-shadow: 0 2px 6px rgba(0, 0, 0, 0.2);
  transform: translate(-50%, -50%);
  z-index: 3;
  transition: left 0.18s cubic-bezier(0.2, 0, 0, 1);
  pointer-events: none;
}

/* 刻度文本 */
.effort-scale-labels {
  display: flex;
  justify-content: space-between;
  padding: 0 6px;
}

.scale-label {
  font-size: 11px;
  font-weight: 500;
  color: var(--agent-text-muted, #64748b);
  cursor: pointer;
  user-select: none;
  transition: color 0.12s ease;
}

.scale-label.is-active {
  font-weight: 800;
  color: var(--agent-blue-text, #2563eb);
}

/* 2. 引擎选择列表 */
.section-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 2px;
}

.section-title {
  font-size: 12px;
  font-weight: 700;
  color: var(--agent-text-secondary, #475569);
}

.section-subhint {
  font-size: 10px;
  color: var(--agent-text-quiet, #94a3b8);
}

.engine-refresh-button {
  border: 0;
  padding: 2px 4px;
  background: transparent;
  color: var(--agent-text-muted, #64748b);
  font-size: 10px;
  cursor: pointer;
}

.engine-refresh-button:disabled {
  cursor: default;
  color: var(--agent-text-quiet, #94a3b8);
}

.engine-checked-at {
  margin-top: -2px;
  text-align: right;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 10px;
}

.engine-select-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.engine-card-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 10px;
  cursor: pointer;
  transition: all 0.12s ease;
}

.engine-card-item:hover {
  background: var(--agent-canvas, #f8fafc);
  border-color: var(--agent-border-strong, #cbd5e1);
}

.engine-card-item.is-active {
  border-color: var(--agent-blue-border, #93c5fd);
  background: var(--agent-blue-surface, #eff6ff);
}

.card-main-info {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.engine-title {
  font-size: 13px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
}

.engine-quota-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 6px;
}

.engine-quota-pill.sufficient {
  background: var(--agent-green-surface, #ecfdf5);
  color: var(--agent-green-text, #059669);
}

.engine-quota-pill.warning,
.engine-quota-pill.empty {
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text-muted, #64748b);
}

.engine-quota-pill.insufficient {
  background: var(--agent-red-surface, #fef2f2);
  color: var(--agent-red-text, #dc2626);
}

.engine-quota-link {
  color: var(--agent-blue-text, #2563eb);
  font-size: 11px;
  font-weight: 600;
  text-decoration: underline;
  text-underline-offset: 2px;
}

.model-quota-info {
  display: grid;
  gap: 2px;
  padding: 0 4px 8px;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
}

.model-quota-header {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 2px 8px;
}

.model-quota-title {
  color: var(--agent-text-secondary, #334155);
  font-size: 12px;
  font-weight: 600;
}

.model-quota-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.model-quota-action {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  min-height: 28px;
  padding: 2px 6px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: var(--agent-text-secondary, #475569);
  font-size: 11px;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}

.model-quota-action:hover {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-blue-text, #2563eb);
}

.model-quota-action:focus-visible {
  outline: 2px solid #2563eb;
  outline-offset: 1px;
}

.model-quota-action:disabled {
  color: var(--agent-text-muted, #64748b);
  cursor: default;
}

.model-quota-list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.model-quota-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  padding: 3px 0;
}

.quota-row-info {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 0 8px;
}

.quota-metric-label,
.quota-metric-note,
.model-quota-details {
  color: var(--agent-text-muted, #64748b);
  font-size: 11px;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.quota-metric-label {
  color: var(--agent-text-secondary, #475569);
}

.quota-metric-value {
  color: var(--agent-text, #1e293b);
  font-size: 12px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.quota-metric-value.quota-exhausted {
  color: var(--agent-amber-text, #b45309);
}

.model-quota-details {
  white-space: pre-line;
}

.card-action-col {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-left: 8px;
  flex-shrink: 0;
}

.card-check {
  font-size: 14px;
  font-weight: 700;
  color: var(--agent-blue-text, #2563eb);
}

.card-chevron {
  font-size: 16px;
  color: var(--agent-text-quiet, #94a3b8);
  font-weight: 500;
}

/* Level 2: 纯净型号列表 (极简无说明文案) */
.models-menu-list {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.model-row-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 12px;
  border-radius: 9px;
  border: 1px solid transparent;
  cursor: pointer;
  transition: all 0.12s ease;
}

.model-row-item:hover {
  background: var(--agent-soft, #f1f5f9);
}

.model-row-item.is-active {
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #bfdbfe);
}

.model-name-text {
  font-size: 13px;
  font-weight: 600;
  color: var(--agent-text, #1e293b);
}

.model-row-item.is-active .model-name-text {
  color: var(--agent-blue-text, #2563eb);
  font-weight: 700;
}

.model-row-action {
  display: flex;
  align-items: center;
  margin-left: 8px;
  flex-shrink: 0;
}

.model-check {
  font-size: 14px;
  font-weight: 700;
  color: var(--agent-blue-text, #2563eb);
}
</style>
