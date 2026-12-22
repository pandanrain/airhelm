import { ref, reactive, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'
import { getAgentTasks, getAgentTaskDetail, postAgentTaskAction, deleteAgentTask, uploadAgentAsset, getStoredAgentSessionToken, type EngineInfo, type AgentTask, type QueuedPromptItem } from '@agent/api/agent'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { syncSessionPrefsPatch } from '@agent/utils/sessionPrefs'
import { isTerminalTaskStatus, notifyTaskFinished, syncWebPushSubscriptionIfEnabled } from '@agent/utils/notifications'
import { removeTaskFromCache } from '@agent/utils/tasksCache'
import { markTaskAsRead } from '@agent/composables/useAgentTasksPage'
import { useDetailCache, loadDetailDraft, saveDetailDraft, clearDetailDraft } from '@agent/composables/detail/useDetailCache'
import { useDetailApproval } from '@agent/composables/detail/useDetailApproval'
import { useDetailDiffActions } from '@agent/composables/detail/useDetailDiffActions'
import {
  createDefaultEngineOptions,
  formatCompactModelLabel,
  legacyEffortFromModel,
  normalizeModelValue,
  resolveEffortForModel,
  resolveValidModelForEngine,
  useEngineStatus
} from '@agent/composables/useAgentEngines'
import {
  buildChatMessagesFromTask,
  isNativeAgentTask,
  resolveAssetUrl,
  parseDiffStats,
  parseDiffBlocks,
  renderMarkdown,
  isInternalProtocolLog,
  type ChatMessage,
  type ChatPart,
  type DiffFileBlock
} from '@agent/utils/agentChat'

export interface ActionReceiptState {
  actionId?: string
  type: string
  title: string
  detail?: string
  status: 'delivering' | 'received' | 'completed' | 'failed'
  timer?: any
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

export function useAgentDetail() {
const agentAuth = useAgentAuthStore()
const route = useRoute()
const router = useRouter()

const taskId = computed(() => String(route.params.id || ''))
const routeDeviceId = computed(() => typeof route.query.deviceId === 'string' ? route.query.deviceId : '')
const fetchRetryCount = ref(0)
let fetchRetryTimer: any = null

const {
  getCacheSessionId,
  getTasksCacheKey,
  syncDetailToTasksCache,
  flushDetailCache,
  saveDetailCache,
  loadDetailCache,
} = useDetailCache({
  getSessionId: () => agentAuth.sessionId || agentAuth.cachedSessionId || '',
  routeDeviceId,
  detailDeviceId: computed(() => routeDeviceId.value || task.value?.deviceId || ''),
})

const orchChildren = ref<AgentTask[]>([])
let lastOrchChildrenFetchAt = 0

function loadOrchChildrenFromCache() {
  const pid = taskId.value
  const deviceId = routeDeviceId.value || task.value?.deviceId || detailDeviceId.value
  if (!pid || !deviceId || !getCacheSessionId()) {
    orchChildren.value = []
    return
  }
  try {
    const raw = localStorage.getItem(getTasksCacheKey(deviceId))
    if (!raw) {
      orchChildren.value = []
      return
    }
    const parsed = JSON.parse(raw)
    const list: AgentTask[] = Array.isArray(parsed) ? parsed : (Array.isArray(parsed?.tasks) ? parsed.tasks : [])
    orchChildren.value = list
      .filter((t) => t && t.parentTaskId === pid)
      .sort((a, b) => new Date(a.createdAt || 0).getTime() - new Date(b.createdAt || 0).getTime())
  } catch {}
}

async function refreshOrchChildren(force = false) {
  const pid = taskId.value
  if (!pid || !agentAuth.authenticated) return
  if (task.value?.parentTaskId || nativeMirror.value) {
    orchChildren.value = []
    return
  }
  if (!force && orchChildren.value.length === 0) return
  const now = Date.now()
  if (!force && now - lastOrchChildrenFetchAt < 5000) return
  lastOrchChildrenFetchAt = now
  const deviceId = routeDeviceId.value || task.value?.deviceId || detailDeviceId.value
  try {
    const res = await getAgentTasks(false, deviceId || undefined)
    const list = Array.isArray(res?.tasks) ? res.tasks : []
    orchChildren.value = list
      .filter((t) => t && t.parentTaskId === pid)
      .sort((a, b) => new Date(a.createdAt || 0).getTime() - new Date(b.createdAt || 0).getTime())
  } catch {}
}

function openRelatedTask(targetId: string) {
  if (!targetId || targetId === taskId.value) return
  const deviceId = routeDeviceId.value || task.value?.deviceId || detailDeviceId.value
  router.push({
    name: 'agent-detail',
    params: { id: targetId },
    query: deviceId ? { deviceId } : undefined,
  })
}

const PINNED_TASKS_KEY = 'airhelm_pinned_task_ids'
const isFirstDetailLoad = ref(true)

const showActionMenu = ref(false)
const showDeleteConfirm = ref(false)
const deleting = ref(false)


const actionReceipt = ref<ActionReceiptState | null>(null)
const nativeMirror = computed(() => isNativeAgentTask(task.value))
const nativeCanSend = computed(() => {
  const current = task.value
  if (!current || !nativeMirror.value) return true
  if (current.nativeCapabilities) return current.nativeCapabilities.send
  return current.nativeControl === 'codex' || current.nativeControl === 'codebuddy' || current.nativeControl === 'idle'
})
const nativeCanStop = computed(() => {
  if (!nativeMirror.value) return true
  if (task.value?.nativeCapabilities) return task.value.nativeCapabilities.stop
  return (task.value?.nativeControl === 'codex' && Boolean(task.value.nativeActiveTurnId)) ||
    (task.value?.nativeControl === 'codebuddy' && Boolean(task.value.nativeActiveTurnId))
})
const nativeControlHint = computed(() => {
  const current = task.value
  if (!current || !nativeMirror.value) return ''
  if (current.nativeCapabilities?.reason) return current.nativeCapabilities.reason
  if (current.nativeControlReason) return current.nativeControlReason
  if (current.errorMessage && current.nativeControl === 'idle') return current.errorMessage
  if (current.currentStage === 'Gov 正在使用原生 CLI 续聊') return current.currentStage
  switch (current.nativeControl) {
    case 'codex': return current.currentStage || t('detail.nativeConnectedCodex')
    case 'codebuddy': return current.status === 'RUNNING' ? t('detail.nativeCodebuddyRunning') : t('detail.nativeCodebuddyReady')
    case 'idle': return current.status === 'RUNNING' ? (current.currentStage || t('detail.nativeIdleRunning')) : t('detail.nativeIdleReady')
    default: return current.status === 'RUNNING' ? (current.currentStage || t('detail.nativeIdleRunning')) : t('detail.nativeIdleReady')
  }
})
let nativeReceipt: { id: string; taskId: string; done?: () => void } | null = null
const optimisticBaselineCount = new Map<string, number>()
const pendingNativePromptActions = new Map<string, {
  taskId: string
  optId?: string
  queueId?: string
  savedText: string
  savedFiles: AttachedFile[]
}>()

function countUserPromptMatches(messages: any[], promptText: string): number {
  const clean = normalizeUserPrompt(promptText)
  const trimmed = (promptText || '').trim()
  if (!clean && !trimmed) return 0
  let count = 0
  for (const m of messages || []) {
    if (!m || m.role !== 'user') continue
    const raw = (m.content || '').trim()
    const mClean = normalizeUserPrompt(raw)
    if ((clean && mClean === clean) || (trimmed && raw === trimmed)) {
      count++
    }
  }
  return count
}

function applyOutgoingStatusGuard(incoming: AgentTask): AgentTask {
  const upper = (incoming.status || '').toUpperCase()
  if (!['FINISHED', 'COMPLETED', 'TESTING', 'RESOLVED', 'PAUSED', 'FAILED', 'CREATED'].includes(upper)) {
    return incoming
  }
  const actStatus = (incoming.lastAction?.status || '').toLowerCase()
  if (actStatus === 'failed' || actStatus === 'unknown') {
    return incoming
  }
  if (['pause', 'reject_gate'].includes(incoming.actionPending || '')) {
    return incoming
  }
  const hasQueued = Array.isArray(incoming.queuedPrompts) && incoming.queuedPrompts.length > 0
  const hasPendingAction = ['prompt', 'correct', 'chat', 'resume', 'approve_gate', 'approve_readonly'].includes(incoming.actionPending || '') ||
    Array.from(pendingNativePromptActions.values()).some(p => p.taskId === incoming.id)
  const hasOptimistic = incoming.id === taskId.value && (
    optimisticMessages.value.length > 0 ||
    optimisticQueuedPrompts.value.length > 0 ||
    actionSubmitting.value
  )
  if (hasQueued || hasPendingAction || hasOptimistic) {
    return { ...incoming, status: 'RUNNING' }
  }
  return incoming
}

function acceptTaskSnapshot(incoming: AgentTask): boolean {
  if (incoming.id !== taskId.value) return false
  const current = task.value
  if (!current || current.id !== incoming.id) return true
  if (current.syncRevision && incoming.syncRevision) return incoming.syncRevision >= current.syncRevision
  return !current.currentVersion || !incoming.currentVersion || incoming.currentVersion >= current.currentVersion
}

const isClientOnline = ref(true)
const lastSyncTime = ref<Date>(new Date())

// 会话请求序号与空历史重试隔离计数器 (杜绝串会话覆盖与无限重试)
let currentFetchSeq = 0
const emptyHistoryRetryCount = ref(0)
const historySyncTimedOut = ref(false)
let historySyncTimeoutTimer: any = null

function armHistorySyncTimeout() {
  if (historySyncTimeoutTimer) clearTimeout(historySyncTimeoutTimer)
  historySyncTimedOut.value = false
  historySyncTimeoutTimer = setTimeout(() => {
    historySyncTimedOut.value = true
    loading.value = false
  }, 5000)
}

// 乐观排队待办指令 (0毫秒响应，解决提交排队后需等待心跳轮询数秒才上屏的问题)
const optimisticQueuedPrompts = ref<QueuedPromptItem[]>([])

const displayQueuedPrompts = computed<QueuedPromptItem[]>(() => {
  const serverQueued = task.value?.queuedPrompts || []
  const serverIds = new Set(serverQueued.map(q => q.id).filter(Boolean))
  const serverPrompts = new Set(serverQueued.map(q => (q.prompt || '').trim()).filter(Boolean))
  const hist = task.value?.chatHistory || []

  // 过滤 optimisticQueuedPrompts：
  // 1. 已在 serverQueued 中的过滤掉
  // 2. 已经在 chatHistory 中确认进入会话流的过滤掉
  const pendingOpts = optimisticQueuedPrompts.value.filter(opt => {
    const optText = (opt.prompt || '').trim()
    if (serverIds.has(opt.id) || (optText && serverPrompts.has(optText))) {
      return false
    }
    const baseline = optimisticBaselineCount.get(opt.id) ?? 0
    if (countUserPromptMatches(hist, optText) > baseline) {
      return false
    }
    return true
  })

  // 前端防御：按 id 去重，对尚未落入服务端的乐观排队项再按文本去重，杜绝重复排队气泡
  const deduped: QueuedPromptItem[] = []
  const seenIds = new Set<string>()
  const seenPrompts = new Set<string>()
  for (const item of serverQueued) {
    const text = (item.prompt || '').trim()
    const hasAtts = Array.isArray(item.attachments) && item.attachments.length > 0
    if (!text && !hasAtts) continue
    if (!nativeMirror.value) {
      const baseline = item.id ? (optimisticBaselineCount.get(item.id) ?? 0) : 0
      if (countUserPromptMatches(hist, text) > baseline) continue
    }
    if (item.id && seenIds.has(item.id)) continue
    if (!nativeMirror.value && text && seenPrompts.has(text)) continue
    if (item.id) seenIds.add(item.id)
    if (text) seenPrompts.add(text)
    deduped.push(item)
  }
  for (const item of pendingOpts) {
    const text = (item.prompt || '').trim()
    const hasAtts = Array.isArray(item.attachments) && item.attachments.length > 0
    if (!text && !hasAtts) continue
    if (item.id && seenIds.has(item.id)) continue
    if (text && seenPrompts.has(text)) continue
    if (item.id) seenIds.add(item.id)
    if (text) seenPrompts.add(text)
    deduped.push(item)
  }
  return deduped
})

function setActionReceipt(type: string, initialDetail: string, shortTitle = t('detail.receiptProcessing')) {
  if (actionReceipt.value?.timer) {
    clearTimeout(actionReceipt.value.timer)
  }
  actionReceipt.value = {
    type,
    title: shortTitle,
    detail: initialDetail,
    status: 'delivering',
  }
}

function updateActionReceiptAck(actionId: string, message?: string, title?: string) {
  if (!actionReceipt.value) return
  actionReceipt.value.actionId = actionId
  actionReceipt.value.status = 'received'
  actionReceipt.value.title = title || t('detail.receiptReceived')
  actionReceipt.value.detail = message || t('detail.receiptLocalRunning')
}

function dismissActionReceipt() {
  if (actionReceipt.value?.timer) {
    clearTimeout(actionReceipt.value.timer)
  }
  actionReceipt.value = null
}

function checkActionStatusFromTask(taskSnap: AgentTask) {
  const actIdentifier = taskSnap.lastAction?.actionId || taskSnap.lastAction?.id
  const actStatus = (taskSnap.lastAction?.status || '').toLowerCase()
  if (actIdentifier && ['completed', 'acked', 'failed', 'unknown'].includes(actStatus)) {
    const pendingPrompt = pendingNativePromptActions.get(actIdentifier)
    if (pendingPrompt && pendingPrompt.taskId === taskSnap.id) {
      pendingNativePromptActions.delete(actIdentifier)
      if (actStatus === 'failed') {
        if (pendingPrompt.queueId) {
          optimisticQueuedPrompts.value = optimisticQueuedPrompts.value.filter(item => item.id !== pendingPrompt.queueId)
          optimisticBaselineCount.delete(pendingPrompt.queueId)
        }
        if (pendingPrompt.optId) {
          optimisticMessages.value = optimisticMessages.value.filter(m => m.id !== pendingPrompt.optId)
          optimisticBaselineCount.delete(pendingPrompt.optId)
        }
        if (optimisticMessages.value.length === 0) {
          isAwaitingAssistant.value = false
        }
        if (!userPrompt.value.trim() && pendingPrompt.savedText) {
          userPrompt.value = pendingPrompt.savedText
        }
        if (detailFiles.value.length === 0 && pendingPrompt.savedFiles.length > 0) {
          detailFiles.value = pendingPrompt.savedFiles
        }
        toast.error(taskSnap.lastAction?.errorMessage || t('detail.receiptDeviceExecFailed'))
      }
    }
  }
  if (!actionReceipt.value?.actionId) return
  if (!taskSnap.lastAction || actIdentifier !== actionReceipt.value.actionId) return
  if (!['completed', 'acked', 'failed', 'unknown'].includes(actStatus)) return
  if (actionReceipt.value.status === 'completed' || actionReceipt.value.status === 'failed') return
  const native = nativeReceipt
  if (native?.id === actIdentifier && native.taskId === taskSnap.id) {
    nativeReceipt = null
    if (actStatus === 'completed' || actStatus === 'acked') native.done?.()
  }
  const failed = actStatus === 'failed' || actStatus === 'unknown'
  actionReceipt.value.status = failed ? 'failed' : 'completed'
  actionReceipt.value.title = actStatus === 'unknown' ? t('detail.receiptUnknown') : failed ? t('detail.receiptFailed') : getActionCompletedTitle(actionReceipt.value.type)
  actionReceipt.value.detail = failed ? taskSnap.lastAction.errorMessage || t('detail.receiptDeviceErr') : ''
  if (actionReceipt.value.timer) clearTimeout(actionReceipt.value.timer)
  actionReceipt.value.timer = setTimeout(() => { actionReceipt.value = null }, failed ? 8000 : 3200)
}

async function dispatchNativeAction(
  action: string,
  payload?: Record<string, unknown>,
  done?: () => void,
  promptMeta?: { optId?: string; queueId?: string; savedText: string; savedFiles: AttachedFile[] }
): Promise<boolean> {
  const target = task.value
  const isPromptAction = action === 'prompt' || action === 'steer'
  if (!target || actionSubmitting.value) return false
  if (!isPromptAction && (target.actionPending || nativeReceipt)) {
    toast.info(t('detail.receiptAlreadyPending'))
    return false
  }
  actionSubmitting.value = true
  setActionReceipt(action, t('detail.receiptWaitEngine'), t('detail.receiptSubmitting'))
  try {
    const response = await sendTaskAction(target.id, action, payload)
    if (taskId.value !== target.id || !actionReceipt.value) return false
    if (isPromptAction && promptMeta && response.actionId) {
      pendingNativePromptActions.set(response.actionId, {
        taskId: target.id,
        ...promptMeta
      })
    }
    if (!isPromptAction) {
      nativeReceipt = { id: response.actionId, taskId: target.id, done }
    } else {
      done?.()
    }
    actionReceipt.value.actionId = response.actionId
    actionReceipt.value.status = 'received'
    actionReceipt.value.title = t('detail.receiptWaitEngineShort')
    if (task.value) checkActionStatusFromTask(task.value)
    fetchTask()
    return true
  } catch (err: any) {
    if (taskId.value !== target.id || !actionReceipt.value) return false
    actionReceipt.value.status = 'failed'
    actionReceipt.value.title = t('detail.receiptSubmitFailed')
    actionReceipt.value.detail = err.message || t('detail.receiptNotReceived')
    toast.error(err.message || t('detail.receiptSendFailed'))
    return false
  } finally {
    if (taskId.value === target.id) actionSubmitting.value = false
  }
}


function getActionCompletedTitle(type: string): string {
  switch (type) {
    case 'prompt':
    case 'steer': return nativeMirror.value && task.value?.nativeControl === 'idle' ? t('detail.receiptStartCli') : t('detail.receiptEngineReceived')
    case 'history_page': return t('detail.receiptHistoryLoaded')
    case 'start_queue': return t('detail.receiptStartQueue')
    case 'cancel_queue': return t('detail.receiptCancelQueue')
    case 'pause': return nativeMirror.value ? t('detail.receiptNativeStop') : t('detail.receiptPaused')
    case 'archive': return t('detail.receiptArchived')
    case 'unarchive': return t('detail.receiptUnarchived')
    case 'correct':
    case 'send': return t('detail.receiptPromptReceived')
    default: return t('detail.receiptDone')
  }
}

const isPinned = computed(() => {
  return !!task.value?.isPinned
})

async function togglePin() {
  if (!taskId.value || !task.value) return
  const nextPinned = !task.value.isPinned
  task.value.isPinned = nextPinned
  syncDetailToTasksCache(task.value)
  toast.success(nextPinned ? t('tasks.sessionPinned') : t('tasks.sessionUnpinned'))
  showActionMenu.value = false
  try {
    await sendTaskAction(taskId.value, nextPinned ? 'pin' : 'unpin')
  } catch (err: any) {
    task.value.isPinned = !nextPinned
    syncDetailToTasksCache(task.value)
    toast.error(t('tasks.actionFailed', { err: err.message || t('common.networkError') }))
  }
}

async function toggleArchive() {
  if (!taskId.value || !task.value) return
  const willArchive = !task.value.isArchived
  task.value.isArchived = willArchive
  syncDetailToTasksCache(task.value)
  showActionMenu.value = false
  setActionReceipt(willArchive ? 'archive' : 'unarchive', willArchive ? t('detail.receiptArchived') : t('detail.receiptUnarchived'))
  try {
    const res = await sendTaskAction(taskId.value, willArchive ? 'archive' : 'unarchive')
    updateActionReceiptAck(res.actionId, willArchive ? t('detail.receiptArchived') : t('detail.receiptUnarchived'))
    toast.success(willArchive ? t('tasks.sessionArchived') : t('tasks.sessionRestored'))
    if (willArchive) {
      setTimeout(() => {
        router.push({ name: 'agent-tasks' })
      }, 800)
    }
  } catch (err: any) {
    task.value.isArchived = !willArchive
    syncDetailToTasksCache(task.value)
    toast.error(t('tasks.actionFailed', { err: err.message || t('common.networkError') }))
  }
}

function confirmArchiveFromDeleteModal() {
  showDeleteConfirm.value = false
  toggleArchive()
}

function promptDelete() {
  showActionMenu.value = false
  showDeleteConfirm.value = true
}

async function executeDelete() {
  if (!taskId.value || deleting.value) return
  deleting.value = true
  const idToDelete = taskId.value
  try {
    await deleteAgentTask(idToDelete, detailDeviceId.value || undefined)

    // 清理本地 tasks 缓存并通知列表页实时移除
    removeTaskFromCache(getCacheSessionId(), detailDeviceId.value, idToDelete)

    toast.success(t('tasks.deleteSession'))
    showDeleteConfirm.value = false
    router.replace({ name: 'agent-tasks' })
  } catch (err: any) {
    toast.error(err.message || t('tasks.deleteFailed'))
  } finally {
    deleting.value = false
  }
}

// 初始化：优先读取当前用户专属本地缓存或路由状态，0毫秒极速秒开详情
function resolveInitialTask(targetId: string): AgentTask | null {
  if (!targetId) return null

  // 读取任务列表缓存中的最新摘要，用于与详情缓存对比对齐，防止旧缓存残留 RUNNING 状态导致首屏闪跳
  let listMatch: AgentTask | null = null
  const cachedRaw = routeDeviceId.value && getCacheSessionId()
    ? localStorage.getItem(getTasksCacheKey(routeDeviceId.value)) : null
  if (cachedRaw) {
    try {
      const parsed = JSON.parse(cachedRaw)
      if (Array.isArray(parsed.tasks)) {
        listMatch = parsed.tasks.find((t: AgentTask) => t.id === targetId) || null
      }
    } catch {}
  }

  const st = typeof window !== 'undefined' ? (window.history?.state as any) : null

  // 1. 优先读取本会话历史会话快照 (含最近消息)，并与列表/路由最新状态合并，0毫秒瞬间秒开且状态准确
  const cachedDetail = loadDetailCache(targetId)
  if (cachedDetail && cachedDetail.chatHistory && cachedDetail.chatHistory.length > 0) {
    const detailTime = new Date(cachedDetail.updatedAt || cachedDetail.lastMessageAt || cachedDetail.createdAt || 0).getTime()
    if (listMatch) {
      const listTime = new Date(listMatch.updatedAt || listMatch.lastMessageAt || listMatch.createdAt || 0).getTime()
      const listStatusChangedFromStaleRunning = cachedDetail.status === 'RUNNING' && Boolean(listMatch.status) && listMatch.status !== 'RUNNING'
      if (!cachedDetail.updatedAt || listTime >= detailTime || listStatusChangedFromStaleRunning) {
        if (listMatch.status) cachedDetail.status = listMatch.status
        if (listMatch.currentStage !== undefined) cachedDetail.currentStage = listMatch.currentStage
        if (listMatch.title) cachedDetail.title = listMatch.title
        if (listMatch.repoName !== undefined) cachedDetail.repoName = listMatch.repoName
        if (listMatch.updatedAt) cachedDetail.updatedAt = listMatch.updatedAt
        if (listMatch.lastMessageAt) cachedDetail.lastMessageAt = listMatch.lastMessageAt
        if (listMatch.mrUrl !== undefined) cachedDetail.mrUrl = listMatch.mrUrl
        if (listMatch.isPinned !== undefined) cachedDetail.isPinned = listMatch.isPinned
        if (listMatch.isArchived !== undefined) cachedDetail.isArchived = listMatch.isArchived
      }
    }
    if (st) {
      const stTime = st.taskUpdatedAt ? new Date(st.taskUpdatedAt).getTime() : 0
      const stStatusOverride = cachedDetail.status === 'RUNNING' && Boolean(st.taskStatus) && st.taskStatus !== 'RUNNING'
      if (st.taskTitle && !cachedDetail.title) cachedDetail.title = st.taskTitle
      if (st.taskRepo && cachedDetail.repoName === undefined) cachedDetail.repoName = st.taskRepo
      if (st.taskStatus && (stStatusOverride || (stTime > 0 && stTime >= detailTime))) {
        cachedDetail.status = st.taskStatus
        if (st.taskCurrentStage !== undefined) cachedDetail.currentStage = st.taskCurrentStage
      }
    }
    if (cachedDetail.status === 'RUNNING' && cachedDetail.chatHistory.length > 0) {
      const lastItem = cachedDetail.chatHistory[cachedDetail.chatHistory.length - 1]
      if (lastItem && lastItem.role !== 'user') {
        if (lastItem.status === 'stopped') {
          cachedDetail.status = 'PAUSED'
        } else if (lastItem.status === 'failed') {
          cachedDetail.status = 'FAILED'
        }
      }
    }
    return cachedDetail
  }

  // 2. 其次读取任务列表缓存
  let found: AgentTask | null = listMatch

  if (!found) {
    const parts = targetId.split(':')
    const engine = parts.length > 1 ? parts[0] : 'codex'
    const sid = parts.length > 1 ? parts[1] : targetId
    const shortId = sid.slice(0, 8)
    found = {
      id: targetId,
      title: st?.taskTitle || `${engine.toUpperCase()} (${shortId})`,
      repoName: st?.taskRepo || '',
      engine: st?.taskEngine || engine,
      status: st?.taskStatus || 'FINISHED',
      chatHistory: []
    } as any
  } else if (st) {
    if (!found.title && st.taskTitle) found.title = st.taskTitle
    if (!found.repoName && st.taskRepo) found.repoName = st.taskRepo
    if (!found.status && st.taskStatus) found.status = st.taskStatus
  }

  // 初始骨架快照强制置空排队待办队列与未装载的对话历史，杜绝首屏闪烁Queued气泡或合成虚假首条消息
  if (found) {
    found = {
      ...found,
      chatHistory: undefined,
      queuedPrompts: [],
      logSummary: [],
      currentStage: found.status === 'RUNNING' ? (found.currentStage || 'Thinking...') : ''
    }
  }

  return found
}

const initialTask = resolveInitialTask(taskId.value)
const task = ref<AgentTask | null>(initialTask)
const detailDeviceId = computed(() => routeDeviceId.value || task.value?.deviceId || '')

function sendTaskAction(id: string, action: string, payload?: any) {
  return postAgentTaskAction(id, action, payload, detailDeviceId.value || undefined)
}

// 详情页已读同步：只要用户处于详情页，自动将该任务标记为已读，杜绝刷新后假冒蓝点
watch(
  () => [task.value?.id, task.value?.updatedAt, task.value?.lastMessageAt],
  ([id, up, lastMsg]) => {
    if (id && typeof id === 'string') {
      markTaskAsRead(id, (lastMsg || up) as string)
    }
  },
  { immediate: true }
)

const hasInitialHistory = Boolean(initialTask?.chatHistory && initialTask.chatHistory.length > 0)
const loading = ref(!hasInitialHistory) // 顶部导航与项目 title 已知，秒开直出；当未装载历史时平滑展示骨架屏

const userPrompt = ref(loadDetailDraft(taskId.value))

watch(userPrompt, (val) => {
  if (taskId.value) {
    saveDetailDraft(taskId.value, val)
  }
})

watch([taskId, routeDeviceId], ([newId]) => {
  if (newId) {
    userPrompt.value = loadDetailDraft(newId)
  }
})
const isInputFocused = ref(false)
const showRenameModal = ref(false)
const renameTitleInput = ref('')
const renaming = ref(false)
const isDiffFullscreen = ref(false)
const diffTab = ref<'modified' | 'all'>('modified')
const collapsedHunks = ref<Record<string, boolean>>({})
const actionSubmitting = ref(false)
const expandedLogs = ref<Record<string, boolean>>({})
const showDiffModal = ref(false)
const showScrollBottom = ref(false)
const chatScrollRef = ref<HTMLElement | null>(null)
const messagesWrapperRef = ref<HTMLElement | null>(null)
const earlierSentinelRef = ref<HTMLElement | null>(null)
const isInitialScrolled = ref(false)
let messagesResizeObserver: ResizeObserver | null = null
let earlierIntersectionObserver: IntersectionObserver | null = null
let scrollRafId: number | null = null
let autoScrollRafId: number | null = null
const inputRef = ref<HTMLTextAreaElement | null>(null)
const inputBarRef = ref<HTMLElement | null>(null)
const detailFileInputRef = ref<HTMLInputElement | null>(null)
const clientHostname = ref('Local Device')
const displayClientHost = computed(() => {
  let h = clientHostname.value || 'Mac'
  h = h.replace(/\.local$/i, '')
  return h
})
const selectedDiffFile = ref('')

const engineOptions = ref<EngineInfo[]>(createDefaultEngineOptions())

function getSortedModels(opt: EngineInfo) {
  if (!opt.models || opt.models.length <= 1) return opt.models || []
  const activeVal = normalizeModelValue(opt.value, getSelectedModelForEngine(opt.value))
  const activeIdx = opt.models.findIndex(m => normalizeModelValue(opt.value, m.value) === activeVal)
  if (activeIdx <= 0) return opt.models
  const activeModel = opt.models[activeIdx]
  const rest = opt.models.filter((_, idx) => idx !== activeIdx)
  return [activeModel, ...rest]
}

const preferredModelsMap = ref<Record<string, string>>({})

function getSelectedModelForEngine(engVal: string): string {
  const mapped = preferredModelsMap.value[engVal]
  if (mapped && mapped !== 'default') {
    return normalizeModelValue(engVal, mapped)
  }
  const saved = localStorage.getItem(`airhelm_preferred_model_${engVal}`) || ''
  const resolved = resolveValidModelForEngine(engineOptions.value, engVal, saved)
  return normalizeModelValue(engVal, resolved)
}

function selectModelForEngine(engVal: string, modelVal: string) {
  const legacyEffort = legacyEffortFromModel(engVal, modelVal)
  const normalizedModel = normalizeModelValue(engVal, modelVal)
  currentEngine.value = engVal
  preferredModelsMap.value[engVal] = normalizedModel
  localStorage.setItem('airhelm_preferred_engine', engVal)
  localStorage.setItem(`airhelm_preferred_model_${engVal}`, normalizedModel)
  localStorage.setItem(`airhelm_model_${engVal}`, normalizedModel)
  syncSessionPrefsPatch({
    preferredEngine: engVal,
    preferredModels: { ...preferredModelsMap.value, [engVal]: normalizedModel },
  })
  const savedEffort = localStorage.getItem(`airhelm_preferred_effort_${engVal}`) || ''
  currentEffort.value = resolveEffortForModel(engineOptions.value, engVal, normalizedModel, legacyEffort || savedEffort)
  if (task.value) {
    task.value.engine = engVal
    task.value.model = normalizedModel
    task.value.reasoningEffort = currentEffort.value
  }
  if (nativeMirror.value && taskId.value) {
    sendTaskAction(taskId.value, 'update_runtime', {
      model: normalizedModel,
      effort: currentEffort.value
    }).catch(() => {})
  }
}

const { loadEngines, refreshingEngine, engineStatusMessage } = useEngineStatus(engineOptions, () => detailDeviceId.value)

const showEngineSheet = ref(false)

watch([showEngineSheet, detailDeviceId], ([visible, devId]) => {
  if (visible || devId) void loadEngines()
}, { immediate: true })

// 图片预览灯箱状态
const previewImageUrl = ref<string | null>(null)
const previewImageTitle = ref<string>('')

function openImagePreview(url: string, title?: string) {
  if (!url) return
  previewImageUrl.value = url
  previewImageTitle.value = title || t('lightbox.previewTitle')
}

function closeImagePreview() {
  previewImageUrl.value = null
}


const currentEngine = ref(
  (initialTask as any)?.engine ||
  (() => {
    const saved = localStorage.getItem('airhelm_preferred_engine')
    if (saved && saved !== 'codebuddy') return saved
    return 'antigravity'
  })()
)

if ((initialTask as any)?.engine && (initialTask as any)?.model) {
  preferredModelsMap.value[(initialTask as any).engine] = (initialTask as any).model
}

const currentEffort = ref<string>(
  localStorage.getItem(`airhelm_preferred_effort_${currentEngine.value}`) || 'high'
)

const currentEngineLabel = computed(() => {
  const modelVal = getSelectedModelForEngine(currentEngine.value)
  const savedEffort = currentEffort.value || localStorage.getItem(`airhelm_preferred_effort_${currentEngine.value}`) || ''
  return formatCompactModelLabel(currentEngine.value, modelVal, savedEffort, engineOptions.value)
})

function selectEngine(val: string) {
  currentEngine.value = val
  localStorage.setItem('airhelm_preferred_engine', val)
  syncSessionPrefsPatch({ preferredEngine: val })
  if (task.value) {
    task.value.engine = val
  }
}

  
const detailFiles = ref<AttachedFile[]>([])

let pollTimer: number | null = null
let sseSource: EventSource | null = null
let hasConnectedSSEOnce = false
const taskSseConnected = ref(false)
const taskSseReconnecting = ref(false)
const sseConnectionState = computed<'connected' | 'reconnecting'>(() =>
  agentAuth.authenticated && taskSseReconnecting.value && !taskSseConnected.value ? 'reconnecting' : 'connected'
)
let activeFetchPromise: Promise<void> | null = null
let activeFetchKey = ''
let activeFetchToken = 0
let mountTimestamp = 0

function scheduleAdaptivePoll() {
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
  if (!taskId.value) return

  // SSE 在线且历史已就绪时退居低频兜底 (15s/30s)，避免与 SSE 并行高频轮询制造无效请求；
  // 仅当 SSE 断开或首屏仍在等待内容时才启用 1.8s 补偿轮询
  const now = Date.now()
  const isFreshMount = (now - mountTimestamp) < 12000
  const isRunning = (task.value?.status || '').toUpperCase() === 'RUNNING'
  const interval = taskSseConnected.value && !isContentLoading.value
    ? (isRunning ? 15000 : 30000)
    : ((isRunning || isFreshMount || isContentLoading.value) ? 1800 : 8000)

  pollTimer = window.setTimeout(async () => {
    if (document.visibilityState === 'visible') {
      await fetchTask()
    }
    scheduleAdaptivePoll()
  }, interval)
}

function handleIncomingTaskUpdate(rawTask: AgentTask) {
  if (!rawTask || !acceptTaskSnapshot(rawTask)) return
  const prevStatus = (task.value?.status || '').toLowerCase()
  const updatedTask = applyOutgoingStatusGuard(rawTask)
  task.value = updatedTask
  const nextStatus = (updatedTask.status || '').toLowerCase()
  if (prevStatus === 'running' && isTerminalTaskStatus(updatedTask.status)) {
    notifyTaskFinished(updatedTask)
  }
  saveDetailCache(updatedTask, prevStatus !== nextStatus)
  lastSyncTime.value = new Date()
  isClientOnline.value = true
  checkActionStatusFromTask(updatedTask)
  if (updatedTask.title) {
    document.title = `${updatedTask.title} · Airhelm`
  }
  if (updatedTask.engine) {
    currentEngine.value = updatedTask.engine
  }
  if (updatedTask.model) {
    preferredModelsMap.value[updatedTask.engine || currentEngine.value] = updatedTask.model
  }
  const hasRenderableHistory = Boolean(
    (updatedTask.chatHistory && updatedTask.chatHistory.length > 0) ||
    (updatedTask.logSummary && updatedTask.logSummary.length > 0) ||
    updatedTask.nativeHistoryReady ||
    !isNativeAgentTask(updatedTask)
  )
  if (loading.value && hasRenderableHistory) {
    loading.value = false
  }
  syncOptimisticStateFromTask(updatedTask, prevStatus === 'running')
  if (hasRenderableHistory || visibleMessages.value.length > 0) {
    if (!isInitialScrolled.value) {
      pinInitialScrollToBottom()
    } else {
      isFirstDetailLoad.value = false
      if (!isUserScrolledUp.value && !isUserTouching.value) {
        scheduleScrollToBottom()
      }
    }
  }
}

function applyTaskDelta(delta: any) {
  const cur = task.value
  const curHist = cur?.chatHistory || []
  if (
    !cur ||
    !delta ||
    cur.id !== delta.id ||
    typeof delta.baseHistoryCount !== 'number' ||
    curHist.length !== delta.baseHistoryCount ||
    typeof delta.replaceFrom !== 'number' ||
    delta.replaceFrom < 0 ||
    delta.replaceFrom > curHist.length
  ) {
    void fetchTask()
    return
  }
  const tail = Array.isArray(delta.tailMessages) ? delta.tailMessages : []
  const nextHistory = [...curHist.slice(0, delta.replaceFrom), ...tail]
  const merged: AgentTask = {
    ...cur,
    title: delta.title ?? cur.title,
    repoName: delta.repoName ?? cur.repoName,
    engine: delta.engine ?? cur.engine,
    model: delta.model ?? cur.model,
    reasoningEffort: delta.reasoningEffort ?? cur.reasoningEffort,
    status: delta.status ?? cur.status,
    currentStage: delta.currentStage ?? '',
    currentExecutionId: delta.currentExecutionId ?? '',
    errorMessage: delta.errorMessage ?? '',
    actionPending: delta.actionPending ?? '',
    lastAction: delta.lastAction ?? cur.lastAction,
    queuedPrompts: Array.isArray(delta.queuedPrompts) ? delta.queuedPrompts : [],
    pendingApproval: delta.pendingApproval,
    approvalMode: delta.approvalMode ?? cur.approvalMode,
    approvalRules: Array.isArray(delta.approvalRules) ? delta.approvalRules : [],
    nativeControl: delta.nativeControl ?? cur.nativeControl,
    nativeControlReason: delta.nativeControlReason ?? '',
    nativeActiveTurnId: delta.nativeActiveTurnId ?? '',
    nativeCapabilities: delta.nativeCapabilities ?? cur.nativeCapabilities,
    nativeHistoryReady: delta.nativeHistoryReady ?? cur.nativeHistoryReady,
    nativeHistoryCursor: delta.nativeHistoryCursor ?? '',
    mrUrl: delta.mrUrl ?? cur.mrUrl,
    mrIid: delta.mrIid ?? cur.mrIid,
    mrTargetBranch: delta.mrTargetBranch ?? cur.mrTargetBranch,
    mrStatus: delta.mrStatus ?? cur.mrStatus,
    mrMerged: delta.mrMerged ?? cur.mrMerged,
    mrClosed: delta.mrClosed ?? cur.mrClosed,
    isPinned: delta.isPinned ?? cur.isPinned,
    isArchived: delta.isArchived ?? cur.isArchived,
    updatedAt: delta.updatedAt ?? cur.updatedAt,
    lastMessageAt: delta.lastMessageAt ?? cur.lastMessageAt,
    syncRevision: delta.syncRevision ?? cur.syncRevision,
    currentVersion: delta.currentVersion ?? cur.currentVersion,
    diffSummary: delta.diffChanged ? (delta.diffSummary || '') : cur.diffSummary,
    chatHistory: nextHistory,
  }
  handleIncomingTaskUpdate(merged)
}

function connectTaskSSE() {
  if (!taskId.value || !agentAuth.authenticated) return
  if (sseSource) {
    taskSseConnected.value = false
    taskSseReconnecting.value = false
    sseSource.close()
    sseSource = null
  }

  const params = new URLSearchParams({ id: taskId.value, skipInit: '1', delta: '1' })
  const token = getStoredAgentSessionToken()
  if (token) params.set('token', token)
  if (detailDeviceId.value) params.set('deviceId', detailDeviceId.value)
  const sseUrl = `/api/agent/tasks/stream?${params}`

  try {
    sseSource = new EventSource(sseUrl, { withCredentials: true })

    sseSource.onopen = () => {
      taskSseConnected.value = true
      taskSseReconnecting.value = false
      scheduleAdaptivePoll()
    }

    sseSource.addEventListener('ready', () => {
      taskSseConnected.value = true
      taskSseReconnecting.value = false
      scheduleAdaptivePoll()
      if (hasConnectedSSEOnce) {
        void fetchTask()
      }
      hasConnectedSSEOnce = true
    })

    sseSource.addEventListener('task', (e: MessageEvent) => {
      taskSseConnected.value = true
      taskSseReconnecting.value = false
      hasConnectedSSEOnce = true
      try {
        const rawTask = JSON.parse(e.data)
        handleIncomingTaskUpdate(rawTask)
      } catch (err) {
        console.error('解析实时任务流数据失败:', err)
      }
    })

    sseSource.addEventListener('task_delta', (e: MessageEvent) => {
      taskSseConnected.value = true
      taskSseReconnecting.value = false
      hasConnectedSSEOnce = true
      try {
        const delta = JSON.parse(e.data)
        applyTaskDelta(delta)
      } catch (err) {
        console.error('解析增量任务流数据失败:', err)
        void fetchTask()
      }
    })

    sseSource.onerror = () => {
      taskSseConnected.value = false
      taskSseReconnecting.value = true
      scheduleAdaptivePoll()
      // 网络波动时 EventSource 内部会自动重连，此时保留静默兜底轮询保障数据一致性
    }
  } catch (err) {
    taskSseConnected.value = false
    console.warn('SSE 流式推送连接初始化失败:', err)
  }
}

function normalizeUserPrompt(text: string): string {
  if (!text) return ''
  return text
    .replace(/<USER_REQUEST>[\s\S]*?<\/USER_REQUEST>/gi, (match) => {
      return match.replace(/<\/?USER_REQUEST>/gi, '')
    })
    .replace(/<environment_context>[\s\S]*?<\/environment_context>/gi, '')
    .replace(/<ADDITIONAL_METADATA>[\s\S]*?<\/ADDITIONAL_METADATA>/gi, '')
    .replace(/^💡\s*(人工纠正|用户指示)\s*(\(v\d+\))?:\s*/, '')
    .replace(/\s*-(agent|repo)\s+\S+/g, '')
    .replace(/\n*\[附件材料\]:[\s\S]*$/g, '')
    .replace(/\n*\[附件文件:\s*[^,\]]+,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*[^\]]+\]/g, '')
    .replace(/\s*\[附件图片\/截图:\s*[^\]]+\]/g, '')
    .trim()
}

