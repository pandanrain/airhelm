import { ref, reactive, computed, watch, onMounted, onActivated, onDeactivated, onUnmounted, nextTick } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { toast } from '@agent/utils/toast'
import {
  getAgentTasks,
  postAgentClaim,
  postAgentProject,
  postAgentTaskAction,
  deleteAgentTask,
  getAgentZentaoBugs,
  getAgentZentaoBugDetail,
  getAgentFeishuMessages,
  postAgentAssetPresign,
  uploadAgentAsset,
  type EngineInfo,
  type AgentTask,
  type PairedDeviceInfo,
  type DiscoveredRepo,
  type ZentaoBugItem,
  type FeishuMentionItem
} from '@agent/api/agent'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import {
  buildSelectedModelValue,
  createDefaultEngineOptions,
  formatCompactModelLabel,
  formatModelDisplayName,
  normalizeModelValue,
  resolveValidModelForEngine,
  useEngineStatus
} from '@agent/composables/useAgentEngines'
import { devicePrefScopeKey, hydrateSessionPrefs, syncSessionPrefsPatch } from '@agent/utils/sessionPrefs'
import { applyTaskAlertsPref, isTerminalTaskStatus, notifyTaskFinished } from '@agent/utils/notifications'
import {
  agentDeviceStorageKey,
  compareTasksByRecent,
  loadTasksCacheSnapshot,
  patchTaskSummaryInCache,
  removeTaskFromCache,
  saveTasksCacheSnapshot,
  toLightTaskSummary,
  TASK_UPDATED_EVENT,
  TASK_DELETED_EVENT
} from '@agent/utils/tasksCache'

export interface FeishuChatHistoryItem {
  chatId: string
  chatName: string
  lastUsed: number
}

export interface AttachedFile {
  id?: string
  name: string
  size: number
  type: string
  previewUrl?: string
  content?: string
  key?: string
  url?: string
  status?: 'uploading' | 'done' | 'error'
  errorMessage?: string
  rawFile?: File
}

export interface ProjectFilterItem {
  repoName: string
  count: number
  hasRunning: boolean
}

export interface ProjectDetailItem {
  name: string
  path: string
  baseBranch: string
  activeCount: number
  archivedCount: number
  totalCount: number
  hasRunning: boolean
  isCustom: boolean
}

export interface ProjectGroup {
  repoName: string
  isUnassigned: boolean
  tasks: AgentTask[]
  count: number
  runningCount: number
}

export type PlatformFilterType = 'claude' | 'codex' | 'antigravity' | 'deepseek' | 'codebuddy'

export interface PlatformOption {
  value: PlatformFilterType
  label: string
  desc: string
}

export const PLATFORM_OPTIONS: PlatformOption[] = [
  { value: 'claude', label: 'Claude Code', desc: 'Anthropic Claude Code CLI' },
  { value: 'codex', label: 'Codex', desc: 'OpenAI Codex Framework' },
  { value: 'antigravity', label: 'Antigravity', desc: 'Google DeepMind Agent' },
  { value: 'deepseek', label: 'DeepSeek', desc: 'DeepSeek AI Agent' },
  { value: 'codebuddy', label: 'CodeBuddy', desc: 'Tencent CodeBuddy CLI' }
]

export function mapEngineToPlatform(engine?: string): PlatformFilterType {
  const eng = (engine || '').toLowerCase()
  if (eng.includes('claude') || eng === 'cc' || eng.startsWith('claude:')) {
    return 'claude'
  }
  if (eng === 'antigravity' || eng === 'agy') {
    return 'antigravity'
  }
  if (eng.includes('deepseek') || eng === 'ds' || eng.startsWith('ds:')) {
    return 'deepseek'
  }
  if (eng.includes('codebuddy') || eng === 'cbc') {
    return 'codebuddy'
  }
  return 'codex'
}


export { agentDeviceStorageKey }

function loadInitialPlatformFilter(): PlatformFilterType {
  if (typeof window !== 'undefined') {
    const saved = localStorage.getItem('airhelm_platform_filter')
    if (saved === 'claude' || saved === 'codex' || saved === 'antigravity' || saved === 'deepseek' || saved === 'codebuddy') {
      return saved as PlatformFilterType
    }
    const preferredEng = localStorage.getItem('airhelm_preferred_engine')
    if (preferredEng) {
      const p = mapEngineToPlatform(preferredEng)
      if (p) return p
    }
  }
  return 'antigravity'
}

function loadSavedExpandedProjects(): Record<string, boolean> {
  if (typeof window === 'undefined') return {}
  try {
    const raw = localStorage.getItem('airhelm_expanded_projects')
    if (raw) return JSON.parse(raw)
  } catch {}
  return {}
}

function loadSavedEmptyProjectsExpanded(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return localStorage.getItem('airhelm_empty_projects_expanded') === 'true'
  } catch {}
  return false
}

const platformFilter = ref<PlatformFilterType>(loadInitialPlatformFilter())
const globalExpandedProjects = ref<Record<string, boolean>>(loadSavedExpandedProjects())
const globalEmptyProjectsExpanded = ref<boolean>(loadSavedEmptyProjectsExpanded())

export const taskLastReadMap = ref<Record<string, number>>({})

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

taskLastReadMap.value = loadLastReadMap()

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

export function useAgentTasksPage() {
const agentAuth = useAgentAuthStore()
const router = useRouter()
const route = useRoute()

const showPairModal = ref(false)
const showDevicesSheet = ref(false)
const pendingPairCode = ref('')

function openPairModal(code = '') {
  if (code) {
    pendingPairCode.value = code
  }
  showDevicesSheet.value = false
  showPairModal.value = true
}

function closePairModal() {
  showPairModal.value = false
  if (route.query.pair) {
    const nextQuery = { ...route.query }
    delete nextQuery.pair
    void router.replace({ path: route.path, query: nextQuery })
  }
}

function onPairedSuccess() {
  showPairModal.value = false
  pendingPairCode.value = ''
  if (route.query.pair) {
    const nextQuery = { ...route.query }
    delete nextQuery.pair
    void router.replace({ path: route.path, query: nextQuery })
  }
  connectHomeSse()
  void fetchTasks(true)
}

// 可选项目基线覆盖表
const KNOWN_BASE_BRANCHES: Record<string, string> = {}

function formatDisplayPath(p?: string): string {
  if (!p) return ''
  return p.replace(/^\/Users\/[^/]+/, '~')
}

const selectedDeviceId = computed(() => agentAuth.selectedDeviceId)
const userRepoConfigs = ref<Record<string, { path?: string; baseBranch?: string }>>({})
const repoDetails = ref<Record<string, DiscoveredRepo>>({})
const tasks = ref<AgentTask[]>([])
const showDoctorDrawer = ref(false)
const doctorDevice = ref<PairedDeviceInfo | null>(null)
const loading = ref(true)

function openDoctorDrawer(device: PairedDeviceInfo) {
  doctorDevice.value = device
  showDoctorDrawer.value = true
}

const liveDoctorDevice = computed(() =>
  agentAuth.devices.find(device => device.deviceId === doctorDevice.value?.deviceId) || null
)

function selectDevice(deviceId: string) {
  agentAuth.selectDevice(deviceId)
  viewMode.value = 'active'
  showDevicesSheet.value = false
  taskStatusInitialized = false
  prevTaskStatusMap.clear()
}

function deviceStorageKey(base: string) {
  return agentDeviceStorageKey(base, agentAuth.sessionId, selectedDeviceId.value)
}

function loadDevicePreference<T>(base: string, fallback: T): T {
  if (!selectedDeviceId.value) return fallback
  try {
    const value = localStorage.getItem(deviceStorageKey(base))
    if (value !== null) return JSON.parse(value) as T
  } catch {}
  return fallback
}

function saveDevicePreference(base: string, value: unknown) {
  if (!selectedDeviceId.value) return
  try { localStorage.setItem(deviceStorageKey(base), JSON.stringify(value)) } catch {}
}

function toggleArchivedView() {
  viewMode.value = viewMode.value === 'archived' ? 'active' : 'archived'
}

const DRAFT_CLAIM_KEY = 'airhelm_draft_claim'

function loadClaimDraft(): string {
  if (typeof window === 'undefined') return ''
  try {
    return localStorage.getItem(DRAFT_CLAIM_KEY) || ''
  } catch {}
  return ''
}

const claimInput = ref(loadClaimDraft())

watch(claimInput, (val) => {
  if (typeof window !== 'undefined') {
    try {
      if (val && val.trim()) {
        localStorage.setItem(DRAFT_CLAIM_KEY, val)
      } else {
        localStorage.removeItem(DRAFT_CLAIM_KEY)
      }
    } catch {}
  }
})
const submitting = ref(false)
const pinnedExpanded = ref(true)
const selectedRepo = ref('')
const collapsedProjects = ref<Record<string, boolean>>({})
const hiddenProjects = ref<string[]>([])

const HIDDEN_PROJECTS_KEY = 'agent_hidden_projects'
const USER_REPO_CONFIGS_KEY = 'airhelm_custom_repo_configs'
const PREFERRED_REPO_KEY = 'airhelm_preferred_repo'

function syncCurrentDevicePrefs() {
  const devId = selectedDeviceId.value
  if (!devId || !agentAuth.authenticated) return
  syncSessionPrefsPatch({
    [devicePrefScopeKey(devId)]: {
      hiddenProjects: hiddenProjects.value,
      userRepoConfigs: userRepoConfigs.value,
      preferredRepo: selectedRepo.value === '未指定仓库' ? '' : selectedRepo.value,
    }
  })
}

function chooseRepo(repo: string) {
  selectedRepo.value = repo
  saveDevicePreference(PREFERRED_REPO_KEY, repo === '未指定仓库' ? '' : repo)
  syncCurrentDevicePrefs()
}

function getProjectBaseBranch(repo: string): string {
  if (!repo || repo === '未分配仓库') return 'main'
  if (userRepoConfigs.value[repo]?.baseBranch) {
    return userRepoConfigs.value[repo].baseBranch!
  }
  const lower = repo.toLowerCase()
  return repoDetails.value[repo]?.baseBranch || KNOWN_BASE_BRANCHES[lower] || 'main'
}

function getProjectWorkspacePath(repo: string): string {
  if (!repo || repo === '未分配仓库') return ''
  if (userRepoConfigs.value[repo]?.path) {
    return userRepoConfigs.value[repo].path!
  }
  return repoDetails.value[repo]?.path || `~/www/workspace/${repo}`
}

const savedProjects = ref<string[]>([])
const showAddProjectModal = ref(false)
const showProjectSettingModal = ref(false)
const settingProjectName = ref('')

function openProjectSetting(repoName: string) {
  if (!repoName) return
  settingProjectName.value = repoName
  showProjectSettingModal.value = true
}

function saveProjectConfig(payload: { projectName: string; path: string; baseBranch: string }) {
  const { projectName, path, baseBranch } = payload
  if (!projectName) return
  const cleanPath = path.trim()
  const cleanBranch = baseBranch.trim()

  userRepoConfigs.value[projectName] = {
    path: cleanPath,
    baseBranch: cleanBranch
  }
  saveDevicePreference(USER_REPO_CONFIGS_KEY, userRepoConfigs.value)
  syncCurrentDevicePrefs()
  repoDetails.value[projectName] = {
    name: projectName,
    path: cleanPath || repoDetails.value[projectName]?.path || '',
    baseBranch: cleanBranch || repoDetails.value[projectName]?.baseBranch || ''
  }

  toast.success(`已保存项目 ${projectName} 的路径与分支配置`)
}
const newProjectInput = ref('')
const projectInputRef = ref<HTMLInputElement | null>(null)
const suggestedRepos = ref<string[]>([])

const allRepos = computed(() => {
  const s = new Set<string>(suggestedRepos.value)
  Object.keys(repoDetails.value).forEach(r => s.add(r))
  savedProjects.value.forEach(r => s.add(r))
  return Array.from(s).filter(repo => !hiddenProjects.value.includes(repo))
})

// ==================== 禅道待办缺陷 (ZenTao Bugs) ====================
const showZentaoDrawer = ref(false)
const isLoadingZentao = ref(false)
const zentaoBugs = ref<ZentaoBugItem[]>([])
const selectedBug = ref<ZentaoBugItem | null>(null)

async function fetchZentaoBugs(refresh = false) {
  if (!agentAuth.authenticated) {
    zentaoBugs.value = []
    return
  }
  isLoadingZentao.value = true
  try {
    const res = await getAgentZentaoBugs(refresh, 7)
    if (res && Array.isArray(res.bugs)) {
      zentaoBugs.value = res.bugs
    } else {
      zentaoBugs.value = []
    }
  } catch (err: any) {
    zentaoBugs.value = []
    if (refresh) {
      toast.error(err?.response?.data?.message || err?.message || '拉取禅道缺陷失败')
    }
  } finally {
    isLoadingZentao.value = false
  }
}

function openZentaoDrawer() {
  showZentaoDrawer.value = true
  if (zentaoBugs.value.length === 0) {
    fetchZentaoBugs(false)
  }
}

function selectBugForView(bug: ZentaoBugItem) {
  if (selectedBug.value?.id === bug.id) {
    selectedBug.value = null
  } else {
    selectedBug.value = bug
  }
}

function formatBugSeverity(sev: number): string {
  switch (sev) {
    case 1: return '🔴 致命'
    case 2: return '🟠 严重'
    case 3: return '🟡 一般'
    case 4: return '⚪ 轻微'
    default: return `S${sev}`
  }
}

function formatRelativeDate(dateStr?: string): string {
  if (!dateStr) return ''
  const m = dateStr.match(/^\d{4}-(\d{2}-\d{2}\s+\d{2}:\d{2})/)
  return m ? m[1] : dateStr
}

function cleanHtmlToMarkdown(html?: string): string {
  if (!html) return ''
  return html
    .replace(/<br\s*\/?>/gi, '\n')
    .replace(/<\/p>/gi, '\n')
    .replace(/<p[^>]*>/gi, '')
    .replace(/&nbsp;/gi, ' ')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&amp;/gi, '&')
    .replace(/<[^>]+>/gi, '')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
}

