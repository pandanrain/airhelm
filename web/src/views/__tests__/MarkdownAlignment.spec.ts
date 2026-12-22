import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory } from 'vue-router'
import ChatMessageItem from '@agent/components/detail/ChatMessageItem.vue'
import RoomChatView from '@agent/views/RoomChatView.vue'
import * as roomsApi from '@agent/api/rooms'

vi.mock('@agent/api/agent', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@agent/api/agent')>()
  return {
    ...actual,
    getAgentSession: vi.fn().mockResolvedValue({
      authenticated: true,
      devices: [{ deviceId: 'dev_1', name: 'MacBook', online: true }],
    }),
    getAgentStatus: vi.fn().mockResolvedValue({ active: true, clientCount: 1, devices: [] }),
    getAgentEngines: vi.fn().mockResolvedValue({ engines: [] }),
    getAgentTasks: vi.fn().mockResolvedValue({ tasks: [], availableRepos: [] }),
  }
})

vi.mock('@agent/api/rooms', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@agent/api/rooms')>()
  return {
    ...actual,
    getRoomDetail: vi.fn(),
  }
})

const SAMPLE_MD = [
  '核心结论：检查 `payload.target_id` 与 [wish.go](/docs/wish.go)。',
  '',
  '1. 第一条要点',
  '   - 嵌套子项 `msg.from`',
  '',
  '> 引用说明',
  '',
  '| 字段 | 说明 |',
  '| --- | --- |',
  '| target_id | 接收方 UID |',
  '',
  '```go',
  'func check(uid int64) bool { return uid > 0 }',
  '```',
].join('\n')

describe('Console & Room Markdown rendering alignment', () => {
  const writeTextMock = vi.fn().mockResolvedValue(undefined)

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: writeTextMock },
      configurable: true,
    })
  })

  it('renders identical shared markdown classes and code-copy interaction in Console ChatMessageItem', async () => {
    const wrapper = mount(ChatMessageItem, {
      props: {
        msg: {
          id: 'm1',
          role: 'assistant',
          content: SAMPLE_MD,
          timestamp: new Date().toISOString(),
        } as any,
      },
    })
    await flushPromises()

    const mdRoot = wrapper.find('.assistant-content.agent-markdown-body')
    expect(mdRoot.exists()).toBe(true)
    expect(mdRoot.find('.chat-inline-code').text()).toBe('payload.target_id')
    expect(mdRoot.find('a.chat-link').text()).toBe('wish.go')
    expect(mdRoot.find('.chat-ol').exists()).toBe(true)
    expect(mdRoot.find('.chat-quote').exists()).toBe(true)
    expect(mdRoot.find('.chat-table-wrapper .chat-table').exists()).toBe(true)
    expect(mdRoot.find('.chat-code-block').exists()).toBe(true)

    const copyBtn = mdRoot.find('.btn-copy-code')
    expect(copyBtn.exists()).toBe(true)
    await copyBtn.trigger('click')
    await flushPromises()

    expect(writeTextMock).toHaveBeenCalledWith(expect.stringContaining('func check(uid int64) bool'))
    expect(copyBtn.text()).toBe('Copied!')
  })

  it('renders identical shared markdown classes, code-copy, and message-copy in RoomChatView', async () => {
    vi.mocked(roomsApi.getRoomDetail).mockResolvedValue({
      room: {
        id: 'room_1',
        name: '测试群聊',
        inviteCode: 'TEST-1234',
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      },
      mySessionId: 'sess_1',
      myRole: 'owner',
      members: [{ sessionId: 'sess_1', displayName: '木鱼', role: 'owner', joinedAt: new Date().toISOString() }],
      agents: [],
      messages: [
        {
          id: 'rm_1',
          roomId: 'room_1',
          kind: 'user',
          senderName: '木鱼',
          content: '@木鱼个agy 帮忙看下',
          createdAt: new Date().toISOString(),
        },
        {
          id: 'rm_2',
          roomId: 'room_1',
          kind: 'agent',
          senderName: '@木鱼个agy',
          senderEngine: 'antigravity',
          status: 'completed',
          content: SAMPLE_MD,
          createdAt: new Date().toISOString(),
        },
      ],
    } as any)

    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/rooms', name: 'agent-rooms', component: { template: '<div />' } },
        { path: '/rooms/:id', name: 'agent-room-chat', component: RoomChatView },
      ],
    })
    await router.push('/rooms/room_1')
    await router.isReady()

    const wrapper = mount(RoomChatView, {
      global: { plugins: [router] },
    })
    await flushPromises()

    const mdRoot = wrapper.find('.rc-markdown-body.agent-markdown-body')
    expect(mdRoot.exists()).toBe(true)
    expect(mdRoot.find('.chat-inline-code').text()).toBe('payload.target_id')
    expect(mdRoot.find('a.chat-link').text()).toBe('wish.go')
    expect(mdRoot.find('.chat-ol').exists()).toBe(true)
    expect(mdRoot.find('.chat-quote').exists()).toBe(true)
    expect(mdRoot.find('.chat-table-wrapper .chat-table').exists()).toBe(true)
    expect(mdRoot.find('.chat-code-block').exists()).toBe(true)

    const codeCopyBtn = mdRoot.find('.btn-copy-code')
    expect(codeCopyBtn.exists()).toBe(true)
    await codeCopyBtn.trigger('click')
    await flushPromises()
    expect(writeTextMock).toHaveBeenCalledWith(expect.stringContaining('func check(uid int64) bool'))
    expect(codeCopyBtn.text()).toBe('Copied!')

    const msgCopyBtn = wrapper.find('.rc-copy-btn')
    expect(msgCopyBtn.exists()).toBe(true)
    await msgCopyBtn.trigger('click')
    await flushPromises()
    expect(writeTextMock).toHaveBeenLastCalledWith(SAMPLE_MD)
    expect(msgCopyBtn.text()).toContain('Copied!')

    const timeNodes = wrapper.findAll('.rc-time')
    expect(timeNodes.length).toBeGreaterThan(0)
    for (const node of timeNodes) {
      const txt = node.text().trim()
      expect(txt).not.toMatch(/AM|PM|上午|下午/)
      expect(txt).toMatch(/^(\d{2}-\d{2}\s)?\d{2}:\d{2}$/)
    }
  })
})
