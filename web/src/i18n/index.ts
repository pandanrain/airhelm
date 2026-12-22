import { reactive, ref } from 'vue'

export type AirhelmLocale = 'zh' | 'en'

const LOCALE_STORAGE_KEY = 'airhelm_locale'

const LOCALE_LOADERS: Record<AirhelmLocale, () => Promise<{ default: Record<string, string> }>> = {
  zh: () => import('@agent/i18n/locales/zh'),
  en: () => import('@agent/i18n/locales/en'),
}

function detectInitialLocale(): AirhelmLocale {
  try {
    const saved = typeof localStorage !== 'undefined' ? localStorage.getItem(LOCALE_STORAGE_KEY) : null
    if (saved === 'zh' || saved === 'en') return saved
  } catch {
    // ignore storage access failures in restricted environments
  }
  try {
    const lang = (typeof navigator !== 'undefined' && (navigator.language || (navigator as any).userLanguage)) || ''
    if (String(lang).toLowerCase().startsWith('zh')) return 'zh'
  } catch {
    // ignore
  }
  return 'en'
}

function applyDocumentLang(next: AirhelmLocale): void {
  try {
    if (typeof document !== 'undefined' && document.documentElement) {
      document.documentElement.lang = next === 'zh' ? 'zh-CN' : 'en'
    }
  } catch {
    // ignore
  }
}

export const locale = ref<AirhelmLocale>(detectInitialLocale())
applyDocumentLang(locale.value)

const loadedMessages = reactive<Partial<Record<AirhelmLocale, Record<string, string>>>>({})
const fallbackLocale = ref<AirhelmLocale | null>(null)
const pendingLoads = new Map<AirhelmLocale, Promise<Record<string, string>>>()

export async function ensureLocaleLoaded(loc: AirhelmLocale): Promise<Record<string, string>> {
  const existing = loadedMessages[loc]
  if (existing) {
    return existing
  }
  const inflight = pendingLoads.get(loc)
  if (inflight) {
    return inflight
  }
  const promise = LOCALE_LOADERS[loc]()
    .then((mod) => {
      const dict = mod.default
      loadedMessages[loc] = dict
      if (!fallbackLocale.value) {
        fallbackLocale.value = loc
      }
      return dict
    })
    .finally(() => {
      pendingLoads.delete(loc)
    })
  pendingLoads.set(loc, promise)
  return promise
}

// Kick off loading the active locale immediately on module evaluation.
void ensureLocaleLoaded(locale.value)

export function setLocale(next: AirhelmLocale): void {
  locale.value = next
  applyDocumentLang(next)
  void ensureLocaleLoaded(next)
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(LOCALE_STORAGE_KEY, next)
    }
  } catch {
    // ignore
  }
}

export function toggleLocale(): void {
  setLocale(locale.value === 'zh' ? 'en' : 'zh')
}

export function getLocaleMessages(loc: AirhelmLocale): Record<string, string> {
  return loadedMessages[loc] ?? {}
}

export function t(key: string, params?: Record<string, string | number>): string {
  const activeDict = loadedMessages[locale.value]
  const fallbackDict = loadedMessages.en ?? (fallbackLocale.value ? loadedMessages[fallbackLocale.value] : undefined)
  let text = activeDict?.[key] ?? fallbackDict?.[key] ?? key
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      text = text.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v))
    }
  }
  return text
}

export function formatRelativeTime(iso?: string | Date | number): string {
  if (!iso) return ''
  const d = iso instanceof Date ? iso : new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const diffSec = Math.max(0, Math.floor((Date.now() - d.getTime()) / 1000))
  if (diffSec < 60) return t('common.justNow')
  if (diffSec < 3600) return t('common.minutesAgo', { n: Math.floor(diffSec / 60) })
  if (diffSec < 86400) return t('common.hoursAgo', { n: Math.floor(diffSec / 3600) })
  const days = Math.floor(diffSec / 86400)
  if (days === 1) return t('common.yesterday')
  if (days < 7) return t('common.daysAgo', { n: days })
  return `${d.getMonth() + 1}/${d.getDate()}`
}