const optimisticMessages = ref<ChatMessage[]>([])
const isAwaitingAssistant = ref(false)

function syncOptimisticStateFromTask(serverTask: AgentTask, wasRunning = false) {
  const history = serverTask.chatHistory || []
  const serverQueued = serverTask.queuedPrompts || []
  const serverQueuedIds = new Set(serverQueued.map((q: any) => q.id).filter(Boolean))
  const serverQueuedPrompts = new Set(serverQueued.map((q: any) => (q.prompt || '').trim()).filter(Boolean))

  if (optimisticMessages.value.length > 0) {
    optimisticMessages.value = optimisticMessages.value.filter(opt => {
      const optClean = normalizeUserPrompt(opt.content)
      const optText = (opt.content || '').trim()
      const baseline = optimisticBaselineCount.get(opt.id) ?? 0
      if (countUserPromptMatches(history, optText) > baseline) {
        optimisticBaselineCount.delete(opt.id)
        return false
      }
      if ((optClean && serverQueuedPrompts.has(optClean)) || (optText && serverQueuedPrompts.has(optText))) {
        optimisticBaselineCount.delete(opt.id)
        return false
      }
      return true
    })
  }

  if (optimisticQueuedPrompts.value.length > 0) {
    const hasPendingQueueAck = Array.from(pendingNativePromptActions.values()).some(
      p => p.taskId === serverTask.id && Boolean(p.queueId)
    ) || serverTask.actionPending === 'prompt'
    optimisticQueuedPrompts.value = optimisticQueuedPrompts.value.filter(opt => {
      const optText = (opt.prompt || '').trim()
      const baseline = optimisticBaselineCount.get(opt.id) ?? 0
      if (countUserPromptMatches(history, optText) > baseline) {
        optimisticBaselineCount.delete(opt.id)
        return false
      }
      if (serverQueuedIds.has(opt.id) || (optText && serverQueuedPrompts.has(optText))) {
        if (hasPendingQueueAck) {
          return true
        }
        optimisticBaselineCount.delete(opt.id)
        return false
      }
      return true
    })
  }

  const lastHist = history.length > 0 ? history[history.length - 1] : null
  const hasPendingAction = ['prompt', 'correct', 'chat', 'resume', 'approve_gate', 'approve_readonly'].includes(serverTask.actionPending || '') ||
    Array.from(pendingNativePromptActions.values()).some(p => p.taskId === serverTask.id)
  const assistantHasAnswered = lastHist && lastHist.role === 'assistant' &&
    (Boolean(lastHist.content) || (Array.isArray(lastHist.parts) && lastHist.parts.length > 0) || serverTask.status !== 'RUNNING')
  const endedAfterRun = wasRunning && (serverTask.status || '').toUpperCase() !== 'RUNNING'
  if (optimisticMessages.value.length === 0 && !hasPendingAction && serverQueued.length === 0 &&
    (assistantHasAnswered || endedAfterRun || (!actionSubmitting.value && (serverTask.status === 'FAILED' || serverTask.status === 'PAUSED' || serverTask.status === 'CANCELLED')))) {
    isAwaitingAssistant.value = false
  }
}