// ==================== 飞书 @我 消息 (Feishu Mentions) ====================


const RECENT_FEISHU_CHATS_KEY = 'agent_feishu_recent_chats'

function loadRecentFeishuChats(): FeishuChatHistoryItem[] {
  try {
    const raw = localStorage.getItem(RECENT_FEISHU_CHATS_KEY)
    if (raw) {
      const list = JSON.parse(raw)
      if (Array.isArray(list)) return list
    }
  } catch {}
  return []
}

function saveRecentFeishuChats(list: FeishuChatHistoryItem[]) {
  try {
    localStorage.setItem(RECENT_FEISHU_CHATS_KEY, JSON.stringify(list))
  } catch {}
}

const showFeishuDrawer = ref(false)
const isLoadingFeishu = ref(false)
const feishuChatIdInput = ref(localStorage.getItem('agent_feishu_chat_id') || '')
const feishuChatInputText = ref(localStorage.getItem('agent_feishu_chat_id') || '')
const isChatInputFocused = ref(false)
const feishuAllowedChats = ref<string[]>([])
const feishuMessages = ref<FeishuMentionItem[]>([])

const recentFeishuChats = ref<FeishuChatHistoryItem[]>(loadRecentFeishuChats())
const currentFeishuChatName = ref<string>('')
const showChatDropdown = ref(false)

function formatShortChatId(id: string): string {
  if (!id) return ''
  if (id.length <= 14) return id
  return id.slice(0, 6) + '...' + id.slice(-4)
}

function copyChatId(id: string) {
  if (!id) return
  try {
    navigator.clipboard.writeText(id)
    toast.success(`已复制 Chat ID: ${id}`)
  } catch {
    toast.info(`Chat ID: ${id}`)
  }
}

// 合并历史访问群与后端配置群
const allAvailableFeishuChats = computed<FeishuChatHistoryItem[]>(() => {
  const list = [...recentFeishuChats.value]
  const seen = new Set(list.map(c => c.chatId))
  for (const cid of feishuAllowedChats.value) {
    if (cid && !seen.has(cid)) {
      list.push({
        chatId: cid,
        chatName: '配置群聊',
        lastUsed: 0
      })
      seen.add(cid)
    }
  }
  return list
})

function isAllowedConfigChat(cid: string): boolean {
  return feishuAllowedChats.value.includes(cid)
}

function selectHistoryChat(item: FeishuChatHistoryItem) {
  feishuChatIdInput.value = item.chatId
  currentFeishuChatName.value = item.chatName || ''
  feishuChatInputText.value = item.chatName || item.chatId
  showChatDropdown.value = false
  fetchFeishuMessages()
}

function removeChatHistory(chatId: string) {
  recentFeishuChats.value = recentFeishuChats.value.filter(c => c.chatId !== chatId)
  saveRecentFeishuChats(recentFeishuChats.value)
}

// 消息多选状态
const selectedFeishuMsgIds = ref<string[]>([])

const isAllFeishuSelected = computed(() => {
  return feishuMessages.value.length > 0 && selectedFeishuMsgIds.value.length === feishuMessages.value.length
})

function toggleSelectFeishuMsg(msgId: string) {
  const idx = selectedFeishuMsgIds.value.indexOf(msgId)
  if (idx !== -1) {
    selectedFeishuMsgIds.value.splice(idx, 1)
  } else {
    selectedFeishuMsgIds.value.push(msgId)
  }
}

function toggleSelectAllFeishu() {
  if (isAllFeishuSelected.value) {
    selectedFeishuMsgIds.value = []
  } else {
    selectedFeishuMsgIds.value = feishuMessages.value.map(m => m.messageId)
  }
}

const selectedFeishuMessages = computed(() => {
  return feishuMessages.value.filter(m => selectedFeishuMsgIds.value.includes(m.messageId))
})

async function fetchFeishuMessages() {
  // 解析出待请求的真实 Chat ID
  let targetChatId = feishuChatInputText.value.trim()

  // 1. 如果输入框为空，尝试使用已保存的 chatId
  if (!targetChatId) {
    targetChatId = feishuChatIdInput.value.trim()
  }

  // 2. 如果输入框当前显示的是群名称（如 "BUG反馈群"），从已知历史列表反查出对应的真实 Chat ID
  if (!targetChatId.startsWith('oc_')) {
    const matched = allAvailableFeishuChats.value.find(c => c.chatName && c.chatName === targetChatId)
    if (matched) {
      targetChatId = matched.chatId
    } else if (currentFeishuChatName.value === targetChatId && feishuChatIdInput.value.startsWith('oc_')) {
      targetChatId = feishuChatIdInput.value
    } else {
      const found = recentFeishuChats.value.find(c => c.chatName === targetChatId || c.chatId === targetChatId)
      if (found) {
        targetChatId = found.chatId
      }
    }
  }

  if (!targetChatId || !targetChatId.startsWith('oc_')) {
    toast.warning('请输入有效的群 Chat ID (如 oc_xxx)')
    return
  }

  feishuChatIdInput.value = targetChatId
  localStorage.setItem('agent_feishu_chat_id', targetChatId)
  isLoadingFeishu.value = true
  showChatDropdown.value = false

  try {
    const operator = localStorage.getItem('airhelm_feishu_operator') || ''
    const res = await getAgentFeishuMessages(targetChatId, 10, operator)
    if (res) {
      feishuMessages.value = res.messages || []
      if (res.allowedChats) {
        feishuAllowedChats.value = res.allowedChats
      }

      // 同步更新群名称并把输入框文本同步更新为群名称
      if (res.chatName) {
        currentFeishuChatName.value = res.chatName
        feishuChatInputText.value = res.chatName
      } else {
        const found = recentFeishuChats.value.find(c => c.chatId === targetChatId)
        if (found?.chatName) {
          currentFeishuChatName.value = found.chatName
          feishuChatInputText.value = found.chatName
        } else {
          feishuChatInputText.value = targetChatId
        }
      }

      // 更新历史记录并置顶当前群
      const existingIdx = recentFeishuChats.value.findIndex(c => c.chatId === targetChatId)
      const newName = res.chatName || currentFeishuChatName.value || ''
      if (existingIdx !== -1) {
        const item = recentFeishuChats.value[existingIdx]
        item.lastUsed = Date.now()
        if (newName) item.chatName = newName
        recentFeishuChats.value.splice(existingIdx, 1)
        recentFeishuChats.value.unshift(item)
      } else {
        recentFeishuChats.value.unshift({
          chatId: targetChatId,
          chatName: newName,
          lastUsed: Date.now()
        })
      }
      if (recentFeishuChats.value.length > 20) {
        recentFeishuChats.value = recentFeishuChats.value.slice(0, 20)
      }
      saveRecentFeishuChats(recentFeishuChats.value)

      // 默认选中第一条最新反馈
      if (feishuMessages.value.length > 0) {
        selectedFeishuMsgIds.value = [feishuMessages.value[0].messageId]
      } else {
        selectedFeishuMsgIds.value = []
        if (res.message) {
          toast.info(res.message)
        } else if (operator) {
          toast.info(`群聊最近消息中暂未检测到 @${operator} 的反馈`)
        }
      }
    }
  } catch (err: any) {
    toast.error(err?.response?.data?.message || err?.message || '拉取飞书消息失败')
  } finally {
    isLoadingFeishu.value = false
  }
}

function hydrateCachedDeviceData(deviceId = selectedDeviceId.value) {
  const sessionId = agentAuth.sessionId
  if (!sessionId || !deviceId) {
    tasks.value = []
    suggestedRepos.value = []
    repoDetails.value = {}
    savedProjects.value = []
    return
  }
  const snap = loadTasksCacheSnapshot(sessionId, deviceId)
  tasks.value = [...snap.tasks].sort(compareTasksByRecent)
  suggestedRepos.value = snap.availableRepos || []
  repoDetails.value = snap.repoDetails || {}
  savedProjects.value = snap.customProjects || []
  selectedRepo.value = loadDevicePreference(PREFERRED_REPO_KEY, '')
  hiddenProjects.value = loadDevicePreference<string[]>(HIDDEN_PROJECTS_KEY, [])
  userRepoConfigs.value = loadDevicePreference(USER_REPO_CONFIGS_KEY, {})
}

function applyUpdatedTaskSummary(summary: AgentTask | null | undefined) {
  if (!summary?.id) return
  if (summary.deviceId && selectedDeviceId.value && summary.deviceId !== selectedDeviceId.value) return
  const idx = tasks.value.findIndex(item => item.id === summary.id)
  const next = [...tasks.value]
  if (idx >= 0) {
    next[idx] = { ...next[idx], ...summary }
  } else {
    next.unshift(summary)
  }
  next.sort(compareTasksByRecent)
  tasks.value = next
}

function applyDeletedTaskId(taskId: string, deviceId?: string) {
  if (!taskId) return
  if (deviceId && selectedDeviceId.value && deviceId !== selectedDeviceId.value) return
  tasks.value = tasks.value.filter(t => t.id !== taskId)
}

watch(
  [() => agentAuth.sessionId, selectedDeviceId],
  ([sessionId, deviceId], [previousSessionId]) => {
    hydrateCachedDeviceData(deviceId)
    activeProjectFilter.value = ''
    debugTargetRepo.value = ''
    showRepoPickerSheet.value = false
    showProjectSettingModal.value = false
    showAddProjectModal.value = false
    if (!agentAuth.authenticated) showDevicesSheet.value = false
    if (sessionId !== previousSessionId) {
      zentaoBugs.value = []
      feishuMessages.value = []
      selectedFeishuMsgIds.value = []
      if (deviceId) void fetchZentaoBugs()
    }
    if (deviceId) {
      void hydrateSessionPrefs(sessionId, deviceId, sessionId !== previousSessionId).then((prefs) => {
        if (prefs) applyHydratedPrefs(prefs)
      })
      void fetchTasks()
      void loadEngines()
    }
  }
)

watch(showDevicesSheet, (open) => {
  if (open) void refreshVisibleState()
})

function openFeishuDrawer() {
  showFeishuDrawer.value = true
  showChatDropdown.value = false
  const found = recentFeishuChats.value.find(c => c.chatId === feishuChatIdInput.value)
  if (found?.chatName) {
    currentFeishuChatName.value = found.chatName
    feishuChatInputText.value = found.chatName
  } else {
    feishuChatInputText.value = feishuChatIdInput.value
  }
  if (feishuChatIdInput.value && feishuMessages.value.length === 0) {
    fetchFeishuMessages()
  }
}

function selectFeishuChat(cid: string) {
  feishuChatIdInput.value = cid
  const found = recentFeishuChats.value.find(c => c.chatId === cid)
  if (found?.chatName) {
    currentFeishuChatName.value = found.chatName
    feishuChatInputText.value = found.chatName
  } else {
    feishuChatInputText.value = cid
  }
  fetchFeishuMessages()
}

function formatMsgTime(ts: number | string): string {
  if (!ts) return ''
  let ms = typeof ts === 'string' ? parseInt(ts, 10) : ts
  if (isNaN(ms) || ms <= 0) return ''
  if (ms < 10000000000) {
    ms *= 1000
  }
  const d = new Date(ms)
  const now = new Date()
  const pad = (n: number) => (n < 10 ? '0' + n : String(n))
  const hours = pad(d.getHours())
  const minutes = pad(d.getMinutes())

  const isToday = d.getFullYear() === now.getFullYear() &&
                  d.getMonth() === now.getMonth() &&
                  d.getDate() === now.getDate()
  if (isToday) {
    return `${hours}:${minutes}`
  }

  const yesterday = new Date(now)
  yesterday.setDate(yesterday.getDate() - 1)
  const isYesterday = d.getFullYear() === yesterday.getFullYear() &&
                      d.getMonth() === yesterday.getMonth() &&
                      d.getDate() === yesterday.getDate()
  if (isYesterday) {
    return `昨天 ${hours}:${minutes}`
  }

  if (d.getFullYear() === now.getFullYear()) {
    return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hours}:${minutes}`
  }

  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hours}:${minutes}`
}

// ==================== 排障启动调试调度 (Debug Launch Modal) ====================
// 图片全屏预览灯箱 (Lightbox)
const previewImageUrl = ref<string | null>(null)
const previewImageTitle = ref<string>('')

function openImagePreview(url?: string, title?: string) {
  if (!url) return
  previewImageUrl.value = url
  previewImageTitle.value = title || '图片预览'
}

function closeImagePreview() {
  previewImageUrl.value = null
  previewImageTitle.value = ''
}

const showDebugModal = ref(false)
const showRepoPickerSheet = ref(false)
const isLaunchingDebug = ref(false)
const debugSourceType = ref<'zentao' | 'feishu'>('zentao')
const debugContextTitle = ref('')
const debugTargetRepo = ref('')
const debugEnv = ref<'test' | 'prod'>('test')
const debugEngine = ref('antigravity')
const debugPrompt = ref('')
const selectedFeishuMsgs = ref<FeishuMentionItem[]>([])
const debugAttachments = ref<any[]>([])

