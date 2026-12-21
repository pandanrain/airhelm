import { ref } from 'vue'
import { syncSessionPrefsPatch } from '@agent/utils/sessionPrefs'
import { agentDeviceStorageKey } from '@agent/utils/tasksCache'

export type PlatformFilterType = string

export interface PlatformOption {
  value: PlatformFilterType
  label: string
  desc: string
  icon?: string
}

export const PLATFORM_OPTIONS: PlatformOption[] = [
  { value: 'claude', label: 'Claude Code', desc: 'Anthropic Claude Code CLI' },
  { value: 'codex', label: 'Codex', desc: 'OpenAI Codex Framework' },
  { value: 'antigravity', label: 'Antigravity', desc: 'Google DeepMind Agent' },
  { value: 'deepseek', label: 'DeepSeek', desc: 'DeepSeek AI Agent' },
  { value: 'codebuddy', label: 'CodeBuddy', desc: 'Tencent CodeBuddy CLI' }
]

export const BUILTIN_PLATFORMS = new Set(['claude', 'codex', 'antigravity', 'deepseek', 'codebuddy'])

export const DRAFT_CLAIM_KEY = 'airhelm_draft_claim'
export const PINNED_TASKS_KEY = 'airhelm_pinned_task_ids'
export const HIDDEN_PROJECTS_KEY = 'agent_hidden_projects'
export const USER_REPO_CONFIGS_KEY = 'airhelm_custom_repo_configs'
export const PREFERRED_REPO_KEY = 'airhelm_preferred_repo'

export function mapEngineToPlatform(engine?: string): PlatformFilterType {
  const eng = (engine || '').trim().toLowerCase()
  if (!eng) return 'codex'
  if (eng.includes('claude') || eng === 'cc' || eng.startsWith('claude:')) {
    return 'claude'
  }
  if (eng === 'antigravity' || eng === 'agy' || eng === 'gemini') {
    return 'antigravity'
  }
  if (eng.includes('deepseek') || eng === 'ds' || eng.startsWith('ds:')) {
    return 'deepseek'
  }
  if (eng.includes('codebuddy') || eng === 'cbc' || eng === 'cb') {
    return 'codebuddy'
  }
  if (eng === 'codex' || eng === 'cdx') {
    return 'codex'
  }
  return eng
}

export function loadInitialPlatformFilter(): PlatformFilterType {
  if (typeof window !== 'undefined') {
    const saved = (localStorage.getItem('airhelm_platform_filter') || '').trim().toLowerCase()
    if (saved) {
      return saved
    }
    const preferredEng = localStorage.getItem('airhelm_preferred_engine')
    if (preferredEng) {
      const p = mapEngineToPlatform(preferredEng)
      if (p) return p
    }
  }
  return 'antigravity'
}

export function loadSavedExpandedProjects(): Record<string, boolean> {
  if (typeof window === 'undefined') return {}
  try {
    const raw = localStorage.getItem('airhelm_expanded_projects')
    if (raw) return JSON.parse(raw)
  } catch {}
  return {}
}

export function loadSavedEmptyProjectsExpanded(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return localStorage.getItem('airhelm_empty_projects_expanded') === 'true'
  } catch {}
  return false
}

export function loadClaimDraft(): string {
  if (typeof window === 'undefined') return ''
  try {
    return localStorage.getItem(DRAFT_CLAIM_KEY) || ''
  } catch {}
  return ''
}

export function saveClaimDraft(val: string) {
  if (typeof window === 'undefined') return
  try {
    if (val && val.trim()) {
      localStorage.setItem(DRAFT_CLAIM_KEY, val)
    } else {
      localStorage.removeItem(DRAFT_CLAIM_KEY)
    }
  } catch {}
}

export function loadPinnedTaskIds(): string[] {
  if (typeof window === 'undefined') return []
  try {
    const raw = localStorage.getItem(PINNED_TASKS_KEY)
    if (raw) {
      const list = JSON.parse(raw)
      if (Array.isArray(list)) return list
    }
  } catch {}
  return []
}

export function loadDevicePreferenceValue<T>(sessionId: string, deviceId: string, base: string, fallback: T): T {
  if (!deviceId) return fallback
  try {
    const value = localStorage.getItem(agentDeviceStorageKey(base, sessionId, deviceId))
    if (value !== null) return JSON.parse(value) as T
  } catch {}
  return fallback
}

export function saveDevicePreferenceValue(sessionId: string, deviceId: string, base: string, value: unknown) {
  if (!deviceId) return
  try {
    localStorage.setItem(agentDeviceStorageKey(base, sessionId, deviceId), JSON.stringify(value))
  } catch {}
}

export function stripEnginePrefix(id: string): string {
  if (!id) return ''
  const idx = id.indexOf(':')
  return idx >= 0 ? id.slice(idx + 1) : id
}

export function loadLastReadMap(): Record<string, number> {
  if (typeof window === 'undefined') return {}
  try {
    return JSON.parse(localStorage.getItem('airhelm_task_last_read_map') || '{}')
  } catch {
    return {}
  }
}

export const taskLastReadMap = ref<Record<string, number>>(loadLastReadMap())

export function markTaskAsRead(taskId: string, updatedAt?: string) {
  if (!taskId) return
  const currentMap = loadLastReadMap()
  const taskUpTime = updatedAt ? new Date(updatedAt).getTime() : 0
  const readTime = Math.max(Date.now(), taskUpTime)
  const bareId = stripEnginePrefix(taskId)

  // 双向记录：带前缀与原生 ID 均记录已读时间戳，杜绝不同视图 ID 格式差异导致漏标
  currentMap[taskId] = readTime
  if (bareId && bareId !== taskId) {
    currentMap[bareId] = readTime
  }
  taskLastReadMap.value = currentMap

  if (typeof window !== 'undefined') {
    try {
      localStorage.setItem('airhelm_task_last_read_map', JSON.stringify(currentMap))
      syncSessionPrefsPatch({ taskLastReadMap: currentMap })
      window.dispatchEvent(new CustomEvent('airhelm-task-read', { detail: { taskId, readTime } }))
    } catch {}
  }
}

if (typeof window !== 'undefined') {
  window.addEventListener('airhelm-task-read', (e: any) => {
    if (e?.detail?.taskId && e?.detail?.readTime) {
      taskLastReadMap.value = {
        ...taskLastReadMap.value,
        [e.detail.taskId]: e.detail.readTime
      }
    }
  })
}
