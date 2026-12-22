import { ref, computed, type ComputedRef, type Ref } from 'vue'
import type { AgentTask } from '@agent/api/agent'
import {
  parseDiffStats,
  parseDiffBlocks,
  type ChatMessage,
  type DiffFileBlock,
} from '@agent/utils/agentChat'

export interface UseDetailDiffStateOptions {
  task: Ref<AgentTask | null>
  chatMessages: ComputedRef<ChatMessage[]>
  onBeforeOpenModal?: () => void
}

export function useDetailDiffState(options: UseDetailDiffStateOptions) {
  const isDiffFullscreen = ref(false)
  const diffTab = ref<'modified' | 'all'>('modified')
  const collapsedHunks = ref<Record<string, boolean>>({})
  const showDiffModal = ref(false)
  const selectedDiffFile = ref('')
  const selectedRoundDiff = ref<string | null>(null)
  const expandedDiffFiles = ref<Record<string, boolean>>({})

  const activeDiffSummary = computed(() => {
    if (options.task.value?.diffSummary && options.task.value.diffSummary.trim()) {
      return options.task.value.diffSummary
    }
    for (let i = options.chatMessages.value.length - 1; i >= 0; i--) {
      const m = options.chatMessages.value[i]
      if (m.diffSummary && m.diffSummary.trim()) {
        return m.diffSummary
      }
    }
    return ''
  })

  const modalDiffSummary = computed(() => {
    if (selectedRoundDiff.value !== null) {
      return selectedRoundDiff.value
    }
    return activeDiffSummary.value
  })

  const diffStats = computed(() => {
    const fromSummary = parseDiffStats(activeDiffSummary.value)
    if (fromSummary.files > 0) return fromSummary
    for (let i = options.chatMessages.value.length - 1; i >= 0; i--) {
      const m = options.chatMessages.value[i]
      if (m.diffStats && m.diffStats.files > 0) {
        return m.diffStats
      }
    }
    return fromSummary
  })

  const diffBlocks = computed<DiffFileBlock[]>(() => {
    if (!showDiffModal.value) return []
    return parseDiffBlocks(activeDiffSummary.value)
  })

  const filteredDiffBlocks = computed<DiffFileBlock[]>(() => {
    if (!selectedDiffFile.value) return diffBlocks.value
    return diffBlocks.value.filter(b => b.filename === selectedDiffFile.value)
  })

  function openSpecificFileDiff(filename: string) {
    selectedDiffFile.value = filename
    showDiffModal.value = true
  }

  function isFileExpanded(filename: string): boolean {
    if (expandedDiffFiles.value[filename] !== undefined) {
      return expandedDiffFiles.value[filename]
    }
    const blocks = diffBlocks.value
    if (blocks.length > 0 && blocks[0].filename === filename) {
      return true
    }
    return false
  }

  function toggleFileExpanded(filename: string) {
    const current = isFileExpanded(filename)
    expandedDiffFiles.value[filename] = !current
  }

  const areAllFilesExpanded = computed(() => {
    if (diffBlocks.value.length === 0) return false
    return diffBlocks.value.every(b => isFileExpanded(b.filename))
  })

  function toggleAllFilesExpanded() {
    const target = !areAllFilesExpanded.value
    for (const b of diffBlocks.value) {
      expandedDiffFiles.value[b.filename] = target
    }
  }

  function toggleDiffFullscreen() {
    isDiffFullscreen.value = !isDiffFullscreen.value
    if (isDiffFullscreen.value && diffBlocks.value.length > 0) {
      for (const b of diffBlocks.value) {
        expandedDiffFiles.value[b.filename] = true
      }
    }
  }

  function openChangesModal(diff?: unknown) {
    options.onBeforeOpenModal?.()
    diffTab.value = 'modified'
    selectedRoundDiff.value = typeof diff === 'string' && diff.trim() ? diff : null
    if (diffBlocks.value.length > 0) {
      expandedDiffFiles.value[diffBlocks.value[0].filename] = true
    }
    showDiffModal.value = true
  }

  function openFilesTab() {
    options.onBeforeOpenModal?.()
    diffTab.value = 'all'
    showDiffModal.value = true
  }

  function isHunkCollapsed(key: string): boolean {
    return !!collapsedHunks.value[key]
  }

  function toggleHunk(key: string) {
    collapsedHunks.value[key] = !collapsedHunks.value[key]
  }

  return {
    isDiffFullscreen,
    diffTab,
    collapsedHunks,
    showDiffModal,
    selectedDiffFile,
    selectedRoundDiff,
    activeDiffSummary,
    modalDiffSummary,
    diffStats,
    diffBlocks,
    filteredDiffBlocks,
    expandedDiffFiles,
    openSpecificFileDiff,
    isFileExpanded,
    toggleFileExpanded,
    areAllFilesExpanded,
    toggleAllFilesExpanded,
    toggleDiffFullscreen,
    openChangesModal,
    openFilesTab,
    isHunkCollapsed,
    toggleHunk,
  }
}
