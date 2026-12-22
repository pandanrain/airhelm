/**
 * agentChat.ts - 将 Agent 任务及其日志转换为 OpenAI Codex 风格的会话消息流
 */

import { Marked, Renderer, type Tokens } from 'marked'
import DOMPurify from 'dompurify'
import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import css from 'highlight.js/lib/languages/css'
import diff from 'highlight.js/lib/languages/diff'
import dockerfile from 'highlight.js/lib/languages/dockerfile'
import go from 'highlight.js/lib/languages/go'
import java from 'highlight.js/lib/languages/java'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import markdown from 'highlight.js/lib/languages/markdown'
import protobuf from 'highlight.js/lib/languages/protobuf'
import python from 'highlight.js/lib/languages/python'
import rust from 'highlight.js/lib/languages/rust'
import sql from 'highlight.js/lib/languages/sql'
import typescript from 'highlight.js/lib/languages/typescript'
import xml from 'highlight.js/lib/languages/xml'
import yaml from 'highlight.js/lib/languages/yaml'
import { reviewCommentsExtension } from './agentReviewComments'
import { t } from '@agent/i18n'

hljs.registerLanguage('bash', bash)
hljs.registerLanguage('css', css)
hljs.registerLanguage('diff', diff)
hljs.registerLanguage('dockerfile', dockerfile)
hljs.registerLanguage('go', go)
hljs.registerLanguage('java', java)
hljs.registerLanguage('javascript', javascript)
hljs.registerLanguage('json', json)
hljs.registerLanguage('markdown', markdown)
hljs.registerLanguage('protobuf', protobuf)
hljs.registerLanguage('proto', protobuf)
hljs.registerLanguage('python', python)
hljs.registerLanguage('rust', rust)
hljs.registerLanguage('sql', sql)
hljs.registerLanguage('typescript', typescript)
hljs.registerLanguage('xml', xml)
hljs.registerLanguage('html', xml)
hljs.registerLanguage('yaml', yaml)

export interface FileDiffStat {
  filename: string
  basename: string
  add: number
  del: number
  diffContent: string
}

export interface DiffLine {
  type: 'add' | 'del' | 'hunk' | 'meta' | 'context'
  content: string
  html?: string
  oldLineNo?: number | null
  newLineNo?: number | null
}

export interface DiffHunk {
  header: string
  linesSummary: string
  sectionContext?: string
  add: number
  del: number
  lines: DiffLine[]
}

export interface DiffFileBlock {
  header: string
  filename: string
  basename: string
  dirpath: string
  add: number
  del: number
  lines: DiffLine[]
  hunks: DiffHunk[]
}

export interface DiffStats {
  files: number
  add: number
  del: number
  fileList: string[]
  filesDetailed: FileDiffStat[]
}

export interface ChatPart {
  id: string
  toolCallId?: string
  kind: 'text' | 'tool' | 'log'
  text?: string
  name?: string
  input?: string
  output?: string
  status?: 'running' | 'completed' | 'failed' | 'interrupted'
  startedAt?: string
  endedAt?: string
}

export interface ChatAttachment {
  name: string
  size?: number
  type?: string
  previewUrl?: string
  key?: string
  url?: string
  path?: string
}

export interface ChatMessage {
  id: string
  executionId?: string
  role: 'user' | 'assistant' | 'system'
  content: string
  attachments?: ChatAttachment[]
  status?: 'running' | 'completed' | 'stopped' | 'failed'
  parts?: ChatPart[]
  rawLogs?: string[]
  progressLogs?: string[]
  isWorking?: boolean
  stageDesc?: string
  diffSummary?: string
  diffStats?: DiffStats
  mrInfo?: {
    mrUrl: string
    mrIid?: number
    targetBranch?: string
    status?: 'opened' | 'merged' | 'closed' | string
  }
  isTestingReady?: boolean
  isFailed?: boolean
  errorMessage?: string
  usage?: {
    inputTokens?: number
    outputTokens?: number
    cacheReadTokens?: number
    totalTokens?: number
    costUsd?: number
  }
  timestamp?: string
  messageKind?: string
  senderTaskId?: string
  senderEngine?: string
  senderLabel?: string
}

export interface ExecutionFailureDisplay {
  kind: 'quota' | 'auth' | 'connection' | 'permission' | 'timeout' | 'failed'
  title: string
  message: string
}

function compactFailureLine(text: string): string {
  return text
    .replace(/^\d{4}-\d{2}-\d{2}T\S+\s+(ERROR|WARN)\s+\S+:\s*/i, '')
    .replace(/\s+/g, ' ')
    .trim()
}

