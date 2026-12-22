import { computed, ref, type ComputedRef, type Ref } from 'vue'
import { toast } from '@agent/utils/toast'
import type { AgentTask } from '@agent/api/agent'
import { t } from '@agent/i18n'

export interface UseDetailDiffActionsOptions {
  task: Ref<AgentTask | null>
  nativeMirror: ComputedRef<boolean>
  detailApprovalCeiling: ComputedRef<'auto' | 'ask' | 'read-only'>
  isStatusEffectivelyRunning: ComputedRef<boolean>
  actionSubmitting: Ref<boolean>
  sendTaskAction: (id: string, action: string, payload?: any) => Promise<any>
  fetchTask: () => Promise<void> | void
}

/**
 * Diff 工作台变更操作（单文件还原 / 整轮回滚）。
 * 严格限定于 TaskDiffModal 内触发，不侵入对话流状态。
 */
export function useDetailDiffActions(options: UseDetailDiffActionsOptions) {
  const {
    task,
    nativeMirror,
    detailApprovalCeiling,
    isStatusEffectivelyRunning,
    actionSubmitting,
    sendTaskAction,
    fetchTask,
  } = options

  const revertingFile = ref('')
  const rollingBack = ref(false)

  const canMutateDiff = computed(() => {
    if (!task.value) return false
    if (nativeMirror.value) return false
    if (detailApprovalCeiling.value === 'read-only') return false
    if (isStatusEffectivelyRunning.value) return false
    return true
  })

  async function revertDiffFile(filename: string) {
    if (!task.value || !filename || !canMutateDiff.value) return
    if (actionSubmitting.value || revertingFile.value || rollingBack.value) return
    revertingFile.value = filename
    try {
      await sendTaskAction(task.value.id, 'revert_file', { filePath: filename })
      toast.success(t('diff.submittedRevert', { file: filename }))
      await fetchTask()
    } catch (err: any) {
      toast.error(err?.message || t('diff.revertFailed', { file: filename }))
    } finally {
      revertingFile.value = ''
    }
  }

  async function rollbackRoundDiff() {
    if (!task.value || !canMutateDiff.value) return
    if (actionSubmitting.value || revertingFile.value || rollingBack.value) return
    rollingBack.value = true
    try {
      await sendTaskAction(task.value.id, 'rollback_round', {})
      toast.success(t('diff.submittedRollback'))
      await fetchTask()
    } catch (err: any) {
      toast.error(err?.message || t('diff.rollbackFailed'))
    } finally {
      rollingBack.value = false
    }
  }

  return {
    canMutateDiff,
    revertingFile,
    rollingBack,
    revertDiffFile,
    rollbackRoundDiff,
  }
}
