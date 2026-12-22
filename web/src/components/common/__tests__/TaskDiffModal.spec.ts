import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import TaskDiffModal from '@agent/components/common/TaskDiffModal.vue'

const SAMPLE_MULTI_FILE_DIFF = [
  'diff --git a/server/auth.go b/server/auth.go',
  '--- a/server/auth.go',
  '+++ b/server/auth.go',
  '@@ -10,3 +10,4 @@ func Verify() {',
  ' \treturn true',
  '+\t// added check',
  ' }',
  'diff --git a/web/src/App.vue b/web/src/App.vue',
  '--- a/web/src/App.vue',
  '+++ b/web/src/App.vue',
  '@@ -1,2 +1,3 @@',
  ' <template>',
  '+  <div class="ok" />',
  ' </template>',
].join('\n')

function buildLargeHunkDiff(lineCount: number): string {
  const lines = [
    'diff --git a/big.txt b/big.txt',
    '--- a/big.txt',
    '+++ b/big.txt',
    `@@ -1,1 +1,${lineCount} @@`,
  ]
  for (let i = 1; i <= lineCount; i++) {
    lines.push(`+line ${i}`)
  }
  return lines.join('\n')
}

describe('TaskDiffModal (Diff review & action workbench)', () => {
  it('supports two-tap revertFile and rollbackRound emits when canMutate is true', async () => {
    const wrapper = mount(TaskDiffModal, {
      props: {
        modelValue: true,
        repoName: 'airhelm',
        diffSummary: SAMPLE_MULTI_FILE_DIFF,
        canMutate: true,
      },
    })

    // Per-file two-tap revert
    const revertBtns = wrapper.findAll('.btn-file-revert')
    expect(revertBtns.length).toBe(2)
    await revertBtns[0].trigger('click')
    expect(revertBtns[0].text()).toContain('Confirm Revert')
    expect(wrapper.emitted('revertFile')).toBeUndefined()

    await revertBtns[0].trigger('click')
    expect(wrapper.emitted('revertFile')).toEqual([['server/auth.go']])

    // Header two-tap rollback all
    const rollbackBtn = wrapper.find('.btn-rollback-all')
    expect(rollbackBtn.exists()).toBe(true)
    await rollbackBtn.trigger('click')
    expect(rollbackBtn.text()).toContain('Confirm Rollback All')
    expect(wrapper.emitted('rollbackRound')).toBeUndefined()

    await rollbackBtn.trigger('click')
    expect(wrapper.emitted('rollbackRound')?.length).toBe(1)
  })

  it('hides revert and rollback actions when canMutate is false', () => {
    const wrapper = mount(TaskDiffModal, {
      props: {
        modelValue: true,
        repoName: 'airhelm',
        diffSummary: SAMPLE_MULTI_FILE_DIFF,
        canMutate: false,
      },
    })

    expect(wrapper.find('.btn-file-revert').exists()).toBe(false)
    expect(wrapper.find('.btn-rollback-all').exists()).toBe(false)
  })

  it('navigates between files with Prev/Next buttons', async () => {
    const wrapper = mount(TaskDiffModal, {
      props: {
        modelValue: true,
        repoName: 'airhelm',
        diffSummary: SAMPLE_MULTI_FILE_DIFF,
      },
    })

    expect(wrapper.find('.file-nav-index').text()).toBe('1/2')
    const navBtns = wrapper.findAll('.btn-file-nav')
    await navBtns[1].trigger('click')
    expect(wrapper.find('.file-nav-index').text()).toBe('2/2')
    await navBtns[0].trigger('click')
    expect(wrapper.find('.file-nav-index').text()).toBe('1/2')
  })

  it('truncates large hunks over 120 lines and expands on click', async () => {
    const wrapper = mount(TaskDiffModal, {
      props: {
        modelValue: true,
        repoName: 'airhelm',
        diffSummary: buildLargeHunkDiff(150),
      },
    })

    expect(wrapper.findAll('.diff-code-row').length).toBe(120)
    const expandBtn = wrapper.find('.btn-expand-hunk-lines')
    expect(expandBtn.exists()).toBe(true)
    expect(expandBtn.text()).toContain('Show remaining 30 lines')

    await expandBtn.trigger('click')
    expect(wrapper.findAll('.diff-code-row').length).toBe(150)
    expect(wrapper.find('.btn-expand-hunk-lines').exists()).toBe(false)
  })

  it('toggles soft line wrap mode with unified gutter/code rows for mobile readability', async () => {
    const wrapper = mount(TaskDiffModal, {
      props: {
        modelValue: true,
        repoName: 'airhelm',
        diffSummary: SAMPLE_MULTI_FILE_DIFF,
      },
    })

    const wrapBtn = wrapper.find('.btn-wrap-toggle')
    expect(wrapBtn.exists()).toBe(true)
    expect(wrapper.find('.hunk-diff-viewer.is-wrapped').exists()).toBe(false)

    await wrapBtn.trigger('click')
    expect(wrapBtn.classes()).toContain('is-active')
    expect(wrapper.find('.hunk-diff-viewer.is-wrapped').exists()).toBe(true)
    expect(wrapper.findAll('.diff-wrapped-row').length).toBeGreaterThan(0)
  })
})