function getRepoBaseBranch(repo: string): string {
  if (!repo) return 'main'
  const lower = repo.toLowerCase()
  return KNOWN_BASE_BRANCHES[lower] || repoDetails.value[repo]?.baseBranch || 'main'
}

function selectDebugTargetRepo(repo: string) {
  debugTargetRepo.value = repo
  showRepoPickerSheet.value = false
}

const availableEngines = computed(() =>
  engineOptions.value.map(eng => ({
    id: eng.value,
    name: eng.value,
    tag: formatModelDisplayName(eng.value, eng.model || eng.models?.[0]?.value, engineOptions.value)
  }))
)

function formatDebugRepoScope(repo: string): { cleanRepo: string; repoScope: string } {
  const cleanRepo = (repo && repo !== '未指定仓库') ? repo.trim() : ''
  return {
    cleanRepo,
    repoScope: cleanRepo ? `当前代码仓库 (${cleanRepo})` : '手动选择的目标代码仓库'
  }
}

function buildZentaoPrompt(bug: ZentaoBugItem, repo: string, env?: 'test' | 'prod'): string {
  const bugUrl = bug.url || `#${bug.id}`
  const envLine = env ? `\n- 运行环境: ${env === 'prod' ? '生产环境 (prod)' : '测试环境 (test)'}` : ''
  const { cleanRepo, repoScope } = formatDebugRepoScope(repo)
  const projectLine = cleanRepo ? `\n- 目标项目: ${cleanRepo}` : ''

  return `请协助排查并修复禅道缺陷 Bug #${bug.id}: ${bug.title}${projectLine}${envLine}
- 缺陷链接: ${bugUrl}

【排查要求】
请结合${repoScope}，自主读取上述缺陷详情与现场上下文，定位根因并输出修复代码与回归验证方案。`
}

function buildFeishuPrompt(msgs: FeishuMentionItem[], repo: string): string {
  if (msgs.length === 0) return ''
  const { repoScope } = formatDebugRepoScope(repo)
  if (msgs.length === 1) {
    const cleanContent = (msgs[0].content || '').trim()
    return `【反馈内容】
${cleanContent}

【排查要求】
请结合${repoScope}，排查并定位问题原因即可，无需提供修复方案。`
  }

  // 多条消息按时间正序排序 (由早到晚，还原对话时间线)
  const sorted = [...msgs].sort((a, b) => a.createTime - b.createTime)
  const lines = sorted.map((m, idx) => {
    const sender = m.senderName || '用户'
    const time = formatMsgTime(m.createTime)
    const content = (m.content || '').trim()
    return `--- [反馈记录 ${idx + 1}] (${sender} ${time}) ---\n${content}`
  }).join('\n\n')

  return `【反馈上下文 (共 ${sorted.length} 条相关沟通记录)】
${lines}

【排查要求】
上述记录为飞书群内相关的连续反馈与沟通现场，请结合${repoScope}，全面综合排查并定位问题原因即可，无需提供修复方案。`
}

const claimDraftSource = ref<'zentao' | 'feishu' | null>(null)
const claimDraftBug = ref<ZentaoBugItem | null>(null)
const claimDraftFeishuMsgs = ref<FeishuMentionItem[]>([])
const lastGeneratedClaimPrompt = ref('')

function openDebugFromBug(bug: ZentaoBugItem) {
  showZentaoDrawer.value = false
  const targetRepo = (selectedRepo.value && selectedRepo.value !== '未指定仓库') ? selectedRepo.value : ''
  if (targetRepo) selectedEnv.value = 'prod'
  debugEnv.value = 'prod'

  // 用户规范：bug 和飞书发起排障默认切到 antigravity 当前主推模型（High 档位）
  selectedEngine.value = 'antigravity'
  debugEngine.value = 'antigravity'
  const defaultAg = buildSelectedModelValue(
    engineOptions.value,
    'antigravity',
    resolveValidModelForEngine(engineOptions.value, 'antigravity', ''),
    'high'
  )
  selectModelForEngine('antigravity', defaultAg.model)
  localStorage.setItem('airhelm_preferred_engine', 'antigravity')
  localStorage.setItem('airhelm_preferred_model_antigravity', defaultAg.model)
  localStorage.setItem('airhelm_model_antigravity', defaultAg.model)
  if (defaultAg.effort) {
    localStorage.setItem('airhelm_preferred_effort_antigravity', defaultAg.effort)
  }

  const generated = buildZentaoPrompt(bug, targetRepo)
  claimDraftSource.value = 'zentao'
  claimDraftBug.value = bug
  lastGeneratedClaimPrompt.value = generated
  claimInput.value = generated
  selectedFiles.value = []

  nextTick(() => {
    claimTextareaRef.value?.focus()
    const inputEl = document.querySelector('.m-codex-input-container')
    inputEl?.scrollIntoView({ behavior: 'smooth', block: 'end' })
  })
}

function openDebugFromSelectedFeishu(passedMsgs?: any[]) {
  showFeishuDrawer.value = false
  const msgs = (passedMsgs && passedMsgs.length > 0) ? passedMsgs : selectedFeishuMessages.value
  if (msgs.length === 0) {
    toast.warning('请至少勾选一条需要排障的反馈消息')
    return
  }

  // 1. 合并所有选中消息的图片附件材料 (去重并带入输入框附件列表)
  const newFiles: any[] = []
  const seenAttKeys = new Set<string>()
  for (const m of msgs) {
    if (m.attachments) {
      for (const att of m.attachments) {
        const key = att.name || att.url || att.previewUrl || ''
        if (key && !seenAttKeys.has(key)) {
          seenAttKeys.add(key)
          newFiles.push({
            name: att.name || '飞书图片附件',
            size: att.size || 0,
            type: att.type || 'image/png',
            previewUrl: att.previewUrl || att.url || (att.key ? ('/api/agent/assets/view?key=' + encodeURIComponent(att.key)) : ''),
            url: att.url || att.previewUrl || '',
            key: att.key || ''
          })
        }
      }
    }
  }
  selectedFiles.value = newFiles

  // 2. 沿用用户当前手动选择的目标仓库（不做猜测覆盖）
  const targetRepo = (selectedRepo.value && selectedRepo.value !== '未指定仓库') ? selectedRepo.value : ''
  if (targetRepo) selectedEnv.value = 'prod'
  debugEnv.value = 'prod'

  // 用户规范：bug 和飞书发起排障默认切到 antigravity 当前主推模型（High 档位）
  selectedEngine.value = 'antigravity'
  debugEngine.value = 'antigravity'
  const defaultAg = buildSelectedModelValue(
    engineOptions.value,
    'antigravity',
    resolveValidModelForEngine(engineOptions.value, 'antigravity', ''),
    'high'
  )
  selectModelForEngine('antigravity', defaultAg.model)
  localStorage.setItem('airhelm_preferred_engine', 'antigravity')
  localStorage.setItem('airhelm_preferred_model_antigravity', defaultAg.model)
  localStorage.setItem('airhelm_model_antigravity', defaultAg.model)
  if (defaultAg.effort) {
    localStorage.setItem('airhelm_preferred_effort_antigravity', defaultAg.effort)
  }

  const generated = buildFeishuPrompt(msgs, targetRepo)
  claimDraftSource.value = 'feishu'
  claimDraftFeishuMsgs.value = msgs
  lastGeneratedClaimPrompt.value = generated
  claimInput.value = generated

  nextTick(() => {
    claimTextareaRef.value?.focus()
    const inputEl = document.querySelector('.m-codex-input-container')
    inputEl?.scrollIntoView({ behavior: 'smooth', block: 'end' })
  })
}

// 监听环境和仓库变动，智能同步调整 prompt 头部环境描述与排查要求
watch([debugEnv, debugTargetRepo], ([newEnv, newRepo]) => {
  if (debugSourceType.value === 'zentao' && selectedBug.value) {
    debugPrompt.value = buildZentaoPrompt(selectedBug.value, newRepo, newEnv)
  } else if (debugSourceType.value === 'feishu' && selectedFeishuMsgs.value.length > 0) {
    debugPrompt.value = buildFeishuPrompt(selectedFeishuMsgs.value, newRepo)
  }
})

function injectOptimisticSession(opts: {
  taskId: string
  deviceId: string
  input: string
  repo?: string
  env?: string
  engine?: string
  model?: string
  attachments?: any[]
}): AgentTask {
  const smartTitle = formatTaskTitle({ rawContent: opts.input, currentPrompt: opts.input, title: '' } as any) || '排障会话'
  const optTask: AgentTask = {
    id: opts.taskId,
    deviceId: opts.deviceId,
    sourceType: 'chat',
    sourceId: opts.taskId,
    bugId: 0,
    title: smartTitle,
    severity: '一般',
    priority: 'P2',
    status: 'RUNNING',
    repoName: opts.repo && opts.repo !== '未指定仓库' ? opts.repo : '',
    repoPath: '',
    branchName: '',
    worktreePath: '',
    currentVersion: 1,
    engine: opts.engine || 'antigravity',
    model: opts.model,
    env: (opts.env as any) || 'test',
    rawContent: opts.input,
    currentPrompt: opts.input,
    currentStage: '🚀 正在切出隔离分支并初始化工作区...',
    attachments: opts.attachments,
    chatHistory: [
      {
        role: 'user',
        content: opts.input,
        createdAt: new Date().toISOString(),
        attachments: opts.attachments
      }
    ],
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    logSummary: [
      `🚀 任务已派发至本地 Agent，正在切出隔离分支并拉起模型推进...`
    ]
  }

  if (opts.deviceId === selectedDeviceId.value) {
    tasks.value = [optTask, ...tasks.value.filter(t => t.id !== opts.taskId)]
  }
  patchTaskSummaryInCache(agentAuth.sessionId, opts.deviceId, optTask, false)
  // 核心：写入详情缓存，保证进入详情页时 0ms 瞬间秒开且 task 绝不为 null
  if (typeof window !== 'undefined') {
    try {
      sessionStorage.setItem(agentDeviceStorageKey(`airhelm_detail_cache_${opts.taskId}`, agentAuth.sessionId, opts.deviceId), JSON.stringify(optTask))
    } catch {}
  }
  return optTask
}

async function confirmLaunchDebug() {
  if (!debugPrompt.value.trim()) {
    toast.warning('排障指令内容不能为空')
    return
  }
  if (!debugTargetRepo.value) {
    toast.warning('请选择目标代码仓库')
    return
  }

  isLaunchingDebug.value = true
  try {
    // 发送时保底：强制将顶栏 platformFilter 设为新任务的引擎平台，确保退回列表时 100% 能在第一行看到新创建的会话
    const debugTargetPlatform = mapEngineToPlatform(debugEngine.value)
    if (platformFilter.value !== debugTargetPlatform) {
      setPlatformFilter(debugTargetPlatform)
    }

    const chosenModel = getSelectedModelForEngine(debugEngine.value)
    const attachments = (debugSourceType.value === 'feishu' && debugAttachments.value.length > 0)
      ? debugAttachments.value
      : undefined
    const deviceId = selectedDeviceId.value
    if (!deviceId) return
    const res = await postAgentClaim(
      debugPrompt.value.trim(),
      debugEngine.value,
      debugTargetRepo.value,
      attachments,
      chosenModel,
      debugEnv.value,
      undefined,
      deviceId
    )
    // 移除 toast 提示，直接进入会话详情 (用户要求发起会话不要弹顶部toast)
    showDebugModal.value = false
    showZentaoDrawer.value = false
    showFeishuDrawer.value = false

    if (res.taskId) {
      injectOptimisticSession({
        taskId: res.taskId,
        deviceId: res.deviceId || deviceId,
        input: debugPrompt.value.trim(),
        repo: debugTargetRepo.value,
        env: debugEnv.value,
        engine: debugEngine.value,
        model: chosenModel,
        attachments
      })
      router.push({
        name: 'agent-detail',
        params: { id: res.taskId },
        query: { deviceId: res.deviceId || deviceId },
        state: {
          taskTitle: debugPrompt.value.trim().slice(0, 30),
          taskRepo: debugTargetRepo.value,
          taskEngine: debugEngine.value
        }
      })
    } else {
      await fetchTasks()
    }
  } catch (err: any) {
    toast.error(err?.response?.data?.message || err?.message || '发起排障失败')
  } finally {
    isLaunchingDebug.value = false
  }
}

const claimInputRef = ref<HTMLInputElement | null>(null)
const claimTextareaRef = ref<HTMLTextAreaElement | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const isInputFocused = ref(false)

function onInputFocus() {
  isInputFocused.value = true
  nextTick(() => {
    claimTextareaRef.value?.focus()
  })
}

function onInputBlur() {
  setTimeout(() => {
    if (!claimInput.value.trim() && selectedFiles.value.length === 0) {
      isInputFocused.value = false
    }
  }, 200)
}

function insertQuickPrompt() {
  if (!claimInput.value) {
    claimInput.value = '排查并修复：'
  } else if (!claimInput.value.startsWith('排查并修复：')) {
    claimInput.value = '排查并修复：' + claimInput.value
  }
  isInputFocused.value = true
  nextTick(() => {
    claimTextareaRef.value?.focus()
  })
}

const engineOptions = ref<EngineInfo[]>(createDefaultEngineOptions())

const preferredModelsMap = ref<Record<string, string>>({})

function getSortedModels(opt: EngineInfo) {
  if (!opt.models || opt.models.length <= 1) return opt.models || []
  const activeVal = normalizeModelValue(opt.value, getSelectedModelForEngine(opt.value))
  const activeIdx = opt.models.findIndex(m => normalizeModelValue(opt.value, m.value) === activeVal)
  if (activeIdx <= 0) return opt.models
  const activeModel = opt.models[activeIdx]
  const rest = opt.models.filter((_, idx) => idx !== activeIdx)
  return [activeModel, ...rest]
}