function isIgnorableFailureLogLine(line: string): boolean {
  return /SecCodeCheckValidity/i.test(line)
    || /^\[\d{4}\/\d{6}\.\d+:(?:ERROR|WARNING|INFO):electron\//i.test(line)
    || /^Reading additional input/i.test(line)
}

export function describeExecutionFailure(
  rawError?: string,
  content?: string,
  parts?: ChatPart[]
): ExecutionFailureDisplay {
  const partText = (parts || []).map(part => [part.text, part.output].filter(Boolean).join('\n')).join('\n')
  const combined = [content, partText, rawError].filter(Boolean).join('\n')
  const retryAt = combined.match(/try again at\s+([^\n.]+(?:\s*[AP]M)?)/i)?.[1]?.trim()

  if (/usage limit|usage_limit|credit balance|insufficient credits|额度.*(上限|不足|用尽)|配额.*(上限|不足|用尽)/i.test(combined)) {
    return {
      kind: 'quota',
      title: t('chat.failQuotaTitle'),
      message: retryAt
        ? t('chat.failQuotaRetry', { time: retryAt })
        : t('chat.failQuotaNoRetry')
    }
  }
  if (/unauthorized|invalid api key|authentication required|please log in|token expired|missing_credential|account_sign_in_required|no api key for provider|sign in to deepseek|认证失败|登录失效|凭据失效/i.test(combined)) {
    return { kind: 'auth', title: t('chat.failAuthTitle'), message: t('chat.failAuthMsg') }
  }
  if (/failed to connect|connection (?:refused|reset)|websocket.*(?:failed|closed)|network (?:error|unreachable)|无法连接|网络异常/i.test(combined)) {
    return { kind: 'connection', title: t('chat.failConnTitle'), message: t('chat.failConnMsg') }
  }
  if (/permission denied|operation not permitted|access denied|权限不足|无权访问/i.test(combined)) {
    return { kind: 'permission', title: t('chat.failPermTitle'), message: t('chat.failPermMsg') }
  }
  if (/timed? out|deadline exceeded|执行超时|请求超时/i.test(combined)) {
    return { kind: 'timeout', title: t('chat.failTimeoutTitle'), message: t('chat.failTimeoutMsg') }
  }

  const genericExit = /^\s*(exit status \d+|signal: .+|进程异常中断|任务异常中断)\s*$/i
  const raw = compactFailureLine(rawError || '')
  if (raw && !genericExit.test(raw) && !isIgnorableFailureLogLine(raw)) {
    return { kind: 'failed', title: t('chat.failGenericTitle'), message: raw.slice(0, 280) }
  }
  const candidateLines = combined
    .split('\n')
    .map(compactFailureLine)
    .filter(line => line && !genericExit.test(line) && !isIgnorableFailureLogLine(line))
  const logLines = (parts || [])
    .filter(part => part.kind === 'log')
    .flatMap(part => (part.text || '').split('\n'))
    .map(compactFailureLine)
    .filter(line => line && !genericExit.test(line) && !isIgnorableFailureLogLine(line))
  const detail = candidateLines.find(line =>
    /^(?:dsh|codex|claude|agy):/i.test(line)
    || /error|failed|fatal|panic|does not compose|失败|异常/i.test(line)
  ) || logLines[logLines.length - 1]
  return {
    kind: 'failed',
    title: t('chat.failIncompleteTitle'),
    message: detail?.slice(0, 280) || (raw ? t('chat.failIncompleteMsgWithRaw', { raw }) : t('chat.failIncompleteMsg'))
  }
}

const EMPTY_DIFF_STATS: DiffStats = Object.freeze({
  files: 0,
  add: 0,
  del: 0,
  fileList: [],
  filesDetailed: [],
}) as DiffStats

const diffStatsCache = new Map<string, DiffStats>()
const MAX_DIFF_STATS_CACHE = 64

function cacheDiffStats(key: string, value: DiffStats): DiffStats {
  if (diffStatsCache.size >= MAX_DIFF_STATS_CACHE) {
    const oldest = diffStatsCache.keys().next().value
    if (oldest !== undefined) diffStatsCache.delete(oldest)
  }
  diffStatsCache.set(key, value)
  return value
}

export function parseDiffStats(diffText?: string): DiffStats {
  if (!diffText || !diffText.trim()) {
    return EMPTY_DIFF_STATS
  }
  const cached = diffStatsCache.get(diffText)
  if (cached !== undefined) {
    diffStatsCache.delete(diffText)
    diffStatsCache.set(diffText, cached)
    return cached
  }

  const rawChunks = diffText.split(/^diff --git /m).filter(Boolean)
  const filesDetailed: FileDiffStat[] = []
  let totalAdd = 0
  let totalDel = 0
  const fileList: string[] = []

  for (const chunk of rawChunks) {
    const fullChunk = 'diff --git ' + chunk
    const lines = chunk.split('\n')
    const firstLine = lines[0] || ''
    const match = firstLine.match(/a\/(.+?) b\/(.+)/)
    const filename = match ? match[2].trim() : (lines.find(l => l.startsWith('+++ b/'))?.slice(6).trim() || 'unknown')

    if (filename.includes('.agent_task')) continue

    let add = 0
    let del = 0
    for (const line of lines) {
      if (line.startsWith('+') && !line.startsWith('+++')) add++
      else if (line.startsWith('-') && !line.startsWith('---')) del++
    }

    const basename = filename.split('/').pop() || filename
    totalAdd += add
    totalDel += del
    fileList.push(filename)
    filesDetailed.push({
      filename,
      basename,
      add,
      del,
      diffContent: fullChunk.trim()
    })
  }

  // 若没有命中 git diff 格式，回退按行扫描
  if (filesDetailed.length === 0) {
    let add = 0
    let del = 0
    for (const line of diffText.split('\n')) {
      if (line.startsWith('+') && !line.startsWith('+++')) add++
      else if (line.startsWith('-') && !line.startsWith('---')) del++
    }
    return cacheDiffStats(diffText, {
      files: (add > 0 || del > 0) ? 1 : 0,
      add,
      del,
      fileList: [],
      filesDetailed: []
    })
  }

  return cacheDiffStats(diffText, {
    files: filesDetailed.length,
    add: totalAdd,
    del: totalDel,
    fileList,
    filesDetailed
  })
}

function escapeHtml(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

/**
 * 计算行内字符/单词级差异，并在变化区域包裹高亮 mark 标签
 */
export function computeWordDiff(delText: string, addText: string): { delHtml: string; addHtml: string } {
  if (delText === addText) {
    const esc = escapeHtml(delText)
    return { delHtml: esc, addHtml: esc }
  }
  let start = 0
  while (start < delText.length && start < addText.length && delText[start] === addText[start]) {
    start++
  }
  let delEnd = delText.length - 1
  let addEnd = addText.length - 1
  while (delEnd >= start && addEnd >= start && delText[delEnd] === addText[addEnd]) {
    delEnd--
    addEnd--
  }
  const prefix = escapeHtml(delText.slice(0, start))
  const delMid = delText.slice(start, delEnd + 1)
  const addMid = addText.slice(start, addEnd + 1)
  const suffix = escapeHtml(delText.slice(delEnd + 1))

  const delHtml = prefix + (delMid ? `<mark class="diff-word-del">${escapeHtml(delMid)}</mark>` : '') + suffix
  const addHtml = prefix + (addMid ? `<mark class="diff-word-add">${escapeHtml(addMid)}</mark>` : '') + suffix

  return { delHtml, addHtml }
}

function enrichHunkWordDiff(hunk: DiffHunk) {
  let i = 0
  while (i < hunk.lines.length) {
    if (hunk.lines[i].type === 'del') {
      const delStart = i
      while (i < hunk.lines.length && hunk.lines[i].type === 'del') {
        i++
      }
      const addStart = i
      while (i < hunk.lines.length && hunk.lines[i].type === 'add') {
        i++
      }
      const delLines = hunk.lines.slice(delStart, addStart)
      const addLines = hunk.lines.slice(addStart, i)
      const pairCount = Math.min(delLines.length, addLines.length)
      for (let k = 0; k < pairCount; k++) {
        const { delHtml, addHtml } = computeWordDiff(delLines[k].content, addLines[k].content)
        delLines[k].html = delHtml
        addLines[k].html = addHtml
      }
      for (let k = pairCount; k < delLines.length; k++) {
        delLines[k].html = escapeHtml(delLines[k].content)
      }
      for (let k = pairCount; k < addLines.length; k++) {
        addLines[k].html = escapeHtml(addLines[k].content)
      }
    } else {
      if (!hunk.lines[i].html) {
        hunk.lines[i].html = escapeHtml(hunk.lines[i].content)
      }
      i++
    }
  }
}

/**
 * 将 unified diff 文本解析为带有语法高亮类型与行号的文件代码块
 */
export function parseDiffBlocks(diffText?: string): DiffFileBlock[] {
  if (!diffText || !diffText.trim()) return []

  const rawChunks = diffText.split(/^diff --git /m).filter(Boolean)
  const blocks: DiffFileBlock[] = []

  const parseLines = (chunkLines: string[]) => {
    let addCount = 0
    let delCount = 0
    let oldLine = 0
    let newLine = 0
    const lines: DiffLine[] = []
    const hunks: DiffHunk[] = []
    let currentHunk: DiffHunk | null = null

    for (const rawLine of chunkLines) {
      if (rawLine.startsWith('@@')) {
        if (currentHunk) {
          enrichHunkWordDiff(currentHunk)
        }
        // Hunk header e.g. @@ -43,6 +44,11 @@ func
        const hunkMatch = rawLine.match(/@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(?:\s*(.*))?/)
        let linesSummary = rawLine
        let sectionContext = ''
        if (hunkMatch) {
          oldLine = parseInt(hunkMatch[1], 10)
          newLine = parseInt(hunkMatch[3], 10)
          const newCount = hunkMatch[4] ? parseInt(hunkMatch[4], 10) : 1
          linesSummary = `Lines ${newLine}-${newLine + Math.max(0, newCount - 1)}`
          sectionContext = hunkMatch[5] ? hunkMatch[5].trim() : ''
        }
        const diffLine: DiffLine = {
          type: 'hunk',
          content: rawLine,
          html: escapeHtml(rawLine),
          oldLineNo: null,
          newLineNo: null
        }
        lines.push(diffLine)
        currentHunk = {
          header: rawLine,
          linesSummary,
          sectionContext,
          add: 0,
          del: 0,
          lines: []
        }
        hunks.push(currentHunk)
      } else if (rawLine.startsWith('+') && !rawLine.startsWith('+++')) {
        addCount++
        const diffLine: DiffLine = {
          type: 'add',
          content: rawLine.slice(1),
          oldLineNo: null,
          newLineNo: newLine > 0 ? newLine++ : null
        }
        lines.push(diffLine)
        if (currentHunk) {
          currentHunk.add++
          currentHunk.lines.push(diffLine)
        }
      } else if (rawLine.startsWith('-') && !rawLine.startsWith('---')) {
        delCount++
        const diffLine: DiffLine = {
          type: 'del',
          content: rawLine.slice(1),
          oldLineNo: oldLine > 0 ? oldLine++ : null,
          newLineNo: null
        }
        lines.push(diffLine)
        if (currentHunk) {
          currentHunk.del++
          currentHunk.lines.push(diffLine)
        }
      } else if (
        rawLine.startsWith('index ') ||
        rawLine.startsWith('--- ') ||
        rawLine.startsWith('+++ ') ||
        rawLine.startsWith('new file ') ||
        rawLine.startsWith('deleted file ') ||
        rawLine.startsWith('similarity index ') ||
        rawLine.startsWith('rename from ') ||
        rawLine.startsWith('rename to ')
      ) {
        // Git header metadata - 不作为代码行放入 hunk 中
        const diffLine: DiffLine = {
          type: 'meta',
          content: rawLine,
          html: escapeHtml(rawLine),
          oldLineNo: null,
          newLineNo: null
        }
        lines.push(diffLine)
      } else {
        // 仅在已进入有效 Hunk 时解析上下文行，避免首部的 Git 描述行被误当成代码
        if (currentHunk) {
          const c = rawLine.startsWith(' ') ? rawLine.slice(1) : rawLine
          const diffLine: DiffLine = {
            type: 'context',
            content: c,
            html: escapeHtml(c),
            oldLineNo: oldLine > 0 ? oldLine++ : null,
            newLineNo: newLine > 0 ? newLine++ : null
          }
          lines.push(diffLine)
          currentHunk.lines.push(diffLine)
        }
      }
    }
    if (currentHunk) {
      enrichHunkWordDiff(currentHunk)
    }
    return { addCount, delCount, lines, hunks }
  }

  for (const chunk of rawChunks) {
    const fullLines = chunk.split('\n')
    const firstLine = fullLines[0] || ''
    const match = firstLine.match(/a\/(.+?) b\/(.+)/)
    const filename = match ? match[2].trim() : (fullLines.find(l => l.startsWith('+++ b/'))?.slice(6).trim() || 'unknown')
    if (filename.includes('.agent_task')) continue

    const basename = filename.split('/').pop() || filename
    const lastSlash = filename.lastIndexOf('/')
    const dirpath = lastSlash >= 0 ? filename.slice(0, lastSlash) : ''
    const { addCount, delCount, lines, hunks } = parseLines(fullLines)

    blocks.push({
      header: 'diff --git ' + firstLine,
      filename,
      basename,
      dirpath,
      add: addCount,
      del: delCount,
      lines,
      hunks
    })
  }

  // Fallback for single chunk without diff --git
  if (blocks.length === 0 && diffText.trim()) {
    const fullLines = diffText.split('\n')
    const { addCount, delCount, lines, hunks } = parseLines(fullLines)
    blocks.push({
      header: 'patch',
      filename: 'changes.diff',
      basename: 'changes.diff',
      dirpath: '',
      add: addCount,
      del: delCount,
      lines,
      hunks
    })
  }

  return blocks
}

/**
 * 从正文或工具调用输出中解析 GitLab Merge Request 链接与编号
 */
export function extractGitLabMRFromText(text?: string, parts?: ChatPart[]): { mrUrl: string; mrIid?: number } | undefined {
  const re = /https?:\/\/[^\s"'`<>]+(?:\/-\/|\/)merge_requests\/(\d+)/
  if (text) {
    const m = text.match(re)
    if (m) {
      return { mrUrl: m[0], mrIid: parseInt(m[1], 10) }
    }
  }
  if (parts && Array.isArray(parts)) {
    for (const p of parts) {
      if (p.output) {
        const m = p.output.match(re)
        if (m) {
          return { mrUrl: m[0], mrIid: parseInt(m[1], 10) }
        }
      }
      if (p.text) {
        const m = p.text.match(re)
        if (m) {
          return { mrUrl: m[0], mrIid: parseInt(m[1], 10) }
        }
      }
    }
  }
  return undefined
}

/**
 * 校验是否为底层运行时或引擎内部协议数据 (必须直接丢弃，严禁泄露到聊天气泡)
 */
export function isInternalProtocolLog(line?: string): boolean {
  if (!line) return false
  const trimmed = line.trim()
  if (!trimmed) return false
  if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('{\\"') && trimmed.endsWith('}'))) {
    return true
  }
  if (
    trimmed.includes('"session_id":') ||
    trimmed.includes('"sessionId":') ||
    trimmed.includes('"conversationRequestId":') ||
    trimmed.includes('"traceparent":') ||
    trimmed.includes('<persisted-output>') ||
    trimmed.includes('--- line 1 keys=') ||
    trimmed.includes('--- line 2 keys=') ||
    trimmed.includes('Output too large') ||
    trimmed.includes('file-history-snapshot') ||
    trimmed.includes('sensitiveUserInputReviewed') ||
    trimmed.includes('__codebuddyLocal') ||
    trimmed.includes('chatcmpl-tool-')
  ) {
    return true
  }
  return false
}

function cleanStageDesc(stage?: string): string | undefined {
  if (!stage) return undefined
  let trimmed = stage.trim()
  if (!trimmed || trimmed.includes('就绪') || trimmed.includes('已完成') || trimmed.includes('已结束')) {
    return undefined
  }
  // 过滤前置 emoji 字符 (如 🤔 ⚡ 🚀 🟢 等)
  trimmed = trimmed.replace(/^[\p{Emoji}\s]+/u, '').trim()
  if (
    !trimmed ||
    trimmed === '正在深度思考分析中...' ||
    trimmed === '正在思考分析中...' ||
    trimmed.includes('正在分析') ||
    trimmed.includes('分析代码')
  ) {
    return 'Thinking'
  }
  return trimmed
}

/**
 * 将 task 及其 logSummary 解析为多轮会话
 */
export function isNativeAgentTask(task: { id?: string; isExternalMirror?: boolean } | null | undefined): boolean {
  return Boolean(task?.isExternalMirror || /^(codex|claude|cc|agy|antigravity|cb|codebuddy|ds|deepseek):/i.test(task?.id || ''))
}

function arePartsEquivalent(a?: ChatPart[], b?: ChatPart[]): boolean {
  if (a === b) return true
  const al = a?.length || 0
  const bl = b?.length || 0
  if (al !== bl) return false
  for (let i = 0; i < al; i++) {
    const pa = a![i]
    const pb = b![i]
    if (
      pa.id !== pb.id ||
      pa.kind !== pb.kind ||
      pa.status !== pb.status ||
      pa.name !== pb.name ||
      pa.text !== pb.text ||
      pa.input !== pb.input ||
      pa.output !== pb.output ||
      pa.startedAt !== pb.startedAt ||
      pa.endedAt !== pb.endedAt
    ) {
      return false
    }
  }
  return true
}

function canReuseChatMessage(prev: ChatMessage | undefined, next: ChatMessage): boolean {
  if (!prev) return false
  return (
    prev.id === next.id &&
    prev.role === next.role &&
    prev.executionId === next.executionId &&
    prev.content === next.content &&
    prev.status === next.status &&
    prev.isWorking === next.isWorking &&
    prev.stageDesc === next.stageDesc &&
    prev.diffSummary === next.diffSummary &&
    prev.isTestingReady === next.isTestingReady &&
    prev.isFailed === next.isFailed &&
    prev.errorMessage === next.errorMessage &&
    prev.timestamp === next.timestamp &&
    prev.messageKind === next.messageKind &&
    prev.senderTaskId === next.senderTaskId &&
    prev.senderEngine === next.senderEngine &&
    prev.senderLabel === next.senderLabel &&
    (prev.attachments?.length || 0) === (next.attachments?.length || 0) &&
    prev.mrInfo?.mrUrl === next.mrInfo?.mrUrl &&
    prev.mrInfo?.status === next.mrInfo?.status &&
    prev.usage?.totalTokens === next.usage?.totalTokens &&
    arePartsEquivalent(prev.parts, next.parts)
  )
}

export function buildChatMessagesFromTask(task: any, prevMessages?: ChatMessage[]): ChatMessage[] {
  if (!task) return []

  const native = isNativeAgentTask(task)
  if (native && !task.chatHistory?.length) return []
  const messages: ChatMessage[] = []
  const prevById = prevMessages && prevMessages.length > 0
    ? new Map(prevMessages.map((m) => [m.id, m]))
    : null
  const pushOrReuse = (next: ChatMessage) => {
    const prev = prevById?.get(next.id)
    messages.push(canReuseChatMessage(prev, next) ? prev! : next)
  }

  // 1. 首条消息：用户发起排障/开发需求
  let initialContent = task.rawContent || task.title || t('chat.sessionPromptFallback')
  if (isInternalProtocolLog(initialContent)) {
    initialContent = task.title || t('chat.sessionPromptFallback')
  }

  // 优先：若服务端已持久化规范的 ChatHistory (由 localagent 引擎直接记录)，优先基于原生完整会话渲染
  if (Array.isArray(task.chatHistory) && task.chatHistory.length > 0) {
    const isRunning = task.status === 'RUNNING'
    const isTesting = task.status === 'TESTING'
    const isMRCreated = task.status === 'MR_CREATED' || Boolean(task.mrUrl)
    const isFailed = task.status === 'FAILED'

    // 单次扫描定位最后一条用户消息与各 assistant 轮次下标，消除 O(N^2) slice/some
    const assistantIndices: number[] = []
    let lastUserIdx = -1
    for (let i = 0; i < task.chatHistory.length; i++) {
      if (task.chatHistory[i].role === 'user') {
        lastUserIdx = i
      } else {
        assistantIndices.push(i)
      }
    }

    let lastCompletedAssistantIdx = -1
    for (let k = assistantIndices.length - 1; k >= 0; k--) {
      const idx = assistantIndices[k]
      const item = task.chatHistory[idx]
      const hasSubsequent = idx < lastUserIdx
      const isThisTurnRunning = isRunning && !hasSubsequent && (idx === task.chatHistory.length - 1 || item.status === 'running')
      if (!isThisTurnRunning) {
        lastCompletedAssistantIdx = idx
        break
      }
    }

    for (let i = 0; i < task.chatHistory.length; i++) {
      const item = task.chatHistory[i]
      const isLast = i === task.chatHistory.length - 1

      if (item.role === 'user') {
        let userContent = item.content || ''
        if (!native) {
          userContent ||= task.title || t('chat.sessionPromptFallback')
          if (isInternalProtocolLog(userContent)) {
            userContent = task.title || t('chat.sessionPromptFallback')
          }
          userContent = userContent.replace(/^💡\s*(人工纠正|用户指示)\s*(\(v\d+\))?:\s*/, '').trim()
          userContent = userContent.replace(/\s*-(agent|repo)\s+\S+/g, '').trim()
          userContent = userContent.replace(/\n*\[附件材料\]:[\s\S]*$/g, '').trim()
          userContent = userContent.replace(/\n*\[附件文件:\s*[^,\]]+,\s*(?:位于本地工作区|本地路径|访问地址)\s*:\s*[^\]]+\]/g, '').trim()

          // 防御式去重：若前一条是完全相同的用户指令，或上一条是无内容的空 assistant 且再前一条是相同指令，折叠消除重复
          const prevMsg = messages.length > 0 ? messages[messages.length - 1] : null
          if (prevMsg && prevMsg.role === 'user' && prevMsg.content.trim() === userContent.trim()) {
            continue
          }
          if (prevMsg && prevMsg.role === 'assistant' && (!prevMsg.content || !prevMsg.content.trim()) && (!prevMsg.parts || prevMsg.parts.length === 0)) {
            const prevUserMsg = messages.length > 1 ? messages[messages.length - 2] : null
            if (prevUserMsg && prevUserMsg.role === 'user' && prevUserMsg.content.trim() === userContent.trim()) {
              messages.pop()
              continue
            }
          }
        }

        pushOrReuse({
          id: item.id || `msg-${task.id}-user-${i}`,
          role: 'user',
          content: userContent,
          attachments: item.attachments || (i === 0 && task.attachments ? task.attachments : undefined),
          timestamp: item.createdAt || task.createdAt || task.updatedAt,
          messageKind: item.messageKind,
          senderTaskId: item.senderTaskId,
          senderEngine: item.senderEngine,
          senderLabel: item.senderLabel,
        })
      } else {
        // 判断当前轮次之后是否已经有后续的用户追问 (用户已追问说明当前轮次早已结束)
        const hasSubsequentUserTurn = i < lastUserIdx
        // 仅在任务处于全局 RUNNING 态、且当前消息是最新一轮 assistant、且后面没有新用户追问时，才可能为 running
        const isThisTurnRunning = isRunning && !hasSubsequentUserTurn && (isLast || item.status === 'running')
        const parts: ChatPart[] = Array.isArray(item.parts) ? item.parts : []

        // Diff 由 daemon 基于受控 Git 基线生成；前端直接按后端结果展示。
        let msgDiffSummary: string | undefined = item.diffSummary
        if (!msgDiffSummary && (i === lastCompletedAssistantIdx || (assistantIndices.length === 1 && !isThisTurnRunning))) {
          msgDiffSummary = task.diffSummary
        }
        const msgDiffStats = parseDiffStats(msgDiffSummary)

        // 计算该 assistant 消息的 GitLab MR 产物
        let msgMrInfo: { mrUrl: string; mrIid?: number; targetBranch?: string; status?: string } | undefined = undefined
        const effectiveMRStatus = (item as any).mrStatus || (task as any).mrStatus || ((task as any).mrMerged ? 'merged' : ((task as any).mrClosed ? 'closed' : undefined))
        if (item.mrUrl) {
          msgMrInfo = {
            mrUrl: item.mrUrl,
            mrIid: item.mrIid,
            targetBranch: task.mrTargetBranch || 'test',
            status: effectiveMRStatus,
          }
        }
        if (!msgMrInfo) {
          const extracted = extractGitLabMRFromText(item.content, parts)
          if (extracted) {
            msgMrInfo = {
              mrUrl: extracted.mrUrl,
              mrIid: extracted.mrIid,
              targetBranch: task.mrTargetBranch || 'test',
              status: effectiveMRStatus,
            }
          }
        }
        if (!msgMrInfo && isMRCreated && task.mrUrl) {
          if (i === lastCompletedAssistantIdx || (assistantIndices.length === 1 && !isThisTurnRunning)) {
            msgMrInfo = {
              mrUrl: task.mrUrl,
              mrIid: task.mrIid,
              targetBranch: task.mrTargetBranch || 'test',
              status: effectiveMRStatus,
            }
          }
        }

        const isTestingReady = !isThisTurnRunning && msgDiffStats.files > 0 && !msgMrInfo && !isMRCreated && !hasSubsequentUserTurn && (isTesting || isLast)
        const isMsgFailed = item.status === 'failed' || (isLast && isFailed)
        const msgErrorMessage = (isLast && isFailed ? (task.errorMessage || t('chat.processInterrupted')) : undefined) || item.error

        pushOrReuse({
          id: item.id || item.executionId || `msg-${task.id}-turn-${i}`,
          executionId: item.executionId,
          role: 'assistant',
          content: item.content || '',
          status: isThisTurnRunning ? 'running' : 'completed',
          parts,
          progressLogs: undefined,
          isWorking: isThisTurnRunning,
          stageDesc: isThisTurnRunning ? (cleanStageDesc(task.currentStage) || 'Thinking') : undefined,
          diffSummary: msgDiffStats.files > 0 ? msgDiffSummary : undefined,
          diffStats: msgDiffStats.files > 0 ? msgDiffStats : undefined,
          isTestingReady,
          isFailed: isMsgFailed,
          errorMessage: msgErrorMessage,
          mrInfo: msgMrInfo,
          usage: item.usage,
          timestamp: item.createdAt || task.updatedAt,
        })
      }
    }

    // 仅当任务处于真实活跃运行态且最后一条消息是用户指令时，才表示模型正在启动中、尚未生成第一个 assistant 消息快照
    const isActuallyRunning = isRunning && (
      Boolean(task.currentExecutionId) ||
      Boolean(task.currentStage && !task.currentStage.includes('完成') && !task.currentStage.includes('停止') && !task.currentStage.includes('失败')) ||
      (task.updatedAt && (Date.now() - new Date(task.updatedAt).getTime() < 3 * 60 * 1000))
    )
    if (isActuallyRunning && messages.length > 0 && messages[messages.length - 1].role === 'user') {
      pushOrReuse({
        id: `msg-${task.id}-running`,
        role: 'assistant',
        content: '',
        parts: [],
        progressLogs: undefined,
        isWorking: true,
        stageDesc: cleanStageDesc(task.currentStage) || 'Thinking',
        timestamp: task.updatedAt,
      })
    }

    return messages
  }

  // 2. 若没有 chatHistory 且无历史日志 (说明尚未从网络拉取完整历史快照)，返回空列表，由详情页呈现平滑骨架占位，杜绝生成虚假首条消息与页面跳动
  if (!task.chatHistory || task.chatHistory.length === 0) {
    if (!task.logSummary || task.logSummary.length === 0) {
      return []
    }
  }
  const diffStats = parseDiffStats(task.diffSummary)

  messages.push({
    id: `msg-${task.id}-init`,
    role: 'user',
    content: initialContent,
    attachments: task.attachments,
    timestamp: task.createdAt,
  })

  const logs: string[] = task.logSummary || []

  // 2. 切分各轮交互 (基于 logSummary 兼容兜底)
  // 规则：
  // "^💡 (人工纠正|用户指示)" 为用户消息起始点
  // 用户消息之后的非用户指示为 Agent 本轮排障
  let currentLogs: string[] = []

  const flushAssistantTurn = (turnIdx: number, isLast: boolean) => {
    if (currentLogs.length === 0 && !isLast) return

    const assistantContentLines: string[] = []
    const progressLines: string[] = []

    for (const log of currentLogs) {
      const trimmed = log.trim()
      if (!trimmed) {
        if (assistantContentLines.length > 0) {
          assistantContentLines.push(log)
        }
        continue
      }

      // 判定是否属于底层工具调用、思考过程或系统启动日志
      const isProgressStep =
        trimmed.startsWith('⚡') ||
        trimmed.startsWith('✓ [工具结果]') ||
        trimmed.startsWith('✓ [tool_') ||
        trimmed.startsWith('💭') ||
        trimmed.startsWith('🚀') ||
        trimmed.startsWith('🌿') ||
        trimmed.startsWith('🧠') ||
        trimmed.startsWith('🔄') ||
        trimmed.startsWith('📋') ||
        trimmed.startsWith('🛑')

      if (isProgressStep) {
        progressLines.push(log)
      } else {
        // 模型真实下发给用户的正文/排查结论/代码解释/自然语言回答，原汁原味转发展示
        assistantContentLines.push(log)
      }
    }

    let assistantContent = assistantContentLines.join('\n').trim()

    // 消除 Codebuddy stream-json 中 assistant 事件与 result 事件导致的双重完全重复
    if (assistantContentLines.length >= 2 && assistantContentLines.length % 2 === 0) {
      const half = assistantContentLines.length / 2
      const firstHalf = assistantContentLines.slice(0, half).join('\n').trim()
      const secondHalf = assistantContentLines.slice(half).join('\n').trim()
      if (firstHalf === secondHalf) {
        assistantContent = firstHalf
      }
    }
    const isRunning = isLast && task.status === 'RUNNING'
    const isTesting = task.status === 'TESTING'
    const isMRCreated = task.status === 'MR_CREATED' || Boolean(task.mrUrl)
    const isFailed = isLast && task.status === 'FAILED'

    messages.push({
      id: `msg-${task.id}-turn-${turnIdx}`,
      role: 'assistant',
      content: assistantContent || (isRunning ? '' : (progressLines.length > 0 ? progressLines[progressLines.length - 1] : '')),
      progressLogs: progressLines,
      isWorking: isRunning,
      stageDesc: isRunning ? (cleanStageDesc(task.currentStage) || 'Thinking') : undefined,
      diffSummary: diffStats.files > 0 ? task.diffSummary : undefined,
      diffStats: diffStats.files > 0 ? diffStats : undefined,
      isTestingReady: isTesting && !isMRCreated,
      isFailed,
      errorMessage: isFailed ? (task.errorMessage || t('chat.processInterrupted')) : undefined,
      mrInfo: isMRCreated && task.mrUrl ? {
        mrUrl: task.mrUrl,
        mrIid: task.mrIid,
        targetBranch: task.mrTargetBranch || 'test',
        status: (task as any).mrStatus || ((task as any).mrMerged ? 'merged' : ((task as any).mrClosed ? 'closed' : undefined)),
      } : undefined,
      timestamp: task.updatedAt,
    })
  }

  let turnIndex = 0
  for (let i = 0; i < logs.length; i++) {
    const log = logs[i]
    const trimmed = log.trim()
    if (!trimmed) continue

    // 过滤底层内部协议原始 JSON 结构
    if (isInternalProtocolLog(trimmed)) {
      continue
    }

    // 仅当开头为人工纠正/用户指示时才切分为用户消息
    if (/^💡\s*(人工纠正|用户指示)/.test(trimmed)) {
      // 先将之前的 Agent 轮次 flush
      if (currentLogs.length > 0) {
        flushAssistantTurn(turnIndex++, false)
        currentLogs = []
      }

      // 提取干净的用户指令正文
      let userPrompt = trimmed.replace(/^💡\s*(人工纠正|用户指示)\s*(\(v\d+\))?:\s*/, '').trim()
      // 去除结尾可能附带的系统参数标记
      userPrompt = userPrompt.replace(/\s*-(agent|repo)\s+\S+/g, '').trim()

      messages.push({
        id: `msg-${task.id}-user-${i}`,
        role: 'user',
        content: userPrompt || trimmed,
        timestamp: task.updatedAt,
      })
    } else {
      currentLogs.push(log)
    }
  }

  // flush 最后一轮
  flushAssistantTurn(turnIndex, true)

  return messages
}

