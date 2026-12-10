import type { AgentTask, DiscoveredRepo } from '@agent/api/agent'

export interface TasksCacheSnapshot {
  tasks: AgentTask[]
  availableRepos?: string[]
  repoDetails?: Record<string, DiscoveredRepo>
  customProjects?: string[]
  time: number
}

export const TASKS_CACHE_BASE_KEY = 'airhelm_tasks_cache'
export const TASK_UPDATED_EVENT = 'airhelm-task-updated'
export const TASK_DELETED_EVENT = 'airhelm-task-deleted'

export function agentDeviceStorageKey(base: string, sessionId: string, deviceId: string): string {
  return `${base}_${sessionId}:${deviceId}`
}

export function compareTasksByRecent(a: AgentTask, b: AgentTask): number {
  const timeA = new Date(a.updatedAt || a.createdAt || 0).getTime()
  const timeB = new Date(b.updatedAt || b.createdAt || 0).getTime()
  if (timeA !== timeB) {
    return timeB - timeA
  }
  return (a.id || '').localeCompare(b.id || '')
}

export function toLightTaskSummary(t: AgentTask): AgentTask {
  return {
    id: t.id,
    title: t.title,
    repoName: t.repoName,
    engine: t.engine,
    status: t.status,
    currentStage: t.currentStage,
    isPinned: t.isPinned,
    isArchived: t.isArchived,
    isExternalMirror: t.isExternalMirror,
    env: t.env,
    deviceId: t.deviceId,
    clientHostname: t.clientHostname,
    lastMessageRole: t.lastMessageRole,
    lastMessageAt: t.lastMessageAt,
    updatedAt: t.updatedAt,
    createdAt: t.createdAt,
    mrUrl: t.mrUrl
  } as unknown as AgentTask
}

export function loadTasksCacheSnapshot(sessionId: string, deviceId: string): TasksCacheSnapshot {
  const empty: TasksCacheSnapshot = { tasks: [], availableRepos: [], repoDetails: {}, customProjects: [], time: 0 }
  if (typeof window === 'undefined' || !sessionId || !deviceId) return empty
  try {
    const raw = localStorage.getItem(agentDeviceStorageKey(TASKS_CACHE_BASE_KEY, sessionId, deviceId))
    if (!raw) return empty
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object') return empty
    return {
      tasks: Array.isArray(parsed.tasks) ? parsed.tasks : [],
      availableRepos: Array.isArray(parsed.availableRepos) ? parsed.availableRepos : [],
      repoDetails: parsed.repoDetails && typeof parsed.repoDetails === 'object' ? parsed.repoDetails : {},
      customProjects: Array.isArray(parsed.customProjects) ? parsed.customProjects : [],
      time: typeof parsed.time === 'number' ? parsed.time : 0
    }
  } catch {
    return empty
  }
}

export function saveTasksCacheSnapshot(sessionId: string, deviceId: string, snapshot: TasksCacheSnapshot): void {
  if (typeof window === 'undefined' || !sessionId || !deviceId) return
  try {
    localStorage.setItem(
      agentDeviceStorageKey(TASKS_CACHE_BASE_KEY, sessionId, deviceId),
      JSON.stringify(snapshot)
    )
  } catch {}
}

export function patchTaskSummaryInCache(
  sessionId: string,
  deviceId: string,
  task: AgentTask | null | undefined,
  emitEvent = true
): void {
  if (typeof window === 'undefined' || !task?.id) return
  const summary = toLightTaskSummary(task)
  if (sessionId && deviceId) {
    const prev = loadTasksCacheSnapshot(sessionId, deviceId)
    const idx = prev.tasks.findIndex(item => item.id === summary.id)
    const nextTasks = [...prev.tasks]
    if (idx >= 0) {
      nextTasks[idx] = { ...nextTasks[idx], ...summary }
    } else {
      nextTasks.unshift(summary)
    }
    nextTasks.sort(compareTasksByRecent)
    saveTasksCacheSnapshot(sessionId, deviceId, {
      ...prev,
      tasks: nextTasks.slice(0, 60),
      time: Date.now()
    })
  }
  if (emitEvent) {
    try {
      window.dispatchEvent(new CustomEvent(TASK_UPDATED_EVENT, {
        detail: { sessionId, deviceId, task: summary }
      }))
    } catch {}
  }
}

export function removeTaskFromCache(
  sessionId: string,
  deviceId: string,
  taskId: string,
  emitEvent = true
): void {
  if (typeof window === 'undefined' || !taskId) return
  if (sessionId && deviceId) {
    const prev = loadTasksCacheSnapshot(sessionId, deviceId)
    saveTasksCacheSnapshot(sessionId, deviceId, {
      ...prev,
      tasks: prev.tasks.filter(item => item.id !== taskId),
      time: Date.now()
    })
  }
  if (emitEvent) {
    try {
      window.dispatchEvent(new CustomEvent(TASK_DELETED_EVENT, {
        detail: { sessionId, deviceId, taskId }
      }))
    } catch {}
  }
}