function getSelectedModelForEngine(engVal: string): string {
  const preferred = preferredModelsMap.value[engVal] || localStorage.getItem(`airhelm_preferred_model_${engVal}`) || ''
  return resolveValidModelForEngine(engineOptions.value, engVal, preferred)
}

function selectModelForEngine(engVal: string, modelVal: string) {
  selectedEngine.value = engVal
  preferredModelsMap.value[engVal] = modelVal
  localStorage.setItem('airhelm_preferred_engine', engVal)
  localStorage.setItem(`airhelm_preferred_model_${engVal}`, modelVal)
  localStorage.setItem(`airhelm_model_${engVal}`, modelVal)
  syncSessionPrefsPatch({
    preferredEngine: engVal,
    preferredModels: { ...preferredModelsMap.value, [engVal]: modelVal },
  })

  // 联动切换顶栏平台 (方案 1: 若目标引擎所属平台与当前顶部平台不一致，自动切换)
  const targetPlatform = mapEngineToPlatform(engVal)
  if (platformFilter.value !== targetPlatform) {
    setPlatformFilter(targetPlatform)
  }
}

const { loadEngines, refreshingEngine, engineStatusMessage } = useEngineStatus(engineOptions, () => selectedDeviceId.value)

const showEngineSheet = ref(false)

watch([showEngineSheet, selectedDeviceId], ([visible]) => {
  if (visible) void loadEngines()
})
const selectedEngine = ref(
  (() => {
    const saved = localStorage.getItem('airhelm_preferred_engine')
    if (saved && saved !== 'codebuddy') return saved
    return 'antigravity'
  })()
)
const preferredEnvKey = 'airhelm_preferred_env'
const storedEnv = localStorage.getItem(preferredEnvKey)
const selectedEnv = ref<'test' | 'prod' | ''>(storedEnv === 'prod' || storedEnv === 'test' ? storedEnv : '')
const preferredApprovalModeKey = 'airhelm_preferred_approval_mode'
const storedApprovalMode = localStorage.getItem(preferredApprovalModeKey)
const selectedApprovalMode = ref<'auto' | 'ask' | 'read-only'>(
  storedApprovalMode === 'ask' || storedApprovalMode === 'read-only' ? storedApprovalMode : 'auto'
)

function cycleApprovalMode() {
  const order: Array<'auto' | 'ask' | 'read-only'> = ['auto', 'ask', 'read-only']
  const next = order[(order.indexOf(selectedApprovalMode.value) + 1) % order.length]
  selectedApprovalMode.value = next
  try { localStorage.setItem(preferredApprovalModeKey, next) } catch {}
}

watch(selectedRepo, (repo) => {
  if (!claimDraftSource.value || claimInput.value !== lastGeneratedClaimPrompt.value) return
  let nextPrompt = ''
  if (claimDraftSource.value === 'zentao' && claimDraftBug.value) {
    nextPrompt = buildZentaoPrompt(claimDraftBug.value, repo)
  } else if (claimDraftSource.value === 'feishu' && claimDraftFeishuMsgs.value.length > 0) {
    nextPrompt = buildFeishuPrompt(claimDraftFeishuMsgs.value, repo)
  }
  if (!nextPrompt) return
  lastGeneratedClaimPrompt.value = nextPrompt
  claimInput.value = nextPrompt
})

function setSelectedEnv(env: typeof selectedEnv.value) {
  selectedEnv.value = env
  localStorage.setItem(preferredEnvKey, env)
  syncSessionPrefsPatch({ preferredEnv: env })
}

function toggleSelectedEnv() {
  setSelectedEnv(selectedEnv.value === 'test' ? 'prod' : 'test')
}

const currentEngineLabel = computed(() => {
  const modelVal = getSelectedModelForEngine(selectedEngine.value)
  const savedEffort = localStorage.getItem(`airhelm_preferred_effort_${selectedEngine.value}`) || ''
  return formatCompactModelLabel(selectedEngine.value, modelVal, savedEffort, engineOptions.value)
})

function selectEngine(val: string) {
  selectedEngine.value = val
  localStorage.setItem('airhelm_preferred_engine', val)
  syncSessionPrefsPatch({ preferredEngine: val })

  // 联动切换顶栏平台 (方案 1: 若目标引擎所属平台与当前顶部平台不一致，自动切换)
  const targetPlatform = mapEngineToPlatform(val)
  if (platformFilter.value !== targetPlatform) {
    setPlatformFilter(targetPlatform)
  }
}


const selectedFiles = ref<AttachedFile[]>([])
const pendingTaskId = ref<string>('')

function generateLocalTaskId(): string {
  const now = new Date()
  const mm = String(now.getMonth() + 1).padStart(2, '0')
  const dd = String(now.getDate()).padStart(2, '0')
  const hh = String(now.getHours()).padStart(2, '0')
  const mi = String(now.getMinutes()).padStart(2, '0')
  const ss = String(now.getSeconds()).padStart(2, '0')
  const rand = Math.random().toString(16).substring(2, 10)
  return `TASK-${mm}${dd}-${hh}${mi}${ss}-${rand}`
}

function getOrCreatePendingTaskId(): string {
  if (!pendingTaskId.value) {
    pendingTaskId.value = generateLocalTaskId()
  }
  return pendingTaskId.value
}

let timer: number | undefined
let disposed = false
let taskRequestId = 0
let appliedTaskRequestId = 0

const PINNED_TASKS_KEY = 'airhelm_pinned_task_ids'

function loadPinnedTaskIds(): string[] {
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

const viewMode = ref<'active' | 'archived'>('active')
const activeProjectFilter = ref('')

const cutoff90d = computed(() => Date.now() - 90 * 24 * 3600 * 1000)

function matchesPlatform(t: AgentTask, filter: PlatformFilterType): boolean {
  const eng = (t.engine || '').toLowerCase()
  const id = (t.id || '').toLowerCase()
  if (filter === 'claude') {
    return eng.includes('claude') || eng === 'cc' || id.startsWith('claude:') || id.startsWith('cc:')
  }
  if (filter === 'antigravity') {
    return eng === 'antigravity' || eng === 'agy' || id.startsWith('agy:')
  }
  if (filter === 'deepseek') {
    return eng.includes('deepseek') || eng === 'ds' || id.startsWith('deepseek:') || id.startsWith('ds:')
  }
  if (filter === 'codebuddy') {
    return (eng === 'codebuddy' || eng === 'cbc' || id.startsWith('codebuddy:')) && !eng.includes('deepseek') && !eng.includes('ds')
  }
  if (filter === 'codex') {
    return eng === 'codex' || id.startsWith('codex:') || (eng === '' && !id.startsWith('claude:') && !id.startsWith('cc:') && !id.startsWith('agy:') && !id.startsWith('codebuddy:') && !id.startsWith('deepseek:') && !id.startsWith('ds:'))
  }
  return false
}

function setPlatformFilter(p: PlatformFilterType) {
  platformFilter.value = p
  if (typeof window !== 'undefined') {
    localStorage.setItem('airhelm_platform_filter', p)
    localStorage.setItem('airhelm_preferred_engine', p)
  }
  syncSessionPrefsPatch({ platformFilter: p, preferredEngine: p })
  selectedEngine.value = p
  displayLimit.value = 10
  showEarlier.value = false
  projectSessionLimits.value = {}
}

const currentPlatformName = computed(() => {
  const found = PLATFORM_OPTIONS.find(p => p.value === platformFilter.value)
  return found ? found.label : 'Codex'
})

const expandedProjects = globalExpandedProjects
const collapsedArchivedProjects = ref<Record<string, boolean>>({})
const emptyProjectsExpanded = globalEmptyProjectsExpanded
const PROJECT_SESSION_PAGE_SIZE = 6
const projectSessionLimits = ref<Record<string, number>>({})

function getProjectSessionLimit(repoName: string): number {
  return projectSessionLimits.value[repoName] || PROJECT_SESSION_PAGE_SIZE
}

function visibleProjectTasks(project: ProjectGroup): AgentTask[] {
  return project.tasks.slice(0, getProjectSessionLimit(project.repoName))
}

function hasMoreProjectSessions(project: ProjectGroup): boolean {
  return project.tasks.length > getProjectSessionLimit(project.repoName)
}

function remainingProjectSessions(project: ProjectGroup): number {
  return Math.max(0, project.tasks.length - getProjectSessionLimit(project.repoName))
}

function loadMoreProjectSessions(repoName: string) {
  projectSessionLimits.value = {
    ...projectSessionLimits.value,
    [repoName]: getProjectSessionLimit(repoName) + PROJECT_SESSION_PAGE_SIZE
  }
}

function isProjectExpanded(repoName: string) {
  return viewMode.value === 'archived'
    ? !collapsedArchivedProjects.value[repoName]
    : Boolean(expandedProjects.value[repoName])
}

function toggleProjectExpand(repoName: string) {
  if (viewMode.value === 'archived') {
    collapsedArchivedProjects.value[repoName] = isProjectExpanded(repoName)
    return
  }
  const nextExpanded = !expandedProjects.value[repoName]
  expandedProjects.value = {
    ...expandedProjects.value,
    [repoName]: nextExpanded
  }
  if (!nextExpanded && projectSessionLimits.value[repoName]) {
    const nextLimits = { ...projectSessionLimits.value }
    delete nextLimits[repoName]
    projectSessionLimits.value = nextLimits
  }
  if (typeof window !== 'undefined') {
    try {
      localStorage.setItem('airhelm_expanded_projects', JSON.stringify(expandedProjects.value))
    } catch {}
  }
  syncSessionPrefsPatch({ expandedProjects: expandedProjects.value })
  if (expandedProjects.value[repoName]) {
    chooseRepo((repoName === '未分配仓库' || repoName === '自由研讨') ? '' : repoName)
  }
}

function toggleEmptyProjectsExpand() {
  emptyProjectsExpanded.value = !emptyProjectsExpanded.value
  if (typeof window !== 'undefined') {
    try {
      localStorage.setItem('airhelm_empty_projects_expanded', String(emptyProjectsExpanded.value))
    } catch {}
  }
  syncSessionPrefsPatch({ emptyProjectsExpanded: emptyProjectsExpanded.value })
}

function startChatOnProject(repoName: string) {
  const repo = (repoName === '未分配仓库' || repoName === '自由研讨') ? '' : repoName
  chooseRepo(repo)
  activeProjectFilter.value = repo
  expandedProjects.value = {
    ...expandedProjects.value,
    [repoName]: true
  }
  if (typeof window !== 'undefined') {
    try {
      localStorage.setItem('airhelm_expanded_projects', JSON.stringify(expandedProjects.value))
    } catch {}
  }
  isInputFocused.value = true
  claimTextareaRef.value?.focus()
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: document.body.scrollHeight, behavior: 'smooth' })
  }
  nextTick(() => {
    claimTextareaRef.value?.focus()
  })
}

function startChatGlobal() {
  selectedRepo.value = ''
  activeProjectFilter.value = ''
  isInputFocused.value = true
  claimTextareaRef.value?.focus()
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: document.body.scrollHeight, behavior: 'smooth' })
  }
  nextTick(() => {
    claimTextareaRef.value?.focus()
  })
}

const showPlatformSheet = ref(false)
const showPlusActionMenu = ref(false)

function onSelectPlatform(platform: PlatformFilterType) {
  setPlatformFilter(platform)
  showPlatformSheet.value = false
}

const isPinnedExpanded = ref(true)
const isRecentsExpanded = ref(true)

function deduplicateTasks(list: AgentTask[]): AgentTask[] {
  if (!Array.isArray(list)) return []
  const seenIds = new Set<string>()
  const seenNativeIds = new Set<string>()
  const result: AgentTask[] = []
  for (const t of list) {
    if (!t || !t.id) continue
    const bare = stripEnginePrefix(t.id)
    const native = t.nativeSessionId || ''
    if (seenIds.has(t.id)) continue
    if (native && seenNativeIds.has(native)) continue
    if (bare && bare !== t.id && seenNativeIds.has(bare)) continue

    seenIds.add(t.id)
    if (native) seenNativeIds.add(native)
    if (bare) seenNativeIds.add(bare)
    result.push(t)
  }
  return result
}

function formatTimeAgo(iso?: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  const now = new Date()
  const diffSec = Math.floor((now.getTime() - d.getTime()) / 1000)
  if (diffSec < 60) return '刚刚'
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}分钟前`
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}小时前`
  const days = Math.floor(diffSec / 86400)
  if (days === 1) return '昨天'
  if (days < 7) return `${days}天前`
  return `${d.getMonth() + 1}/${d.getDate()}`
}

function getTaskStatusClass(task: AgentTask): string {
  const st = (task.status || '').toLowerCase()
  if (st === 'running') return 'is-running'
  if (st === 'mr_created' || !!task.mrUrl) return 'is-testing'
  if (st === 'failed') return 'is-failed'
  return 'is-finished'
}

// 过滤 90 天内活跃的会话 (保证历史项目会话完整保留)，并统一按最近活跃时间倒序排序
const basePlatformTasks = computed(() => {
  const cutoff = cutoff90d.value
  return deduplicateTasks(tasks.value)
    .filter(t => {
      const tTime = new Date(t.updatedAt || t.createdAt || 0).getTime()
      return tTime >= cutoff && matchesPlatform(t, platformFilter.value)
    })
    .sort(compareTasksByRecent)
})
const activeTasksCount = computed(() => basePlatformTasks.value.filter(t => !t.isArchived).length)
const runningTasksCount = computed(() => basePlatformTasks.value.filter(t => !t.isArchived && isTaskRunning(t)).length)
const unreadTasksCount = computed(() => basePlatformTasks.value.filter(t => !t.isArchived && isTaskUnread(t)).length)
const archivedTasksCount = computed(() => basePlatformTasks.value.filter(t => !!t.isArchived).length)
const currentScopeTasksCount = computed(() => viewMode.value === 'active' ? activeTasksCount.value : archivedTasksCount.value)

