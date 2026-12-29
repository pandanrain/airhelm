import { locale, t } from '@agent/i18n'
import type { RoomMessage } from '@agent/api/rooms'

const RE_MEMBER_SUFFIX = /^(?:成员|Member)-([A-Za-z0-9_-]+)$/
const RE_SYS_CREATED = /^(.+?)\s*创建了群聊「(.+)」，可把邀请码\s+([A-Za-z0-9-]+)\s+发给协作成员加入并接入各自的\s*Agent。$/
const RE_SYS_JOINED = /^(.+?)\s*加入了群聊。$/
const RE_SYS_AGENT_BOUND = /^(.+?)\s*将\s*@([^\s（(]+)[（(](.+?)\s*·\s*(安全只读|写入需审批|自动执行|Read-only|Ask|Auto)[）)]\s*接入了群聊。$/
const RE_SYS_AGENT_REMOVED = /^@([^\s]+)\s*已从群聊中移除。$/
const RE_SYS_LEFT = /^(.+?)\s*退出了群聊。$/

const RE_ERR_OFFLINE = /^(.+?)\s*的设备当前离线，无法响应$/
const RE_ERR_QUOTA = /^已达到主人设置的最多回复上限（(\d+)\/(\d+)\s*次），请联系\s*@([^\s]+)\s*主人调高上限或重置次数$/

function translateApprovalModeLabel(raw: string): string {
  switch (raw) {
    case '写入需审批':
    case 'Ask':
      return t('roomChat.permAsk')
    case '自动执行':
    case 'Auto':
      return t('roomChat.permAuto')
    default:
      return t('roomChat.permReadOnly')
  }
}

export function formatRoomSenderName(name?: string): string {
  const clean = (name || '').trim()
  if (!clean) return ''
  if (clean === '系统' || clean === 'System') {
    return t('roomChat.systemSender')
  }
  if (clean === '成员' || clean === 'Member') {
    return t('roomChat.memberFallback')
  }
  const m = clean.match(RE_MEMBER_SUFFIX)
  if (m) {
    return t('roomChat.memberWithSuffix', { suffix: m[1] })
  }
  return clean
}

export function formatRoomSystemMessage(content?: string): string {
  const raw = (content || '').trim()
  if (!raw) return ''

  let m = raw.match(RE_SYS_CREATED)
  if (m) {
    return t('roomChat.sysCreated', {
      user: formatRoomSenderName(m[1]),
      room: m[2],
      code: m[3],
    })
  }

  m = raw.match(RE_SYS_AGENT_BOUND)
  if (m) {
    return t('roomChat.sysAgentBound', {
      user: formatRoomSenderName(m[1]),
      mention: m[2],
      engine: m[3],
      perm: translateApprovalModeLabel(m[4]),
    })
  }

  m = raw.match(RE_SYS_JOINED)
  if (m) {
    return t('roomChat.sysJoined', { user: formatRoomSenderName(m[1]) })
  }

  m = raw.match(RE_SYS_AGENT_REMOVED)
  if (m) {
    return t('roomChat.sysAgentRemoved', { mention: m[1] })
  }

  m = raw.match(RE_SYS_LEFT)
  if (m) {
    return t('roomChat.sysLeft', { user: formatRoomSenderName(m[1]) })
  }

  return raw
}

export function formatRoomMessageError(error?: string): string {
  const raw = (error || '').trim()
  if (!raw) return ''

  let m = raw.match(RE_ERR_OFFLINE)
  if (m) {
    return t('roomChat.errOwnerOffline', { owner: formatRoomSenderName(m[1]) })
  }

  m = raw.match(RE_ERR_QUOTA)
  if (m) {
    return t('roomChat.errReplyQuotaReached', {
      count: m[1],
      max: m[2],
      mention: m[3],
    })
  }

  if (raw === 'Agent 执行失败') {
    return t('roomChat.failedFallback')
  }
  if (raw === '设备主人已暂停或拒绝本次执行') {
    return t('roomChat.errOwnerRejected')
  }
  if (raw === 'Agent 本轮未产出有效文本回复，请查看设备本地任务日志') {
    return t('roomChat.errNoTextOutput')
  }
  return raw
}

export function formatRoomMessageContent(msg: Pick<RoomMessage, 'kind' | 'content'>): string {
  if (!msg?.content) return ''
  if (msg.kind === 'system') {
    return formatRoomSystemMessage(msg.content)
  }
  const trimmed = msg.content.trim()
  if (trimmed === '（已完成处理，未返回正文内容）') {
    return t('roomChat.emptyReplyFallback')
  }
  return msg.content
}

export function formatRoomSenderColon(): string {
  return locale.value === 'zh' ? '：' : ': '
}

export function formatRoomTaskTitle(title: string): string {
  const trimmed = (title || '').trim()
  if (!trimmed) return ''
  if (trimmed === '[群聊] 协作问答') {
    return t('roomChat.taskTitleCollab')
  }
  if (trimmed.startsWith('[群聊]')) {
    const rest = trimmed.slice('[群聊]'.length).trim()
    return rest ? `${t('roomChat.taskTitlePrefix')} ${rest}` : t('roomChat.taskTitlePrefix')
  }
  return trimmed
}
