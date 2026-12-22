import { computed, type ComputedRef, type Ref } from 'vue'
import { toast } from '@agent/utils/toast'
import type { AgentTask, ApprovalRule } from '@agent/api/agent'
import { t } from '@agent/i18n'

export interface RememberApprovalRulePayload {
  kind: 'readonly_test' | 'write_dir'
  pattern?: string
  label?: string
}

export interface UseDetailApprovalOptions {
  task: Ref<AgentTask | null>
  actionSubmitting: Ref<boolean>
  detailDeviceId: ComputedRef<string>
  selectedDeviceId: ComputedRef<string>
  deviceApprovalCeiling: (deviceId: string) => 'auto' | 'ask' | 'read-only'
  isDeviceOwner: (deviceId: string) => boolean
  sendTaskAction: (id: string, action: string, payload?: any) => Promise<any>
  fetchTask: () => Promise<void> | void
}

function isRememberRulePayload(val: unknown): val is RememberApprovalRulePayload {
  return Boolean(
    val &&
    typeof val === 'object' &&
    'kind' in val &&
    ((val as any).kind === 'readonly_test' || (val as any).kind === 'write_dir')
  )
}

export function useDetailApproval(options: UseDetailApprovalOptions) {
  const { task, actionSubmitting, sendTaskAction, fetchTask } = options

  const pendingApproval = computed(() => task.value?.pendingApproval || null)
  const approvalRules = computed<ApprovalRule[]>(() => task.value?.approvalRules || [])

  const detailTargetDeviceId = computed(
    () => options.detailDeviceId.value || task.value?.deviceId || options.selectedDeviceId.value || ''
  )
  const detailApprovalCeiling = computed<'auto' | 'ask' | 'read-only'>(() =>
    options.deviceApprovalCeiling(detailTargetDeviceId.value)
  )
  const isDetailDeviceOwner = computed(() => options.isDeviceOwner(detailTargetDeviceId.value))

  const effectiveApprovalMode = computed<'auto' | 'ask' | 'read-only'>(() => {
    const m = (task.value?.approvalMode || '').toLowerCase()
    const raw: 'auto' | 'ask' | 'read-only' = (m === 'ask' || m === 'read-only') ? m : 'auto'
    if (detailApprovalCeiling.value === 'read-only') return 'read-only'
    if (detailApprovalCeiling.value === 'ask' && raw === 'auto') return 'ask'
    return raw
  })

  const approvalModeLabel = computed(() => {
    if (effectiveApprovalMode.value === 'ask') return 'Ask'
    if (effectiveApprovalMode.value === 'read-only') return 'Read-only'
    return 'Auto'
  })

  async function approveGate(rememberRule?: RememberApprovalRulePayload | Event) {
    if (!task.value || actionSubmitting.value) return
    actionSubmitting.value = true
    const rule = isRememberRulePayload(rememberRule) ? rememberRule : undefined
    const payload = rule ? { rememberRule: rule } : undefined
    try {
      await sendTaskAction(task.value.id, 'approve_gate', payload)
      task.value.status = 'RUNNING'
      task.value.pendingApproval = undefined
      if (rule) {
        const desc = rule.kind === 'write_dir' && rule.pattern
          ? t('detail.approvalRememberedDir', { dir: rule.pattern })
          : t('detail.approvalRememberedReadonly')
        toast.success(desc)
      } else {
        toast.success(t('detail.approvalApproved'))
      }
      fetchTask()
    } catch (err: any) {
      toast.error(err?.message || t('detail.approvalFailed'))
    } finally {
      actionSubmitting.value = false
    }
  }

  async function approveReadOnly() {
    if (!task.value || actionSubmitting.value) return
    actionSubmitting.value = true
    try {
      await sendTaskAction(task.value.id, 'approve_readonly')
      task.value.status = 'RUNNING'
      task.value.approvalMode = 'read-only'
      task.value.pendingApproval = undefined
      toast.success(t('detail.approvalReadonlyOk'))
      fetchTask()
    } catch (err: any) {
      toast.error(err?.message || t('detail.approvalReadonlyFailed'))
    } finally {
      actionSubmitting.value = false
    }
  }

  async function rejectGate() {
    if (!task.value || actionSubmitting.value) return
    actionSubmitting.value = true
    try {
      await sendTaskAction(task.value.id, 'reject_gate')
      task.value.status = 'PAUSED'
      task.value.pendingApproval = undefined
      toast.info(t('detail.approvalRejected'))
      fetchTask()
    } catch (err: any) {
      toast.error(err?.message || t('detail.approvalRejectFailed'))
    } finally {
      actionSubmitting.value = false
    }
  }

  async function cycleApprovalMode() {
    if (!task.value || actionSubmitting.value) return
    if (detailApprovalCeiling.value === 'read-only') {
      toast.info(t('tasks.shareReadonlyTip'))
      return
    }
    const order: Array<'auto' | 'ask' | 'read-only'> =
      detailApprovalCeiling.value === 'ask' ? ['ask', 'read-only'] : ['auto', 'ask', 'read-only']
    const next = order[(order.indexOf(effectiveApprovalMode.value) + 1) % order.length]
    actionSubmitting.value = true
    try {
      await sendTaskAction(task.value.id, 'set_approval_mode', { approval_mode: next, approvalMode: next })
      task.value.approvalMode = next
      toast.success(t('detail.approvalModeSwitched', { mode: next }))
    } catch (err: any) {
      toast.error(err?.message || t('detail.approvalModeFailed'))
    } finally {
      actionSubmitting.value = false
    }
  }

  async function clearApprovalRules(ruleId?: string) {
    if (!task.value || actionSubmitting.value) return
    actionSubmitting.value = true
    const payload = ruleId ? { ruleId } : undefined
    try {
      await sendTaskAction(task.value.id, 'clear_approval_rules', payload)
      if (ruleId) {
        task.value.approvalRules = (task.value.approvalRules || []).filter(r => r.id !== ruleId)
        toast.success(t('detail.approvalRuleRemoved'))
      } else {
        task.value.approvalRules = []
        toast.success(t('detail.approvalRulesCleared'))
      }
      fetchTask()
    } catch (err: any) {
      toast.error(err?.message || t('detail.approvalRulesFailed'))
    } finally {
      actionSubmitting.value = false
    }
  }

  return {
    pendingApproval,
    approvalRules,
    detailTargetDeviceId,
    detailApprovalCeiling,
    isDetailDeviceOwner,
    effectiveApprovalMode,
    approvalModeLabel,
    approveGate,
    approveReadOnly,
    rejectGate,
    cycleApprovalMode,
    clearApprovalRules,
  }
}