// 仅显示服务端已标记置顶的活跃会话，默认绝不自动置顶，跨设备全量实时同步
const pinnedTasks = computed(() => {
  if (viewMode.value === 'archived') return []
  return filteredTasks.value.filter(t => !!t.isPinned && !t.isArchived)
})

type SessionViewFilter = 'all' | 'running' | 'unread' | 'archived'
const searchQuery = ref('')
const statusFilter = ref<'all' | 'running' | 'unread'>('all')
const sessionView = computed<SessionViewFilter>(() => (viewMode.value === 'archived' ? 'archived' : statusFilter.value))
const hasActiveTaskFilters = computed(() => Boolean(searchQuery.value.trim()) || statusFilter.value !== 'all')
const hasNonDefaultSessionScope = computed(() => viewMode.value === 'archived' || hasActiveTaskFilters.value)

function selectSessionView(view: SessionViewFilter) {
  if (view === 'archived') {
    viewMode.value = 'archived'
    statusFilter.value = 'all'
    return
  }
  viewMode.value = 'active'
  statusFilter.value = view
}

function clearTaskFilters() {
  viewMode.value = 'active'
  searchQuery.value = ''
  statusFilter.value = 'all'
}

const composerReadiness = computed(() => {
  const dev = agentAuth.selectedDevice
  if (!dev) {
    return { ready: false, level: 'error' as const, message: 'No paired device selected' }
  }
  if (!dev.online) {
    return { ready: false, level: 'error' as const, message: `${dev.name || dev.hostname} is offline` }
  }
  const repo = (selectedRepo.value || '').trim()
  if (repo && repo !== '未指定仓库') {
    const detail = repoDetails.value[repo]
    const customPath = userRepoConfigs.value[repo]?.path
    if (detail && !detail.path && !customPath) {
      return { ready: false, level: 'warn' as const, message: `Repo "${repo}" path not ready` }
    }
    if (suggestedRepos.value.length > 0 && !suggestedRepos.value.includes(repo) && !detail?.path && !customPath) {
      return { ready: false, level: 'warn' as const, message: `Repo "${repo}" not found on device` }
    }
  }
  if (engineOptions.value.length > 0) {
    const eng = engineOptions.value.find(o => o.value === selectedEngine.value)
    if (eng && eng.available === false) {
      return { ready: false, level: 'warn' as const, message: `${eng.label || selectedEngine.value} unavailable on device` }
    }
  }
  return { ready: true, level: 'ok' as const, message: '' }
})

const childTasksByParent = computed<Record<string, AgentTask[]>>(() => {
  const map: Record<string, AgentTask[]> = {}
  for (const t of tasks.value) {
    if (!t.parentTaskId) continue
    if (!map[t.parentTaskId]) {
      map[t.parentTaskId] = []
    }
    map[t.parentTaskId].push(t)
  }
  for (const pid of Object.keys(map)) {
    map[pid].sort((a, b) => new Date(a.createdAt || 0).getTime() - new Date(b.createdAt || 0).getTime())
  }
  return map
})

const expandedOrchParents = ref<Record<string, boolean>>({})

function toggleOrchChildren(parentId: string) {
  expandedOrchParents.value = {
    ...expandedOrchParents.value,
    [parentId]: !expandedOrchParents.value[parentId]
  }
}

function getChildTasks(parentId: string): AgentTask[] {
  return childTasksByParent.value[parentId] || []
}

function hasRunningChild(parentId: string): boolean {
  return getChildTasks(parentId).some(c => isTaskRunning(c))
}

const filteredTasks = computed(() => {
  let list = basePlatformTasks.value
  const allIds = new Set(tasks.value.map(t => t.id))

  if (viewMode.value === 'active') {
    list = list.filter(t => !t.isArchived)
  } else {
    list = list.filter(t => !!t.isArchived)
  }

  const q = searchQuery.value.trim().toLowerCase()
  if (!q) {
    // 子协作会话默认折叠挂在父任务下，避免在顶层列表刷屏
    list = list.filter(t => !t.parentTaskId || !allIds.has(t.parentTaskId))
  }

  if (statusFilter.value === 'running') {
    list = list.filter(t => isTaskRunning(t) || hasRunningChild(t.id))
  } else if (statusFilter.value === 'unread') {
    list = list.filter(t => isTaskUnread(t))
  }

  if (q) {
    list = list.filter(t => {
      const hay = `${t.title || ''} ${formatTaskTitle(t)} ${t.repoName || ''} ${t.engine || ''} ${t.orchLabel || ''}`.toLowerCase()
      return hay.includes(q)
    })
  }

  return list
})

const projectGroups = computed<ProjectGroup[]>(() => {
  const currentTasks = filteredTasks.value
  const map: Record<string, AgentTask[]> = {}

  // 1. 将当前平台的所有任务按 repo 分类
  for (const t of currentTasks) {
    const rawRepo = (t.repoName || '').trim()
    const repo = (!rawRepo || rawRepo === '未指定仓库' || rawRepo === '未分配仓库') ? '未分配仓库' : rawRepo
    if (!map[repo]) {
      map[repo] = []
    }
    map[repo].push(t)
  }

  // 2. 仅在活跃视图下，将 PC 端本地物理探测到的仓库纳入 Projects 备选树；
  // 归档视图下严格只显示拥有归档会话的项目，没有归档会话的项目绝不纳入
  if (viewMode.value === 'active') {
    const knownRepos = allRepos.value
    for (const r of knownRepos) {
      if (!map[r]) {
        map[r] = []
      }
    }
  }

  const groups: ProjectGroup[] = []
  for (const [repoName, list] of Object.entries(map)) {
    // 归档模式下二次严格拦截：没有归档会话的项目直接剔除，绝不显示
    if (viewMode.value === 'archived' && list.length === 0) {
      continue
    }
    list.sort(compareTasksByRecent)
    const runningCount = list.filter(t => (t.status || '').toLowerCase() === 'running').length
    groups.push({
      repoName,
      isUnassigned: repoName === '未分配仓库',
      tasks: list,
      count: list.length,
      runningCount
    })
  }

  groups.sort((a, b) => {
    if (a.runningCount > 0 && b.runningCount === 0) return -1
    if (b.runningCount > 0 && a.runningCount === 0) return 1

    if (a.isUnassigned) return 1
    if (b.isUnassigned) return -1

    if (a.count > 0 && b.count === 0) return -1
    if (b.count > 0 && a.count === 0) return 1

    if (a.count !== b.count) return b.count - a.count
    return a.repoName.localeCompare(b.repoName)
  })

  return groups
})

const activeProjectGroups = computed(() => {
  return projectGroups.value.filter(g => g.count > 0 || g.runningCount > 0)
})

const emptyProjectGroups = computed(() => {
  if (viewMode.value === 'archived') return []
  return projectGroups.value.filter(g => g.count === 0 && g.runningCount === 0)
})

const recentTasks = computed(() => {
  return filteredTasks.value.slice(0, 15)
})

// 顶部横向项目胶囊列表：仅展示当前视图下有会话的项目 (count > 0)，或用户主动选中的项目，避免无会话项目铺满横栏
const projectFilterList = computed<ProjectFilterItem[]>(() => {
  const map: Record<string, { count: number; hasRunning: boolean }> = {}

  // 1. 统计当前视图与平台筛选下各项目的实际会话数
  const cutoff = cutoff90d.value
  const scopeTasks = tasks.value.filter(t => {
    const tTime = new Date(t.updatedAt || t.createdAt || 0).getTime()
    if (tTime < cutoff || !matchesPlatform(t, platformFilter.value)) return false
    return viewMode.value === 'active' ? !t.isArchived : !!t.isArchived
  })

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

  // 2. 将用户关注的自定义项目也纳入胶囊备选（即使暂无会话也保留胶囊入口，避免新增后找不到）
  for (const p of savedProjects.value) {
    if (p && !hiddenProjects.value.includes(p) && !map[p]) {
      map[p] = { count: 0, hasRunning: false }
    }
  }

  // 3. 如果当前有主动激活的项目筛选，即使当前暂无会话也保留胶囊以便用户查看
  if (activeProjectFilter.value && !map[activeProjectFilter.value]) {
    map[activeProjectFilter.value] = { count: 0, hasRunning: false }
  }

  // 4. 构建过滤后的胶囊列表：保留有会话的项目、用户显式关注的项目、或当前激活的项目
  const list: ProjectFilterItem[] = Object.keys(map)
    .filter(repoName => map[repoName].count > 0 || savedProjects.value.includes(repoName) || repoName === activeProjectFilter.value)
    .map(repoName => ({
      repoName,
      count: map[repoName].count,
      hasRunning: map[repoName].hasRunning
    }))

  // 4. 排序：正在运行排最前、会话多的排前
  list.sort((a, b) => {
    if (a.hasRunning && !b.hasRunning) return -1
    if (b.hasRunning && !a.hasRunning) return 1
    return b.count - a.count
  })

  return list
})

// 会话流展示列表：默认展示最近 24 小时内的会话，一次最多加载 10 条，置顶优先 + 活跃时间倒序，支持下一页加载更早会话
const displayLimit = ref(10)
const showEarlier = ref(false)

const cutoff24h = computed(() => Date.now() - 24 * 3600 * 1000)

const sortedTasks = computed(() => {
  let list = filteredTasks.value

  // 仓库/项目筛选
  if (activeProjectFilter.value) {
    list = list.filter(t => (t.repoName || '未分配仓库') === activeProjectFilter.value)
  }

  return [...list].sort((a, b) => {
    if (viewMode.value === 'active') {
      const pinA = a.isPinned ? 1 : 0
      const pinB = b.isPinned ? 1 : 0
      if (pinA !== pinB) return pinB - pinA
    }
    const timeA = new Date(a.updatedAt || a.createdAt || 0).getTime()
    const timeB = new Date(b.updatedAt || b.createdAt || 0).getTime()
    return timeB - timeA
  })
})

const totalFilteredCount = computed(() => sortedTasks.value.length)

// 区分最近 24 小时活跃任务与更早任务 (置顶任务在活跃模式下始终归入前序展示)
const recent24hTasks = computed(() => {
  return sortedTasks.value.filter(t => {
    if (t.isPinned && viewMode.value === 'active') return true
    const tTime = new Date(t.updatedAt || t.createdAt || 0).getTime()
    return tTime >= cutoff24h.value
  })
})

const earlierTasks = computed(() => {
  return sortedTasks.value.filter(t => {
    if (t.isPinned && viewMode.value === 'active') return false
    const tTime = new Date(t.updatedAt || t.createdAt || 0).getTime()
    return tTime < cutoff24h.value
  })
})

// 候选任务池：默认仅展示最近 24 小时活跃会话；在主动点击查看更早或处于已归档视图时，放开全部会话池
const candidateTasks = computed(() => {
  if (showEarlier.value || viewMode.value === 'archived') {
    return sortedTasks.value
  }
  return recent24hTasks.value
})

const displayTasks = computed(() => {
  return candidateTasks.value.slice(0, displayLimit.value)
})

// 分页状态：当前批次内是否还有下一页，或者是否存在更早的会话未加载
const hasMoreCandidates = computed(() => displayLimit.value < candidateTasks.value.length)
const hasEarlierTasks = computed(() => !showEarlier.value && earlierTasks.value.length > 0 && viewMode.value === 'active')
const hasMoreTasks = computed(() => hasMoreCandidates.value || hasEarlierTasks.value)

function loadMoreTasks() {
  if (hasMoreCandidates.value) {
    displayLimit.value += 10
  } else if (hasEarlierTasks.value) {
    showEarlier.value = true
    displayLimit.value = displayTasks.value.length + 10
  }
}

watch(viewMode, () => {
  displayLimit.value = 10
  showEarlier.value = false
  projectSessionLimits.value = {}
})

watch(selectedDeviceId, () => {
  collapsedArchivedProjects.value = {}
  displayLimit.value = 10
  showEarlier.value = false
  projectSessionLimits.value = {}
})

function setProjectFilter(repoName: string) {
  displayLimit.value = 10
  showEarlier.value = false
  if (activeProjectFilter.value === repoName) {
    activeProjectFilter.value = ''
    selectedRepo.value = ''
  } else {
    activeProjectFilter.value = repoName
    if (repoName && repoName !== '未分配仓库') {
      chooseRepo(repoName)
    } else {
      selectedRepo.value = ''
    }
  }
}

