import test from 'node:test'
import assert from 'node:assert/strict'
import {
  isStepProgressTool,
  isFocusTool,
  parseUpdateStepsInput,
  parseUpdateFocusInput,
  dedupeToolTarget,
  extractTimelineFromParts
} from '../src/utils/agentTimeline.ts'

test('parseUpdateStepsInput handles full and 300-rune truncated JSON payloads', () => {
  const full = JSON.stringify({
    steps: [
      { status: 'done', title: 'Run tests and commit changes to main' },
      { status: 'in_progress', title: 'Restart service and verify live sandbox' },
      { status: 'pending', title: 'Summarize verification results' }
    ]
  })
  const parsed = parseUpdateStepsInput(full)
  assert.deepEqual(parsed, [
    { status: 'done', title: 'Run tests and commit changes to main' },
    { status: 'in_progress', title: 'Restart service and verify live sandbox' },
    { status: 'pending', title: 'Summarize verification results' }
  ])

  // Simulated legacy airhelm 300-char truncation ending mid-object
  const truncated =
    '{"steps":[{"status":"done","title":"Step one done"},{"status":"in_progress","title":"Step two active"},{"status":"pending","title":"Cut off mid-wa...'
  const recovered = parseUpdateStepsInput(truncated)
  assert.deepEqual(recovered, [
    { status: 'done', title: 'Step one done' },
    { status: 'in_progress', title: 'Step two active' }
  ])
})

test('parseUpdateFocusInput extracts focus text cleanly', () => {
  assert.equal(
    parseUpdateFocusInput('{"focus":"Verifying live health and integration sandbox execution"}'),
    'Verifying live health and integration sandbox execution'
  )
  assert.equal(
    parseUpdateFocusInput('{"focus":"Truncated focus label'),
    'Truncated focus label'
  )
})

test('dedupeToolTarget removes repeated action/target summaries', () => {
  assert.equal(
    dedupeToolTarget('Deploy updated governance binary and web UI', 'Deploy updated governance binary and web UI'),
    ''
  )
  assert.equal(dedupeToolTarget('edit', 'internal/core/integration/service_test.go'), 'internal/core/integration/service_test.go')
})

test('extractTimelineFromParts suppresses focus noise and consolidates latest steps checklist', () => {
  const parts = [
    { id: 't1', kind: 'tool', name: 'edit_file', input: '{"Path":"/app/foo.go"}', status: 'completed' },
    { id: 'f1', kind: 'tool', name: 'update_focus', input: '{"focus":"Editing foo"}', status: 'completed', startedAt: '2026-12-03T10:00:01Z' },
    {
      id: 's1',
      kind: 'tool',
      name: 'update_steps',
      input: JSON.stringify({ steps: [{ status: 'in_progress', title: 'Edit foo' }, { status: 'pending', title: 'Deploy' }] }),
      status: 'completed'
    },
    { id: 'x1', kind: 'text', text: 'Pushed to main', status: 'completed' },
    { id: 't2', kind: 'tool', name: 'run_command', input: '{"CommandLine":"make deploy"}', status: 'completed' },
    { id: 'x2', kind: 'text', text: 'Updated remote config', status: 'completed' },
    {
      id: 's2',
      kind: 'tool',
      name: 'update_steps',
      input: JSON.stringify({ steps: [{ status: 'done', title: 'Edit foo' }, { status: 'in_progress', title: 'Deploy' }] }),
      status: 'completed',
      startedAt: '2026-12-03T10:01:00Z'
    },
    { id: 'f2', kind: 'tool', name: 'update_focus', input: '{"focus":"Verifying live health"}', status: 'running', startedAt: '2026-12-03T10:01:05Z' }
  ]

  assert.equal(isStepProgressTool(parts[2]), true)
  assert.equal(isFocusTool(parts[1]), true)

  const timeline = extractTimelineFromParts(parts, 'msg-1')
  assert.equal(timeline.latestFocus?.text, 'Verifying live health')
  assert.equal(timeline.groups.map(g => g.type).join(','), 'tool_group,text,tool_group,text,steps')

  // update_focus and earlier update_steps must NOT pollute tool_group 1
  assert.equal(timeline.groups[0].tools?.length, 1)
  assert.equal(timeline.groups[0].tools?.[0].id, 't1')

  // Only latest steps checklist is rendered cleanly at its final position
  const stepsGroup = timeline.groups[4]
  assert.equal(stepsGroup.type, 'steps')
  assert.equal(stepsGroup.allDone, false)
  assert.deepEqual(stepsGroup.steps, [
    { status: 'done', title: 'Edit foo' },
    { status: 'in_progress', title: 'Deploy' }
  ])
})