let lastBuiltBaseMessages: ChatMessage[] = []

const chatMessages = computed<ChatMessage[]>(() => {
  const base = buildChatMessagesFromTask(task.value, lastBuiltBaseMessages)
  lastBuiltBaseMessages = base

  // 提取当前 Queued 队列中正在排队的 prompt 集合
  const queuedPromptsSet = new Set<string>()
  for (const qp of displayQueuedPrompts.value) {
    const qText = (qp.prompt || '').trim()
    if (qText) {
      queuedPromptsSet.add(qText)
      const qClean = normalizeUserPrompt(qText)
      if (qClean) queuedPromptsSet.add(qClean)
    }
  }

  // 过滤掉已经在 base 中确认上屏的 optimistic 消息，以及当前处于排队中的消息 (排队消息必须仅由 QueuedPromptCard 展示)
  const unconfirmed = optimisticMessages.value.filter(opt => {
    const optText = (opt.content || '').trim()
    const optClean = normalizeUserPrompt(optText)
    const baseline = optimisticBaselineCount.get(opt.id) ?? 0
    if (countUserPromptMatches(base, optText) > baseline) {
      return false
    }

    // 核心互斥保护：若该指令当前正在排队待办中 (displayQueuedPrompts)，绝不能作为普通对话气泡在对话流重现！
    if ((optClean && queuedPromptsSet.has(optClean)) || (optText && queuedPromptsSet.has(optText))) {
      return false
    }

    return true
  })

  // 将尚未在服务端确认的乐观消息追加到末尾
  const combined = unconfirmed.length > 0 ? [...base, ...unconfirmed] : [...base]

  // 关键体验优化 (对齐 OpenAI Codex / Antigravity 原生交互):
  // 只要处于以下任一活跃状态:
  // 1) 正在网络提交中 (actionSubmitting)
  // 2) 用户刚刚发送了指令正在等待模型输出 (isAwaitingAssistant)
  // 3) 任务在后台处于活跃排障状态 (task.status === 'RUNNING')
  // 只要末尾最后一条是用户消息，且尚未产生 assistant 消息卡片，必须零秒立即呈现一个 Working / Thinking 提示，绝不能白屏干等几秒！
  const isAwaitingReply = actionSubmitting.value || isAwaitingAssistant.value || task.value?.status === 'RUNNING'
  if (isAwaitingReply && combined.length > 0) {
    const lastMsg = combined[combined.length - 1]
    if (lastMsg && lastMsg.role === 'user') {
      const defaultStage = task.value?.engine === 'codex' ? 'Working' : 'Thinking'
      combined.push({
        id: 'msg-optimistic-working',
        role: 'assistant',
        content: '',
        parts: [],
        isWorking: true,
        stageDesc: task.value?.currentStage || defaultStage,
        timestamp: new Date().toISOString()
      })
    }
  }

  return combined
})