// 智能清洗提取会话标题：剥离模板前缀，提取第一行实质性问题
function formatTaskTitle(task: AgentTask): string {
  let title = (task.title || '').trim()

  const isGeneric =
    !title ||
    title === '请协助排查飞书群反馈问题：' ||
    title === '请协助排查飞书群反馈问题:' ||
    title === '【反馈内容】' ||
    title === '排查处理附件中的问题:' ||
    title.startsWith('请协助排查飞书群反馈问题')

  if (isGeneric) {
    const raw = (task.rawContent || task.currentPrompt || '').trim()
    if (raw) {
      // 1. 尝试从飞书富文本 JSON content 中提取真实用户描述 text
      const jsonRegex = /"text"\s*:\s*"([^"]+)"/g
      let match: RegExpExecArray | null
      while ((match = jsonRegex.exec(raw)) !== null) {
        const textVal = match[1].replace(/\\n/g, ' ').trim()
        if (textVal && textVal.length > 2 && !textVal.startsWith('@') && !textVal.includes('请协助排查')) {
          return textVal.length > 65 ? textVal.slice(0, 65) + '...' : textVal
        }
      }

      // 2. 尝试从行文本中剔除模板标记，提取第一行有意义的业务描述
      const lines = raw.split('\n').map((l: string) => l.trim()).filter(Boolean)
      for (const line of lines) {
        if (
          line.startsWith('请协助排查') ||
          line.startsWith('【') ||
          line.startsWith('- 反馈人') ||
          line.startsWith('- 发送时间') ||
          line.startsWith('- 来源群聊') ||
          line.startsWith('- 目标项目') ||
          line.startsWith('- 运行环境') ||
          line.startsWith('- 缺陷链接') ||
          line.startsWith('[附件材料]') ||
          line.startsWith('[附件文件:') ||
          line.startsWith('{') ||
          line.startsWith('```') ||
          line.startsWith('http://') ||
          line.startsWith('https://')
        ) {
          continue
        }
        if (line.length > 2) {
          return line.length > 65 ? line.slice(0, 65) + '...' : line
        }
      }
    }
  }

  // 禅道长模板标题简化: "请协助排查并修复禅道缺陷 Bug #1042: xxx" -> "Bug #1042: xxx"
  if (title.startsWith('请协助排查并修复禅道缺陷')) {
    const colonIdx = title.indexOf(':')
    if (colonIdx !== -1) {
      const sub = title.slice(colonIdx + 1).trim()
      return sub.length > 65 ? sub.slice(0, 65) + '...' : sub
    }
  }

  return title || '排障会话'
}

async function quickUnarchive(targetTask: AgentTask) {
  try {
    targetTask.isArchived = false
    patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
    await postAgentTaskAction(targetTask.id, 'unarchive', undefined, targetTask.deviceId || selectedDeviceId.value)
    toast.success('Restored to active sessions')
  } catch (err: any) {
    targetTask.isArchived = true
    patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
    toast.error('Failed to restore session: ' + (err.message || 'network error'))
  }
}

async function toggleTaskPin(targetTask: AgentTask) {
  const nextPinned = !targetTask.isPinned
  targetTask.isPinned = nextPinned
  patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
  try {
    await postAgentTaskAction(targetTask.id, nextPinned ? 'pin' : 'unpin', undefined, targetTask.deviceId || selectedDeviceId.value)
    toast.success(nextPinned ? 'Session pinned' : 'Session unpinned')
  } catch (err: any) {
    targetTask.isPinned = !nextPinned
    patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
    toast.error('Failed to update pin: ' + (err.message || 'network error'))
  }
}

async function toggleTaskArchive(targetTask: AgentTask) {
  const willArchive = !targetTask.isArchived
  targetTask.isArchived = willArchive
  patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
  try {
    await postAgentTaskAction(targetTask.id, willArchive ? 'archive' : 'unarchive', undefined, targetTask.deviceId || selectedDeviceId.value)
    toast.success(willArchive ? 'Moved to Archived' : 'Restored to active sessions')
  } catch (err: any) {
    targetTask.isArchived = !willArchive
    patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
    toast.error('Failed to update archive: ' + (err.message || 'network error'))
  }
}

async function renameTaskSession(targetTask: AgentTask, newTitle: string) {
  const cleanTitle = newTitle.trim()
  if (!cleanTitle) return
  const prevTitle = targetTask.title
  targetTask.title = cleanTitle
  patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
  try {
    await postAgentTaskAction(targetTask.id, 'rename', { title: cleanTitle }, targetTask.deviceId || selectedDeviceId.value)
    toast.success('Session renamed')
  } catch (err: any) {
    targetTask.title = prevTitle
    patchTaskSummaryInCache(agentAuth.sessionId, targetTask.deviceId || selectedDeviceId.value, targetTask, false)
    toast.error('Failed to rename session: ' + (err.message || 'network error'))
    throw err
  }
}

async function deleteTaskSession(targetTask: AgentTask) {
  const targetId = targetTask.id
  const devId = targetTask.deviceId || selectedDeviceId.value
  await deleteAgentTask(targetId, devId)
  tasks.value = tasks.value.filter(t => t.id !== targetId)
  removeTaskFromCache(agentAuth.sessionId, devId, targetId, false)
  toast.success('Session deleted')
}



// 项目详情与全量项目列表 (汇聚用户关注、设备上报与已有会话项目)
const allProjectsList = computed<ProjectDetailItem[]>(() => {
  const set = new Set<string>()

  // 1. 用户关注的自定义项目
  for (const p of savedProjects.value) {
    if (p && !hiddenProjects.value.includes(p)) set.add(p)
  }

  // 2. 本地/设备上报的仓库
  for (const p of suggestedRepos.value) {
    if (p && !hiddenProjects.value.includes(p)) set.add(p)
  }

  // 3. 当前任务列表中出现过的项目
  for (const t of tasks.value) {
    if (t.repoName && t.repoName !== '未分配仓库' && !hiddenProjects.value.includes(t.repoName)) {
      set.add(t.repoName)
    }
  }

  // 4. 本地发现详情库
  for (const r of Object.keys(repoDetails.value)) {
    if (r && !hiddenProjects.value.includes(r)) set.add(r)
  }

  const items: ProjectDetailItem[] = Array.from(set).map(name => {
    const activeCount = tasks.value.filter(t => !t.isArchived && t.repoName === name).length
    const archivedCount = tasks.value.filter(t => !!t.isArchived && t.repoName === name).length
    const hasRunning = tasks.value.some(t => t.repoName === name && (t.status || '').toLowerCase() === 'running')
    const path = repoDetails.value[name]?.path || `~/www/workspace/${name}`
    const baseBranch = repoDetails.value[name]?.baseBranch || KNOWN_BASE_BRANCHES[name.toLowerCase()] || 'main'

    return {
      name,
      path,
      baseBranch,
      activeCount,
      archivedCount,
      totalCount: activeCount + archivedCount,
      hasRunning,
      isCustom: savedProjects.value.includes(name)
    }
  })

  // 排序：有运行排最前、有会话的排前、按总会话数倒序、自定义关注排前
  items.sort((a, b) => {
    if (a.hasRunning && !b.hasRunning) return -1
    if (b.hasRunning && !a.hasRunning) return 1
    if (a.totalCount !== b.totalCount) return b.totalCount - a.totalCount
    if (a.isCustom && !b.isCustom) return -1
    if (b.isCustom && !a.isCustom) return 1
    return a.name.localeCompare(b.name)
  })

  return items
})

const unaddedSuggestedRepos = computed(() => {
  const existingNames = new Set(allProjectsList.value.map(p => p.name))
  return suggestedRepos.value.filter(r => r && !existingNames.has(r))
})

async function updateFollowedProject(repo: string, action: 'add' | 'remove') {
  const sessionId = agentAuth.sessionId
  const deviceId = selectedDeviceId.value
  if (!deviceId) return false
  try {
    const result = await postAgentProject(repo, action, deviceId)
    if (sessionId !== agentAuth.sessionId || deviceId !== selectedDeviceId.value) return false
    appliedTaskRequestId = taskRequestId
    savedProjects.value = result.projects
    return true
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '同步项目失败')
    return false
  }
}

async function removeProject(repoName: string) {
  if (savedProjects.value.includes(repoName) && !await updateFollowedProject(repoName, 'remove')) return
  if (!hiddenProjects.value.includes(repoName)) {
    hiddenProjects.value.push(repoName)
    saveDevicePreference(HIDDEN_PROJECTS_KEY, hiddenProjects.value)
    syncCurrentDevicePrefs()
  }
  if (activeProjectFilter.value === repoName) {
    activeProjectFilter.value = ''
    selectedRepo.value = ''
  }
}

function unhideProject(repoName: string) {
  if (!hiddenProjects.value.includes(repoName)) return
  hiddenProjects.value = hiddenProjects.value.filter(p => p !== repoName)
  saveDevicePreference(HIDDEN_PROJECTS_KEY, hiddenProjects.value)
  syncCurrentDevicePrefs()
}

async function toggleFollowProject(repoName: string) {
  const action = savedProjects.value.includes(repoName) ? 'remove' : 'add'
  if (await updateFollowedProject(repoName, action) && action === 'add') unhideProject(repoName)
}

function openAddProjectModal() {
  newProjectInput.value = ''
  showAddProjectModal.value = true
  nextTick(() => {
    projectInputRef.value?.focus()
  })
}

function selectSuggestedRepo(repo: string) {
  newProjectInput.value = repo
  confirmAddProject()
}

async function confirmAddProject(explicitName?: string) {
  const name = (explicitName || newProjectInput.value).trim()
  if (!name) return
  if (!savedProjects.value.includes(name) && !await updateFollowedProject(name, 'add')) return
  unhideProject(name)

  // 自动选定该仓库，并切换至该项目过滤
  chooseRepo(name)
  activeProjectFilter.value = name
  collapsedProjects.value[name] = false
  showAddProjectModal.value = false
  newProjectInput.value = ''

  // 聚焦底部会话输入框
  isInputFocused.value = true
  nextTick(() => {
    claimTextareaRef.value?.focus()
  })
}

function toggleProject(repoName: string) {
  collapsedProjects.value[repoName] = !collapsedProjects.value[repoName]
}

// 本地会话已读记录 Map (记录上次阅读时间戳，对齐 Codex 蓝点与 Spinner)


function isTaskRunning(task: AgentTask): boolean {
  if (!task) return false
  const s = (task.status || '').toUpperCase()
  return s === 'RUNNING'
}

function isTaskUnread(task: AgentTask): boolean {
  if (!task || isTaskRunning(task)) return false

  // 1. 若当前路由正打开着该任务，绝不显示未读
  const currentRouteId = (router?.currentRoute?.value?.params?.id as string) || ''
  if (currentRouteId) {
    const curBare = stripEnginePrefix(currentRouteId)
    const taskBare = stripEnginePrefix(task.id)
    if (currentRouteId === task.id || (curBare && curBare === taskBare)) {
      return false
    }
  }

  // 保证已读状态表与本地存储时刻对齐
  if (!taskLastReadMap.value || Object.keys(taskLastReadMap.value).length === 0) {
    taskLastReadMap.value = loadLastReadMap()
  }

  const bareId = stripEnginePrefix(task.id)
  const lastRead = taskLastReadMap.value[task.id] ?? (bareId ? taskLastReadMap.value[bareId] : undefined)

  if (lastRead === undefined) {
    // 首次见到的会话，记录其当前更新时间为已读基准，避免老历史会话全员爆蓝
    markTaskAsRead(task.id, task.updatedAt || task.createdAt)
    return false
  }

  // 2. 核心未读准则：基于对话消息时间与角色 (lastMessageAt / lastMessageRole)
  if (task.lastMessageAt) {
    const msgTime = new Date(task.lastMessageAt).getTime()
    if (msgTime > 0) {
      // 若最新一条消息是用户自己发送的，无需向自己提示未读
      if (task.lastMessageRole === 'user') {
        return false
      }
      // 仅当模型/系统回复的时间晚于用户最后阅读时间时，才提示未读
      return msgTime > (lastRead + 3000)
    }
  }

  // 3. 稳态防误触：对于没有消息元数据的已完成/历史任务，一旦用户看过了，绝不因后台心跳刷新 updatedAt 而反复冒蓝点
  const isFinished = (task.status || '').toUpperCase() === 'FINISHED' || (task.status || '').toUpperCase() === 'COMPLETED'
  if (isFinished) {
    return false
  }

  const updatedTime = new Date(task.updatedAt || task.createdAt || 0).getTime()
  if (!updatedTime) return false

  return updatedTime > (lastRead + 15000)
}

function openTask(taskOrId: AgentTask | string) {
  const id = typeof taskOrId === 'string' ? taskOrId : taskOrId.id
  const title = typeof taskOrId === 'object' ? (taskOrId.title || '') : ''
  const repo = typeof taskOrId === 'object' ? (taskOrId.repoName || '') : ''
  const engine = typeof taskOrId === 'object' ? (taskOrId.engine || '') : ''
  const updatedAt = typeof taskOrId === 'object' ? (taskOrId.updatedAt || taskOrId.createdAt) : undefined

  // 点击进入会话即刻消除未读蓝点 (基准时间设为当前与任务更新时间的最大值)
  markTaskAsRead(id, updatedAt)

  // 确保进入会话后所属项目保持展开，返回列表时绝不折叠
  if (repo && repo !== '未分配仓库' && repo !== '自由研讨') {
    expandedProjects.value = {
      ...expandedProjects.value,
      [repo]: true
    }
    if (typeof window !== 'undefined') {
      try {
        localStorage.setItem('airhelm_expanded_projects', JSON.stringify(expandedProjects.value))
      } catch {}
    }
  }

  router.push({
    name: 'agent-detail',
    params: { id },
    query: { deviceId: typeof taskOrId === 'object' ? taskOrId.deviceId || selectedDeviceId.value : selectedDeviceId.value },
    state: {
      taskTitle: title,
      taskRepo: repo,
      taskEngine: engine,
      ...(typeof taskOrId === 'object' && taskOrId ? {
        taskStatus: taskOrId.status,
        taskCurrentStage: taskOrId.currentStage,
        taskUpdatedAt: taskOrId.updatedAt
      } : {})
    }
  })
}

