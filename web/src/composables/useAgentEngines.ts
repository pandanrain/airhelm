import { ref, computed, watch, type Ref } from 'vue'
import { getAgentEngines, type EngineInfo, type EngineModelOption } from '@agent/api/agent'
import { t } from '@agent/i18n'
import { localizeModelLabel } from '@agent/utils/engineI18n'

const EFFORT_SUFFIX_RE = /-(low|medium|high|xhigh|max)$/i

export const KNOWN_EFFORT_ORDER = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'] as const

const EFFORT_SHORT_LABELS: Record<string, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'XHigh',
  max: 'Max',
  ultra: 'Ultra'
}

const EFFORT_SHORT_KEYS: Record<string, string> = {
  low: 'engine.effortLow',
  medium: 'engine.effortMedium',
  high: 'engine.effortHigh',
  xhigh: 'engine.effortXhigh',
  max: 'engine.effortMax',
  ultra: 'engine.effortUltra'
}

const EFFORT_DISPLAY_KEYS: Record<string, string> = {
  low: 'engine.effortDisplayLow',
  medium: 'engine.effortDisplayMedium',
  high: 'engine.effortDisplayHigh',
  xhigh: 'engine.effortDisplayXhigh',
  max: 'engine.effortDisplayMax',
  ultra: 'engine.effortDisplayUltra'
}

export function createDefaultEngineOptions(): EngineInfo[] {
  return [
    {
      label: 'Antigravity',
      value: 'antigravity',
      desc: t('engine.descAntigravity'),
      model: 'gemini-4-hydrogen',
      account: '',
      balance: t('engine.pendingCheck'),
      balanceType: 'warning',
      quotaDetails: '',
      models: [
        { label: 'Gemini 4 Hydrogen', value: 'gemini-4-hydrogen', efforts: ['low', 'medium', 'high', 'xhigh'], defaultEffort: 'high', effortMode: 'suffix' },
        { label: 'Gemini 3.8 Flash', value: 'gemini-3.8-flash', efforts: ['low', 'medium', 'high'], defaultEffort: 'high', effortMode: 'suffix' },
        { label: 'Claude Sonnet 4.6 (Thinking)', value: 'claude-sonnet-4-6', effortMode: 'none' },
        { label: 'Claude Opus 4.6 (Thinking)', value: 'claude-opus-4-6-thinking', effortMode: 'none' },
        { label: 'GPT-OSS 120B', value: 'gpt-oss-120b-medium', effortMode: 'none' }
      ]
    },
    {
      label: 'Codex',
      value: 'codex',
      desc: t('engine.descCodex'),
      model: 'gpt-6.2-astra',
      account: '',
      balance: t('engine.pendingCheck'),
      balanceType: 'warning',
      quotaDetails: '',
      models: [
        { label: 'GPT-6.2 Astra', value: 'gpt-6.2-astra', efforts: ['low', 'medium', 'high', 'xhigh'], defaultEffort: 'high', effortMode: 'flag' },
        { label: 'GPT-6.2 Sol', value: 'gpt-6.2-sol', efforts: ['low', 'medium', 'high', 'xhigh'], defaultEffort: 'high', effortMode: 'flag' },
        { label: 'GPT-6.1 Terra', value: 'gpt-6.1-terra', efforts: ['low', 'medium', 'high'], defaultEffort: 'high', effortMode: 'flag' }
      ]
    },
    {
      label: 'DeepSeek',
      value: 'deepseek',
      desc: t('engine.descDeepseek'),
      model: 'deepseek-v4.1-flash',
      account: '',
      balance: t('engine.pendingCheck'),
      balanceType: 'warning',
      quotaDetails: '',
      models: [
        { label: 'DeepSeek 4.1 Flash', value: 'deepseek-v4.1-flash', effortMode: 'none' },
        { label: 'DeepSeek 4.0 Pro', value: 'deepseek-v4-pro', effortMode: 'none' },
        { label: 'DeepSeek R1 (Reasoner)', value: 'deepseek-reasoner', effortMode: 'none' },
        { label: 'DeepSeek V3 (Chat)', value: 'deepseek-chat', effortMode: 'none' }
      ]
    },
    {
      label: 'Claude Code',
      value: 'claude',
      desc: t('engine.descClaude'),
      model: 'claude-sonnet-4-6',
      account: '',
      balance: t('engine.pendingCheck'),
      balanceType: 'warning',
      quotaDetails: '',
      models: [
        { label: 'Claude Sonnet 4.6', value: 'claude-sonnet-4-6', effortMode: 'none' },
        { label: 'Claude Opus 4.6', value: 'claude-opus-4-6', effortMode: 'none' },
        { label: 'Claude Haiku 4.5', value: 'claude-haiku-4-5', effortMode: 'none' }
      ]
    },
    {
      label: 'CodeBuddy',
      value: 'codebuddy',
      desc: t('engine.descCodebuddy'),
      model: 'hy4std',
      account: '',
      balance: t('engine.pendingCheck'),
      balanceType: 'warning',
      quotaDetails: '',
      models: [
        { label: 'Hunyuan 4 Standard', value: 'hy4std', effortMode: 'none' },
        { label: 'Hunyuan 4 Flash', value: 'hy4flash', effortMode: 'none' },
        { label: 'Hunyuan 4 Pro', value: 'hy4pro', effortMode: 'none' },
        { label: 'Hunyuan T1 (Thinking)', value: 'hy-t1', effortMode: 'none' }
      ]
    }
  ]
}

