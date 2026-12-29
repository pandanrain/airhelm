import { describe, it, expect, beforeEach } from 'vitest'
import { ensureLocaleLoaded, setLocale } from '@agent/i18n'
import {
  formatRoomMessageContent,
  formatRoomMessageError,
  formatRoomSenderColon,
  formatRoomSenderName,
  formatRoomSystemMessage,
  formatRoomTaskTitle,
} from '../roomI18n'

describe('roomI18n', () => {
  beforeEach(async () => {
    await Promise.all([ensureLocaleLoaded('en'), ensureLocaleLoaded('zh')])
    setLocale('en')
  })

  it('localizes room sender names and default member names in en and zh', () => {
    expect(formatRoomSenderName('系统')).toBe('System')
    expect(formatRoomSenderName('成员')).toBe('Member')
    expect(formatRoomSenderName('成员-9f2a')).toBe('Member-9f2a')
    expect(formatRoomSenderName('Alice')).toBe('Alice')
    expect(formatRoomSenderColon()).toBe(': ')

    setLocale('zh')
    expect(formatRoomSenderName('系统')).toBe('系统')
    expect(formatRoomSenderName('System')).toBe('系统')
    expect(formatRoomSenderName('成员')).toBe('成员')
    expect(formatRoomSenderName('Member-9f2a')).toBe('成员-9f2a')
    expect(formatRoomSenderColon()).toBe('：')
  })

  it('localizes all persisted Chinese system messages when viewing in en', () => {
    expect(
      formatRoomSystemMessage('成员-12ab 创建了群聊「Order War Room」，可把邀请码 ABCD-2345 发给协作成员加入并接入各自的 Agent。')
    ).toBe(
      'Member-12ab created room "Order War Room". Share invite code ABCD-2345 with teammates so they can join and mount their agents.'
    )

    expect(formatRoomSystemMessage('Alice 加入了群聊。')).toBe('Alice joined the room.')
    expect(formatRoomSystemMessage('Alice 退出了群聊。')).toBe('Alice left the room.')
    expect(formatRoomSystemMessage('@devA 已从群聊中移除。')).toBe('@devA was removed from the room.')

    expect(
      formatRoomSystemMessage('成员 将 @devA（claude · imchat · 安全只读）接入了群聊。')
    ).toBe('Member mounted @devA (claude · imchat · Read-only) to the room.')

    expect(
      formatRoomSystemMessage('Alice 将 @qaB（codex · 写入需审批）接入了群聊。')
    ).toBe('Alice mounted @qaB (codex · Ask) to the room.')

    expect(
      formatRoomSystemMessage('Bob 将 @ops（deepseek · 自动执行）接入了群聊。')
    ).toBe('Bob mounted @ops (deepseek · Auto) to the room.')
  })

  it('localizes persisted room agent reply errors and empty fallback content', () => {
    expect(formatRoomMessageError('成员 的设备当前离线，无法响应')).toBe(
      "Member's device is currently offline and cannot respond"
    )
    expect(
      formatRoomMessageError('已达到主人设置的最多回复上限（5/5 次），请联系 @devA 主人调高上限或重置次数')
    ).toBe(
      "Reply cap reached (5/5). Ask @devA's owner to raise the cap or reset the counter."
    )
    expect(formatRoomMessageError('Agent 执行失败')).toBe('Execution failed')
    expect(formatRoomMessageError('设备主人已暂停或拒绝本次执行')).toBe(
      'Device owner paused or rejected this run'
    )
    expect(formatRoomMessageError('Agent 本轮未产出有效文本回复，请查看设备本地任务日志')).toBe(
      'Agent produced no text reply this turn. Check the local task logs on the device.'
    )

    expect(
      formatRoomMessageContent({ kind: 'agent_reply', content: '（已完成处理，未返回正文内容）' })
    ).toBe('(Completed without text output)')
    expect(
      formatRoomMessageContent({ kind: 'system', content: 'Alice 加入了群聊。' })
    ).toBe('Alice joined the room.')
  })

  it('localizes room-dispatched task titles in task lists', () => {
    expect(formatRoomTaskTitle('[群聊] @devA')).toBe('[Room] @devA')
    expect(formatRoomTaskTitle('[群聊] 协作问答')).toBe('[Room] Collaborative Q&A')

    setLocale('zh')
    expect(formatRoomTaskTitle('[群聊] @devA')).toBe('[群聊] @devA')
    expect(formatRoomTaskTitle('[群聊] 协作问答')).toBe('[群聊] 协作问答')
  })
})