// 项目卡片右侧快捷发起会话
function startChatForProject(repoName: string) {
  chooseRepo(repoName)
  activeProjectFilter.value = repoName
  collapsedProjects.value[repoName] = false
  isInputFocused.value = true
  nextTick(() => {
    claimTextareaRef.value?.focus()
  })
}

// 加号直接调起系统相册/文件选择器
function triggerFileInput() {
  fileInputRef.value?.click()
}

async function processAndAddClaimFiles(files: File[]) {
  const tid = getOrCreatePendingTaskId()
  for (const file of files) {
    const isImage = file.type.startsWith('image/') || /\.(png|jpe?g|gif|webp|bmp|heic|heif)$/i.test(file.name)
    const mimeType = file.type || (/\.png$/i.test(file.name) ? 'image/png' : 'image/jpeg')
    const fileId = `att_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`

    if (isImage) {
      // 0ms 瞬间创建本地对象 URL 乐观显示在输入框内
      const previewUrl = URL.createObjectURL(file)
      const item: AttachedFile = reactive({
        id: fileId,
        name: file.name || `image_${Date.now()}.png`,
        size: file.size,
        type: mimeType,
        previewUrl,
        status: 'uploading',
        rawFile: file
      })
      selectedFiles.value.push(item)
      // 后台静默并发上传，无骚扰提示
      silentUploadClaimFile(item, tid)
    } else {
      const item: AttachedFile = reactive({
        id: fileId,
        name: file.name,
        size: file.size,
        type: file.type || 'text/plain',
        status: 'done',
        rawFile: file
      })
      if (file.size < 512 * 1024) {
        const reader = new FileReader()
        reader.onload = (re) => {
          item.content = (re.target?.result as string)?.slice(0, 4000)
        }
        reader.readAsText(file)
      }
      selectedFiles.value.push(item)
    }
  }
}

async function silentUploadClaimFile(item: AttachedFile, tid: string) {
  if (!item.rawFile) return
  const match = selectedFiles.value.find(f => f.id === item.id) || item
  match.status = 'uploading'
  match.errorMessage = ''
  try {
    const res = await uploadAgentAsset(item.rawFile, tid)
    match.key = res.key
    match.url = res.url || res.previewUrl
    match.previewUrl = res.previewUrl || match.previewUrl
    match.status = 'done'
  } catch (err: any) {
    console.warn('[silentUploadClaimFile] 附件上传异常:', err)
    match.status = 'error'
    match.errorMessage = err?.message || '网络异常，上传失败'
  }
}

function retryUploadClaimFile(item: AttachedFile) {
  if (!item.rawFile) return
  const tid = getOrCreatePendingTaskId()
  silentUploadClaimFile(item, tid)
}

function removeFile(index: number) {
  const target = selectedFiles.value[index]
  if (target?.previewUrl && target.previewUrl.startsWith('blob:')) {
    try {
      URL.revokeObjectURL(target.previewUrl)
    } catch {}
  }
  selectedFiles.value.splice(index, 1)
}

function onFilesSelected(e: Event) {
  const input = e.target as HTMLInputElement
  if (!input.files || input.files.length === 0) return
  const files = Array.from(input.files)
  input.value = ''
  processAndAddClaimFiles(files)
}

async function onClaimPaste(e: ClipboardEvent) {
  const items = e.clipboardData?.items
  if (!items || items.length === 0) return

  const imageFiles: File[] = []
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (item.kind === 'file' && item.type.startsWith('image/')) {
      const file = item.getAsFile()
      if (file) {
        imageFiles.push(file)
      }
    }
  }

  if (imageFiles.length > 0) {
    e.preventDefault()
    processAndAddClaimFiles(imageFiles)
  }
}

async function fetchTasks(refresh = false) {
  if (!agentAuth.authenticated) {
    loading.value = false
    return
  }
  const sessionId = agentAuth.sessionId
  const deviceId = selectedDeviceId.value
  if (!deviceId) return
  const requestId = ++taskRequestId
  taskLastReadMap.value = loadLastReadMap()
  if (tasks.value.length === 0) {
    loading.value = true
  }
  try {
    const data = await getAgentTasks(refresh, deviceId)
    if (disposed || !agentAuth.authenticated || sessionId !== agentAuth.sessionId ||
        deviceId !== selectedDeviceId.value || requestId <= appliedTaskRequestId) return
    if (data && Array.isArray(data.tasks)) {
      appliedTaskRequestId = requestId
      const deduplicated = deduplicateTasks(data.tasks).sort(compareTasksByRecent)
      if (taskStatusInitialized) {
        for (const t of deduplicated) {
          const prev = prevTaskStatusMap.get(t.id)
          if (prev === 'running' && isTerminalTaskStatus(t.status)) {
            notifyTaskFinished({
              id: t.id,
              title: formatTaskTitle(t),
              status: t.status,
              repoName: t.repoName
            }, () => openTask(t))
          }
        }
      }
      const nextStatusMap = new Map<string, string>()
      for (const t of deduplicated) {
        nextStatusMap.set(t.id, (t.status || '').toLowerCase())
      }
      prevTaskStatusMap = nextStatusMap
      taskStatusInitialized = true
      tasks.value = deduplicated
      suggestedRepos.value = data.availableRepos || []
      repoDetails.value = data.repoDetails || {}
      savedProjects.value = data.customProjects || []
      // 写入轻量任务列表与仓库缓存，支撑列表页返回与首屏 0ms 瞬间秒开
      try {
        const lightTasks = tasks.value.slice(0, 60).map(toLightTaskSummary)
        saveTasksCacheSnapshot(sessionId, deviceId, {
          tasks: lightTasks,
          availableRepos: suggestedRepos.value,
          repoDetails: repoDetails.value,
          customProjects: savedProjects.value,
          time: Date.now()
        })
      } catch {}
      if (selectedRepo.value && !allRepos.value.includes(selectedRepo.value)) selectedRepo.value = ''

      // 本地旧版置顶数据平滑迁移至云端与本地守护进程
      const legacyPinned = loadPinnedTaskIds()
      if (legacyPinned.length > 0) {
        for (const t of tasks.value) {
          if (legacyPinned.includes(t.id) && !t.isPinned) {
            t.isPinned = true
            postAgentTaskAction(t.id, 'pin', undefined, deviceId).catch(() => {})
          }
        }
        try {
          localStorage.setItem(PINNED_TASKS_KEY, JSON.stringify(legacyPinned.filter(id => !tasks.value.some(task => task.id === id))))
        } catch {}
      }
    }
  } catch (err: any) {
    console.error('拉取任务列表失败:', err)
  } finally {
    if (requestId === taskRequestId) loading.value = false
  }
}

let lastSessionCheckAt = 0
let taskStatusInitialized = false
let prevTaskStatusMap = new Map<string, string>()
let homeSseSource: EventSource | null = null
let homeSseRefreshTimer: number | undefined
const homeSseConnected = ref(false)
const hasActiveRunningTasks = computed(() => tasks.value.some(t => isTaskRunning(t)))

function scheduleSseRefresh(reason = 'tasks') {
  if (disposed || !agentAuth.authenticated) return
  if (homeSseRefreshTimer !== undefined) {
    window.clearTimeout(homeSseRefreshTimer)
  }
  homeSseRefreshTimer = window.setTimeout(async () => {
    homeSseRefreshTimer = undefined
    if (disposed || !agentAuth.authenticated) return
    if (reason === 'devices') {
      lastSessionCheckAt = Date.now()
      await agentAuth.ensureSession(true)
    }
    if (!disposed && agentAuth.authenticated) {
      void fetchTasks()
    }
  }, 200)
}

function disconnectHomeSse() {
  homeSseConnected.value = false
  if (homeSseRefreshTimer !== undefined) {
    window.clearTimeout(homeSseRefreshTimer)
    homeSseRefreshTimer = undefined
  }
  if (homeSseSource) {
    homeSseSource.close()
    homeSseSource = null
  }
}

function connectHomeSse() {
  if (disposed || !agentAuth.authenticated || typeof EventSource === 'undefined') return
  if (homeSseSource && homeSseSource.readyState !== EventSource.CLOSED) return
  disconnectHomeSse()
  try {
    const src = new EventSource('/api/agent/events', { withCredentials: true })
    src.addEventListener('ready', () => {
      homeSseConnected.value = true
      scheduleNextPoll()
    })
    src.addEventListener('refresh', (evt: MessageEvent) => {
      let reason = 'tasks'
      try {
        const payload = JSON.parse(evt.data || '{}')
        if (payload?.reason) reason = String(payload.reason)
      } catch {}
      scheduleSseRefresh(reason)
    })
    src.onopen = () => {
      homeSseConnected.value = true
      scheduleNextPoll()
    }
    src.onerror = () => {
      homeSseConnected.value = false
      scheduleNextPoll()
    }
    homeSseSource = src
  } catch {
    homeSseConnected.value = false
  }
}

function scheduleNextPoll() {
  if (timer !== undefined) {
    window.clearTimeout(timer)
    timer = undefined
  }
  if (disposed) return
  const intervalMs = homeSseConnected.value ? 30000 : (hasActiveRunningTasks.value ? 3500 : 15000)
  timer = window.setTimeout(() => {
    void pollTick()
  }, intervalMs)
}

async function pollTick() {
  if (disposed) return
  if (document.visibilityState === 'visible' && agentAuth.authenticated) {
    const now = Date.now()
    if (now - lastSessionCheckAt >= 45000) {
      lastSessionCheckAt = now
      await agentAuth.ensureSession(true)
    }
    if (!disposed) await fetchTasks()
  }
  scheduleNextPoll()
}

async function refreshVisibleState() {
  if (document.visibilityState !== 'visible' || !agentAuth.authenticated) return
  connectHomeSse()
  lastSessionCheckAt = Date.now()
  await agentAuth.ensureSession(true)
  if (!disposed) {
    await fetchTasks()
    void loadEngines()
  }
  scheduleNextPoll()
}

function applyHydratedPrefs(prefs: Record<string, any> | null) {
  if (!prefs) return
  if (typeof prefs.notifyOnComplete === 'boolean' && localStorage.getItem('airhelm_notify_complete') === null) {
    applyTaskAlertsPref(prefs.notifyOnComplete)
  }
  if (typeof prefs.platformFilter === 'string' && localStorage.getItem('airhelm_platform_filter') === null) {
    const p = prefs.platformFilter as PlatformFilterType
    if (['claude', 'codex', 'antigravity', 'deepseek', 'codebuddy'].includes(p)) {
      platformFilter.value = p
    }
  }
  if (typeof prefs.preferredEngine === 'string' && prefs.preferredEngine && localStorage.getItem('airhelm_preferred_engine') === null) {
    selectedEngine.value = prefs.preferredEngine
  }
  const preferredEnv = prefs.preferredEnv
  if ((preferredEnv === '' || preferredEnv === 'test' || preferredEnv === 'prod') && localStorage.getItem(preferredEnvKey) === null) {
    localStorage.setItem(preferredEnvKey, preferredEnv)
    selectedEnv.value = preferredEnv
  }
  if (prefs.expandedProjects && typeof prefs.expandedProjects === 'object') {
    expandedProjects.value = { ...prefs.expandedProjects, ...expandedProjects.value }
  }
  if (typeof prefs.emptyProjectsExpanded === 'boolean' && localStorage.getItem('airhelm_empty_projects_expanded') === null) {
    emptyProjectsExpanded.value = prefs.emptyProjectsExpanded
  }
  taskLastReadMap.value = loadLastReadMap()
  if (selectedDeviceId.value) {
    selectedRepo.value = loadDevicePreference(PREFERRED_REPO_KEY, selectedRepo.value)
    hiddenProjects.value = loadDevicePreference<string[]>(HIDDEN_PROJECTS_KEY, hiddenProjects.value)
    userRepoConfigs.value = loadDevicePreference(USER_REPO_CONFIGS_KEY, userRepoConfigs.value)
  }
}

watch(hasActiveRunningTasks, () => {
  if (!disposed && agentAuth.authenticated) scheduleNextPoll()
})