// 历史日志分页加载：默认展示最近 15 条消息，首屏秒开，支持上滑触顶或点击加载更早历史
const displayedMessageCount = ref(15)

const hasEarlierMessages = computed(() => chatMessages.value.length > displayedMessageCount.value || Boolean(task.value?.nativeHistoryCursor))
const earlierMessagesRemaining = computed(() => Math.max(0, chatMessages.value.length - displayedMessageCount.value))

const visibleMessages = computed<ChatMessage[]>(() => {
  const all = chatMessages.value
  if (all.length <= displayedMessageCount.value) {
    return all
  }
  return all.slice(all.length - displayedMessageCount.value)
})

// 会话内容加载状态：若没有完整上屏的消息且正在异步加载/重试拉取，展示优雅骨架屏
const isContentLoading = computed(() => {
  if (visibleMessages.value.length > 0 || displayQueuedPrompts.value.length > 0) {
    return false
  }
  const hasLoadedHistory = Boolean(task.value?.chatHistory && task.value.chatHistory.length > 0)
  if (hasLoadedHistory) {
    return false
  }
  if (loading.value || fetchRetryCount.value > 0 || emptyHistoryRetryCount.value > 0 || !task.value) {
    return true
  }
  if (nativeMirror.value && !task.value.nativeHistoryReady && !historySyncTimedOut.value) {
    return true
  }
  return false
})

watch([isContentLoading, () => visibleMessages.value.length], ([contentLoading, msgCount]) => {
  if (!contentLoading && msgCount > 0 && !isInitialScrolled.value) {
    pinInitialScrollToBottom()
  }
}, { immediate: true, flush: 'post' })

let isLoadingEarlier = false
let lastEarlierLoadTime = 0
function loadEarlierMessages(batch = 15) {
  const now = Date.now()
  if (!hasEarlierMessages.value || isLoadingEarlier || now - lastEarlierLoadTime < 800) return
  if (earlierMessagesRemaining.value === 0 && task.value?.nativeHistoryCursor) {
    if (actionSubmitting.value || nativeReceipt || task.value.actionPending) return
    const scrollEl = chatScrollRef.value
    const height = scrollEl?.scrollHeight || 0
    const top = scrollEl?.scrollTop || 0
    dispatchNativeAction('history_page', { cursor: task.value.nativeHistoryCursor }, () => {
      displayedMessageCount.value += batch
      nextTick(() => {
        if (scrollEl) scrollEl.scrollTop = top + Math.max(0, scrollEl.scrollHeight - height)
      })
    })
    return
  }
  isLoadingEarlier = true
  lastEarlierLoadTime = now
  const scrollEl = chatScrollRef.value
  const oldScrollHeight = scrollEl ? scrollEl.scrollHeight : 0
  const oldScrollTop = scrollEl ? scrollEl.scrollTop : 0

  displayedMessageCount.value += batch

  nextTick(() => {
    if (scrollEl) {
      const newScrollHeight = scrollEl.scrollHeight
      const heightDiff = newScrollHeight - oldScrollHeight
      if (heightDiff > 0) {
        scrollEl.scrollTop = oldScrollTop + heightDiff
      }
    }
    setTimeout(() => {
      isLoadingEarlier = false
    }, 400)
  })
}

const selectedRoundDiff = ref<string | null>(null)

const activeDiffSummary = computed(() => {
  if (task.value?.diffSummary && task.value.diffSummary.trim()) {
    return task.value.diffSummary
  }
  for (let i = chatMessages.value.length - 1; i >= 0; i--) {
    const m = chatMessages.value[i]
    if (m.diffSummary && m.diffSummary.trim()) {
      return m.diffSummary
    }
  }
  return ''
})

const modalDiffSummary = computed(() => {
  if (selectedRoundDiff.value !== null) {
    return selectedRoundDiff.value
  }
  return activeDiffSummary.value
})

const diffStats = computed(() => {
  const fromSummary = parseDiffStats(activeDiffSummary.value)
  if (fromSummary.files > 0) return fromSummary
  for (let i = chatMessages.value.length - 1; i >= 0; i--) {
    const m = chatMessages.value[i]
    if (m.diffStats && m.diffStats.files > 0) {
      return m.diffStats
    }
  }
  return fromSummary
})

const diffBlocks = computed<DiffFileBlock[]>(() => {
  if (!showDiffModal.value) return []
  return parseDiffBlocks(activeDiffSummary.value)
})

const filteredDiffBlocks = computed<DiffFileBlock[]>(() => {
  if (!selectedDiffFile.value) return diffBlocks.value
  return diffBlocks.value.filter(b => b.filename === selectedDiffFile.value)
})

function openSpecificFileDiff(filename: string) {
  selectedDiffFile.value = filename
  showDiffModal.value = true
}



  

const expandedToolGroups = reactive<Record<string, boolean>>({})









const expandedTools = reactive<Record<string, boolean>>({})















