import { describe, it, expect } from 'vitest'
import {
  buildChatMessagesFromTask,
  describeExecutionFailure,
  parseDiffStats,
  renderMarkdown,
  type ChatMessage,
} from '../agentChat'
import type { AgentTask } from '@agent/api/agent'

const ALL_ENGINES = ['antigravity', 'codex', 'deepseek', 'codebuddy', 'claude'] as const

function makeTask(engine: string, tailText: string): AgentTask {
  return {
    id: `task-${engine}`,
    engine,
    status: 'RUNNING',
    currentStage: 'Running',
    createdAt: '2026-12-20T10:00:00Z',
    updatedAt: '2026-12-20T10:01:00Z',
    chatHistory: [
      {
        role: 'user',
        content: 'Investigate performance issue',
        createdAt: '2026-12-20T10:00:00Z',
      },
      {
        role: 'assistant',
        content: 'Found the bottleneck in loop.',
        createdAt: '2026-12-20T10:00:20Z',
        parts: [
          { id: 'p-read', kind: 'tool', name: 'read_file', status: 'completed', input: 'a.ts', output: 'ok' },
          { id: 'p-txt1', kind: 'text', text: 'Found the bottleneck in loop.' },
        ],
      },
      {
        role: 'user',
        content: 'Please optimize it',
        createdAt: '2026-12-20T10:00:30Z',
      },
      {
        role: 'assistant',
        content: tailText,
        createdAt: '2026-12-20T10:01:00Z',
        parts: [
          { id: 'p-txt2', kind: 'text', text: tailText },
        ],
      },
    ],
  } as AgentTask
}

describe('conversation stream smoothness optimizations', () => {
  it.each(ALL_ENGINES)('reuses unchanged prefix ChatMessage references across streaming updates for %s', (engine) => {
    const first = buildChatMessagesFromTask(makeTask(engine, 'Patching...'))
    expect(first.length).toBe(4)

    const second = buildChatMessagesFromTask(makeTask(engine, 'Patching... done!'), first)
    expect(second.length).toBe(4)

    // Historical prefix messages (indices 0, 1, 2) must keep exact object identity
    expect(second[0]).toBe(first[0])
    expect(second[1]).toBe(first[1])
    expect(second[2]).toBe(first[2])
    // Only the mutated tail message is rebuilt
    expect(second[3]).not.toBe(first[3])
    expect(second[3].content).toBe('Patching... done!')
    expect(second[3].isWorking).toBe(true)
  })

  it('rebuilds prefix message when a historical part changes status or output', () => {
    const t1 = makeTask('codex', 'streaming...')
    const first = buildChatMessagesFromTask(t1)

    const t2 = makeTask('codex', 'streaming...')
    t2.chatHistory![1].parts![0].output = 'updated output'
    const second: ChatMessage[] = buildChatMessagesFromTask(t2, first)

    expect(second[0]).toBe(first[0])
    expect(second[1]).not.toBe(first[1])
  })

  it('returns cached stable DiffStats for empty and repeated diffs', () => {
    const empty1 = parseDiffStats('')
    const empty2 = parseDiffStats(undefined)
    expect(empty1).toBe(empty2)
    expect(empty1).toMatchObject({ files: 0, add: 0, del: 0, fileList: [] })

    const diff = 'diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1,2 @@\n a\n+b\n'
    const s1 = parseDiffStats(diff)
    const s2 = parseDiffStats(diff)
    expect(s1).toBe(s2)
    expect(s1).toMatchObject({ files: 1, add: 1, del: 0, fileList: ['x.go'] })
  })

  it('skips highlightAuto during streaming without polluting final cached markdown output', () => {
    const md = '```\nconst x = 1 + 2;\nconsole.log(x);\n```'
    const streamingHtml = renderMarkdown(md, { streaming: true })
    const finalHtml = renderMarkdown(md, { streaming: false })

    expect(streamingHtml).toContain('const x = 1 + 2;')
    expect(finalHtml).toContain('const x = 1 + 2;')
    // Final render must not be polluted by the unhighlighted streaming output
    expect(streamingHtml).not.toContain('hljs-')
  })

  it('skips Electron codesign stderr noise when extracting failure details', () => {
    const res = describeExecutionFailure('exit status 1', '', [
      {
        id: 'log-1',
        kind: 'log',
        text: [
          '[1222/154630.452022:ERROR:electron/shell/common/mac/codesign_util.cc:149] SecCodeCheckValidity: Error Domain=NSOSStatusErrorDomain Code=-67034 "(null)" (-67034)',
          'session "session-e311a54f" runs under agent preset "standard", which the one-shot runner does not compose',
          'dsh: session "session-e311a54f" runs under agent preset "standard", which the one-shot runner does not compose',
        ].join('\n'),
      },
    ])
    expect(res.kind).toBe('failed')
    expect(res.message).not.toContain('SecCodeCheckValidity')
    expect(res.message).toContain('runs under agent preset "standard"')
  })

  it('classifies DeepSeek credential errors as auth failures', () => {
    const res = describeExecutionFailure('exit status 1', '', [
      {
        id: 'log-cred',
        kind: 'log',
        text: 'dsh: MISSING_CREDENTIAL: llm-deepseek: no API key for provider route "deepseek-official"',
      },
    ])
    expect(res.kind).toBe('auth')
  })
})
