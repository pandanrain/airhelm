import { ref, computed, onUnmounted } from 'vue'
import type { AgentTask } from '@agent/api/agent'
import { getAgentTasks, postAgentTaskAction, postAgentProject } from '@agent/api/agent'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'

export const CUSTOM_PROJECTS_KEY = 'agent_custom_projects'
export const REPO_DETAILS_KEY = 'agent_repo_details'

export interface AgentRepoDetailItem {
  branch?: string
  path?: string
  isClean?: boolean
  changesCount?: number
}

export interface ProjectFilterItem {
  repoName: string
  count: number
  hasRunning: boolean
}

export function useAgentTasks() {
  const loading = ref(false)
  const tasks = ref<AgentTask[]>([])
  const clientCount = ref(0)
  const suggestedRepos = ref<string[]>([])
  const repoDetails = ref<Record<string, AgentRepoDetailItem>>({})
  const savedProjects = ref<string[]>([])

  const viewMode = ref<'active' | 'archived'>('active')
  const activeProjectFilter = ref<string>('')
  const searchQuery = ref('')

  let pollTimer: any = null

  const activeTasksCount = computed(() => tasks.value.filter(t => !t.isArchived).length)
  const archivedTasksCount = computed(() => tasks.value.filter(t => !!t.isArchived).length)
  const currentScopeTasksCount = computed(() =>
    viewMode.value === 'active' ? activeTasksCount.value : archivedTasksCount.value
  )

  const filteredTasks = computed(() => {
    let list = tasks.value
    if (viewMode.value === 'active') {
      list = list.filter(t => !t.isArchived)
    } else {
      list = list.filter(t => !!t.isArchived)
    }
    if (!searchQuery.value.trim()) return list
    const q = searchQuery.value.toLowerCase()
    return list.filter(t =>
      (t.title && t.title.toLowerCase().includes(q)) ||
      (t.repoName && t.repoName.toLowerCase().includes(q)) ||
      (t.rawContent && t.rawContent.toLowerCase().includes(q)) ||
      (t.currentPrompt && t.currentPrompt.toLowerCase().includes(q)) ||
      String(t.bugId || '').includes(q)
    )
  })

  const pinnedTasks = computed(() => {
    if (viewMode.value === 'archived') return []
    return filteredTasks.value.filter(t => !!t.isPinned && !t.isArchived)
  })

  // 按项目筛选后的最终卡片列表 (置顶在前)
  const displayTasks = computed(() => {
    let list = filteredTasks.value
    if (activeProjectFilter.value) {
      list = list.filter(t => (t.repoName || '') === activeProjectFilter.value)
    }
    // 置顶排前，其余按更新时间降序
    return [...list].sort((a, b) => {
      if (viewMode.value === 'active') {
        if (a.isPinned && !b.isPinned) return -1
        if (!a.isPinned && b.isPinned) return 1
      }
      const timeA = new Date(a.updatedAt || a.createdAt || 0).getTime()
      const timeB = new Date(b.updatedAt || b.createdAt || 0).getTime()
      return timeB - timeA
    })
  })

  // 顶部横向项目胶囊列表
  const projectFilterList = computed<ProjectFilterItem[]>(() => {
    const map: Record<string, { count: number; hasRunning: boolean }> = {}

    const scopeTasks = viewMode.value === 'active'
      ? tasks.value.filter(t => !t.isArchived)
      : tasks.value.filter(t => !!t.isArchived)

    for (const t of scopeTasks) {
      const repo = t.repoName || '未分配仓库'
      if (!map[repo]) {
        map[repo] = { count: 0, hasRunning: false }
      }
      map[repo].count++
      if ((t.status || '').toLowerCase() === 'running') {
        map[repo].hasRunning = true
      }
    }

    if (activeProjectFilter.value && !map[activeProjectFilter.value]) {
      map[activeProjectFilter.value] = { count: 0, hasRunning: false }
    }

    return Object.keys(map)
      .filter(repoName => map[repoName].count > 0 || repoName === activeProjectFilter.value)
      .map(repoName => ({
        repoName,
        count: map[repoName].count,
        hasRunning: map[repoName].hasRunning
      }))
      .sort((a, b) => b.count - a.count)
  })

  async function fetchTasks(silent = false, refresh = false) {
    if (!silent && tasks.value.length === 0) loading.value = true
    try {
      const data = await getAgentTasks(refresh)
      tasks.value = data.tasks || []
      clientCount.value = data.clientCount || 0
      if (data.availableRepos && data.availableRepos.length > 0) {
        suggestedRepos.value = data.availableRepos
      }
      if (data.repoDetails) {
        repoDetails.value = data.repoDetails
        try {
          localStorage.setItem(REPO_DETAILS_KEY, JSON.stringify(data.repoDetails))
        } catch {}
      }

      if (Array.isArray(data.customProjects)) {
        if (data.customProjects.length > 0) {
          savedProjects.value = data.customProjects
        } else if (savedProjects.value.length > 0) {
          for (const p of savedProjects.value) {
            postAgentProject(p, 'add').catch(() => {})
          }
        }
        try {
          localStorage.setItem(CUSTOM_PROJECTS_KEY, JSON.stringify(savedProjects.value))
        } catch {}
      }
    } catch (err: any) {
      if (!silent) console.error('拉取任务列表失败:', err)
    } finally {
      if (!silent) loading.value = false
    }
  }

  async function quickArchive(targetTask: AgentTask) {
    try {
      targetTask.isArchived = true
      await postAgentTaskAction(targetTask.id, 'archive')
      toast.success(t('tasks.sessionArchived'))
    } catch (err: any) {
      targetTask.isArchived = false
      toast.error(t('tasks.archiveFailed', { err: err.message || t('common.networkError') }))
    }
  }

  async function quickUnarchive(targetTask: AgentTask) {
    try {
      targetTask.isArchived = false
      await postAgentTaskAction(targetTask.id, 'unarchive')
      toast.success(t('tasks.sessionRestored'))
    } catch (err: any) {
      targetTask.isArchived = true
      toast.error(t('tasks.restoreFailed', { err: err.message || t('common.networkError') }))
    }
  }

  async function togglePin(targetTask: AgentTask) {
    const next = !targetTask.isPinned
    targetTask.isPinned = next
    try {
      await postAgentTaskAction(targetTask.id, next ? 'pin' : 'unpin')
      toast.success(next ? t('tasks.sessionPinned') : t('tasks.sessionUnpinned'))
    } catch (err: any) {
      targetTask.isPinned = !next
      toast.error(t('tasks.actionFailed', { err: err.message || t('common.networkError') }))
    }
  }

  function startTasksPolling(intervalMs = 10000) {
    stopTasksPolling()
    pollTimer = setInterval(() => {
      fetchTasks(true)
    }, intervalMs)
  }

  function stopTasksPolling() {
    if (pollTimer) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  }

  onUnmounted(() => {
    stopTasksPolling()
  })

  return {
    loading,
    tasks,
    clientCount,
    suggestedRepos,
    repoDetails,
    savedProjects,
    viewMode,
    activeProjectFilter,
    searchQuery,
    activeTasksCount,
    archivedTasksCount,
    currentScopeTasksCount,
    pinnedTasks,
    filteredTasks,
    displayTasks,
    projectFilterList,
    fetchTasks,
    quickArchive,
    quickUnarchive,
    togglePin,
    startTasksPolling,
    stopTasksPolling
  }
}