function formatTaskStatus(status?: string): string {
  if (!status) return ''
  if (task.value?.isArchived) return t('detail.statusArchived')
  switch (status.toUpperCase()) {
    case 'RUNNING':
      return t('detail.statusRunning')
    case 'TESTING':
      return t('detail.statusTesting')
    case 'MR_CREATED':
      return t('detail.statusDraftMr')
    case 'RESOLVED':
    case 'COMPLETED':
      return t('detail.statusCompleted')
    case 'FAILED':
      return t('detail.statusFailed')
    case 'PAUSED':
    case 'INTERRUPTED':
      return t('detail.statusPaused')
    default:
      return status
  }
}





function formatSyncTime(d?: Date): string {
  if (!d) return t('common.justNow')
  const now = new Date()
  const diffSec = Math.floor((now.getTime() - d.getTime()) / 1000)
  if (diffSec < 5) return t('common.justNow')
  if (diffSec < 60) return t('common.secondsAgo', { n: diffSec })
  const diffMin = Math.floor(diffSec / 60)
  if (diffMin < 60) return t('common.minutesAgo', { n: diffMin })
  return `${d.getHours().toString().padStart(2, '0')}:${d.getMinutes().toString().padStart(2, '0')}`
}



function triggerDetailFileInput() {
  detailFileInputRef.value?.click()
}