async function handleClaim() {
  const deviceId = selectedDeviceId.value
  if (!deviceId) return
  let input = claimInput.value.trim()
  if (!input && selectedFiles.value.length === 0) return

  // 等待附件上传完成与错误拦截
  if (selectedFiles.value.length > 0) {
    const hasUploading = selectedFiles.value.some(f => f.status === 'uploading')
    if (hasUploading) {
      toast.info('正在等待图片后台上传完成，请稍候...')
      const start = Date.now()
      while (selectedFiles.value.some(f => f.status === 'uploading') && Date.now() - start < 5000) {
        await new Promise(r => setTimeout(r, 200))
      }
    }
    const hasError = selectedFiles.value.find(f => f.status === 'error')
    if (hasError) {
      toast.warning(`图片【${hasError.name}】上传失败，请点击图片重试或移除后再发送`)
      return
    }
  }

  // 附件大小检查与组装
  const oversized = selectedFiles.value.find(f => f.size > 2 * 1024 * 1024)
  if (oversized) {
    toast.warning(`附件 ${oversized.name} 超过 2MB，请截取关键区域重新上传`)
    return
  }

  if (deviceId !== selectedDeviceId.value) return
  const attachmentsPayload = selectedFiles.value.map(f => ({
    name: f.name,
    size: f.size,
    type: f.type,
    previewUrl: f.previewUrl,
    key: f.key,
    url: f.url || f.previewUrl,
    content: f.content
  }))

  // 附件注入提示词 (仅当包含非图片文件如日志文本内容时注入正文，图片已有单独 attachments 实体传输并落盘工作区，避免在正文中重复堆砌文件名)
  const logFiles = selectedFiles.value.filter(f => f.content)
  if (logFiles.length > 0) {
    const attachDesc = logFiles.map(f => `[附件日志: ${f.name}]\n${f.content}`).join('\n\n')
    input = input ? `${input}\n\n${attachDesc}` : `排查处理附件中的问题:\n\n${attachDesc}`
  } else if (!input && selectedFiles.value.length > 0) {
    input = '请查看并分析附件图片中的内容'
  }

  // 自动将所选项目与环境注入提示词，保证会话内容显式具备上下文
  const targetRepo = selectedRepo.value === '未指定仓库' ? '' : selectedRepo.value
  const targetEnv = targetRepo ? selectedEnv.value || undefined : undefined
  if (targetRepo && !input.startsWith('【项目:') && !input.startsWith('【环境:')) {
    const envTag = targetEnv ? ` | 环境: ${targetEnv}` : ''
    const contextTag = `【项目: ${targetRepo}${envTag}】`
    input = input ? `${contextTag}\n${input}` : `${contextTag}\n排查处理相关问题`
  }

  submitting.value = true
  const initialTaskIds = new Set(tasks.value.map(t => t.id))

  // 发送时保底：若引擎对应平台与当前顶栏平台不一致，强制将 platformFilter 设为新任务的引擎平台，确保退回列表时 100% 能在第一行看到新创建的会话
  const sendingPlatform = mapEngineToPlatform(selectedEngine.value)
  if (platformFilter.value !== sendingPlatform) {
    setPlatformFilter(sendingPlatform)
  }

  try {
    const chosenModel = getSelectedModelForEngine(selectedEngine.value)
    const targetTaskId = pendingTaskId.value || undefined
    const res = await postAgentClaim(input, selectedEngine.value, targetRepo || undefined, attachmentsPayload, chosenModel, targetEnv, targetTaskId, deviceId, selectedApprovalMode.value)
    claimInput.value = ''
    claimDraftSource.value = null
    claimDraftBug.value = null
    claimDraftFeishuMsgs.value = []
    lastGeneratedClaimPrompt.value = ''
    try { localStorage.removeItem(DRAFT_CLAIM_KEY) } catch {}
    selectedFiles.value.forEach(f => {
      if (f.previewUrl?.startsWith('blob:')) {
        try { URL.revokeObjectURL(f.previewUrl) } catch {}
      }
    })
    selectedFiles.value = []
    pendingTaskId.value = ''
    selectedRepo.value = ''
    isInputFocused.value = false

    // 若指定了仓库，自动展开该仓库文件夹
    if (targetRepo) {
      collapsedProjects.value[targetRepo] = false
    }

    // 1. 若服务端直接返回了目标任务编号，立即跳转进入详情页面 (0ms 极速秒开无等待，静默进入无需 toast)
    if (res && res.taskId) {
      injectOptimisticSession({
        taskId: res.taskId,
        deviceId: res.deviceId || deviceId,
        input,
        repo: targetRepo,
        env: targetEnv,
        engine: selectedEngine.value,
        model: chosenModel,
        attachments: attachmentsPayload
      })
      fetchTasks().catch(() => {})
      const cleanTitle = input.replace(/【[^】]*】/g, '').trim().slice(0, 30) || input.slice(0, 30) || '新建会话'
      router.push({
        name: 'agent-detail',
        params: { id: res.taskId },
        query: { deviceId: res.deviceId || deviceId },
        state: {
          taskTitle: cleanTitle,
          taskRepo: targetRepo,
          taskEngine: selectedEngine.value
        }
      })
      return
    }

    // 2. 轮询等待本地守护进程创建任务并同步到中继 (最多轮询 6 秒，每 500ms 一次)
    const startTime = Date.now()
    let foundTask: AgentTask | null = null
    while (deviceId === selectedDeviceId.value && Date.now() - startTime < 6000) {
      await new Promise(r => setTimeout(r, 500))
      await fetchTasks()

      // 优先找新出现的任务
      const newTask = tasks.value.find(t => !initialTaskIds.has(t.id))
      if (newTask) {
        foundTask = newTask
        break
      }

      // 匹配 bugId 或 title
      const matched = tasks.value.find(t =>
        String(t.bugId) === input ||
        (t.title && (t.title.includes(input) || input.includes(String(t.bugId))))
      )
      if (matched && !initialTaskIds.has(matched.id)) {
        foundTask = matched
        break
      }
    }

    if (foundTask) {
      if (foundTask.repoName) {
        collapsedProjects.value[foundTask.repoName] = false
      }
      router.push({
        name: 'agent-detail',
        params: { id: foundTask.id },
        query: { deviceId: foundTask.deviceId || deviceId },
        state: {
          taskTitle: foundTask.title || input.slice(0, 30),
          taskRepo: foundTask.repoName || targetRepo,
          taskEngine: foundTask.engine || selectedEngine.value
        }
      })
      return
    }

    await fetchTasks()
  } catch (err: any) {
    toast.error(err.message || '开启会话失败')
  } finally {
    submitting.value = false
    pendingTaskId.value = ''
  }
}

function applyRepoQuery(repo?: string) {
  if (repo) {
    chooseRepo(repo)
    activeProjectFilter.value = repo
    collapsedProjects.value[repo] = false
    isInputFocused.value = true
    nextTick(() => {
      claimTextareaRef.value?.focus()
      // 滚动到底部输入区
      window.scrollTo({ top: document.body.scrollHeight, behavior: 'smooth' })
    })
  }
}

watch(() => route.query.repo, (newRepo) => {
  if (typeof newRepo === 'string') {
    applyRepoQuery(newRepo)
  }
})

watch(() => route.query.pair, (newPair) => {
  if (typeof newPair === 'string' && newPair.trim()) {
    pendingPairCode.value = newPair.trim()
    if (agentAuth.authenticated) {
      showPairModal.value = true
    }
  }
})

function onExternalTaskUpdated(e: Event) {
  const detail = (e as CustomEvent)?.detail
  if (!detail?.task) return
  if (detail.sessionId && agentAuth.sessionId && detail.sessionId !== agentAuth.sessionId) return
  applyUpdatedTaskSummary(detail.task)
}

function onExternalTaskDeleted(e: Event) {
  const detail = (e as CustomEvent)?.detail
  if (!detail?.taskId) return
  if (detail.sessionId && agentAuth.sessionId && detail.sessionId !== agentAuth.sessionId) return
  applyDeletedTaskId(detail.taskId, detail.deviceId)
}

if (agentAuth.authenticated && selectedDeviceId.value) {
  hydrateCachedDeviceData(selectedDeviceId.value)
}

onMounted(async () => {
  document.title = 'Agent 控制台'
  const initialPlatform = loadInitialPlatformFilter()
  if (platformFilter.value !== initialPlatform) {
    platformFilter.value = initialPlatform
  }

  const pairParam = typeof route.query.pair === 'string' ? route.query.pair.trim() : ''
  if (pairParam) {
    pendingPairCode.value = pairParam
  }

  document.addEventListener('visibilitychange', refreshVisibleState)
  window.addEventListener(TASK_UPDATED_EVENT, onExternalTaskUpdated)
  window.addEventListener(TASK_DELETED_EVENT, onExternalTaskDeleted)

  // 若登录态已初始化（如从详情页返回首次挂载列表页），先同步加载缓存再无阻塞拉取，避免空列表闪烁
  const wasInitialized = agentAuth.initialized
  if (!wasInitialized) {
    const ok = await agentAuth.ensureSession(true)
    if (disposed) return
    if (!ok) {
      tasks.value = []
      loading.value = false
      return
    }
  } else if (!agentAuth.authenticated) {
    tasks.value = []
    loading.value = false
    return
  }

  hydrateCachedDeviceData(selectedDeviceId.value)
  lastSessionCheckAt = Date.now()
  if (pairParam) {
    showPairModal.value = true
  }

  if (selectedDeviceId.value && wasInitialized) {
    void fetchTasks()
    void fetchZentaoBugs()
    void loadEngines()
  }
  connectHomeSse()
  scheduleNextPoll()
  applyRepoQuery(route.query.repo as string)

  if (wasInitialized) {
    void agentAuth.ensureSession(true).then(async (sessionOk) => {
      if (disposed || !sessionOk) return
      lastSessionCheckAt = Date.now()
      const hydrated = await hydrateSessionPrefs(agentAuth.sessionId, selectedDeviceId.value, true)
      if (disposed) return
      applyHydratedPrefs(hydrated)
    })
  }
})

onActivated(() => {
  if (disposed) return
  document.title = 'Agent 控制台'
  taskLastReadMap.value = loadLastReadMap()
  if (!agentAuth.authenticated) return
  connectHomeSse()
  if (selectedDeviceId.value) {
    void fetchTasks()
  }
  const now = Date.now()
  if (now - lastSessionCheckAt >= 45000) {
    lastSessionCheckAt = now
    void agentAuth.ensureSession(true)
  }
  scheduleNextPoll()
})

onDeactivated(() => {
  disconnectHomeSse()
  if (timer !== undefined) {
    window.clearTimeout(timer)
    timer = undefined
  }
})

onUnmounted(() => {
  disposed = true
  document.removeEventListener('visibilitychange', refreshVisibleState)
  window.removeEventListener(TASK_UPDATED_EVENT, onExternalTaskUpdated)
  window.removeEventListener(TASK_DELETED_EVENT, onExternalTaskDeleted)
  disconnectHomeSse()
  if (timer !== undefined) window.clearTimeout(timer)
})


  return {
    agentAuth, router, route,
    showPairModal, showDevicesSheet, pendingPairCode, openPairModal, closePairModal, onPairedSuccess,
    loading, tasks, viewMode, activeTasksCount, runningTasksCount, unreadTasksCount, archivedTasksCount, currentScopeTasksCount, fetchTasks,
    showDoctorDrawer, openDoctorDrawer, doctorDevice: liveDoctorDevice, refreshVisibleState,
    selectedDeviceId, selectDevice, toggleArchivedView, sessionView, selectSessionView, hasNonDefaultSessionScope,
    displayTasks, totalFilteredCount, hasMoreTasks, loadMoreTasks, candidateTasks, recent24hTasks, earlierTasks, hasMoreCandidates, hasEarlierTasks, showEarlier,
    searchQuery, statusFilter, hasActiveTaskFilters, clearTaskFilters, composerReadiness,
    platformFilter, setPlatformFilter, currentPlatformName, platformOptions: PLATFORM_OPTIONS,
    projectGroups, activeProjectGroups, emptyProjectGroups, emptyProjectsExpanded, toggleEmptyProjectsExpand, isProjectExpanded, toggleProjectExpand, startChatOnProject, startChatGlobal,
    visibleProjectTasks, hasMoreProjectSessions, remainingProjectSessions, loadMoreProjectSessions,
    showPlatformSheet, showPlusActionMenu, onSelectPlatform,
    pinnedTasks, isPinnedExpanded, recentTasks, isRecentsExpanded, formatTimeAgo, getTaskStatusClass,
    childTasksByParent, expandedOrchParents, toggleOrchChildren, getChildTasks, hasRunningChild,
    openTask, quickUnarchive, toggleTaskPin, toggleTaskArchive, renameTaskSession, deleteTaskSession, formatTaskTitle, formatDisplayPath,
    isTaskRunning, isTaskUnread, markTaskAsRead,
    activeProjectFilter, setProjectFilter, startChatForProject, projectFilterList, allProjectsList,
    getProjectBaseBranch, getProjectWorkspacePath, getRepoBaseBranch, repoDetails, allRepos, chooseRepo,
    showAddProjectModal, newProjectInput, projectInputRef, openAddProjectModal, selectSuggestedRepo, confirmAddProject, removeProject, toggleFollowProject, unaddedSuggestedRepos,
    showProjectSettingModal, settingProjectName, openProjectSetting, saveProjectConfig,
    claimInput, claimInputRef, claimTextareaRef, isInputFocused, onInputFocus, onInputBlur, handleClaim, submitting,
    selectedRepo, selectedEnv, toggleSelectedEnv, setSelectedEnv, selectedApprovalMode, cycleApprovalMode, selectedFiles, pendingTaskId, fileInputRef, triggerFileInput, onFilesSelected, onClaimPaste, removeFile, retryUploadClaimFile,
    selectedEngine, engineOptions, availableEngines, showEngineSheet, currentEngineLabel, selectEngine, selectModelForEngine, getSelectedModelForEngine, getSortedModels, loadEngines, refreshingEngine, engineStatusMessage,
    showZentaoDrawer, isLoadingZentao, zentaoBugs, selectedBug, openZentaoDrawer, fetchZentaoBugs, selectBugForView, formatBugSeverity, formatRelativeDate, cleanHtmlToMarkdown, openDebugFromBug,
    showFeishuDrawer, isLoadingFeishu, feishuMessages, selectedFeishuMsgIds, feishuChatIdInput, feishuChatInputText, isChatInputFocused,
    openFeishuDrawer, fetchFeishuMessages, formatShortChatId, copyChatId, selectHistoryChat, removeChatHistory, showChatDropdown, allAvailableFeishuChats, isAllowedConfigChat,
    toggleSelectFeishuMsg, toggleSelectAllFeishu, isAllFeishuSelected, formatMsgTime, openDebugFromSelectedFeishu,
    showDebugModal, debugSourceType, debugContextTitle, debugTargetRepo, debugEnv, debugEngine, debugPrompt, debugAttachments,
    confirmLaunchDebug, isLaunchingDebug, showRepoPickerSheet, selectDebugTargetRepo,
    previewImageUrl, previewImageTitle, openImagePreview, closeImagePreview
  }
}