// 全局单例引擎状态，保证跨页面一致
const engineOptions = ref<EngineInfo[]>(createDefaultEngineOptions())
const currentEngine = ref(
  (typeof window !== 'undefined'
    ? (() => {
        const saved = localStorage.getItem('airhelm_preferred_engine')
        if (saved && saved !== 'codebuddy') return saved
        return 'antigravity'
      })()
    : '') || 'antigravity'
)

export function normalizeEngineKey(engine?: string): string {
  const eng = (engine || '').trim().toLowerCase()
  if (eng === 'agy' || eng === 'ag' || eng === 'gemini' || eng.includes('antigravity')) return 'antigravity'
  if (eng === 'cdx' || eng.includes('codex')) return 'codex'
  if (eng === 'cc' || eng.includes('claude')) return 'claude'
  if (eng === 'ds' || eng.includes('deepseek')) return 'deepseek'
  if (eng === 'cb' || eng === 'cbc' || eng.includes('codebuddy')) return 'codebuddy'
  return eng || 'antigravity'
}

export function normalizeModelValue(engine: string, modelVal: string): string {
  const value = (modelVal || '').trim()
  if (!value) return ''
  const eng = normalizeEngineKey(engine)
  const lower = value.toLowerCase()
  if (eng === 'antigravity') {
    if (lower.includes('orchestrator') || lower === 'gpt-oss-120b-medium') {
      return value
    }
    return value.replace(EFFORT_SUFFIX_RE, '')
  }
  return value
}

export function legacyEffortFromModel(engine: string, modelVal: string): string {
  const value = (modelVal || '').trim()
  if (!value || normalizeEngineKey(engine) !== 'antigravity') return ''
  const lower = value.toLowerCase()
  if (lower.includes('orchestrator') || lower === 'gpt-oss-120b-medium') return ''
  return value.match(EFFORT_SUFFIX_RE)?.[1]?.toLowerCase() || ''
}

export function formatEffortShortLabel(effort?: string): string {
  const key = (effort || '').trim().toLowerCase()
  return EFFORT_SHORT_LABELS[key] || (key ? key.charAt(0).toUpperCase() + key.slice(1) : '')
}

export function formatEffortScaleLabel(effort: string): string {
  const key = effort.trim().toLowerCase()
  const i18nKey = EFFORT_SHORT_KEYS[key]
  return i18nKey ? t(i18nKey) : formatEffortShortLabel(key)
}

export function formatEffortDisplayName(effort: string): string {
  const key = effort.trim().toLowerCase()
  const i18nKey = EFFORT_DISPLAY_KEYS[key]
  return i18nKey ? t(i18nKey) : formatEffortShortLabel(key)
}

export function findEngineInfo(options: EngineInfo[] | undefined, engine?: string): EngineInfo | undefined {
  const eng = normalizeEngineKey(engine)
  return (options || []).find(o => normalizeEngineKey(o.value) === eng)
}

export function findModelOption(
  options: EngineInfo[] | undefined,
  engine?: string,
  modelVal?: string
): EngineModelOption | undefined {
  const engInfo = findEngineInfo(options, engine)
  const models = engInfo?.models || []
  const raw = (modelVal || '').trim()
  if (!raw || models.length === 0) return undefined
  const lowerRaw = raw.toLowerCase()
  const exact = models.find(m => m.value.toLowerCase() === lowerRaw)
  if (exact) return exact
  const base = normalizeModelValue(engInfo?.value || engine || '', raw).toLowerCase()
  if (!base) return undefined
  return models.find(m => normalizeModelValue(engInfo?.value || engine || '', m.value).toLowerCase() === base)
}