function onDetailFilesSelected(e: Event) {
  const input = e.target as HTMLInputElement
  if (!input.files || input.files.length === 0) return

  Array.from(input.files).forEach(file => {
    const isImage = file.type.startsWith('image/')
    const item: AttachedFile = reactive({
      id: `att_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
      name: file.name,
      size: file.size,
      type: file.type,
      status: isImage ? 'uploading' : 'done'
    })

    if (isImage) {
      detailFiles.value.push(item)
      uploadAgentAsset(file, taskId.value || '')
        .then((res) => {
          item.key = res.key
          item.previewUrl = res.previewUrl
          item.url = res.url || res.previewUrl
          item.status = 'done'
          toast.success(t('composer.imageUploaded', { name: file.name }))
        })
        .catch((err: any) => {
          console.error('上传图片失败:', err)
          item.status = 'error'
          item.errorMessage = err?.message || t('common.networkError')
          toast.error(t('composer.imageUploadFailed', { name: file.name, err: err?.message || t('common.networkError') }))
        })
    } else {
      const reader = new FileReader()
      reader.onload = (re) => {
        item.content = (re.target?.result as string)?.slice(0, 4000)
        detailFiles.value.push(item)
      }
      reader.readAsText(file)
    }
  })

  input.value = ''
  toast.success(t('composer.attachmentAdded'))
}

function removeDetailFile(index: number) {
  const target = detailFiles.value[index]
  if (target?.previewUrl && target.previewUrl.startsWith('blob:')) {
    try {
      URL.revokeObjectURL(target.previewUrl)
    } catch {}
  }
  detailFiles.value.splice(index, 1)
}

async function fetchTask() {
  if (!agentAuth.authenticated) {
    loading.value = false
    return
  }
  const reqTaskId = taskId.value
  const deviceId = detailDeviceId.value || undefined
  if (!reqTaskId) return
  const fetchKey = `${reqTaskId}::${deviceId || ''}`
  if (activeFetchPromise && activeFetchKey === fetchKey) {
    return activeFetchPromise
  }

  const fetchToken = ++activeFetchToken
  const run = (async () => {
  const reqSeq = ++currentFetchSeq
  let keepLoading = false
  try {
    // 优先调用单任务轻量详情接口 (毫秒级响应，零缓存，杜绝拉取全量 91 个任务的大 JSON 导致手机主线程卡顿)
    let found: AgentTask | null = null
    try {
      found = await getAgentTaskDetail(reqTaskId, deviceId)
    } catch {
      // 降级兜底：单任务接口若未命中，走普通列表兜底查询 (严禁传 refresh=true 避免触发全设备重扫)
      const res = await getAgentTasks(false, deviceId)
      found = (res.tasks || []).find(t => t.id === reqTaskId) || null
    }

    // 校验请求序号与当前会话 ID，防止迟到的旧请求覆盖新会话
    if (reqSeq !== currentFetchSeq || reqTaskId !== taskId.value) {
      keepLoading = loading.value
      return
    }

    if (found && found.id) {
      if (!acceptTaskSnapshot(found)) return
      const guardedFound = applyOutgoingStatusGuard(found)
      const prevStatus = (task.value?.status || '').toUpperCase()
      const statusChanged = prevStatus !== (guardedFound.status || '').toUpperCase()
      task.value = guardedFound
      saveDetailCache(guardedFound, isFirstDetailLoad.value || statusChanged)
      fetchRetryCount.value = 0
      if (fetchRetryTimer) {
        clearTimeout(fetchRetryTimer)
        fetchRetryTimer = null
      }
      lastSyncTime.value = new Date()
      isClientOnline.value = true
      checkActionStatusFromTask(guardedFound)

      // 已读状态由 task watcher 统一同步，避免此处重复同步读写 localStorage
      if (found.title) {
        document.title = `${found.title} · Airhelm`
      }
      if (found.engine) {
        currentEngine.value = found.engine
      }
      if (found.model) {
        preferredModelsMap.value[found.engine || currentEngine.value] = found.model
      }
      syncOptimisticStateFromTask(found, prevStatus === 'RUNNING')
      // 原生会话首次加载保护：若本地日志尚未推送上屏，静默重试拉取完整历史 (独立计数，最多 3 次，杜绝无限重试)
      const isNative = isNativeAgentTask(found)
      if (isNative && (!found.chatHistory || found.chatHistory.length === 0) && !found.nativeHistoryReady && emptyHistoryRetryCount.value < 3) {
        emptyHistoryRetryCount.value++
        keepLoading = true
        loading.value = true
        if (fetchRetryTimer) clearTimeout(fetchRetryTimer)
        fetchRetryTimer = setTimeout(fetchTask, 800)
        return
      }
      loading.value = false

      // 首屏加载强制置底 (force=true)，已置底后仅在底部有新增内容时温和跟随，杜绝二次强行跳屏
      if (!isInitialScrolled.value && visibleMessages.value.length > 0) {
        pinInitialScrollToBottom()
      } else {
        isFirstDetailLoad.value = false
        if (!isUserScrolledUp.value && !isUserTouching.value) {
          scheduleScrollToBottom()
        }
      }
    } else {
      if (!task.value) {
        if (fetchRetryCount.value < 4) {
          fetchRetryCount.value++
          keepLoading = true
          loading.value = true
          if (fetchRetryTimer) clearTimeout(fetchRetryTimer)
          fetchRetryTimer = setTimeout(fetchTask, 400)
          return
        }
      }
    }
  } catch (err: any) {
    console.error('拉取任务详情失败:', err)
  } finally {
    if (activeFetchToken === fetchToken) {
      activeFetchPromise = null
      activeFetchKey = ''
    }
    if (!keepLoading) {
      loading.value = false
    }
  }
  })()
  activeFetchKey = fetchKey
  activeFetchPromise = run
  return run
}

const hasInputContent = computed(() => {
  return Boolean(userPrompt.value.trim() || detailFiles.value.length > 0)
})

const isTaskRunning = computed(() => {
  return (task.value?.status || '').toUpperCase() === 'RUNNING'
})

const actionBtnTitle = computed(() => {
  if (actionSubmitting.value) return t('composer.submitting')
  if (isTaskRunning.value && !hasInputContent.value) return t('composer.stopDetailDesc')
  if (isTaskRunning.value && hasInputContent.value) return t('composer.queueDetailDesc')
  if (hasInputContent.value) return t('composer.sendDetailDesc')
  return t('composer.enterDetailDesc')
})

function handleActionBtnClick() {
  if (actionSubmitting.value) return
  if (isTaskRunning.value && !hasInputContent.value) {
    doPause()
  } else if (hasInputContent.value) {
    handleSend(false)
  }
}

function handleUrgentSend() {
  handleSend(true)
}

function clearInputAfterSend() {
  userPrompt.value = ''
  if (taskId.value) {
    clearDetailDraft(taskId.value)
  }
  detailFiles.value = []
  isInputFocused.value = false
  inputRef.value?.blur()
  if (inputRef.value) {
    inputRef.value.style.height = 'auto'
  }
}

async function handleSend(isUrgent = false) {
  let text = userPrompt.value.trim()
  if (!text && detailFiles.value.length === 0) return
  if (!task.value) {
    toast.info(t('detail.connectingSession'))
    await fetchTask()
    if (!task.value) {
      toast.warning(t('detail.sessionNotReady'))
      return
    }
  }
  if (actionSubmitting.value) {
    toast.warning(t('detail.prevSubmitting'))
    return
  }

  if (nativeMirror.value) {
    if (!nativeCanSend.value) {
      toast.warning(nativeControlHint.value || t('detail.nativeNotSendable'))
      return
    }
    if (isUrgent && !task.value.nativeCapabilities?.steer && task.value.nativeControl !== 'codex') return
    // 等待附件上传完成与错误拦截
    if (detailFiles.value.length > 0) {
      const hasUploading = detailFiles.value.some(f => f.status === 'uploading')
      if (hasUploading) {
        toast.info(t('composer.uploadingWait'))
        const start = Date.now()
        while (detailFiles.value.some(f => f.status === 'uploading') && Date.now() - start < 5000) {
          await new Promise(r => setTimeout(r, 200))
        }
      }
      const hasError = detailFiles.value.find(f => f.status === 'error')
      if (hasError) {
        toast.warning(t('composer.attachmentUploadError', { name: hasError.name }))
        return
      }
    }
    const oversizedNative = detailFiles.value.find(f => f.size > 2 * 1024 * 1024)
    if (oversizedNative) {
      toast.warning(t('composer.attachmentOversized', { name: oversizedNative.name }))
      return
    }

    const savedText = userPrompt.value
    const savedFiles = [...detailFiles.value]
    const attachmentsPayload = savedFiles.map(f => ({
      name: f.name,
      size: f.size,
      type: f.type,
      previewUrl: f.previewUrl,
      key: f.key,
      url: f.url || f.previewUrl,
      content: f.content
    }))

    const draft = text || (attachmentsPayload.length > 0 ? t('composer.analyzeImagesDefault') : '')
    if (!draft && attachmentsPayload.length === 0) return

    const chosenModel = getSelectedModelForEngine(currentEngine.value)
    const isBusy = (
      task.value?.status === 'RUNNING' ||
      isTaskRunning.value ||
      displayQueuedPrompts.value.length > 0 ||
      optimisticMessages.value.length > 0 ||
      isAwaitingAssistant.value ||
      task.value?.actionPending === 'prompt'
    ) && !isUrgent
    const queueId = `q-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    const optId = `opt-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    const prevMatchCount = countUserPromptMatches(task.value?.chatHistory || [], draft)
    const taskEnv = ((task.value as any)?.env as string) || undefined

    // 1. 立即清空输入区并 0ms 乐观上屏
    clearInputAfterSend()

    if (isBusy) {
      optimisticBaselineCount.set(queueId, prevMatchCount)
      optimisticQueuedPrompts.value.push({
        id: queueId,
        prompt: draft,
        model: chosenModel,
        env: taskEnv,
        effort: currentEffort.value,
        attachments: attachmentsPayload,
        engine: currentEngine.value,
        createdAt: new Date().toISOString()
      })
    } else {
      optimisticBaselineCount.set(optId, prevMatchCount)
      optimisticMessages.value.push({
        id: optId,
        role: 'user',
        content: draft,
        attachments: attachmentsPayload,
        timestamp: new Date().toISOString()
      })
      isAwaitingAssistant.value = true
    }

    if (task.value) {
      task.value.isArchived = false
      task.value.updatedAt = new Date().toISOString()
      if (!isBusy) {
        task.value.status = 'RUNNING'
      }
      syncDetailToTasksCache(task.value)
    }
    isUserScrolledUp.value = false
    showScrollBottom.value = false
    scrollToBottom(true, true)

    const submitted = await dispatchNativeAction(isUrgent ? 'steer' : 'prompt', {
      prompt: draft,
      attachments: attachmentsPayload,
      model: chosenModel,
      env: taskEnv,
      effort: currentEffort.value,
      queueId: isBusy ? queueId : undefined
    }, undefined, {
      optId: isBusy ? undefined : optId,
      queueId: isBusy ? queueId : undefined,
      savedText,
      savedFiles
    })
    if (!submitted) {
      if (isBusy) {
        optimisticQueuedPrompts.value = optimisticQueuedPrompts.value.filter(item => item.id !== queueId)
        optimisticBaselineCount.delete(queueId)
      } else {
        optimisticMessages.value = optimisticMessages.value.filter(m => m.id !== optId)
        optimisticBaselineCount.delete(optId)
        if (optimisticMessages.value.length === 0) {
          isAwaitingAssistant.value = false
        }
      }
      userPrompt.value = savedText
      detailFiles.value = savedFiles
    }
    return
  }

  // 等待附件上传完成与错误拦截
  if (detailFiles.value.length > 0) {
    const hasUploading = detailFiles.value.some(f => f.status === 'uploading')
    if (hasUploading) {
      toast.info(t('composer.uploadingWait'))
      const start = Date.now()
      while (detailFiles.value.some(f => f.status === 'uploading') && Date.now() - start < 5000) {
        await new Promise(r => setTimeout(r, 200))
      }
    }
    const hasError = detailFiles.value.find(f => f.status === 'error')
    if (hasError) {
      toast.warning(t('composer.attachmentUploadError', { name: hasError.name }))
      return
    }
  }

  // 附件大小检查与组装
  const oversized = detailFiles.value.find(f => f.size > 2 * 1024 * 1024)
  if (oversized) {
    toast.warning(t('composer.attachmentOversized', { name: oversized.name }))
    return
  }

  const attachmentsPayload = detailFiles.value.map(f => ({
    name: f.name,
    size: f.size,
    type: f.type,
    previewUrl: f.previewUrl,
    key: f.key,
    url: f.url || f.previewUrl,
    content: f.content
  }))

  const savedText = text
  const savedFiles = [...detailFiles.value]

  // 仅对带有文本内容的日志注入提示词，图片已通过 attachments 结构化传递，不再在正文中拼接重复的 [附件图片/截图: ...]
  const logFiles = detailFiles.value.filter(f => f.content)
  if (logFiles.length > 0) {
    const attachDesc = logFiles.map(f => `[附件日志: ${f.name}]\n${f.content}`).join('\n\n')
    text = text ? `${text}\n\n${attachDesc}` : t('composer.analyzeLogsDefault', { logs: attachDesc })
  } else if (!text && detailFiles.value.length > 0) {
    text = t('composer.analyzeLogsEmpty')
  }

  // 1. 立即清空输入区与附件列表，收起展开的卡片恢复紧凑单行药丸状态
  clearInputAfterSend()

  // 2. 0毫秒无感知乐观上屏：根据当前任务状态，区分是排队 (Queued 卡片) 还是立即首发/紧急插话 (常规对话气泡)
  const isBusy = isTaskRunning.value ||
    (displayQueuedPrompts.value && displayQueuedPrompts.value.length > 0) ||
    optimisticMessages.value.length > 0 ||
    isAwaitingAssistant.value ||
    actionSubmitting.value
  const shouldQueue = isBusy && !isUrgent

  const optId = `opt-${Date.now()}`
  const queueId = `q-${Date.now()}`
  const prevMatchCount = countUserPromptMatches(task.value?.chatHistory || [], text)

  if (shouldQueue) {
    optimisticBaselineCount.set(queueId, prevMatchCount)
    optimisticQueuedPrompts.value.push({
      id: queueId,
      prompt: text,
      repo: task.value?.repoName,
      attachments: savedFiles.map(f => ({
        name: f.name,
        size: f.size,
        type: f.type,
        previewUrl: f.previewUrl,
        key: f.key,
        url: f.url || f.previewUrl,
        content: f.content
      })),
      createdAt: new Date().toISOString()
    })
  } else {
    optimisticBaselineCount.set(optId, prevMatchCount)
    optimisticMessages.value.push({
      id: optId,
      role: 'user',
      content: text,
      attachments: savedFiles.map(f => ({
        name: f.name,
        size: f.size,
        type: f.type,
        previewUrl: f.previewUrl,
        key: f.key,
        url: f.url || f.previewUrl,
        content: f.content
      })),
      timestamp: new Date().toISOString()
    })
    isAwaitingAssistant.value = true
  }

  if (task.value) {
    task.value.isArchived = false
    task.value.updatedAt = new Date().toISOString()
    if (!shouldQueue) {
      task.value.status = 'RUNNING'
    }
    syncDetailToTasksCache(task.value)
  }

  isUserScrolledUp.value = false
  showScrollBottom.value = false
  scrollToBottom(true, true)

  actionSubmitting.value = true
  try {
    const chosenModel = getSelectedModelForEngine(currentEngine.value)
    await sendTaskAction(task.value.id, 'correct', {
      prompt: text,
      queueId: shouldQueue ? queueId : undefined,
      repo: task.value.repoName,
      agent: currentEngine.value,
      model: chosenModel,
      env: ((task.value as any)?.env as string) || undefined,
      attachments: attachmentsPayload,
      urgent: isUrgent,
      steer: isUrgent
    })
    // 发送成功后立即轻量刷新，确保任务状态与服务端对齐
    fetchTask()
  } catch (err: any) {
    // 派发失败时回滚乐观数据
    if (shouldQueue) {
      optimisticQueuedPrompts.value = optimisticQueuedPrompts.value.filter(q => q.id !== queueId)
      optimisticBaselineCount.delete(queueId)
    } else {
      optimisticMessages.value = optimisticMessages.value.filter(m => m.id !== optId)
      optimisticBaselineCount.delete(optId)
      if (optimisticMessages.value.length === 0) {
        isAwaitingAssistant.value = false
      }
    }
    userPrompt.value = savedText
    detailFiles.value = savedFiles
    if (actionReceipt.value) {
      actionReceipt.value.status = 'failed'
      actionReceipt.value.title = t('detail.receiptSendFailTitle')
      actionReceipt.value.detail = err.message || t('detail.receiptNetErr')
    }
    toast.error(err.message || t('detail.receiptSendFailed'))
  } finally {
    actionSubmitting.value = false
  }
}

async function cancelQueuedPrompt(promptId: string): Promise<boolean> {
  if (!task.value || actionSubmitting.value) return false
  const prevQueued = task.value.queuedPrompts ? [...task.value.queuedPrompts] : []
  const prevOpts = [...optimisticQueuedPrompts.value]
  optimisticQueuedPrompts.value = optimisticQueuedPrompts.value.filter(q => q.id !== promptId)
  if (task.value.queuedPrompts) {
    task.value.queuedPrompts = task.value.queuedPrompts.filter(q => q.id !== promptId)
  }
  if (nativeMirror.value) {
    const accepted = await dispatchNativeAction('cancel_queue', { promptId })
    if (!accepted && task.value) {
      task.value.queuedPrompts = prevQueued
      optimisticQueuedPrompts.value = prevOpts
    }
    return accepted
  }
  actionSubmitting.value = true
  setActionReceipt('cancel', t('detail.receiptCancelling'), t('detail.receiptCancellingShort'))
  try {
    const res = await sendTaskAction(task.value.id, 'cancel_queue', { promptId })
    updateActionReceiptAck(res.actionId, t('detail.receiptCancelled'), t('detail.receiptCancelledShort'))
    toast.success(t('detail.receiptCancelled'))
    return true
  } catch (err: any) {
    if (task.value) {
      task.value.queuedPrompts = prevQueued
    }
    optimisticQueuedPrompts.value = prevOpts
    toast.error(t('detail.receiptCancelFailed', { err: err.message || t('common.networkError') }))
    fetchTask()
    return false
  } finally {
    actionSubmitting.value = false
  }
}

async function recallQueuedPrompt(qp: QueuedPromptItem): Promise<boolean> {
  if (!qp || !qp.id) return false
  return cancelQueuedPrompt(qp.id)
}

async function editQueuedPrompt(qp: QueuedPromptItem) {
  if (!qp) return
  const restoredPrompt = qp.prompt || ''
  const restoredFiles = Array.isArray(qp.attachments) ? qp.attachments.map((att: any, idx: number) => {
      const url = resolveAssetUrl(att) || att.url || att.previewUrl || (att.key ? `/api/agent/assets/view?key=${encodeURIComponent(att.key)}` : '')
      return {
        id: att.id || att.key || `att-${Date.now()}-${idx}`,
        name: att.name || t('chat.attachmentFallback'),
        size: att.size || 0,
        type: att.type || 'image/png',
        status: 'done' as const,
        previewUrl: url,
        url: url,
        key: att.key,
        content: att.content
      }
    }) : []
  if (!await recallQueuedPrompt(qp)) {
    toast.error(t('detail.receiptEditCancelFailed'))
    return
  }
  userPrompt.value = restoredPrompt
  detailFiles.value = restoredFiles
  isInputFocused.value = true
  nextTick(() => {
    inputRef.value?.focus()
  })
}

// 队列卡片上点击 [⚡ 立即发送]：中断当前旧步骤并以此排队指令推进 (显式从排队转为立即插话)
async function sendQueuedPromptNow(qp: QueuedPromptItem) {
  if (!task.value || actionSubmitting.value) return
  if (nativeMirror.value) {
    if (task.value.nativeCapabilities && !task.value.nativeCapabilities.startQueue) {
      toast.error(task.value.nativeCapabilities.reason || t('detail.receiptNoQueueRun'))
      return false
    }
    return dispatchNativeAction('start_queue', { promptId: qp.id })
  }

  // 1. 从乐观队列和服务端队列中移除
  const prevOpts = [...optimisticQueuedPrompts.value]
  const prevQueued = task.value.queuedPrompts ? [...task.value.queuedPrompts] : []
  optimisticQueuedPrompts.value = optimisticQueuedPrompts.value.filter(q => q.id !== qp.id && q.prompt !== qp.prompt)
  if (task.value.queuedPrompts) {
    task.value.queuedPrompts = task.value.queuedPrompts.filter(q => q.id !== qp.id && q.prompt !== qp.prompt)
  }

  // 2. 乐观推入用户对话气泡上屏
  const optMsgId = `opt-${Date.now()}`
  optimisticMessages.value.push({
    id: optMsgId,
    role: 'user',
    content: qp.prompt,
    attachments: qp.attachments,
    timestamp: new Date().toISOString()
  })
  isAwaitingAssistant.value = true
  scrollToBottom(true, true)

  actionSubmitting.value = true
  try {
    const chosenModel = getSelectedModelForEngine(currentEngine.value)
    await sendTaskAction(task.value.id, 'correct', {
      prompt: qp.prompt,
      repo: task.value.repoName,
      agent: currentEngine.value,
      model: chosenModel,
      attachments: qp.attachments,
      urgent: true,
      steer: true
    })

    // 同时通知后端移除原排队记录
    if (qp.id && !qp.id.startsWith('opt-')) {
      sendTaskAction(task.value.id, 'cancel_queue', { promptId: qp.id }).catch(() => {})
    }
  } catch (err: any) {
    optimisticMessages.value = optimisticMessages.value.filter(m => m.id !== optMsgId)
    isAwaitingAssistant.value = false
    optimisticQueuedPrompts.value = prevOpts
    if (task.value) {
      task.value.queuedPrompts = prevQueued
    }
    toast.error(t('detail.receiptRunFailed', { err: err.message || t('common.networkError') }))
  } finally {
    actionSubmitting.value = false
  }
}

async function doPause() {
  if (!task.value || actionSubmitting.value) return
  if (nativeMirror.value) {
    if (!nativeCanStop.value) return undefined
    const stopped = await dispatchNativeAction('pause')
    if (stopped) {
      isAwaitingAssistant.value = false
    }
    return stopped
  }
  isAwaitingAssistant.value = false
  actionSubmitting.value = true
  if (task.value) {
    task.value.currentStage = t('detail.receiptStopStage')
  }
  setActionReceipt('pause', t('detail.receiptStopping'), t('detail.receiptStoppingShort'))
  try {
    const res = await sendTaskAction(task.value.id, 'pause')
    updateActionReceiptAck(res.actionId, t('detail.receiptStopDispatched'), t('detail.receiptStopDispatchedShort'))
    toast.success(t('detail.receiptStopSent'))
  } catch (err: any) {
    if (actionReceipt.value) {
      actionReceipt.value.status = 'failed'
      actionReceipt.value.title = t('detail.receiptStopFailed')
      actionReceipt.value.detail = err.message || t('detail.receiptStopErrDetail')
    }
    toast.error(err.message || t('detail.receiptStopFailed'))
  } finally {
    actionSubmitting.value = false
  }
}

async function doResume(customPrompt?: string) {
  if (!task.value || actionSubmitting.value) return
  if (nativeMirror.value) return customPrompt && nativeCanSend.value ? dispatchNativeAction('prompt', { prompt: customPrompt }) : undefined
  actionSubmitting.value = true
  setActionReceipt('resume', t('detail.receiptResuming'), t('detail.receiptResumingShort'))
  try {
    const payload = customPrompt ? { prompt: customPrompt } : undefined
    const res = await sendTaskAction(task.value.id, 'resume', payload)
    updateActionReceiptAck(res.actionId, t('detail.receiptResumeDispatched'), t('detail.receiptResumeDispatchedShort'))
    task.value.status = 'RUNNING'
    task.value.currentStage = t('detail.receiptResumeStage')
    toast.success(t('detail.receiptResumed'))
    fetchTask()
  } catch (err: any) {
    if (actionReceipt.value) {
      actionReceipt.value.status = 'failed'
      actionReceipt.value.title = t('detail.receiptResumeFailed')
      actionReceipt.value.detail = err.message || t('detail.receiptStopErrDetail')
    }
    toast.error(err.message || t('detail.receiptResumeFailedToast'))
  } finally {
    actionSubmitting.value = false
  }
}

function autoResizeTextarea() {
  const el = inputRef.value
  if (!el) return
  if (!isInputFocused.value && !hasInputContent.value) {
    el.style.height = '24px'
    return
  }
  el.style.height = 'auto'
  el.style.height = Math.min(Math.max(el.scrollHeight, 60), 140) + 'px'
}

function onInputFocus() {
  isInputFocused.value = true
  nextTick(() => {
    autoResizeTextarea()
  })
}

function onInputBlur(e?: FocusEvent) {
  if (showEngineSheet.value) return
  const relatedTarget = e?.relatedTarget as HTMLElement | null
  if (relatedTarget && inputBarRef.value?.contains(relatedTarget)) {
    return
  }
  setTimeout(() => {
    if (showEngineSheet.value) return
    if (!userPrompt.value.trim() && detailFiles.value.length === 0) {
      isInputFocused.value = false
      if (inputRef.value) {
        inputRef.value.style.height = '24px'
      }
    }
  }, 180)
}

function handleEnterKey(e: KeyboardEvent) {
  if (e.shiftKey) return
  if (window.innerWidth > 768) {
    e.preventDefault()
    handleSend(false)
  }
}

function insertQuickPrompt() {
  if (!userPrompt.value) {
    userPrompt.value = t('composer.debugPrefill')
  } else {
    userPrompt.value += ' '
  }
  nextTick(() => {
    inputRef.value?.focus()
  })
}

function openRenameModal() {
  showActionMenu.value = false
  renameTitleInput.value = task.value?.title || ''
  showRenameModal.value = true
}

async function executeRename() {
  const newTitle = renameTitleInput.value.trim()
  if (!newTitle || !taskId.value || renaming.value) return
  renaming.value = true
  try {
    await sendTaskAction(taskId.value, 'rename', { title: newTitle })
    if (task.value) {
      task.value.title = newTitle
      syncDetailToTasksCache(task.value)
    }
    toast.success(t('detail.renameSuccess'))
    showRenameModal.value = false
  } catch (err: any) {
    toast.error(err.message || t('detail.renameFailed'))
  } finally {
    renaming.value = false
  }
}

async function copyThreadId() {
  showActionMenu.value = false
  if (!taskId.value) return
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(taskId.value)
    } else {
      const input = document.createElement('input')
      input.value = taskId.value
      document.body.appendChild(input)
      input.select()
      document.execCommand('copy')
      document.body.removeChild(input)
    }
    toast.success(t('detail.threadIdCopied'))
  } catch {
    toast.info(`Thread ID: ${taskId.value}`)
  }
}

const expandedDiffFiles = ref<Record<string, boolean>>({})

function isFileExpanded(filename: string): boolean {
  if (expandedDiffFiles.value[filename] !== undefined) {
    return expandedDiffFiles.value[filename]
  }
  const blocks = diffBlocks.value
  if (blocks.length > 0 && blocks[0].filename === filename) {
    return true
  }
  return false
}

function toggleFileExpanded(filename: string) {
  const current = isFileExpanded(filename)
  expandedDiffFiles.value[filename] = !current
}

const areAllFilesExpanded = computed(() => {
  if (diffBlocks.value.length === 0) return false
  return diffBlocks.value.every(b => isFileExpanded(b.filename))
})

function toggleAllFilesExpanded() {
  const target = !areAllFilesExpanded.value
  for (const b of diffBlocks.value) {
    expandedDiffFiles.value[b.filename] = target
  }
}

function toggleDiffFullscreen() {
  isDiffFullscreen.value = !isDiffFullscreen.value
  if (isDiffFullscreen.value && diffBlocks.value.length > 0) {
    for (const b of diffBlocks.value) {
      expandedDiffFiles.value[b.filename] = true
    }
  }
}

function openChangesModal(diff?: any) {
  showActionMenu.value = false
  diffTab.value = 'modified'
  selectedRoundDiff.value = typeof diff === 'string' && diff.trim() ? diff : null
  if (diffBlocks.value.length > 0) {
    expandedDiffFiles.value[diffBlocks.value[0].filename] = true
  }
  showDiffModal.value = true
}

function openFilesTab() {
  showActionMenu.value = false
  diffTab.value = 'all'
  showDiffModal.value = true
}

function openNewChatPrompt() {
  if (task.value?.repoName) {
    router.push({ name: 'agent-tasks', query: { repo: task.value.repoName } })
  } else {
    router.push({ name: 'agent-tasks' })
  }
}

function isHunkCollapsed(key: string): boolean {
  return !!collapsedHunks.value[key]
}

function toggleHunk(key: string) {
  collapsedHunks.value[key] = !collapsedHunks.value[key]
}

function formatKCount(count: number): string {
  if (!count) return '0'
  if (count >= 1000) {
    return (count / 1000).toFixed(1).replace(/\.0$/, '') + 'K'
  }
  return String(count)
}




const isUserScrolledUp = ref(false)
const isUserTouching = ref(false)
let lastScrollTop = 0

function handleTouchStart() {
  isUserTouching.value = true
}

function handleTouchEnd() {
  isUserTouching.value = false
  if (chatScrollRef.value) {
    const { scrollTop, scrollHeight, clientHeight } = chatScrollRef.value
    isUserScrolledUp.value = scrollHeight - (scrollTop + clientHeight) > 35
  }
}

let programmaticScrollCount = 0

function runProgrammaticScroll(fn: () => void) {
  programmaticScrollCount++
  try {
    fn()
  } finally {
    requestAnimationFrame(() => {
      programmaticScrollCount = Math.max(0, programmaticScrollCount - 1)
    })
  }
}

function pinInitialScrollToBottom() {
  const el = chatScrollRef.value
  if (!el) return
  isUserScrolledUp.value = false
  showScrollBottom.value = false
  runProgrammaticScroll(() => {
    el.scrollTop = el.scrollHeight
  })
  // 同步置底并立即解除隐藏，避免等待下一帧先绘出白屏再闪现
  isInitialScrolled.value = true
  isFirstDetailLoad.value = false
  requestAnimationFrame(() => {
    const currentEl = chatScrollRef.value
    if (currentEl && !isUserScrolledUp.value && !isUserTouching.value) {
      const diff = currentEl.scrollHeight - (currentEl.scrollTop + currentEl.clientHeight)
      if (diff > 2) {
        runProgrammaticScroll(() => {
          currentEl.scrollTop = currentEl.scrollHeight
        })
      }
    }
  })
}

function scheduleScrollToBottom() {
  if (autoScrollRafId !== null) return
  if (isUserScrolledUp.value || isUserTouching.value || !chatScrollRef.value) return
  autoScrollRafId = requestAnimationFrame(() => {
    autoScrollRafId = null
    const scrollEl = chatScrollRef.value
    if (!scrollEl || !isInitialScrolled.value || isUserScrolledUp.value || isUserTouching.value) {
      return
    }
    const diff = scrollEl.scrollHeight - (scrollEl.scrollTop + scrollEl.clientHeight)
    if (diff > 2) {
      runProgrammaticScroll(() => {
        scrollEl.scrollTop = scrollEl.scrollHeight
      })
    }
  })
}

watch(messagesWrapperRef, (el) => {
  if (messagesResizeObserver) {
    messagesResizeObserver.disconnect()
    messagesResizeObserver = null
  }
  if (!el || typeof ResizeObserver === 'undefined') return
  messagesResizeObserver = new ResizeObserver(() => {
    if (!isInitialScrolled.value || isUserScrolledUp.value || isUserTouching.value) {
      return
    }
    const inSettleWindow = mountTimestamp > 0 && (Date.now() - mountTimestamp) < 2500
    if (!inSettleWindow && !isWorking.value) {
      return
    }
    scheduleScrollToBottom()
  })
  messagesResizeObserver.observe(el)
})

watch([earlierSentinelRef, chatScrollRef], ([sentinel, scrollEl]) => {
  if (earlierIntersectionObserver) {
    earlierIntersectionObserver.disconnect()
    earlierIntersectionObserver = null
  }
  if (!sentinel || !scrollEl || typeof IntersectionObserver === 'undefined') return
  earlierIntersectionObserver = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting || !isInitialScrolled.value || isContentLoading.value) continue
        loadEarlierMessages()
      }
    },
    { root: scrollEl, rootMargin: '80px 0px 0px 0px', threshold: 0 }
  )
  earlierIntersectionObserver.observe(sentinel)
})

function onChatScroll() {
  if (isInputFocused.value && !userPrompt.value.trim() && detailFiles.value.length === 0) {
    isInputFocused.value = false
    inputRef.value?.blur()
    if (inputRef.value) {
      inputRef.value.style.height = '24px'
    }
  }
  if (scrollRafId !== null) return
  scrollRafId = requestAnimationFrame(() => {
    scrollRafId = null
    if (!chatScrollRef.value || !isInitialScrolled.value || programmaticScrollCount > 0) return
    const { scrollTop, scrollHeight, clientHeight } = chatScrollRef.value
    const distanceFromBottom = scrollHeight - (scrollTop + clientHeight)

    isUserScrolledUp.value = distanceFromBottom > 35
    showScrollBottom.value = distanceFromBottom > 60
  })
}

function handleScrollToBottomClick() {
  isUserScrolledUp.value = false
  showScrollBottom.value = false
  scrollToBottom(true, true)
}

function scrollToBottom(smooth = false, force = false) {
  // 当用户主动上滑阅读，或手指正在屏幕上触摸滑动时，坚决不自动置底，把控制权 100% 交还给用户
  if ((isUserScrolledUp.value || isUserTouching.value) && !force) {
    return
  }
  nextTick(() => {
    if (chatScrollRef.value) {
      runProgrammaticScroll(() => {
        if (!chatScrollRef.value) return
        if (smooth) {
          chatScrollRef.value.scrollTo({
            top: chatScrollRef.value.scrollHeight,
            behavior: 'smooth'
          })
        } else {
          chatScrollRef.value.scrollTop = chatScrollRef.value.scrollHeight
        }
      })
      // 仅非 smooth 模式在第二帧校准高度，避免打断平滑滚动动画
      if (!smooth) {
        requestAnimationFrame(() => {
          if (chatScrollRef.value && (!isUserScrolledUp.value || force)) {
            runProgrammaticScroll(() => {
              if (chatScrollRef.value) {
                chatScrollRef.value.scrollTop = chatScrollRef.value.scrollHeight
              }
            })
          }
        })
      }
    }
  })
}

function handleChatClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null
  if (!target) return

  // 点击会话空白或气泡时，若输入框处于展开状态且无输入无附件，收起并失焦
  if (isInputFocused.value && !userPrompt.value.trim() && detailFiles.value.length === 0) {
    if (!target.closest('.chat-input-bar')) {
      isInputFocused.value = false
      inputRef.value?.blur()
      if (inputRef.value) {
        inputRef.value.style.height = '24px'
      }
    }
  }

  // 1. 代码块复制按钮事件代理
  const copyBtn = target.closest('.btn-copy-code') as HTMLElement | null
  if (copyBtn) {
    if ((window as any).__copyCodeBlock) {
      (window as any).__copyCodeBlock(copyBtn)
    }
    return
  }

  // 2. 图片卡片点击放大预览事件代理
  const imgCard = target.closest('[data-action="preview-image"]') as HTMLElement | null
  if (imgCard) {
    const src = imgCard.getAttribute('data-src') || ''
    const title = imgCard.getAttribute('data-title') || ''
    if (src && src !== '#') {
      openImagePreview(src, title)
    }
  }
}

function goBack() {
  router.push({ name: 'agent-tasks' })
}

function handleVisibilityChange() {
  if (document.visibilityState === 'visible') {
    fetchTask()
    if (!sseSource || sseSource.readyState === EventSource.CLOSED) {
      connectTaskSSE()
    }
    scheduleAdaptivePoll()
  } else {
    flushDetailCache()
  }
}

onMounted(async () => {
  window.addEventListener('visibilitychange', handleVisibilityChange);
  (window as any).__previewChatImage = (src: string, title?: string) => {
    openImagePreview(src, title)
  }

  (window as any).__copyCodeBlock = (btn: HTMLElement) => {
    try {
      const codeBlock = btn.closest('.chat-code-block')
      const codeEl = codeBlock?.querySelector('pre code')
      const text = codeEl?.textContent || ''
      if (text) {
        const onSuccess = () => {
          const original = btn.textContent || t('chat.copyBtn')
          btn.textContent = t('chat.copiedBtn')
          btn.classList.add('is-copied')
          setTimeout(() => {
            btn.textContent = original
            btn.classList.remove('is-copied')
          }, 1500)
        }
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(onSuccess).catch(() => {
            const ta = document.createElement('textarea')
            ta.value = text
            ta.style.position = 'fixed'
            ta.style.opacity = '0'
            document.body.appendChild(ta)
            ta.select()
            document.execCommand('copy')
            document.body.removeChild(ta)
            onSuccess()
          })
        } else {
          const ta = document.createElement('textarea')
          ta.value = text
          ta.style.position = 'fixed'
          ta.style.opacity = '0'
          document.body.appendChild(ta)
          ta.select()
          document.execCommand('copy')
          document.body.removeChild(ta)
          onSuccess()
        }
      }
    } catch (e) {
      console.error('Failed to copy code block', e)
    }
  }

  mountTimestamp = Date.now()
  isAwaitingAssistant.value = false
  optimisticMessages.value = []
  document.title = task.value?.title ? `${task.value.title} · Airhelm` : 'Airhelm'

  if (!isContentLoading.value && visibleMessages.value.length > 0 && !isInitialScrolled.value) {
    pinInitialScrollToBottom()
  }

  const authed = await agentAuth.ensureSession()
  if (!authed) {
    loading.value = false
    return
  }

  void startDetailSync()
})

async function onDetailPaired() {
  await startDetailSync()
}

async function startDetailSync() {
  // 1. 若本地缓存已有完整会话历史记录，立即同步置底；若尚未有聊天记录，保持 loading 展示骨架屏
  const hasHistory = !!(task.value?.chatHistory && task.value.chatHistory.length > 0)
  if (hasHistory) {
    loading.value = false
    if (!isInitialScrolled.value) {
      pinInitialScrollToBottom()
    }
  } else {
    loading.value = true
    armHistorySyncTimeout()
  }

  void syncWebPushSubscriptionIfEnabled()
  loadOrchChildrenFromCache()
  refreshOrchChildren(true)
  // 2. 异步网络刷新
  fetchTask().then(() => {
    // 普通受管任务当前直接在项目根目录执行，进入详情时从实际工作目录刷新 Diff。
    if (task.value?.id && !task.value.isExternalMirror && (task.value.worktreePath || task.value.repoPath)) {
      sendTaskAction(task.value.id, 'refresh_diff').catch(() => {})
    }
    if (!isInitialScrolled.value && (task.value?.chatHistory && task.value.chatHistory.length > 0)) {
      pinInitialScrollToBottom()
    }
  })

  connectTaskSSE()
  mountTimestamp = Date.now()
  scheduleAdaptivePoll()
}

onUnmounted(() => {
  if (messagesResizeObserver) {
    messagesResizeObserver.disconnect()
    messagesResizeObserver = null
  }
  if (earlierIntersectionObserver) {
    earlierIntersectionObserver.disconnect()
    earlierIntersectionObserver = null
  }
  if (scrollRafId !== null) {
    cancelAnimationFrame(scrollRafId)
    scrollRafId = null
  }
  if (autoScrollRafId !== null) {
    cancelAnimationFrame(autoScrollRafId)
    autoScrollRafId = null
  }
  lastBuiltBaseMessages = []
  hasConnectedSSEOnce = false
  flushDetailCache()
  isAwaitingAssistant.value = false
  optimisticMessages.value = []
  optimisticBaselineCount.clear()
  pendingNativePromptActions.clear()
  // 离开会话时再次同步最新已读基准，确保在详情页停留期间产生的任何异步刷新均被覆盖为已读
  if (taskId.value) {
    try {
      const raw = localStorage.getItem('airhelm_task_last_read_map') || '{}'
      const map = JSON.parse(raw)
      const taskUpTime = new Date(task.value?.updatedAt || task.value?.createdAt || 0).getTime()
      map[taskId.value] = Math.max(Date.now(), taskUpTime)
      localStorage.setItem('airhelm_task_last_read_map', JSON.stringify(map))
    } catch {}
  }
  window.removeEventListener('visibilitychange', handleVisibilityChange)
  try {
    delete (window as any).__previewChatImage
    delete (window as any).__copyCodeBlock
  } catch {}
  if (sseSource) {
    taskSseConnected.value = false
    taskSseReconnecting.value = false
    sseSource.close()
    sseSource = null
  }
  if (runningElapsedTimer) {
    clearInterval(runningElapsedTimer)
    runningElapsedTimer = null
  }
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
  if (fetchRetryTimer) {
    clearTimeout(fetchRetryTimer)
    fetchRetryTimer = null
  }
  if (historySyncTimeoutTimer) {
    clearTimeout(historySyncTimeoutTimer)
    historySyncTimeoutTimer = null
  }
})

watch([taskId, routeDeviceId], ([newId]) => {
  if (newId) {
    flushDetailCache()
    lastBuiltBaseMessages = []
    hasConnectedSSEOnce = false
    currentFetchSeq++
    nativeReceipt = null
    dismissActionReceipt()
    actionSubmitting.value = false
    emptyHistoryRetryCount.value = 0
    fetchRetryCount.value = 0
    isFirstDetailLoad.value = true
    isInitialScrolled.value = false
    isUserScrolledUp.value = false
    isAwaitingAssistant.value = false
    optimisticQueuedPrompts.value = []
    optimisticMessages.value = []
    optimisticBaselineCount.clear()
    pendingNativePromptActions.clear()
    task.value = resolveInitialTask(newId) // 平滑切换为新会话快照或基础占位，杜绝顶栏闪白与内容跳变
    const hasCachedHistory = Boolean(task.value?.chatHistory && task.value.chatHistory.length > 0)
    loading.value = !hasCachedHistory
    if (!hasCachedHistory) {
      armHistorySyncTimeout()
    } else if (historySyncTimeoutTimer) {
      clearTimeout(historySyncTimeoutTimer)
      historySyncTimeoutTimer = null
    }
    if (fetchRetryTimer) {
      clearTimeout(fetchRetryTimer)
      fetchRetryTimer = null
    }
    displayedMessageCount.value = 15
    void syncWebPushSubscriptionIfEnabled()
  loadOrchChildrenFromCache()
    refreshOrchChildren(true)
    connectTaskSSE()
    mountTimestamp = Date.now()
    fetchTask().then(() => {
      if (task.value?.id && !task.value.isExternalMirror && (task.value.worktreePath || task.value.repoPath)) {
        sendTaskAction(task.value.id, 'refresh_diff').catch(() => {})
      }
      scheduleAdaptivePoll()
    })
  }
})

watch(() => task.value?.status, () => {
  scheduleAdaptivePoll()
  refreshOrchChildren(false)
})

const selectedModelsMap = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {}
  engineOptions.value.forEach(eng => {
    map[eng.value] = getSelectedModelForEngine(eng.value)
  })
  return map
})


  
const isWorking = computed(() => task.value?.status === 'RUNNING')
const isStatusEffectivelyRunning = computed(() => Boolean(
  isWorking.value ||
  isAwaitingAssistant.value ||
  actionSubmitting.value ||
  optimisticMessages.value.length > 0 ||
  displayQueuedPrompts.value.length > 0 ||
  (task.value?.actionPending && ['prompt', 'correct', 'chat', 'resume', 'approve_gate', 'approve_readonly'].includes(task.value.actionPending))
))

// P0.1: 透明化运行指标（本轮实时耗时、工具步数、同仓排队、空闲超时检测）
const runningElapsedSec = ref(0)
let runningStartedAtMs = 0
let runningElapsedTimer: ReturnType<typeof setInterval> | null = null

watch(isStatusEffectivelyRunning, (running) => {
  if (running) {
    if (!runningStartedAtMs) {
      const lastMsg = chatMessages.value[chatMessages.value.length - 1]
      const ts = lastMsg?.timestamp ? new Date(lastMsg.timestamp).getTime() : 0
      const now = Date.now()
      runningStartedAtMs = ts > 0 && now - ts < 30 * 60 * 1000 && now >= ts ? ts : now
    }
    runningElapsedSec.value = Math.max(0, Math.floor((Date.now() - runningStartedAtMs) / 1000))
    if (!runningElapsedTimer) {
      runningElapsedTimer = setInterval(() => {
        runningElapsedSec.value = Math.max(0, Math.floor((Date.now() - runningStartedAtMs) / 1000))
      }, 1000)
    }
  } else {
    runningStartedAtMs = 0
    runningElapsedSec.value = 0
    if (runningElapsedTimer) {
      clearInterval(runningElapsedTimer)
      runningElapsedTimer = null
    }
  }
}, { immediate: true })

const currentRoundToolSteps = computed(() => {
  const msgs = chatMessages.value
  for (let i = msgs.length - 1; i >= 0; i--) {
    if (msgs[i].role === 'assistant') {
      const parts = msgs[i].parts || []
      return parts.filter((p) => p.kind === 'tool').length
    }
    if (msgs[i].role === 'user') break
  }
  return 0
})

const isRepoQueued = computed(() => {
  const st = (task.value?.status || '').toUpperCase()
  const stage = task.value?.currentStage || ''
  return st === 'QUEUED' || /同仓库.*排队|等待.*写锁|queued/i.test(stage)
})

const isIdleTimedOut = computed(() => {
  const st = (task.value?.status || '').toUpperCase()
  if (st === 'RUNNING' || st === 'WAITING_APPROVAL') return false
  const text = `${task.value?.errorMessage || ''} ${task.value?.currentStage || ''}`
  return /idle\s*timeout|空闲超时|无输出超时|长时间无响应/i.test(text)
})

const {
  pendingApproval,
  approvalRules,
  detailApprovalCeiling,
  isDetailDeviceOwner,
  effectiveApprovalMode,
  approvalModeLabel,
  approveGate,
  approveReadOnly,
  rejectGate,
  cycleApprovalMode,
  clearApprovalRules,
} = useDetailApproval({
  task,
  actionSubmitting,
  detailDeviceId,
  selectedDeviceId: computed(() => agentAuth.selectedDeviceId || ''),
  deviceApprovalCeiling: (id) => agentAuth.deviceApprovalCeiling(id),
  isDeviceOwner: (id) => agentAuth.isDeviceOwner(id),
  sendTaskAction,
  fetchTask,
})

const {
  canMutateDiff,
  revertingFile,
  rollingBack,
  revertDiffFile,
  rollbackRoundDiff,
} = useDetailDiffActions({
  task,
  nativeMirror,
  detailApprovalCeiling,
  isStatusEffectivelyRunning,
  actionSubmitting,
  sendTaskAction,
  fetchTask,
})
const selectedFiles = detailFiles
const showImagePreview = computed(() => previewImageUrl.value !== null)
const previewImageAlt = previewImageTitle

  
function handleFilesAdded(newFiles: AttachedFile[]) {
  detailFiles.value.push(...newFiles)
}

const showMountRepoModal = ref(false)
const allRepos = ref<string[]>([])
const repoDetails = ref<Record<string, any>>({})

watch(detailDeviceId, (deviceId, previous) => {
  allRepos.value = []
  repoDetails.value = {}
  if (deviceId && !routeDeviceId.value && (!sseSource || sseSource.readyState === EventSource.CLOSED || (previous && deviceId !== previous))) {
    connectTaskSSE()
  }
  if (showMountRepoModal.value) {
    void fetchAvailableRepos()
  }
})

watch(showMountRepoModal, (visible) => {
  if (visible && allRepos.value.length === 0) {
    void fetchAvailableRepos()
  }
})

async function fetchAvailableRepos() {
  const deviceId = detailDeviceId.value
  if (!deviceId || !agentAuth.authenticated) return
  try {
    const res = await getAgentTasks(false, deviceId)
    if (deviceId !== detailDeviceId.value) return
    allRepos.value = res.availableRepos || []
    repoDetails.value = res.repoDetails || {}
  } catch {}
}

async function doMountRepo(repoName: string) {
  if (!repoName) return
  try {
    actionSubmitting.value = true
    await sendTaskAction(taskId.value, 'mount_repo', { repo: repoName })
    showMountRepoModal.value = false
    toast.success(t('detail.mountSuccess', { repo: repoName }))
  } catch (err: any) {
    toast.error(err?.message || t('detail.mountFailed'))
  } finally {
    actionSubmitting.value = false
  }
}

  return {
    agentAuth,
    onDetailPaired,
    taskId,
    task,
    loading,
    isWorking,
    isStatusEffectivelyRunning,
    sseConnectionState,
    runningElapsedSec,
    currentRoundToolSteps,
    isRepoQueued,
    isIdleTimedOut,
    pendingApproval,
    approvalRules,
    effectiveApprovalMode,
    detailApprovalCeiling,
    isDetailDeviceOwner,
    approvalModeLabel,
    approveGate,
    approveReadOnly,
    rejectGate,
    cycleApprovalMode,
    clearApprovalRules,
    canMutateDiff,
    revertingFile,
    rollingBack,
    revertDiffFile,
    rollbackRoundDiff,
    isPinned,
    isClientOnline,
    lastSyncTime,
    chatMessages,
    visibleMessages,
    hasEarlierMessages,
    earlierMessagesRemaining,
    loadEarlierMessages,
    displayQueuedPrompts,
    nativeMirror,
    nativeCanSend,
    nativeCanStop,
    nativeControlHint,
    handleUrgentSend,
    actionReceipt,
    setActionReceipt,
    updateActionReceiptAck,
    dismissActionReceipt,
    userPrompt,
    isInputFocused,
    selectedFiles,
    triggerDetailFileInput,
    onDetailFilesSelected,
    handleFilesAdded,
    removeDetailFile,
    handleSend,
    engineOptions,
    currentEngine,
    currentEngineLabel,
    getSelectedModelForEngine,
    selectedModelsMap,
    showEngineSheet,
    loadEngines, refreshingEngine, engineStatusMessage,
    selectEngine,
    selectModelForEngine,
    showDiffModal,
    diffTab,
    modalDiffSummary,
    diffStats,
    diffBlocks,
    openChangesModal,
    openFilesTab,
    copyThreadId,
    openSpecificFileDiff,
    showActionMenu,
    showDeleteConfirm,
    deleting,
    showRenameModal,
    renameTitleInput,
    renaming,
    actionSubmitting,
    togglePin,
    toggleArchive,
    openRenameModal,
    executeRename,
    promptDelete,
    executeDelete,
    confirmArchiveFromDeleteModal,
    doPause,
    doResume,
    sendQueuedPromptNow,
    recallQueuedPrompt,
    editQueuedPrompt,
    showImagePreview,
    previewImageUrl,
    previewImageAlt,
    openImagePreview,
    closeImagePreview,
    isContentLoading,
    isInitialScrolled,
    showScrollBottom,
    handleScrollToBottomClick,
    scrollToBottom,
    onChatScroll,
    handleTouchStart,
    handleTouchEnd,
    chatScrollRef,
    messagesWrapperRef,
    earlierSentinelRef,
    showMountRepoModal,
    allRepos,
    repoDetails,
    doMountRepo,
    fetchAvailableRepos,
    orchChildren,
    openRelatedTask
  }
}
