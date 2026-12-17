<template>
  <div>
    <!-- Rename Session Modal -->
    <div v-if="showRename" class="confirm-overlay" @click.self="$emit('update:showRename', false)">
      <div class="confirm-modal-box rename-modal-box">
        <div class="confirm-modal-title">Rename Session</div>
        <div class="rename-input-wrap">
          <input
            v-model="renameTitleInput"
            type="text"
            maxlength="100"
            placeholder="Enter session title..."
            class="rename-text-input"
            @keydown.enter.prevent="handleRename"
          />
        </div>
        <div class="confirm-modal-actions">
          <button type="button" class="btn-confirm-cancel" @click="$emit('update:showRename', false)">Cancel</button>
          <button
            type="button"
            class="btn-confirm-primary"
            :disabled="!renameTitleInput.trim() || renaming"
            @click="handleRename"
          >
            <span v-if="renaming" class="spin">⏳</span>
            <span v-else>Save</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Delete Confirm Modal -->
    <div v-if="showDelete" class="confirm-overlay" @click.self="$emit('update:showDelete', false)">
      <div class="confirm-modal-box">
        <div class="confirm-modal-icon">⚠️</div>
        <div class="confirm-modal-title">{{ nativeMirror ? 'Remove from Console?' : 'Delete Session?' }}</div>
        <div v-if="nativeMirror" class="confirm-modal-desc">This removes the mirrored session from this console. Local app history and workspace remain untouched.</div>
        <div v-else class="confirm-modal-desc">
          This permanently removes the session and cleans up its temporary git worktree on the host. To hide it while keeping workspace state, archive it instead.
        </div>
        <div class="confirm-modal-actions">
          <button type="button" class="btn-confirm-cancel" @click="$emit('update:showDelete', false)">Cancel</button>
          <button type="button" class="btn-confirm-archive" @click="handleArchive">Archive</button>
          <button type="button" class="btn-confirm-delete" :disabled="deleting" @click="$emit('confirmDelete')">
            <span v-if="deleting" class="spin">⏳</span>
            <span v-else>{{ nativeMirror ? 'Remove' : 'Delete' }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'

const props = defineProps<{
  showRename: boolean
  showDelete: boolean
  nativeMirror?: boolean
  initialTitle?: string
  renaming?: boolean
  deleting?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:showRename', val: boolean): void
  (e: 'update:showDelete', val: boolean): void
  (e: 'confirmRename', newTitle: string): void
  (e: 'confirmArchive'): void
  (e: 'confirmDelete'): void
}>()

const renameTitleInput = ref(props.initialTitle || '')

watch(() => props.initialTitle, (val) => {
  if (val !== undefined) renameTitleInput.value = val
})

watch(() => props.showRename, (val) => {
  if (val && props.initialTitle !== undefined) {
    renameTitleInput.value = props.initialTitle
  }
})

function handleRename() {
  const t = renameTitleInput.value.trim()
  if (t) {
    emit('confirmRename', t)
  }
}

function handleArchive() {
  emit('update:showDelete', false)
  emit('confirmArchive')
}
</script>

<style scoped>
.confirm-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.45);
  backdrop-filter: blur(4px);
  z-index: 2100;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.confirm-modal-box {
  background: var(--agent-surface, #ffffff);
  border-radius: 16px;
  padding: 20px 18px 16px 18px;
  width: 100%;
  max-width: 320px;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.15);
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

.confirm-modal-icon {
  font-size: 28px;
  margin-bottom: 8px;
}

.confirm-modal-title {
  font-size: 16px;
  font-weight: 700;
  color: var(--agent-text, #111827);
  margin-bottom: 6px;
}

.confirm-modal-desc {
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
  line-height: 1.5;
  margin-bottom: 16px;
}

.confirm-modal-actions {
  display: flex;
  gap: 8px;
  width: 100%;
}

.btn-confirm-cancel {
  flex: 1;
  padding: 8px 0;
  border-radius: 8px;
  background: var(--agent-soft, #f3f4f6);
  border: 1px solid var(--agent-border, #e5e7eb);
  color: var(--agent-text-secondary, #4b5563);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.btn-confirm-archive {
  flex: 1;
  padding: 8px 0;
  border-radius: 8px;
  background: var(--agent-amber-surface, #fef3c7);
  border: 1px solid var(--agent-amber-border, #fde68a);
  color: var(--agent-amber-text, #b45309);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.btn-confirm-delete {
  flex: 1.2;
  padding: 8px 0;
  border-radius: 8px;
  background: #dc2626;
  border: none;
  color: #ffffff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.rename-modal-box {
  align-items: stretch;
  text-align: left;
}

.rename-input-wrap {
  margin: 12px 0 16px 0;
  width: 100%;
}

.rename-text-input {
  width: 100%;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--agent-border-strong, #d1d5db);
  background: var(--agent-bg, #ffffff);
  font-size: 14px;
  color: var(--agent-text, #111827);
  outline: none;
  box-sizing: border-box;
}

.rename-text-input:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.15);
}

.btn-confirm-primary {
  flex: 1;
  padding: 8px 0;
  border-radius: 8px;
  background: #2563eb;
  border: none;
  color: #ffffff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.btn-confirm-primary:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.spin {
  display: inline-block;
  animation: spin 1s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
</style>
