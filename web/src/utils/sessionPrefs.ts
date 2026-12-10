import { getAgentSessionPrefs, saveAgentSessionPrefs } from '@agent/api/agent'

let pendingPatch: Record<string, any> = {}
let flushTimer: number | null = null
let lastHydratedSession = ''
let hasNonReadPrefs = false

export function devicePrefScopeKey(deviceId: string): string {
  return `device:${deviceId}`
}

function trimLastReadMap(raw: Record<string, number>): Record<string, number> {
  const entries = Object.entries(raw || {}).filter(([, ts]) => typeof ts === 'number' && ts > 0)
  entries.sort((a, b) => b[1] - a[1])
  return Object.fromEntries(entries.slice(0, 200))
}

export function syncSessionPrefsPatch(patch: Record<string, any>): void {
  if (typeof window === 'undefined') return
  for (const [key, val] of Object.entries(patch)) {
    if (key === 'taskLastReadMap' && val && typeof val === 'object') {
      pendingPatch[key] = trimLastReadMap(val as Record<string, number>)
    } else {
      pendingPatch[key] = val
      hasNonReadPrefs = true
    }
  }
  const delayMs = hasNonReadPrefs ? 500 : 4000
  if (flushTimer !== null) {
    if (!hasNonReadPrefs) return
    window.clearTimeout(flushTimer)
  }
  flushTimer = window.setTimeout(() => {
    flushTimer = null
    hasNonReadPrefs = false
    const payload = pendingPatch
    pendingPatch = {}
    if (Object.keys(payload).length === 0) return
    void saveAgentSessionPrefs(payload).catch(() => {})
  }, delayMs)
}

export async function hydrateSessionPrefs(sessionId: string, deviceId?: string, force = false): Promise<Record<string, any> | null> {
  if (typeof window === 'undefined' || !sessionId) return null
  if (!force && lastHydratedSession === sessionId) return null
  try {
    const res = await getAgentSessionPrefs()
    lastHydratedSession = sessionId
    const prefs = res?.prefs || {}

    if (typeof prefs.platformFilter === 'string' && !localStorage.getItem('airhelm_platform_filter')) {
      localStorage.setItem('airhelm_platform_filter', prefs.platformFilter)
    }
    if (typeof prefs.preferredEngine === 'string' && !localStorage.getItem('airhelm_preferred_engine')) {
      localStorage.setItem('airhelm_preferred_engine', prefs.preferredEngine)
    }
    if (prefs.preferredModels && typeof prefs.preferredModels === 'object') {
      for (const [eng, model] of Object.entries(prefs.preferredModels as Record<string, string>)) {
        if (typeof model === 'string' && model && !localStorage.getItem(`airhelm_preferred_model_${eng}`)) {
          localStorage.setItem(`airhelm_preferred_model_${eng}`, model)
          localStorage.setItem(`airhelm_model_${eng}`, model)
        }
      }
    }
    if (prefs.preferredEfforts && typeof prefs.preferredEfforts === 'object') {
      for (const [eng, eff] of Object.entries(prefs.preferredEfforts as Record<string, string>)) {
        if (typeof eff === 'string' && eff && !localStorage.getItem(`airhelm_preferred_effort_${eng}`)) {
          localStorage.setItem(`airhelm_preferred_effort_${eng}`, eff)
        }
      }
    }
    if (prefs.expandedProjects && typeof prefs.expandedProjects === 'object' && !localStorage.getItem('airhelm_expanded_projects')) {
      localStorage.setItem('airhelm_expanded_projects', JSON.stringify(prefs.expandedProjects))
    }
    if (typeof prefs.emptyProjectsExpanded === 'boolean' && !localStorage.getItem('airhelm_empty_projects_expanded')) {
      localStorage.setItem('airhelm_empty_projects_expanded', prefs.emptyProjectsExpanded ? 'true' : 'false')
    }
    if (typeof prefs.notifyOnComplete === 'boolean' && !localStorage.getItem('airhelm_notify_complete')) {
      localStorage.setItem('airhelm_notify_complete', prefs.notifyOnComplete ? 'true' : 'false')
    }
    if (prefs.taskLastReadMap && typeof prefs.taskLastReadMap === 'object') {
      let localMap: Record<string, number> = {}
      try {
        localMap = JSON.parse(localStorage.getItem('airhelm_task_last_read_map') || '{}')
      } catch {}
      const merged: Record<string, number> = { ...localMap }
      let changed = false
      for (const [k, v] of Object.entries(prefs.taskLastReadMap as Record<string, number>)) {
        if (typeof v === 'number' && v > (merged[k] || 0)) {
          merged[k] = v
          changed = true
        }
      }
      if (changed) {
        localStorage.setItem('airhelm_task_last_read_map', JSON.stringify(trimLastReadMap(merged)))
      }
    }
    if (deviceId) {
      const scoped = prefs[devicePrefScopeKey(deviceId)]
      if (scoped && typeof scoped === 'object') {
        if (Array.isArray(scoped.hiddenProjects) && !localStorage.getItem(`agent_hidden_projects_${sessionId}:${deviceId}`)) {
          localStorage.setItem(`agent_hidden_projects_${sessionId}:${deviceId}`, JSON.stringify(scoped.hiddenProjects))
        }
        if (scoped.userRepoConfigs && typeof scoped.userRepoConfigs === 'object' && !localStorage.getItem(`airhelm_custom_repo_configs_${sessionId}:${deviceId}`)) {
          localStorage.setItem(`airhelm_custom_repo_configs_${sessionId}:${deviceId}`, JSON.stringify(scoped.userRepoConfigs))
        }
        if (typeof scoped.preferredRepo === 'string' && !localStorage.getItem(`airhelm_preferred_repo_${sessionId}:${deviceId}`)) {
          localStorage.setItem(`airhelm_preferred_repo_${sessionId}:${deviceId}`, JSON.stringify(scoped.preferredRepo))
        }
      }
    }
    return prefs
  } catch {
    return null
  }
}