export function getSupportedEffortsForModel(
  options: EngineInfo[] | undefined,
  engine?: string,
  modelVal?: string
): string[] {
  const eng = normalizeEngineKey(engine)
  const opt = findModelOption(options, eng, modelVal)
  if (opt) {
    if (opt.effortMode === 'none') return []
    if (Array.isArray(opt.efforts)) return opt.efforts.map(e => e.toLowerCase()).filter(Boolean)
  }
  const lower = (modelVal || '').trim().toLowerCase()
  if (eng === 'codebuddy' || eng === 'deepseek') return []
  if (eng === 'antigravity') {
    if (lower.includes('orchestrator') || lower === 'gpt-oss-120b-medium' || lower === 'claude-sonnet-4-6' || lower === 'claude-opus-4-6-thinking') {
      return []
    }
    if (!lower || lower.includes('hydrogen') || lower.includes('neon')) {
      return ['low', 'medium', 'high', 'xhigh']
    }
    return ['low', 'medium', 'high']
  }
  if (eng === 'codex') {
    return ['low', 'medium', 'high', 'xhigh']
  }
  return []
}

export function resolveEffortForModel(
  options: EngineInfo[] | undefined,
  engine?: string,
  modelVal?: string,
  requested?: string
): string {
  const supported = getSupportedEffortsForModel(options, engine, modelVal)
  if (supported.length === 0) return ''
  const req = (requested || '').trim().toLowerCase()
  if (req && supported.includes(req)) return req

  const downgrades: Record<string, string[]> = {
    ultra: ['max', 'xhigh', 'high', 'medium', 'low'],
    max: ['xhigh', 'high', 'medium', 'low'],
    xhigh: ['high', 'medium', 'low'],
    high: ['medium', 'low'],
    medium: ['high', 'low'],
    low: ['medium', 'high']
  }
  for (const fallback of downgrades[req] || []) {
    if (supported.includes(fallback)) return fallback
  }

  const opt = findModelOption(options, engine, modelVal)
  const def = (opt?.defaultEffort || '').trim().toLowerCase()
  if (def && supported.includes(def)) return def
  if (supported.includes('high')) return 'high'
  return supported[0]
}

export function buildSelectedModelValue(
  options: EngineInfo[] | undefined,
  engine: string,
  modelVal: string,
  requestedEffort?: string
): { model: string; baseModel: string; effort: string } {
  const eng = normalizeEngineKey(engine)
  const opt = findModelOption(options, eng, modelVal)
  const baseModel = opt ? opt.value : normalizeModelValue(eng, modelVal)
  const resolvedEffort = resolveEffortForModel(options, eng, baseModel, requestedEffort)

  if (opt) {
    if (opt.effortMode === 'none' || !resolvedEffort) {
      return { model: opt.value, baseModel: opt.value, effort: '' }
    }
    if (opt.effortMode === 'suffix') {
      return { model: `${opt.value}-${resolvedEffort}`, baseModel: opt.value, effort: resolvedEffort }
    }
    return { model: opt.value, baseModel: opt.value, effort: resolvedEffort }
  }

  if (eng === 'antigravity' && resolvedEffort) {
    const lower = baseModel.toLowerCase()
    const shouldSuffix = (lower.startsWith('gemini-') && !lower.includes('orchestrator')) ||
      lower.startsWith('claude-opus-5') || lower.startsWith('claude-sonnet-5')
    if (shouldSuffix) {
      return { model: `${baseModel}-${resolvedEffort}`, baseModel, effort: resolvedEffort }
    }
  }
  return { model: baseModel || modelVal, baseModel: baseModel || modelVal, effort: resolvedEffort }
}

export function resolveValidModelForEngine(
  options: EngineInfo[] | undefined,
  engVal: string,
  preferred?: string
): string {
  const eng = normalizeEngineKey(engVal)
  const found = findEngineInfo(options, eng)
  const cleanedPref = (preferred || '').trim()

  if (cleanedPref && cleanedPref !== 'default') {
    if (found?.modelsSource && found.models && found.models.length > 0) {
      const matched = findModelOption(options, eng, cleanedPref)
      if (matched) return cleanedPref
      return found.model || found.models[0].value
    }
    return cleanedPref
  }

  if (found?.models && found.models.length > 0) {
    return found.model || found.models[0].value
  }
  if (found?.model && found.model !== 'default') return found.model
  return ''
}

