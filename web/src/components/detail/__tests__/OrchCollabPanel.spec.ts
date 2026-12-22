import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import OrchCollabPanel from '@agent/components/detail/OrchCollabPanel.vue'
import type { AgentTask } from '@agent/api/agent'

function makeTask(overrides: Partial<AgentTask>): AgentTask {
  return {
    id: 'task-1',
    sourceType: 'manual',
    sourceId: '',
    bugId: 0,
    title: 'Subtask',
    severity: '',
    priority: '',
    status: 'FINISHED',
    engine: 'codex',
    repoName: 'airhelm',
    repoPath: '/tmp/airhelm',
    branchName: 'main',
    worktreePath: '/tmp/wt',
    currentVersion: 1,
    currentStage: '',
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    ...overrides,
  }
}

describe('OrchCollabPanel', () => {
  it('renders parent navigation bar when viewing a child session', async () => {
    const wrapper = mount(OrchCollabPanel, {
      props: {
        parentTaskId: 'parent-99',
        currentRound: 2,
        currentMaxRounds: 6,
        children: [],
      },
    })

    const btn = wrapper.find('.orch-parent-btn')
    expect(btn.exists()).toBe(true)
    expect(btn.text()).toContain('Back to Parent Session')
    expect(btn.text()).toContain('Round 2/6')
    await btn.trigger('click')
    expect(wrapper.emitted('open-task')?.[0]).toEqual(['parent-99'])
  })

  it('starts collapsed when all children are done and expands on click', async () => {
    const wrapper = mount(OrchCollabPanel, {
      props: {
        children: [
          makeTask({ id: 'c1', orchLabel: 'reviewer', resolutionComment: 'LGTM, 2 edge cases fixed' }),
        ],
      },
    })

    expect(wrapper.find('.orch-compact-pills').exists()).toBe(true)
    expect(wrapper.find('.orch-child-list').exists()).toBe(false)

    await wrapper.find('.orch-collab-head').trigger('click')
    expect(wrapper.find('.orch-child-list').exists()).toBe(true)
    expect(wrapper.find('.orch-child-snippet').text()).toContain('LGTM, 2 edge cases fixed')

    await wrapper.find('.orch-child-item').trigger('click')
    expect(wrapper.emitted('open-task')?.[0]).toEqual(['c1'])
  })

  it('auto-expands when a child is running or waiting approval', () => {
    const wrapper = mount(OrchCollabPanel, {
      props: {
        children: [
          makeTask({ id: 'c1', orchLabel: 'coder', status: 'RUNNING', currentStage: 'Running unit tests' }),
          makeTask({
            id: 'c2',
            orchLabel: 'reviewer',
            status: 'WAITING_APPROVAL',
            pendingApproval: { id: 'ap-1', promptVersion: 2, summary: 'Needs approval to push branch', requestedAt: '' },
          }),
        ],
      },
    })

    expect(wrapper.find('.orch-child-list').exists()).toBe(true)
    expect(wrapper.find('.orch-summary-text').text()).toContain('1 running')
    expect(wrapper.find('.orch-summary-text').text()).toContain('1 waiting approval')
    const items = wrapper.findAll('.orch-child-item')
    expect(items[0].text()).toContain('Running unit tests')
    expect(items[1].text()).toContain('Needs approval to push branch')
  })
})
