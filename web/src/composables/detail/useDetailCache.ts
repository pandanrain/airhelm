import { type ComputedRef, type Ref } from 'vue'
import { getStoredAgentSessionToken, type AgentTask } from '@agent/api/agent'
import { agentDeviceStorageKey, patchTaskSummaryInCache } from '@agent/utils/tasksCache'

export interface UseDetailCacheOptions {
  getSessionId: () => string
  routeDeviceId: ComputedRef<string>
  detailDeviceId: ComputedRef<string>
}

export function useDetailCache(options: UseDetailCacheOptions) {
  let detailCacheTimer: ReturnType<typeof setTimeout> | null = null
  let detailCacheIdleId: number | null = null
  let pendingDetailCacheTask: AgentTask | null = null

  function getCacheSessionId(): string {
    return options.getSessionId() || getStoredAgentSessionToken().split('.')[0] || ''
  }

  function getTasksCacheKey(deviceId: string): string {
    return agentDeviceStorageKey('airhelm_tasks_cache', getCacheSessionId(), deviceId)
  }

  function getDetailCacheKey(id: string, deviceId: string): string {
    return agentDeviceStorageKey(`airhelm_detail_cache_${id}`, getCacheSessionId(), deviceId)
  }

  function syncDetailToTasksCache(targetTask: AgentTask | null | undefined, emitEvent = true) {
    if (!targetTask?.id) return
    const deviceId = options.routeDeviceId.value || targetTask.deviceId || options.detailDeviceId.value
    patchTaskSummaryInCache(getCacheSessionId(), deviceId, targetTask, emitEvent)
  }

  function writeDetailCacheNow(targetTask: AgentTask) {
    const deviceId = options.routeDeviceId.value || targetTask.deviceId
    if (!targetTask.id || !deviceId || !getCacheSessionId()) return
    try {
      const snapshot: any = {
        id: targetTask.id,
        deviceId,
        title: targetTask.title,
        repoName: targetTask.repoName,
        engine: targetTask.engine,
        isExternalMirror: targetTask.isExternalMirror,
        nativeControl: targetTask.nativeControl,
        nativeCapabilities: targetTask.nativeCapabilities,
        nativeControlReason: targetTask.nativeControlReason,
        nativeActiveTurnId: targetTask.nativeActiveTurnId,
        nativeHistoryReady: targetTask.nativeHistoryReady,
        nativeHistoryCursor: targetTask.nativeHistoryCursor,
        reasoningEffort: targetTask.reasoningEffort,
        status: targetTask.status,
        currentStage: targetTask.currentStage,
        diffSummary: targetTask.diffSummary,
        mrUrl: targetTask.mrUrl,
        mrIid: targetTask.mrIid,
        mrStatus: targetTask.mrStatus,
        mrTargetBranch: targetTask.mrTargetBranch,
        mrMerged: targetTask.mrMerged,
        mrClosed: targetTask.mrClosed,
        errorMessage: targetTask.errorMessage,
        syncRevision: targetTask.syncRevision,
        currentVersion: targetTask.currentVersion,
        updatedAt: targetTask.updatedAt,
        lastMessageAt: targetTask.lastMessageAt,
        createdAt: targetTask.createdAt,
        isPinned: targetTask.isPinned,
        isArchived: targetTask.isArchived,
        env: targetTask.env,
        attachments: targetTask.attachments,
        approvalMode: targetTask.approvalMode,
        approvalRules: targetTask.approvalRules,
        queuedPrompts: [],
        // 保留最近 30 条历史，保障首屏秒开零闪烁，同时限制存储大小
        chatHistory: targetTask.chatHistory ? targetTask.chatHistory.slice(-30) : []
      }
      const val = JSON.stringify(snapshot)
      const cacheKey = getDetailCacheKey(targetTask.id, deviceId)
      sessionStorage.setItem(cacheKey, val)
      // Also store a compact history snapshot in localStorage so reopening PWA renders immediately without 5s skeleton.
      try {
        const compactSnapshot: any = {
          ...snapshot,
          diffSummary: snapshot.diffSummary && snapshot.diffSummary.length > 16384 ? '' : snapshot.diffSummary,
          chatHistory: targetTask.chatHistory ? targetTask.chatHistory.slice(-20) : []
        }
        localStorage.setItem(cacheKey, JSON.stringify(compactSnapshot))
        const lruIndexKey = 'airhelm_detail_cache_lru'
        const maxCachedDetails = 15
        let lruKeys: string[] = []
        try {
          const rawIndex = localStorage.getItem(lruIndexKey)
          if (rawIndex) {
            const parsed = JSON.parse(rawIndex)
            if (Array.isArray(parsed)) {
              lruKeys = parsed.filter((k): k is string => typeof k === 'string' && k.length > 0)
            }
          } else {
            // 首次迁移：扫描一次已有详情缓存键构建索引，后续写入 O(1) 维护
            const prefix = 'airhelm_detail_cache_'
            for (let i = 0; i < localStorage.length; i++) {
              const k = localStorage.key(i)
              if (k && k !== lruIndexKey && k.includes(prefix)) {
                lruKeys.push(k)
              }
            }
          }
        } catch {
          lruKeys = []
        }
        lruKeys = lruKeys.filter((k) => k !== cacheKey)
        lruKeys.push(cacheKey)
        while (lruKeys.length > maxCachedDetails) {
          const evicted = lruKeys.shift()
          if (evicted) {
            localStorage.removeItem(evicted)
          }
        }
        localStorage.setItem(lruIndexKey, JSON.stringify(lruKeys))
      } catch {}
      syncDetailToTasksCache(targetTask)
    } catch {}
  }

  function cancelScheduledIdleCache() {
    if (detailCacheIdleId !== null) {
      if (typeof window !== 'undefined' && typeof (window as any).cancelIdleCallback === 'function') {
        ;(window as any).cancelIdleCallback(detailCacheIdleId)
      }
      detailCacheIdleId = null
    }
  }

  function flushDetailCache() {
    if (detailCacheTimer) {
      clearTimeout(detailCacheTimer)
      detailCacheTimer = null
    }
    cancelScheduledIdleCache()
    if (pendingDetailCacheTask) {
      const t = pendingDetailCacheTask
      pendingDetailCacheTask = null
      writeDetailCacheNow(t)
    }
  }

  function saveDetailCache(targetTask: AgentTask, immediate = false) {
    pendingDetailCacheTask = targetTask
    if (immediate) {
      flushDetailCache()
      return
    }
    if (detailCacheTimer || detailCacheIdleId !== null) return
    detailCacheTimer = setTimeout(() => {
      detailCacheTimer = null
      const commit = () => {
        detailCacheIdleId = null
        if (pendingDetailCacheTask) {
          const t = pendingDetailCacheTask
          pendingDetailCacheTask = null
          writeDetailCacheNow(t)
        }
      }
      if (typeof window !== 'undefined' && typeof (window as any).requestIdleCallback === 'function') {
        detailCacheIdleId = (window as any).requestIdleCallback(commit, { timeout: 2000 })
      } else {
        commit()
      }
    }, 1500)
  }

  function loadDetailCache(targetId: string): AgentTask | null {
    if (!targetId || !options.routeDeviceId.value || !getCacheSessionId()) return null
    try {
      const cacheKey = getDetailCacheKey(targetId, options.routeDeviceId.value)
      const raw = sessionStorage.getItem(cacheKey) || localStorage.getItem(cacheKey)
      if (raw) {
        return JSON.parse(raw) as AgentTask
      }
    } catch {}
    return null
  }

  return {
    getCacheSessionId,
    getTasksCacheKey,
    getDetailCacheKey,
    syncDetailToTasksCache,
    writeDetailCacheNow,
    flushDetailCache,
    saveDetailCache,
    loadDetailCache,
  }
}

