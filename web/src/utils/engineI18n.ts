import { locale, t } from '@agent/i18n'

export function localizeModelLabel(label: string): string {
  const clean = (label || '').trim()
  if (!clean) return ''
  if (locale.value === 'zh') return clean
  return clean.replace(/混元/g, 'Hunyuan')
}

export function localizeQuotaWindowLabel(label: string): string {
  const clean = (label || '').trim()
  if (!clean || locale.value === 'zh') return clean
  return clean
    .replace(/主要周期/g, t('engine.windowPrimary'))
    .replace(/次要周期/g, t('engine.windowSecondary'))
    .replace(/每周/g, t('engine.windowWeekly'))
    .replace(/(\d+)\s*天/g, (_, n) => t('engine.windowDays', { n }))
    .replace(/(\d+)\s*小时/g, (_, n) => t('engine.windowHours', { n }))
    .replace(/(\d+)\s*分钟/g, (_, n) => t('engine.windowMinutes', { n }))
}

const EXACT_BALANCE_KEYS: Record<string, string> = {
  '待检测': 'engine.pendingCheck',
  '不可用': 'engine.unavailable',
  '未安装': 'engine.notInstalled',
  '未登录': 'engine.notLoggedIn',
  '插件已就绪': 'engine.pluginReady',
  '插件就绪': 'engine.pluginReady',
  '官网查看积分': 'engine.quotaLinkCodebuddy',
  '未配置 API Key': 'engine.apiKeyMissing',
  '余量读取失败': 'engine.quotaReadFailed',
  '余额读取失败': 'engine.balanceReadFailed',
  '积分不限量': 'engine.unlimited',
  '仅支持 Apple Silicon macOS': 'engine.geminiAppAppleSiliconOnly',
  '未安装 /Applications/Gemini.app': 'engine.geminiAppNotInstalled',
  '未安装 gemini-app-run (GeminiDock)': 'engine.geminiDockNotInstalled',
  'Gemini.app 权限或状态未就绪': 'engine.geminiAppNotReady',
  'Gemini.app 任务模式就绪': 'engine.geminiAppReady',
}

export function localizeEngineBalance(balance: string): string {
  const clean = (balance || '').trim()
  if (!clean) return t('engine.pendingCheck')

  const exactKey = EXACT_BALANCE_KEYS[clean]
  if (exactKey) return t(exactKey)

  if (locale.value === 'zh') return clean

  const geminiMin = clean.match(/^Gemini 最低 (\d{1,3})%$/)
  if (geminiMin) {
    return t('engine.geminiMinRemaining', { percent: geminiMin[1] })
  }

  const apiBal = clean.match(/^API 余额 (.+)$/)
  if (apiBal) {
    return t('engine.apiBalancePrefix', { amount: apiBal[1] })
  }

  const credits = clean.match(/^积分余额 (.+)$/)
  if (credits) {
    return `${t('engine.creditBalance')} ${credits[1]}`
  }

  // Codex / multi-window summary like "5 小时 83% · 每周 95%"
  return localizeQuotaWindowLabel(clean)
}

const EXACT_NOTE_KEYS: Record<string, string> = {
  '可在本机 Antigravity CLI 中运行 /usage 查看。': 'engine.noteAntigravityUsage',
  'Antigravity CLI 查询超时，可重新刷新。': 'engine.noteAntigravityTimeout',
  'Antigravity CLI 执行 /usage 失败，请检查本机登录状态。': 'engine.noteAntigravityFailed',
  'Antigravity CLI 未返回 Gemini 额度，请在本机用 /usage 检查。': 'engine.noteAntigravityEmpty',
  '可在 Codex 用量页或本机 CLI 的 /status 查看。': 'engine.noteCodexStatus',
  '使用本机 Agent 的 DEEPSEEK_API_KEY 查询开放平台 API 账户余额。': 'engine.noteDeepseekKey',
  '请检查本机 Agent 的 DeepSeek API Key 或网络连接。': 'engine.noteDeepseekError',
  '在 CodeBuddy 官网的套餐与用量页查看积分。': 'engine.noteCodebuddyUsage',
  '通过本机 /Applications/Gemini.app 任务模式执行（受单实例串行锁保护）。': 'engine.noteGeminiAppTaskMode',
}

export function localizeEngineQuotaNote(line: string): string {
  const clean = (line || '').trim()
  if (!clean) return ''
  const key = EXACT_NOTE_KEYS[clean]
  if (key) return t(key)
  return localizeEngineBalance(clean)
}
