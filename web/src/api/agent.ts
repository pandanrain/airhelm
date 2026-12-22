import axios from 'axios'

export const AGENT_SESSION_TOKEN_KEY = 'airhelm_session_token'

export function getStoredAgentSessionToken(): string {
  if (typeof window === 'undefined') return ''
  try {
    return localStorage.getItem(AGENT_SESSION_TOKEN_KEY) || sessionStorage.getItem(AGENT_SESSION_TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function setStoredAgentSessionToken(token?: string) {
  if (typeof window === 'undefined') return
  try {
    const clean = (token || '').trim()
    if (clean) {
      localStorage.setItem(AGENT_SESSION_TOKEN_KEY, clean)
      sessionStorage.setItem(AGENT_SESSION_TOKEN_KEY, clean)
    } else {
      localStorage.removeItem(AGENT_SESSION_TOKEN_KEY)
      sessionStorage.removeItem(AGENT_SESSION_TOKEN_KEY)
    }
  } catch {}
}

// 独立的 Agent 控制台请求客户端：默认依赖 HttpOnly Cookie (airhelm_session)，
// 并在跨域或受限环境下自动附加隔离的 Agent 会话令牌，绝不注入治理平台 2FA Token，也不触发 2FA 登录弹窗。
export const agentApi = axios.create({
  baseURL: '/api',
  timeout: 20000,
  withCredentials: true,
  headers: {
    'X-Client-Source': 'web-agent',
  },
})

agentApi.interceptors.request.use((config) => {
  config.withCredentials = true
  config.headers['X-Client-Source'] = 'web-agent'
  const sessionToken = getStoredAgentSessionToken()
  if (sessionToken) {
    config.headers.Authorization = `Bearer ${sessionToken}`
  }
  return config
})

agentApi.interceptors.response.use(
  (res) => {
    if (res.data && res.data.code === 0) {
      return res.data.data
    }
    return Promise.reject(new Error(res.data?.message || 'API Error'))
  },
  (err) => {
    if (axios.isCancel(err)) {
      return Promise.reject(err)
    }
    if (err.response?.status === 401) {
      setStoredAgentSessionToken('')
      if (typeof window !== 'undefined') {
        window.dispatchEvent(new CustomEvent('airhelm-unauthorized'))
      }
    }
    const msg = err.response?.data?.message || err.message
    return Promise.reject(Object.assign(new Error(msg), { httpStatus: err.response?.status }))
  }
)

export interface DeviceGrant {
  role: 'owner' | 'share' | string
  allowedRepos?: string[]
  allowedEngines?: string[]
  approvalCeiling?: 'read-only' | 'ask' | 'auto' | string
  expiresAt?: number
}

export interface PairedDeviceInfo {
  deviceId: string
  hostname: string
  name?: string
  online: boolean
  lastSeen?: number
  revision?: string
  updateAvailable?: boolean
  updateStatus?: string
  grant?: DeviceGrant
}

export interface PairedSessionSummary {
  sessionId: string
  label?: string
  createdAt: number
  lastActiveAt: number
  current?: boolean
  deviceIds?: string[]
  grants?: Record<string, DeviceGrant>
}

export interface AgentSessionStatusResponse {
  authenticated: boolean
  sessionId?: string
  isAdmin?: boolean
  enrollMode?: 'invite' | 'open' | string
  devices: PairedDeviceInfo[]
}

export interface EnrollTokenInfo {
  id: string
  label?: string
  createdAt: number
  expiresAt: number
}

export interface CreateEnrollTokenResponse {
  token: string
  info: EnrollTokenInfo
  expiresIn: number
}

export interface AdminDeviceInfo {
  deviceId: string
  hostname: string
  online: boolean
  lastSeen?: number
  createdAt: number
  sessionCount: number
  isSelf?: boolean
}

export interface PairInfoResponse {
  kind?: 'device' | 'sync'
  code: string
  shortCode: string
  deviceId: string
  hostname: string
  deviceCount?: number
  deviceNames?: string[]
  shareGrant?: DeviceGrant
  expiresAt: number
  confirmed: boolean
}

export interface PairStartResponse {
  code: string
  shortCode: string
  pairUrl?: string
  qrDataUrl?: string
  expiresAt: number
  expiresSec: number
}

export interface PairSyncStartResponse {
  code: string
  shortCode: string
  syncUrl?: string
  qrDataUrl?: string
  deviceCount: number
  deviceNames?: string[]
  expiresAt: number
  expiresSec: number
}

export interface PairConfirmResponse {
  sessionToken: string
  sessionId: string
  device: PairedDeviceInfo
  devices: PairedDeviceInfo[]
}

export const getAgentSession = (): Promise<AgentSessionStatusResponse> => agentApi.get('/agent/session')
export const logoutAgentSession = (): Promise<{ loggedOut: boolean }> => agentApi.post('/agent/session/logout')
export const getAgentSessionPrefs = (): Promise<{ prefs: Record<string, any> }> => agentApi.get('/agent/prefs')
export const saveAgentSessionPrefs = (prefs: Record<string, any>): Promise<{ prefs: Record<string, any> }> =>
  agentApi.post('/agent/prefs', { prefs })
export const getAgentPairInfo = (code: string): Promise<PairInfoResponse> =>
  agentApi.get('/agent/pair/info', { params: { code } })
export const startAgentDeviceShare = (params: {
  deviceId: string
  hostname?: string
  shareGrant: DeviceGrant
}): Promise<PairStartResponse> =>
  agentApi.post('/agent/pair/start', params)
export const startAgentPairSync = (): Promise<PairSyncStartResponse> =>
  agentApi.post('/agent/pair/sync/start')
export const getAgentPairSessions = (deviceId?: string): Promise<{ deviceId?: string; sessions: PairedSessionSummary[] }> =>
  agentApi.get('/agent/pair/list', { params: deviceId ? { deviceId } : undefined })
export const confirmAgentPair = (code: string, label?: string): Promise<PairConfirmResponse> =>
  agentApi.post('/agent/pair/confirm', { code, label })
export const revokeAgentPair = (params: { deviceId?: string; sessionId?: string; all?: boolean }): Promise<{ revoked: boolean; devices?: PairedDeviceInfo[]; sessions?: PairedSessionSummary[] }> =>
  agentApi.post('/agent/pair/revoke', params)
export const updateAgentPairGrant = (params: {
  sessionId: string
  deviceId: string
  allowedRepos?: string[]
  allowedEngines?: string[]
  approvalCeiling?: 'read-only' | 'ask' | 'auto' | string
  expiresAt?: number
}): Promise<{ grant: DeviceGrant; sessions?: PairedSessionSummary[] }> =>
  agentApi.post('/agent/pair/grant', params)
export const renameAgentDevice = (deviceId: string, name: string): Promise<{ devices: PairedDeviceInfo[] }> =>
  agentApi.post('/agent/pair/rename', { deviceId, name })

export interface AgentUpdateStatus {
  supported: boolean
  online: boolean
  version?: string
  latestVersion?: string
  revision?: string
  targetRevision?: string
  status?: 'queued' | 'updating' | 'restarting' | 'succeeded' | 'failed' | 'up_to_date'
  error?: string
}

export const getAgentUpdateStatus = (deviceId: string): Promise<AgentUpdateStatus> =>
  agentApi.get('/agent/devices/update', { params: { deviceId } })
export const requestAgentUpdate = (deviceId: string): Promise<AgentUpdateStatus> =>
  agentApi.post('/agent/devices/update', {}, { params: { deviceId } })

export interface AgentTaskActionSummary {
  id?: string
  actionId?: string
  action?: string
  type?: string
  status: string
  errorMessage?: string
  completedAt?: string
}

export interface QueuedPromptItem {
  id: string
  prompt: string
  repo?: string
  engine?: string
  model?: string
  env?: string
  effort?: string
  attachments?: any[]
  createdAt: string
  messageKind?: string
  senderTaskId?: string
  senderEngine?: string
  senderLabel?: string
}

export interface NativeCapabilities {
  send: boolean
  queue: boolean
  cancelQueue: boolean
  startQueue: boolean
  steer: boolean
  stop: boolean
  hostConnected: boolean
  sessionLoaded: boolean
  reason?: string
}

export interface TokenUsage {
  inputTokens?: number
  outputTokens?: number
  cacheReadTokens?: number
  totalTokens?: number
  costUsd?: number
}

export interface ApprovalRule {
  id: string
  kind: 'readonly_test' | 'write_dir' | string
  pattern?: string
  label?: string
  createdAt?: string
}

export interface ApprovalRequest {
  id: string
  kind?: string
  title?: string
  promptVersion?: number
  version?: number
  summary: string
  toolName?: string
  command?: string
  suggestedDir?: string
  runtime?: boolean
  prompt?: string
  promptPreview?: string
  engine?: string
  model?: string
  requestedAt: string
}

export interface AgentTask {
  id: string
  sourceType: string
  sourceId: string
  bugId: number
  title: string
  severity: string
  priority: string
  status: string
  actionPending?: string
  engine: string
  model?: string
  env?: 'test' | 'prod' | string
  repoName: string
  repoPath: string
  baseCommitSha?: string
  baseBranch?: string
  branchName: string
  worktreePath: string
  currentVersion: number
  currentStage: string
  currentExecutionId?: string
  chatHistory?: any[]
  queuedPrompts?: QueuedPromptItem[]
  attachments?: any[]
  logSummary?: string[]
  diffSummary?: string
  mrUrl?: string
  mrIid?: number
  mrTargetBranch?: string
  mrStatus?: string
  mrMerged?: boolean
  mrClosed?: boolean
  resolutionComment?: string
  verificationEvidence?: string
  assignee?: string
  rawContent?: string
  currentPrompt?: string
  errorMessage?: string
  lastAction?: AgentTaskActionSummary
  isPinned?: boolean
  isArchived?: boolean
  nativeSessionId?: string
  isExternalMirror?: boolean
  nativeControl?: 'readonly' | 'idle' | 'codex' | 'codebuddy'
  nativeCapabilities?: NativeCapabilities
  nativeControlReason?: string
  nativeActiveTurnId?: string
  nativeHistoryReady?: boolean
  nativeHistoryCursor?: string
  reasoningEffort?: string
  syncRevision?: number
  lastMessageAt?: string
  lastMessageRole?: string
  approvalMode?: 'auto' | 'ask' | 'read-only' | string
  approvedVersion?: number
  pendingApproval?: ApprovalRequest
  approvalRules?: ApprovalRule[]
  deviceId?: string
  clientHostname?: string
  parentTaskId?: string
  orchDepth?: number
  orchLabel?: string
  orchAutoReturn?: boolean
  orchRound?: number
  orchMaxRounds?: number
  createdAt: string
  updatedAt: string
}

export interface DiscoveredRepo {
  name: string
  path: string
  baseBranch: string
}

export interface AgentTasksResponse {
  tasks: AgentTask[]
  total: number
  clientCount: number
  clientHostname?: string
  availableRepos?: string[]
  customProjects?: string[]
  repoDetails?: Record<string, DiscoveredRepo>
}

export interface AgentStatusResponse {
  bound?: boolean
  active: boolean
  clientCount: number
  user?: string
  sessionId?: string
  devices?: PairedDeviceInfo[]
}

export const getAgentStatus = (): Promise<AgentStatusResponse> => agentApi.get('/agent/status')
export const postAgentClaim = (input: string, agent?: string, repo?: string, attachments?: any[], model?: string, env?: string, taskId?: string, deviceId?: string, approvalMode?: string): Promise<{ message: string; actionId: string; taskId?: string; status: string; deviceId?: string }> =>
  agentApi.post('/agent/claim', { input, agent, repo, attachments, model, env, taskId, deviceId, approvalMode })
export const getAgentTasks = (refresh?: boolean, deviceId?: string): Promise<AgentTasksResponse> =>
  agentApi.get('/agent/tasks', { params: { refresh: refresh ? 'true' : undefined, deviceId } })
export const getAgentTaskDetail = (id: string, deviceId?: string): Promise<AgentTask> => agentApi.get('/agent/tasks/detail', { params: { id, deviceId } })
export const postAgentTaskAction = (id: string, action: string, payload?: any, deviceId?: string): Promise<{ message: string; actionId: string; status: string }> =>
  agentApi.post('/agent/tasks/action', { action, payload }, { params: { id, deviceId } })
export const deleteAgentTask = (id: string, deviceId?: string): Promise<{ id: string; deleted: boolean; message: string }> =>
  agentApi.post('/agent/tasks/delete', undefined, { params: { id, deviceId } })
export const getAgentProjects = (): Promise<{ projects: string[] }> => agentApi.get('/agent/projects')
export const postAgentProject = (project: string, action: 'add' | 'remove', deviceId?: string): Promise<{ projects: string[] }> =>
  agentApi.post('/agent/projects', { project, action }, { params: { deviceId } })
export const initAgentProject = (name: string, deviceId?: string, path?: string): Promise<{ project: string; path?: string; deviceId: string; projects: string[] }> =>
  agentApi.post('/agent/projects/init', { name, deviceId, path: path?.trim() || undefined })

export interface BrowseDirEntry {
  name: string
  path: string
  isGit?: boolean
}

export interface BrowseDirsResponse {
  deviceId: string
  path: string
  parent?: string
  home?: string
  workspaceRoot?: string
  entries: BrowseDirEntry[]
}

export const browseAgentDirs = (deviceId?: string, path?: string, showHidden = false): Promise<BrowseDirsResponse> =>
  agentApi.get('/agent/projects/browse', {
    params: {
      deviceId: deviceId || undefined,
      path: path?.trim() || undefined,
      showHidden: showHidden ? '1' : undefined,
    }
  })

export interface DeviceWebhookConfig {
  name?: string
  url: string
  type?: '' | 'feishu' | 'slack' | 'discord' | 'webhook' | string
  events?: string[]
  secret?: string
  hasSecret?: boolean
  enabled: boolean
}

export interface DeviceConfig {
  workspaceRoot: string
  defaultEngine: string
  approvalMode: '' | 'auto' | 'ask' | 'read-only' | string
  headlessTimeoutSec: number
  maxConcurrentSlots: number
  maxWorktrees: number
  worktreeIdleTtlHours: number
  webhooks: DeviceWebhookConfig[]
}

export const getAgentDeviceConfig = (deviceId?: string): Promise<{ deviceId: string; config: DeviceConfig }> =>
  agentApi.get('/agent/config', { params: { deviceId: deviceId || undefined } })

export const updateAgentDeviceConfig = (
  config: DeviceConfig,
  deviceId?: string
): Promise<{ deviceId: string; config: DeviceConfig }> =>
  agentApi.post('/agent/config', { ...config, deviceId: deviceId || undefined }, {
    params: { deviceId: deviceId || undefined }
  })

export interface WorktreeItem {
  name: string
  path: string
  repoName?: string
  repoPath?: string
  branch?: string
  sizeBytes: number
  lastModified: number
  taskId?: string
  taskTitle?: string
  taskStatus?: string
  running?: boolean
  dirty?: boolean
  idle?: boolean
  prunable?: boolean
  idleHours?: number
}

export interface WorktreesResponse {
  deviceId?: string
  workspaceRoot: string
  worktreesDir: string
  maxWorktrees: number
  idleTtlHours: number
  totalCount: number
  idleCount: number
  prunableCount: number
  totalSizeBytes: number
  items: WorktreeItem[]
}

export interface PruneWorktreesResult {
  removedCount: number
  freedBytes: number
  removedPaths?: string[]
  skippedPaths?: string[]
  errors?: string[]
  snapshot?: WorktreesResponse
}

export interface WeeklyStatsBucket {
  key: string
  label: string
  tasks: number
  turns: number
  durationSec: number
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  totalTokens: number
  costUsd: number
}

export interface WeeklyStatsResponse {
  deviceId?: string
  days: number
  fromTimestamp: number
  toTimestamp: number
  totalTasks: number
  totalTurns: number
  totalDurationSec: number
  totalInputTokens: number
  totalOutputTokens: number
  totalCacheReadTokens: number
  totalTokens: number
  totalCostUsd: number
  byEngine: WeeklyStatsBucket[]
  byProject: WeeklyStatsBucket[]
}

export const getAgentWorktrees = (deviceId?: string): Promise<WorktreesResponse> =>
  agentApi.get('/agent/worktrees', { params: { deviceId: deviceId || undefined } })

export const pruneAgentWorktrees = (params: {
  deviceId?: string
  mode?: 'idle' | 'path'
  path?: string
  forceDirty?: boolean
}): Promise<PruneWorktreesResult> =>
  agentApi.post('/agent/worktrees/prune', params, {
    params: { deviceId: params.deviceId || undefined }
  })

export const getAgentWeeklyStats = (deviceId?: string, days = 7): Promise<WeeklyStatsResponse> =>
  agentApi.get('/agent/stats/weekly', { params: { deviceId: deviceId || undefined, days } })

export const getAgentEngines = (refresh = false, engine?: string, deviceId?: string): Promise<{ engines: EngineInfo[]; refreshing?: boolean; online?: boolean }> =>
  agentApi.get('/agent/engines', { params: { refresh: refresh ? 'true' : undefined, engine, deviceId } })

export interface AssetPresignResponse {
  uploadUrl: string
  key: string
  previewUrl: string
  name: string
  type: string
}

export const postAgentAssetPresign = (taskId: string, name: string, size?: number, type?: string): Promise<AssetPresignResponse> =>
  agentApi.post('/agent/assets/presign', { taskId, name, size, type })

export const uploadAgentAssetDirect = async (
  file: File,
  taskId?: string
): Promise<{ key: string; url: string; previewUrl: string }> => {
  const formData = new FormData()
  formData.append('file', file)
  if (taskId) formData.append('taskId', taskId)
  const res: any = await agentApi.post('/agent/assets/upload', formData, {
    headers: { 'Content-Type': 'multipart/form-data' }
  })
  return {
    key: res.key,
    url: res.previewUrl || res.url,
    previewUrl: res.previewUrl || res.url
  }
}

export const uploadAgentAsset = async (
  file: File,
  taskId?: string
): Promise<{ key: string; url: string; previewUrl: string }> => {
  try {
    const presign = await postAgentAssetPresign(taskId || '', file.name, file.size, file.type)
    const directRes = await fetch(presign.uploadUrl, {
      method: 'PUT',
      body: file
    })
    if (!directRes.ok) {
      throw new Error(`COS 直传失败: HTTP ${directRes.status}`)
    }
    return {
      key: presign.key,
      url: presign.previewUrl,
      previewUrl: presign.previewUrl
    }
  } catch (err) {
    console.warn('预签名直传失败，自动平滑降级至服务端中转直传:', err)
    return await uploadAgentAssetDirect(file, taskId)
  }
}

export interface EngineModelOption {
  label: string
  value: string
  desc?: string
  efforts?: string[]
  defaultEffort?: string
  effortMode?: 'suffix' | 'flag' | 'none' | string
}

export interface EngineInfo {
  label: string
  value: string
  desc: string
  icon?: string
  model?: string
  account?: string
  balance?: string
  balanceType?: 'sufficient' | 'warning' | 'empty' | 'insufficient'
  available?: boolean
  models?: EngineModelOption[]
  modelsSource?: string
  quotaDetails?: string
  checkedAt?: string
  balanceSource?: string
  scopedQuotaRefresh?: boolean
}

export interface SourcePluginField {
  key: string
  label?: string
  placeholder?: string
  default?: string
  required?: boolean
}

export interface SourcePluginDescriptor {
  id: string
  name: string
  description?: string
  icon?: string
  queryLabel?: string
  queryPlaceholder?: string
  supportsQuery?: boolean
  fields?: SourcePluginField[]
  hasDetail?: boolean
  promptTemplate?: string
  defaultLimit?: number
  itemCount?: number
  hasUI?: boolean
}

export interface SourceAttachment {
  name: string
  size?: number
  type?: string
  path?: string
  key?: string
  url?: string
  previewUrl?: string
}

export interface SourceItem {
  id: string
  title: string
  summary?: string
  body?: string
  author?: string
  severity?: string
  status?: string
  url?: string
  tags?: string[]
  attachments?: SourceAttachment[]
  createdAt?: string
  updatedAt?: string
  extra?: Record<string, string>
}

export const getAgentSourcePlugins = (
  deviceId?: string
): Promise<{ plugins: SourcePluginDescriptor[]; count: number; deviceId?: string }> =>
  agentApi.get('/agent/sources/plugins', {
    params: {
      deviceId: deviceId || undefined
    }
  })

export const getAgentSourceItems = (
  pluginId: string,
  opts?: { query?: string; params?: Record<string, string>; limit?: number; refresh?: boolean; deviceId?: string }
): Promise<{ pluginId: string; items: SourceItem[]; meta?: Record<string, any>; count?: number; cached?: boolean }> => {
  const cleanParams: Record<string, string> = {}
  if (opts?.params) {
    for (const [k, v] of Object.entries(opts.params)) {
      const trimmed = typeof v === 'string' ? v.trim() : ''
      if (k && trimmed) cleanParams[k] = trimmed
    }
  }
  return agentApi.get('/agent/sources/items', {
    params: {
      pluginId,
      query: opts?.query || undefined,
      params: Object.keys(cleanParams).length > 0 ? JSON.stringify(cleanParams) : undefined,
      limit: opts?.limit || undefined,
      refresh: opts?.refresh ? '1' : undefined,
      deviceId: opts?.deviceId || undefined
    }
  })
}

export const getAgentSourceDetail = (
  pluginId: string,
  id: string,
  deviceId?: string
): Promise<{ pluginId: string; item: SourceItem }> =>
  agentApi.get('/agent/sources/detail', {
    params: {
      pluginId,
      id,
      deviceId: deviceId || undefined
    }
  })

export const getAgentSourceUI = (
  pluginId: string,
  deviceId?: string
): Promise<{ pluginId: string; html: string; hash?: string }> =>
  agentApi.get('/agent/sources/ui', {
    params: {
      pluginId,
      deviceId: deviceId || undefined
    }
  })

export interface DoctorCheckItem {
  key: string
  title: string
  status: 'ok' | 'warn' | 'error' | 'info'
  message: string
  action?: string
}

export interface DoctorCheckCategory {
  key: string
  title: string
  icon: string
  status: 'ok' | 'warn' | 'error' | 'info'
  items: DoctorCheckItem[]
}

export interface DoctorReport {
  timestamp: number
  deviceId: string
  hostname: string
  version: string
  overallStatus: 'ok' | 'warn' | 'error'
  summary: string
  categories: DoctorCheckCategory[]
  rawOutput?: string
}

export interface AgentDoctorResponse {
  isOnline: boolean
  clientCount: number
  hostname: string
  message?: string
  tip?: string
  report?: DoctorReport
}

export const getAgentDoctor = (deviceId: string): Promise<AgentDoctorResponse> =>
  agentApi.get('/agent/doctor', { params: { deviceId } })

export const postRefreshAgentDoctor = (deviceId: string): Promise<{ message: string; actionId: string; refreshed: boolean }> =>
  agentApi.post('/agent/doctor/refresh', undefined, { params: { deviceId } })

const doctorReportMemoryCache = new Map<string, AgentDoctorResponse>()

function doctorReportCacheKey(sessionId: string, deviceId: string): string {
  return `airhelm_doctor_cache_${sessionId}_${deviceId}`
}

export function readCachedAgentDoctor(sessionId: string, deviceId: string): AgentDoctorResponse | null {
  if (!sessionId || !deviceId) return null
  const key = doctorReportCacheKey(sessionId, deviceId)
  const mem = doctorReportMemoryCache.get(key)
  if (mem?.report) return mem
  try {
    const raw = sessionStorage.getItem(key)
    if (raw) {
      const parsed = JSON.parse(raw) as AgentDoctorResponse
      if (parsed?.report) {
        doctorReportMemoryCache.set(key, parsed)
        return parsed
      }
    }
  } catch {}
  return null
}

export function writeCachedAgentDoctor(sessionId: string, deviceId: string, res: AgentDoctorResponse | null | undefined) {
  if (!sessionId || !deviceId || !res?.report) return
  const key = doctorReportCacheKey(sessionId, deviceId)
  doctorReportMemoryCache.set(key, res)
  try {
    sessionStorage.setItem(key, JSON.stringify(res))
  } catch {}
}

export async function prefetchAgentDoctor(sessionId: string, deviceId: string): Promise<void> {
  if (!sessionId || !deviceId || readCachedAgentDoctor(sessionId, deviceId)) return
  try {
    const res = await getAgentDoctor(deviceId)
    writeCachedAgentDoctor(sessionId, deviceId, res)
  } catch {}
}

export interface WebPushVapidKeyResponse {
  enabled: boolean
  publicKey: string
}

export interface WebPushSubscriptionPayload {
  endpoint: string
  keys: {
    p256dh: string
    auth: string
  }
}

export const getWebPushVapidPublicKey = (): Promise<WebPushVapidKeyResponse> =>
  agentApi.get('/agent/push/vapid-public-key')

export const postWebPushSubscribe = (sub: WebPushSubscriptionPayload): Promise<{ subscribed: boolean }> =>
  agentApi.post('/agent/push/subscribe', sub)

export const postWebPushUnsubscribe = (endpoint?: string): Promise<{ unsubscribed: boolean }> =>
  agentApi.post('/agent/push/unsubscribe', endpoint ? { endpoint } : {})

export const postWebPushTest = (): Promise<{ sent: number; total: number }> =>
  agentApi.post('/agent/push/test')

export const getAdminEnrollTokens = (): Promise<{ enrollMode: 'invite' | 'open'; tokens: EnrollTokenInfo[] }> =>
  agentApi.get('/agent/admin/enroll-tokens')

export const createAdminEnrollToken = (label?: string, ttlMinutes = 10): Promise<CreateEnrollTokenResponse> =>
  agentApi.post('/agent/admin/enroll-tokens', { label, ttlMinutes })

export const deleteAdminEnrollToken = (id: string): Promise<{ deleted: boolean }> =>
  agentApi.delete('/agent/admin/enroll-tokens', { params: { id } })

export const getAdminDevices = (): Promise<{ devices: AdminDeviceInfo[] }> =>
  agentApi.get('/agent/admin/devices')

export const revokeAdminDevice = (deviceId: string): Promise<{ revoked: boolean; deviceId: string }> =>
  agentApi.post('/agent/admin/devices/revoke', { deviceId })