const mdCache = new Map<string, string>()
const MAX_MD_CACHE = 300

function preprocessMarkdown(md: string): string {
  const lines = md.split('\n')
  const merged: string[] = []
  let inCodeBlock = false
  let fenceChar = ''
  let fenceLen = 0

  for (let i = 0; i < lines.length; i++) {
    const rawLine = lines[i]
    const fenceMatch = rawLine.match(/^(?: {0,3})(`{3,}|~{3,})/)

    if (!inCodeBlock) {
      if (fenceMatch) {
        inCodeBlock = true
        fenceChar = fenceMatch[1][0]
        fenceLen = fenceMatch[1].length
        merged.push(rawLine)
        continue
      }
    } else {
      // 处于代码块内，原样保留，绝对不修改或合并任何代码行
      merged.push(rawLine)
      const closeMatch = rawLine.match(/^(?: {0,3})(`{3,}|~{3,})\s*$/)
      if (closeMatch && closeMatch[1][0] === fenceChar && closeMatch[1].length >= fenceLen) {
        inCodeBlock = false
      }
      continue
    }

    // 仅在代码块外部：规范化独立的中文大段落标题（如 "一、代码仓库现状" 或 "二、具体落地方案"）
    const cur = rawLine.replace(/^([一二三四五六七八九十]+、\s*[^\n]+)$/, '### $1')

    if (merged.length === 0) {
      merged.push(cur)
      continue
    }

    const prev = merged[merged.length - 1]

    // 检查 cur 是否为结构性元素（空行、标题、表格、列表、引用、分割线），绝不合并到上一行！
    const isStructural =
      cur.trim() === '' ||
      /^ {0,3}::code-comment\{/.test(cur) ||
      /^#{1,6}\s/.test(cur) ||
      /^\s*\|/.test(cur) ||
      /^\s*(?:[-*+]|\d+\.)\s/.test(cur) ||
      /^\s*>/.test(cur) ||
      /^\s*(?:---|\*\*\*|___)\s*$/.test(cur)

    if (isStructural) {
      merged.push(cur)
      continue
    }

    // 检查 prev 行是否有未闭合的 inline code (奇数个反引号 `)
    const tickCount = (prev.match(/(?<!\\)`/g) || []).length
    const isUnclosedCode = tickCount % 2 !== 0

    // 检查 prev 行是否有未闭合的 bold (奇数个 **)
    const boldCount = (prev.match(/\*\*/g) || []).length
    const isUnclosedBold = boldCount % 2 !== 0

    // 检查 prev 行是否有未闭合的链接 [ ... ]
    const openBrackets = (prev.match(/\[/g) || []).length
    const closeBrackets = (prev.match(/\]/g) || []).length
    const isUnclosedLink = openBrackets > closeBrackets

    if (isUnclosedCode || isUnclosedBold || isUnclosedLink) {
      const c1 = prev.charCodeAt(prev.length - 1)
      const c2 = cur.charCodeAt(0)
      const isCJK = c1 >= 0x4e00 && c1 <= 0x9fff && c2 >= 0x4e00 && c2 <= 0x9fff
      merged[merged.length - 1] = prev + (isCJK ? '' : ' ') + cur
    } else {
      merged.push(cur)
    }
  }

  return merged.join('\n')
}

let activeStreamingRender = false

function highlightCode(rawCode: string, lang: string, skipAutoDetect = false): { html: string; language: string } {
  const normalizedLang = (lang || '').trim().toLowerCase()
  const langAliases: Record<string, string> = {
    golang: 'go',
    shell: 'bash',
    sh: 'bash',
    zsh: 'bash',
    js: 'javascript',
    ts: 'typescript',
    yml: 'yaml',
  }
  const targetLang = langAliases[normalizedLang] || normalizedLang

  if (targetLang && hljs.getLanguage(targetLang)) {
    try {
      const res = hljs.highlight(rawCode, { language: targetLang, ignoreIllegals: true })
      return { html: res.value, language: targetLang }
    } catch {
      // fallback
    }
  }

  if (!normalizedLang && !skipAutoDetect) {
    try {
      const res = hljs.highlightAuto(rawCode, ['go', 'sql', 'json', 'bash', 'yaml', 'typescript'])
      if (res && res.language && res.relevance > 2) {
        return { html: res.value, language: res.language }
      }
    } catch {
      // fallback
    }
  }

  const cleanCode = rawCode
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
  return { html: cleanCode, language: normalizedLang || 'code' }
}

function sanitizeUrl(rawUrl: string): string {
  if (!rawUrl) return ''
  const trimmed = rawUrl.trim()
  if (/^(?:https?:\/\/|mailto:|\/|[a-zA-Z0-9_\-./]+$)/i.test(trimmed)) {
    return escapeHtml(trimmed)
  }
  if (/^data:image\/(?:png|jpeg|jpg|gif|webp);base64,[a-zA-Z0-9+/=]+$/i.test(trimmed)) {
    return trimmed
  }
  return '#'
}

const markedInstance = new Marked({
  gfm: true,
  breaks: false,
  extensions: [reviewCommentsExtension(escapeHtml)],
  renderer: {
    code(token: Tokens.Code) {
      const lang = (token.lang || '').trim()
      const { html: cleanCode, language: resolvedLang } = highlightCode(token.text, lang, activeStreamingRender)
      const displayLang = escapeHtml(lang || (resolvedLang !== 'code' ? resolvedLang : 'code'))
      const safeResolvedLang = escapeHtml(resolvedLang || '')
      return `<div class="chat-code-block"><div class="code-head"><span class="code-lang font-mono">${displayLang}</span><button type="button" class="btn-copy-code" data-action="copy-code">${escapeHtml(t('chat.copyBtn'))}</button></div><pre class="font-mono"><code class="hljs ${safeResolvedLang ? `language-${safeResolvedLang}` : ''}">${cleanCode}</code></pre></div>\n`
    },
    codespan(token: Tokens.Codespan) {
      return `<code class="chat-inline-code">${escapeHtml(token.text)}</code>`
    },
    table(token: Tokens.Table) {
      const html = Renderer.prototype.table.call(this, token)
      return `<div class="chat-table-wrapper">${html.replace('<table', '<table class="chat-table"')}</div>\n`
    },
    image(token: Tokens.Image) {
      const safeSrc = sanitizeUrl(token.href)
      const cleanAlt = escapeHtml(token.text || '')
      const cleanTitle = escapeHtml(token.title || token.text || '')
      return `<span class="chat-img-card" data-action="preview-image" data-src="${safeSrc}" data-title="${cleanAlt}"><span class="chat-img-frame"><img src="${safeSrc}" alt="${cleanAlt}" title="${cleanTitle}" class="chat-img" loading="lazy" /></span>${cleanAlt ? `<span class="chat-img-caption">${cleanAlt}</span>` : ''}</span>`
    },
    link(token: Tokens.Link) {
      const safeHref = sanitizeUrl(token.href)
      const isExternal = /^https?:\/\//i.test(safeHref)
      const target = isExternal ? ' target="_blank" rel="noopener noreferrer"' : ''
      const text = this.parser.parseInline(token.tokens)
      return `<a href="${safeHref}"${target} class="chat-link">${text}${isExternal ? ' ↗' : ''}</a>`
    },
    heading(token: Tokens.Heading) {
      const text = this.parser.parseInline(token.tokens)
      const isCnSection = /^[一二三四五六七八九十]+、/.test(token.text.trim())
      const tag = `h${token.depth}`
      const cls = `chat-heading chat-${tag}${isCnSection ? ' chat-cn-section' : ''}`
      return `<${tag} class="${cls}">${text}</${tag}>\n`
    },
    paragraph(token: Tokens.Paragraph) {
      const text = this.parser.parseInline(token.tokens)
      return `<p class="chat-p">${text}</p>\n`
    },
    list(token: Tokens.List) {
      const tag = token.ordered ? 'ol' : 'ul'
      const cls = token.ordered ? 'chat-ol' : 'chat-ul'
      const startAttr = token.ordered && token.start !== 1 ? ` start="${token.start}"` : ''
      let body = ''
      for (const item of token.items) {
        body += this.listitem(item)
      }
      return `<${tag} class="${cls}"${startAttr}>\n${body}</${tag}>\n`
    },
    listitem(token: Tokens.ListItem) {
      let content = ''
      if (token.tokens) {
        content = this.parser.parse(token.tokens)
      } else {
        content = token.text
      }
      return `<li class="chat-li">${content}</li>\n`
    },
    blockquote(token: Tokens.Blockquote) {
      const body = this.parser.parse(token.tokens)
      return `<blockquote class="chat-quote">${body}</blockquote>\n`
    },
    hr() {
      return '<hr class="chat-hr" />\n'
    }
  }
})

/**
 * 现代、极速、符合 GFM 标准的 Markdown 渲染器 (基于 marked AST，深度对齐 OpenAI Codex 与 Hapi 视觉基线)
 */
export function renderMarkdown(md?: string, options?: { streaming?: boolean }): string {
  if (!md) return ''
  const streaming = Boolean(options?.streaming)
  const cached = mdCache.get(md)
  if (cached !== undefined) {
    // True LRU: refresh recency on cache hit
    mdCache.delete(md)
    mdCache.set(md, cached)
    return cached
  }
  const preprocessed = preprocessMarkdown(md)
  activeStreamingRender = streaming
  let rendered: string
  try {
    rendered = markedInstance.parse(preprocessed) as string
  } finally {
    activeStreamingRender = false
  }
  const sanitized = DOMPurify.sanitize(rendered, {
    ALLOWED_TAGS: [
      'div', 'span', 'p', 'pre', 'code', 'blockquote',
      'ul', 'ol', 'li', 'table', 'thead', 'tbody', 'tr', 'th', 'td',
      'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'br',
      'a', 'img', 'button', 'strong', 'em', 'del', 'sub', 'sup', 'details', 'summary'
    ],
    ALLOWED_ATTR: [
      'class', 'href', 'src', 'alt', 'title', 'target', 'rel',
      'type', 'start', 'loading', 'data-action', 'data-src', 'data-title', 'open'
    ],
    ALLOWED_URI_REGEXP: /^(?:(?:(?:f|ht)tps?|mailto|tel|callto|cid|xmpp):|[^a-z]|[a-z+.\-]+(?:[^a-z+.\-:]|$)|data:image\/(?:png|jpe?g|gif|webp);)/i
  })
  if (!streaming) {
    if (mdCache.size >= MAX_MD_CACHE) {
      const firstKey = mdCache.keys().next().value
      if (firstKey !== undefined) mdCache.delete(firstKey)
    }
    mdCache.set(md, sanitized)
  }
  return sanitized
}

export { resolveAssetUrl } from '@agent/utils/assetUrl'
