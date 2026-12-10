import type { ChatPart } from '@agent/utils/agentChat'

export type AgentStepStatus = 'pending' | 'in_progress' | 'done' | 'skipped' | 'failed'

export interface AgentStepItem {
  title: string
  status: AgentStepStatus
}

export interface PartGroupItem {
  type: 'text' | 'tool_group' | 'steps'
  id: string
  part?: ChatPart
  tools?: ChatPart[]
  steps?: AgentStepItem[]
  allDone?: boolean
}

export interface TimelineFocusState {
  text: string
  startedAt?: string
  status?: string
}

export interface TimelineStepsState {
  steps: AgentStepItem[]
  startedAt?: string
  allDone: boolean
}

export interface TimelineExtraction {
  groups: PartGroupItem[]
  latestFocus?: TimelineFocusState
  latestSteps?: TimelineStepsState
}

const VALID_STEP_STATUSES = new Set<AgentStepStatus>([
  'pending',
  'in_progress',
  'done',
  'skipped',
  'failed'
])

function normalizeToolName(name?: string): string {
  return (name || '').trim().toLowerCase().replace(/\s+/g, '_')
}

/** Reports whether a tool part represents Antigravity's checklist progress update. */
export function isStepProgressTool(part?: ChatPart): boolean {
  if (!part || part.kind !== 'tool') return false
  return normalizeToolName(part.name) === 'update_steps'
}

/** Reports whether a tool part represents Antigravity's live focus status update. */
export function isFocusTool(part?: ChatPart): boolean {
  if (!part || part.kind !== 'tool') return false
  return normalizeToolName(part.name) === 'update_focus'
}

function unwrapJsonString(raw?: string): string {
  if (!raw) return ''
  let trimmed = raw.trim()
  if (trimmed.startsWith('"') && trimmed.endsWith('"') && trimmed.length > 1) {
    try {
      const inner = JSON.parse(trimmed)
      if (typeof inner === 'string') trimmed = inner.trim()
    } catch {
      // Keep original string if outer unquote fails (e.g. truncated payload)
    }
  }
  return trimmed
}

function normalizeStepItem(raw: unknown): AgentStepItem | null {
  if (!raw || typeof raw !== 'object') return null
  const record = raw as Record<string, unknown>
  const title = typeof record.title === 'string' ? record.title.trim() : ''
  if (!title) return null
  const statusRaw = typeof record.status === 'string' ? record.status.trim().toLowerCase() : 'pending'
  const status: AgentStepStatus = VALID_STEP_STATUSES.has(statusRaw as AgentStepStatus)
    ? (statusRaw as AgentStepStatus)
    : 'pending'
  return { title, status }
}

/**
 * Extracts completed JSON object literals from a partially truncated `{"steps":[...]}` string.
 * Older agent daemons truncate tool input at 300 runes, so recovering complete objects preserves
 * already-closed steps even when the final entry was cut off.
 */
function recoverTruncatedStepObjects(text: string): AgentStepItem[] {
  const arrayStart = text.indexOf('[')
  if (arrayStart < 0) return []
  const items: AgentStepItem[] = []
  let depth = 0
  let objStart = -1
  let inString = false
  let escaped = false

  for (let i = arrayStart + 1; i < text.length; i++) {
    const ch = text[i]
    if (inString) {
      if (escaped) {
        escaped = false
      } else if (ch === '\\') {
        escaped = true
      } else if (ch === '"') {
        inString = false
      }
      continue
    }
    if (ch === '"') {
      inString = true
      continue
    }
    if (ch === '{') {
      if (depth === 0) objStart = i
      depth++
    } else if (ch === '}') {
      if (depth > 0) {
        depth--
        if (depth === 0 && objStart >= 0) {
          const slice = text.slice(objStart, i + 1)
          objStart = -1
          try {
            const step = normalizeStepItem(JSON.parse(slice))
            if (step) items.push(step)
          } catch {
            // Ignore malformed fragment
          }
        }
      }
    }
  }
  return items
}

/** Parses `update_steps` tool input JSON into normalized checklist steps. */
export function parseUpdateStepsInput(input?: string): AgentStepItem[] {
  const text = unwrapJsonString(input)
  if (!text) return []
  try {
    const parsed = JSON.parse(text)
    const rawSteps = Array.isArray(parsed) ? parsed : parsed?.steps
    if (Array.isArray(rawSteps)) {
      return rawSteps.map(normalizeStepItem).filter((s): s is AgentStepItem => s !== null)
    }
  } catch {
    return recoverTruncatedStepObjects(text)
  }
  return []
}