export function resolveDraftDetailKey(id: string): string {
  return `airhelm_draft_detail_${id || 'default'}`
}

export function loadDetailDraft(id: string): string {
  if (typeof window === 'undefined' || !id) return ''
  try {
    return localStorage.getItem(resolveDraftDetailKey(id)) || ''
  } catch {}
  return ''
}

export function saveDetailDraft(id: string, val: string) {
  if (typeof window === 'undefined' || !id) return
  try {
    if (val && val.trim()) {
      localStorage.setItem(resolveDraftDetailKey(id), val)
    } else {
      localStorage.removeItem(resolveDraftDetailKey(id))
    }
  } catch {}
}

export function clearDetailDraft(id: string) {
  if (typeof window === 'undefined' || !id) return
  try {
    localStorage.removeItem(resolveDraftDetailKey(id))
  } catch {}
}

export function syncReadTimestampLocal(taskId: string, taskRef: Ref<AgentTask | null>) {
  if (!taskId) return
  try {
    const raw = localStorage.getItem('airhelm_task_last_read_map') || '{}'
    const map = JSON.parse(raw)
    const taskUpTime = new Date(taskRef.value?.updatedAt || taskRef.value?.createdAt || 0).getTime()
    const readTime = Math.max(Date.now(), taskUpTime)
    map[taskId] = readTime
    const colonIdx = taskId.indexOf(':')
    if (colonIdx >= 0) {
      const bareId = taskId.slice(colonIdx + 1)
      if (bareId) map[bareId] = readTime
    }
    localStorage.setItem('airhelm_task_last_read_map', JSON.stringify(map))
  } catch {}
}