export function stripRedundantEffortSuffixFromLabel(label: string): string {
  if (!label || label === 'default') return ''
  return label
    .replace(/\s*\((low|medium|high|xhigh|max|ultra)\)\s*$/i, '')
    .replace(/\s*\b(XHigh|High|Medium|Low)\b(?=\s*(\(|$))/gi, '')
    .replace(/\s*\(推荐\)/g, '')
    .replace(/\s*\(极速\)/g, '')
    .replace(/\s*\[高档\]|\s*\[中档\]|\s*\[低档\]/g, '')
    .replace(/\s*高档|\s*中档|\s*低档/g, '')
    .trim()
    .replace(/[-_]$/, '')
    .trim()
}

export function humanizeModelSlug(engine: string, modelVal?: string): string {
  const raw = (modelVal || '').trim()
  if (!raw || raw === 'default') return t('engine.defaultModel')
  const eng = normalizeEngineKey(engine)
  const base = normalizeModelValue(eng, raw)
  const lower = base.toLowerCase()

  if (lower === 'hy4std' || lower === 'hy4') return localizeModelLabel('混元 4 Standard')
  if (lower === 'hy4flash') return localizeModelLabel('混元 4 Flash')
  if (lower === 'hy4flash-free') return localizeModelLabel('混元 4 Flash (Free)')
  if (lower === 'hy4pro') return localizeModelLabel('混元 4 Pro')
  if (lower === 'hy-t1') return localizeModelLabel('混元 T1')

  if (lower.startsWith('claude-opus-') || lower.startsWith('claude-sonnet-')) {
    const parts = base.split('-')
    const family = parts[1] ? parts[1].charAt(0).toUpperCase() + parts[1].slice(1) : ''
    const versionParts = parts.slice(2).filter(p => !/^(thinking|low|medium|high|xhigh|max)$/i.test(p))
    const version = versionParts.join('.')
    return ['Claude', family, version].filter(Boolean).join(' ')
  }

  if (lower.startsWith('gemini-pro-orchestrator')) {
    const suffix = base.slice('gemini-pro-orchestrator'.length).replace(/^-/, '')
    if (!suffix) return 'Orchestrator (Carbon)'
    return `Orchestrator (${suffix.charAt(0).toUpperCase() + suffix.slice(1)})`
  }

  const tokens = base.split(/[-_]+/).filter(Boolean)
  return tokens
    .map(tok => {
      const t = tok.toLowerCase()
      if (t === 'gpt') return 'GPT'
      if (t === 'oss') return 'OSS'
      if (t === 'glm') return 'GLM'
      if (t === 'deepseek') return 'DeepSeek'
      if (t === 'gemini') return 'Gemini'
      if (t === 'claude') return 'Claude'
      if (t === 'pro') return 'Pro'
      if (t === 'flash') return 'Flash'
      if (t === 'kimi') return 'Kimi'
      if (t === 'minimax') return 'MiniMax'
      if (/^\d+b$/i.test(t)) return tok.toUpperCase()
      return tok.charAt(0).toUpperCase() + tok.slice(1)
    })
    .join(' ')
}

export function formatModelDisplayName(
  engine?: string,
  modelVal?: string,
  options?: EngineInfo[]
): string {
  const catalog = options && options.length > 0 ? options : engineOptions.value
  const opt = findModelOption(catalog, engine, modelVal)
  if (opt?.label) {
    const cleaned = opt.effortMode === 'none'
      ? opt.label.replace(/\s*\(推荐\)/g, '').replace(/\s*\(极速\)/g, '').trim()
      : stripRedundantEffortSuffixFromLabel(opt.label) || opt.label
    return localizeModelLabel(cleaned)
  }
  return humanizeModelSlug(engine || '', modelVal)
}

// 完整平台名称 + 精简核心型号 + 档位（优先使用端侧动态返回的真实模型名称与档位）
export function formatCompactModelLabel(
  engine?: string,
  modelVal?: string,
  effort?: string,
  options?: EngineInfo[]
): string {
  const catalog = options && options.length > 0 ? options : engineOptions.value
  const eng = normalizeEngineKey(engine)
  const engInfo = findEngineInfo(catalog, eng)

  let engTag = engInfo?.label || (eng ? eng.charAt(0).toUpperCase() + eng.slice(1) : 'Antigravity')
  if (eng === 'antigravity') engTag = 'Antigravity'
  else if (eng === 'codex') engTag = 'Codex'
  else if (eng === 'deepseek') engTag = 'DeepSeek'
  else if (eng === 'codebuddy') engTag = 'CodeBuddy'

  const effectiveModel = (modelVal && modelVal !== 'default')
    ? modelVal
    : (engInfo?.model || engInfo?.models?.[0]?.value || '')
  const modelName = formatModelDisplayName(eng, effectiveModel, catalog)

  const inferredEffort = effort || legacyEffortFromModel(eng, effectiveModel)
  const resolvedEffort = resolveEffortForModel(catalog, eng, effectiveModel, inferredEffort)
  const effLabel = formatEffortShortLabel(resolvedEffort)

  return effLabel ? `${engTag} · ${modelName} · ${effLabel}` : `${engTag} · ${modelName}`
}

export function useEngineStatus(options: Ref<EngineInfo[]>, deviceId?: () => string | undefined) {
  const refreshingEngine = ref<string | null>(null)
  const engineStatusMessage = ref('')
  const defaultOptions = options.value
  let requestVersion = 0

  if (deviceId) {
    watch(deviceId, () => {
      requestVersion++
      options.value = defaultOptions
      refreshingEngine.value = null
      engineStatusMessage.value = ''
    }, { flush: 'sync' })
  }

  async function loadEngines(refresh = false, engine?: string) {
    if (refreshingEngine.value !== null) return
    const target = deviceId?.()
    if (deviceId && !target) return
    const version = ++requestVersion
    refreshingEngine.value = refresh ? (engine ?? '') : null
    engineStatusMessage.value = ''
    const deadline = Date.now() + 32_000
    try {
      let result = await getAgentEngines(refresh, engine, target)
      while (true) {
        if (version !== requestVersion) return
        if (result.engines?.length) options.value = result.engines
        if (result.online === false) {
          engineStatusMessage.value = options.value.some(eng => eng.checkedAt)
            ? t('engine.offlineLastResult')
            : t('engine.offlineConnectCheck')
          break
        }
        if (!refresh || !result.refreshing) break
        if (Date.now() >= deadline) {
          engineStatusMessage.value = t('engine.checkTimeout')
          break
        }
        await new Promise(resolve => setTimeout(resolve, 1200))
        if (version !== requestVersion) return
        result = await getAgentEngines(false, engine, target)
      }
    } catch (error) {
      if (version === requestVersion) {
        engineStatusMessage.value = error instanceof Error && 'httpStatus' in error && error.httpStatus === 409
          ? error.message
          : t('engine.loadFailed')
      }
    } finally {
      if (version === requestVersion) refreshingEngine.value = null
    }
  }

  return { loadEngines, refreshingEngine, engineStatusMessage }
}

export function useAgentEngines() {
  function getSelectedModelForEngine(engVal: string): string {
    if (typeof window === 'undefined') return ''
    const saved = localStorage.getItem(`airhelm_preferred_model_${engVal}`) || ''
    const resolved = resolveValidModelForEngine(engineOptions.value, engVal, saved)
    return normalizeModelValue(engVal, resolved)
  }

  function getSortedModels(opt: EngineInfo) {
    if (!opt.models || opt.models.length <= 1) return opt.models || []
    const activeVal = getSelectedModelForEngine(opt.value)
    const activeIdx = opt.models.findIndex(m => normalizeModelValue(opt.value, m.value) === activeVal)
    if (activeIdx <= 0) return opt.models
    const activeModel = opt.models[activeIdx]
    const rest = opt.models.filter((_, idx) => idx !== activeIdx)
    return [activeModel, ...rest]
  }

  const currentEngineLabel = computed(() => {
    const modelVal = getSelectedModelForEngine(currentEngine.value)
    const savedEffort = (typeof window !== 'undefined' ? localStorage.getItem(`airhelm_preferred_effort_${currentEngine.value}`) : '') || ''
    return formatCompactModelLabel(currentEngine.value, modelVal, savedEffort, engineOptions.value)
  })

  function selectEngine(val: string) {
    currentEngine.value = val
    if (typeof window !== 'undefined') {
      localStorage.setItem('airhelm_preferred_engine', val)
    }
  }

  function selectEngineAndModel(engVal: string, modelVal: string) {
    const effort = legacyEffortFromModel(engVal, modelVal)
    modelVal = normalizeModelValue(engVal, modelVal)
    currentEngine.value = engVal
    if (typeof window !== 'undefined') {
      localStorage.setItem('airhelm_preferred_engine', engVal)
      localStorage.setItem(`airhelm_preferred_model_${engVal}`, modelVal)
      if (effort) localStorage.setItem(`airhelm_preferred_effort_${engVal}`, effort)
    }
  }

  const engineStatus = useEngineStatus(engineOptions)

  return {
    engineOptions,
    currentEngine,
    currentEngineLabel,
    getSelectedModelForEngine,
    getSortedModels,
    selectEngine,
    selectEngineAndModel,
    ...engineStatus
  }
}