/** Parses `update_focus` tool input JSON into the concise active focus label. */
export function parseUpdateFocusInput(input?: string): string {
  const text = unwrapJsonString(input)
  if (!text) return ''
  try {
    const parsed = JSON.parse(text)
    if (typeof parsed?.focus === 'string') {
      return parsed.focus.trim()
    }
  } catch {
    const match = text.match(/"focus"\s*:\s*"((?:\\.|[^"\\])*)/)
    if (match?.[1]) {
      return match[1].replace(/\\"/g, '"').trim()
    }
  }
  return ''
}

/** Avoids repeating identical action & target strings when toolSummary was mapped into both fields. */
export function dedupeToolTarget(action?: string, target?: string): string {
  const cleanTarget = (target || '').trim()
  if (!cleanTarget) return ''
  const normAction = (action || '').trim().replace(/\s+/g, ' ').toLowerCase()
  const normTarget = cleanTarget.replace(/\s+/g, ' ').toLowerCase()
  if (normAction && normAction === normTarget) {
    return ''
  }
  return cleanTarget
}

/**
 * Groups an assistant turn's chronological parts into text blocks, collapsible tool groups,
 * a single consolidated checklist card (`update_steps` at its latest position), and live focus state.
 */
export function extractTimelineFromParts(
  parts?: ChatPart[],
  msgId?: string,
  shouldIgnoreLog?: (line?: string) => boolean
): TimelineExtraction {
  if (!parts || parts.length === 0) {
    return { groups: [] }
  }

  let latestFocus: TimelineFocusState | undefined
  let lastStepsIdx = -1
  let lastStepsParsed: AgentStepItem[] = []

  for (let i = 0; i < parts.length; i++) {
    const part = parts[i]
    if (isFocusTool(part)) {
      const focusText = parseUpdateFocusInput(part.input)
      if (focusText) {
        latestFocus = {
          text: focusText,
          startedAt: part.startedAt,
          status: part.status
        }
      }
    } else if (isStepProgressTool(part)) {
      const parsed = parseUpdateStepsInput(part.input)
      if (parsed.length > 0) {
        lastStepsIdx = i
        lastStepsParsed = parsed
      }
    }
  }

  const groups: PartGroupItem[] = []
  let currentTools: ChatPart[] = []

  const flushTools = () => {
    if (currentTools.length > 0) {
      groups.push({
        type: 'tool_group',
        id: `tg-${msgId || 'msg'}-${groups.length}`,
        tools: [...currentTools]
      })
      currentTools = []
    }
  }

  for (let i = 0; i < parts.length; i++) {
    const part = parts[i]
    if (isFocusTool(part)) {
      continue
    }
    if (isStepProgressTool(part)) {
      if (i === lastStepsIdx && lastStepsParsed.length > 0) {
        flushTools()
        const allDone = lastStepsParsed.every(s => s.status === 'done' || s.status === 'skipped')
        groups.push({
          type: 'steps',
          id: `steps-${msgId || 'msg'}-${i}`,
          part,
          steps: lastStepsParsed,
          allDone
        })
      }
      continue
    }
    if (part.kind === 'tool') {
      currentTools.push(part)
    } else if (part.kind === 'log') {
      if (!part.text || !part.text.trim() || shouldIgnoreLog?.(part.text)) {
        continue
      }
      currentTools.push(part)
    } else if (part.kind === 'text') {
      if (part.text && part.text.trim()) {
        flushTools()
        groups.push({
          type: 'text',
          id: part.id || `text-${msgId || 'msg'}-${groups.length}`,
          part
        })
      }
    }
  }
  flushTools()

  const latestSteps =
    lastStepsIdx >= 0 && lastStepsParsed.length > 0
      ? {
          steps: lastStepsParsed,
          startedAt: parts[lastStepsIdx]?.startedAt,
          allDone: lastStepsParsed.every(s => s.status === 'done' || s.status === 'skipped')
        }
      : undefined

  return {
    groups,
    latestFocus,
    latestSteps
  }
}
