<template>
  <div class="room-chat-page">
    <header class="rc-header">
      <div class="rc-header-inner">
        <button type="button" class="rc-icon-btn" @click="router.push('/rooms')" :title="t('nav.backToRooms')">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="15 18 9 12 15 6"></polyline>
          </svg>
        </button>

        <div class="rc-title-block">
          <div class="rc-title">{{ snapshot?.room.name || t('roomChat.loadingRoom') }}</div>
          <div v-if="snapshot" class="rc-subtitle">
            <span>{{ t('rooms.membersCount', { count: snapshot.members.length }) }}</span>
            <span>·</span>
            <span>{{ t('rooms.agentsOnline', { online: onlineAgentsCount, total: snapshot.agents.length }) }}</span>
          </div>
        </div>

        <div class="rc-header-actions">
          <button
            v-if="snapshot"
            type="button"
            class="rc-pill-btn rc-invite-btn"
            :title="t('roomChat.copyInviteTitle')"
            :aria-label="t('roomChat.copyInviteTitle')"
            @click="copyInviteLink"
          >
            <svg class="rc-pill-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
              <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
            </svg>
            <span class="rc-pill-text-full">{{ t('roomChat.inviteCodePrefix', { code: snapshot.room.inviteCode }) }}</span>
          </button>
          <button
            type="button"
            class="rc-pill-btn rc-manage-btn is-primary"
            :title="t('roomChat.manageBtn', { members: snapshot?.members.length || 0, agents: snapshot?.agents.length || 0 })"
            :aria-label="t('roomChat.manageBtn', { members: snapshot?.members.length || 0, agents: snapshot?.agents.length || 0 })"
            @click="openManageDrawer"
          >
            <svg class="rc-pill-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
              <circle cx="9" cy="7" r="4" />
              <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
              <path d="M16 3.13a4 4 0 0 1 0 7.75" />
            </svg>
            <span class="rc-pill-text-full">{{ t('roomChat.manageBtn', { members: snapshot?.members.length || 0, agents: snapshot?.agents.length || 0 }) }}</span>
            <span class="rc-pill-text-short">{{ snapshot?.agents.length || 0 }}</span>
          </button>
          <SettingsMenuButton v-if="agentAuth.authenticated" />
        </div>
      </div>

      <!-- 快捷 @Agent 状态条 -->
      <div v-if="snapshot && snapshot.agents.length > 0" class="rc-agent-bar">
        <button
          v-for="ag in snapshot.agents"
          :key="ag.id"
          type="button"
          class="rc-agent-chip"
          :class="{ 'is-online': ag.online, 'is-mine': ag.ownerSessionId === snapshot.mySessionId }"
          :title="t('roomChat.agentTooltip', { owner: formatRoomSenderName(ag.ownerName) || t('roomChat.memberFallback'), engine: ag.engine, repo: agentRepos(ag).length > 0 ? ' · ' + agentRepos(ag).join(', ') : '', perm: permLabel(ag.approvalMode) })"
          @click="insertMention(ag.mentionName)"
        >
          <span class="rc-dot"></span>
          <span class="rc-mention">@{{ ag.mentionName }}</span>
        </button>
        <button
          type="button"
          class="rc-agent-chip is-all"
          :title="t('roomChat.allAgentsTitle')"
          @click="insertMention('all')"
        >
          <span>@all</span>
        </button>
      </div>
    </header>

    <div v-if="!agentAuth.initialized" class="rc-center-msg">{{ t('common.checkingSession') }}</div>
    <div v-else-if="!agentAuth.authenticated" class="rc-pair-wrap">
      <AgentPairCard @paired="onPaired" />
    </div>
    <div v-else-if="loadError" class="rc-center-msg is-error">{{ loadError }}</div>

    <template v-else-if="snapshot">
      <!-- 群聊消息时间线（仅展示最终回调结果，不展示中间思考与工具细节） -->
      <main ref="messagesScrollRef" class="rc-messages-scroll" @scroll="handleMessagesScroll">
        <div class="rc-messages-inner">
          <div v-if="snapshot.agents.length === 0" class="rc-onboard-banner">
            <div>{{ t('roomChat.emptyAgentsBanner') }}</div>
            <button type="button" class="rc-onboard-btn" @click="openManageDrawer">{{ t('roomChat.emptyAgentsBtn') }}</button>
          </div>

          <div v-for="msg in snapshot.messages" :key="msg.id" class="rc-msg-row" :class="rowClass(msg)">
            <div v-if="msg.kind === 'system'" class="rc-system-pill">
              {{ formatRoomSystemMessage(msg.content) }}
            </div>

            <div v-else-if="msg.kind === 'user'" class="rc-user-bubble-wrap">
              <div class="rc-sender-meta is-right">
                <span>{{ formatRoomSenderName(msg.senderName) }}</span>
                <span class="rc-time">{{ formatTime(msg.createdAt) }}</span>
              </div>
              <div v-if="msg.attachments && msg.attachments.length > 0" class="rc-msg-images is-right">
                <button
                  v-for="(att, idx) in msg.attachments"
                  :key="att.key || att.url || idx"
                  type="button"
                  class="rc-msg-image-btn"
                  :title="t('composer.previewTileTitle', { name: att.name || t('chat.imageAlt') })"
                  @click="openImagePreview(resolveAttachmentSrc(att), att.name || t('chat.imageAlt'))"
                >
                  <img :src="resolveAttachmentSrc(att)" :alt="att.name || t('chat.imageAlt')" class="rc-msg-image" />
                </button>
              </div>
              <div v-if="msg.content" class="rc-user-bubble">{{ msg.content }}</div>
            </div>

            <div v-else class="rc-agent-bubble-wrap">
              <div class="rc-sender-meta">
                <span class="rc-agent-badge">{{ msg.senderName }}</span>
                <span v-if="msg.senderEngine" class="rc-engine-pill">{{ msg.senderEngine }}</span>
                <span class="rc-time">{{ formatTime(msg.createdAt) }}</span>
              </div>

              <div class="rc-agent-card" :class="`is-${msg.status || 'completed'}`">
                <template v-if="msg.status === 'pending' || msg.status === 'running'">
                  <div class="rc-status-line">
                    <span class="rc-spinner"></span>
                    <span>{{ msg.status === 'pending' ? t('roomChat.pendingText') : t('roomChat.runningText') }}</span>
                  </div>
                  <div v-if="msg.status === 'running' && msg.content" class="rc-live-log">
                    {{ msg.content }}
                  </div>
                </template>
                <template v-else-if="msg.status === 'waiting_approval'">
                  <div class="rc-status-line is-approval">
                    <span>{{ t('roomChat.approvalText') }}</span>
                  </div>
                  <div v-if="msg.content" class="rc-live-log">
                    {{ msg.content }}
                  </div>
                </template>
                <div v-else-if="msg.status === 'failed'" class="rc-status-line is-failed">
                  <span>⚠️ {{ formatRoomMessageError(msg.error) || t('roomChat.failedFallback') }}</span>
                </div>
                <div
                  v-else
                  class="rc-markdown-body agent-markdown-body"
                  @click="handleMarkdownClick"
                  v-html="renderMarkdown(formatRoomMessageContent(msg))"
                ></div>
              </div>
              <div v-if="msg.content && (!msg.status || msg.status === 'completed')" class="rc-msg-actions">
                <button
                  type="button"
                  class="rc-copy-btn"
                  :class="{ 'is-copied': copiedMsgId === msg.id }"
                  :title="t('roomChat.copyReplyTitle')"
                  @click="copyMessageContent(msg.content, msg.id)"
                >
                  <svg v-if="copiedMsgId !== msg.id" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="9" y="9" width="13" height="13" rx="2" ry="2"/>
                    <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>
                  </svg>
                  <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                    <polyline points="20 6 9 17 4 12"/>
                  </svg>
                  <span>{{ copiedMsgId === msg.id ? t('chat.copiedBtn') : t('chat.copyBtn') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </main>

      <div v-if="hasUnreadNewMessages" class="rc-new-msg-bar">
        <button type="button" class="rc-new-msg-pill" @click="jumpToLatestMessages">
          {{ t('roomChat.newMessagesPill') }}
        </button>
      </div>

      <!-- 底部 @mention 与图片输入区 -->
      <footer class="rc-composer-wrap" @dragover.prevent @drop.prevent="handleComposerDrop">
        <div v-if="pendingImages.length > 0" class="rc-pending-images">
          <div
            v-for="(img, idx) in pendingImages"
            :key="img.id"
            class="rc-pending-tile"
            :class="`is-${img.status}`"
            :title="img.status === 'error' ? (img.errorMessage || t('composer.uploadFailedTitle')) : t('composer.previewTileTitle', { name: img.name })"
            @click="handlePendingImageClick(img)"
          >
            <img :src="img.previewUrl || img.url" :alt="img.name" />
            <div v-if="img.status === 'uploading'" class="rc-tile-overlay">
              <span class="rc-spinner"></span>
            </div>
            <div v-else-if="img.status === 'error'" class="rc-tile-overlay is-error">{{ t('common.retry') }}</div>
            <button type="button" class="rc-tile-remove" :title="t('composer.removeAttachment')" @click.stop="removePendingImage(idx)">×</button>
          </div>
        </div>

        <div class="rc-composer-inner">
          <div v-if="showMentionMenu && filteredMentionAgents.length > 0" class="rc-mention-popup">
            <button
              v-for="(ag, idx) in filteredMentionAgents"
              :key="ag.id"
              type="button"
              class="rc-mention-option"
              :class="{ 'is-active': idx === mentionMenuIndex }"
              @mousedown.prevent="applyMentionAutocomplete(ag.mentionName)"
            >
              <span class="rc-dot" :class="{ 'is-online': ag.online }"></span>
              <span class="rc-opt-name">@{{ ag.mentionName }}</span>
              <span class="rc-opt-meta">{{ formatRoomSenderName(ag.ownerName) }} · {{ ag.engine }}</span>
            </button>
          </div>

          <input
            ref="imageInputRef"
            type="file"
            accept="image/*"
            multiple
            class="rc-hidden-input"
            @change="handleImageFileChange"
          />
          <button
            type="button"
            class="rc-attach-btn"
            :title="t('roomChat.uploadImgTitle')"
            @click="triggerImagePicker"
          >
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <rect x="3" y="3" width="18" height="18" rx="3" ry="3"></rect>
              <circle cx="8.5" cy="8.5" r="1.5"></circle>
              <polyline points="21 15 16 10 5 21"></polyline>
            </svg>
          </button>

          <textarea
            ref="composerRef"
            v-model="draft"
            rows="1"
            class="rc-textarea"
            :placeholder="t('roomChat.composerPlaceholder')"
            @input="handleDraftInput"
            @paste="handleComposerPaste"
            @keydown="handleComposerKeydown"
          ></textarea>
          <button
            type="button"
            class="rc-send-btn"
            :disabled="!canSend"
            @click="handleSend"
          >
            {{ sending ? t('roomChat.sendingBtn') : hasUploadingImages ? t('roomChat.uploadingBtn') : t('roomChat.sendBtn') }}
          </button>
        </div>
      </footer>
    </template>

    <ImagePreviewLightbox
      :image-url="previewImageUrl"
      :title="previewImageTitle"
      @close="closeImagePreview"
    />

    <!-- 从下往上弹出的群 Agent 管理抽屉 -->
    <Transition name="rc-sheet">
      <div v-if="showManageDrawer && snapshot" class="rc-sheet-mask" @click.self="showManageDrawer = false">
        <section class="rc-sheet-panel" role="dialog" aria-modal="true" :aria-label="t('roomChat.drawerAria')">
          <div class="rc-sheet-handle" aria-hidden="true"></div>
          <div class="rc-sheet-head">
            <div>
              <h2>{{ t('roomChat.drawerTitle') }}</h2>
              <p class="rc-sheet-sub">{{ t('roomChat.drawerSub') }}</p>
            </div>
            <button type="button" class="rc-close-btn" :aria-label="t('common.close')" @click="showManageDrawer = false">✕</button>
          </div>

          <div class="rc-sheet-body">
            <section class="rc-sheet-section">
              <div class="rc-sec-head">
                <span class="rc-sec-title">{{ t('roomChat.membersSection', { count: snapshot.members.length }) }}</span>
              </div>
              <div class="rc-members-row">
                <span v-for="m in snapshot.members" :key="m.sessionId" class="rc-member-pill" :class="{ 'is-me': m.sessionId === snapshot.mySessionId }">
                  <span>{{ formatRoomSenderName(m.displayName) }}</span>
                  <small v-if="m.sessionId === snapshot.mySessionId">{{ t('roomChat.meTag') }}</small>
                  <small v-else-if="m.role === 'owner'">{{ t('roomChat.ownerTag') }}</small>
                </span>
              </div>
            </section>

            <section class="rc-sheet-section">
              <div class="rc-sec-head">
                <span class="rc-sec-title">{{ t('roomChat.agentsSection', { count: snapshot.agents.length }) }}</span>
                <span v-if="snapshot.agents.length > 0" class="rc-sec-hint">{{ t('roomChat.agentsOnlineHint', { online: onlineAgentsCount, total: snapshot.agents.length }) }}</span>
              </div>
              <div v-if="snapshot.agents.length === 0" class="rc-empty-card">
                {{ t('roomChat.emptyAgentsHint') }}
              </div>
              <div v-else class="rc-agent-cards">
                <div v-for="ag in snapshot.agents" :key="ag.id" class="rc-bound-agent-card">
                  <div class="rc-bound-top">
                    <div class="rc-bound-id">
                      <span class="rc-dot" :class="{ 'is-online': ag.online }"></span>
                      <strong class="rc-bound-mention">@{{ ag.mentionName }}</strong>
                      <span class="rc-engine-pill">{{ ag.engine }}</span>
                      <span v-if="ag.model" class="rc-model-pill">{{ ag.model }}</span>
                      <span v-if="ag.effort" class="rc-effort-pill">{{ effortLabel(ag.effort) }}</span>
                      <span
                        v-for="(rp, rIdx) in agentRepos(ag)"
                        :key="rp"
                        class="rc-repo-pill"
                        :class="{ 'is-primary': agentRepos(ag).length > 1 && rIdx === 0 }"
                      >
                        {{ rp }}
                      </span>
                      <span
                        v-if="ag.ownerSessionId === snapshot.mySessionId && (ag.maxReplies || 0) > 0"
                        class="rc-quota-pill"
                        :class="{ 'is-exhausted': (ag.replyCount || 0) >= (ag.maxReplies || 0) }"
                      >
                        {{ t('roomChat.repliesQuota', { count: ag.replyCount || 0, max: ag.maxReplies || 0 }) }}
                      </span>
                    </div>
                    <span class="rc-owner-label">{{ formatRoomSenderName(ag.ownerName) }} · {{ ag.deviceName || t('roomChat.localDevice') }}</span>
                  </div>

                  <!-- 设备主人本人可调整权限、模型、思考档位、绑定仓库、回复次数上限或移除 -->
                  <div v-if="ag.ownerSessionId === snapshot.mySessionId" class="rc-owner-controls">
                    <div class="rc-perm-segmented" role="group" :aria-label="t('roomChat.switchPermAria')">
                      <button
                        v-for="opt in permOptions"
                        :key="opt.value"
                        type="button"
                        class="rc-perm-pill"
                        :class="{ 'is-active': (ag.approvalMode || 'read-only') === opt.value, 'is-warn': opt.value === 'auto' }"
                        @click="handleUpdateAgentApprovalMode(ag, opt.value)"
                      >
                        {{ opt.label }}
                      </button>
                    </div>
                    <div class="rc-owner-actions">
                      <select
                        v-if="modelsForEngine(ag.engine).length > 0"
                        class="rc-card-model-select"
                        :value="ag.model || ''"
                        :aria-label="t('roomChat.switchModelAria')"
                        @change="handleUpdateAgentModel(ag, ($event.target as HTMLSelectElement).value)"
                      >
                        <option value="">{{ t('roomChat.defaultModel') }}</option>
                        <option v-for="m in modelsForEngine(ag.engine)" :key="m.value" :value="m.value">
                          {{ localizeModelLabel(m.label) }}
                        </option>
                      </select>
                      <select
                        v-if="effortsForAgent(ag.engine, ag.model).length > 0"
                        class="rc-card-effort-select"
                        :value="ag.effort || ''"
                        :aria-label="t('roomChat.switchEffortAria')"
                        @change="handleUpdateAgentEffort(ag, ($event.target as HTMLSelectElement).value)"
                      >
                        <option value="">{{ t('roomChat.defaultEffort') }}</option>
                        <option v-for="ef in effortsForAgent(ag.engine, ag.model)" :key="ef" :value="ef">
                          {{ effortLabel(ef) }}
                        </option>
                      </select>
                      <button
                        type="button"
                        class="rc-card-repo-btn"
                        :class="{ 'is-active': editingReposAgentId === ag.id }"
                        :title="t('roomChat.repoEditTitle')"
                        @click="toggleEditAgentRepos(ag)"
                      >
                        <span>{{ t('roomChat.repoEditBtn') }}</span>
                        <span v-if="agentRepos(ag).length > 0" class="rc-card-repo-count">{{ agentRepos(ag).length }}</span>
                      </button>
                      <label class="rc-quota-input-wrap" :title="t('roomChat.maxRepliesTitle')">
                        <span>{{ t('roomChat.maxLabel') }}</span>
                        <input
                          type="number"
                          min="0"
                          step="1"
                          class="rc-quota-input"
                          :value="ag.maxReplies || 0"
                          @change="handleUpdateAgentMaxReplies(ag, ($event.target as HTMLInputElement).value)"
                        />
                        <span>{{ t('roomChat.timesLabel') }}</span>
                      </label>
                      <button
                        v-if="(ag.replyCount || 0) > 0"
                        type="button"
                        class="rc-reset-btn"
                        :title="t('roomChat.resetCountTitle')"
                        @click="handleResetAgentReplyCount(ag)"
                      >
                        {{ t('common.reset') }}
                      </button>
                      <button type="button" class="rc-remove-btn" @click="handleRemoveAgent(ag)">{{ t('common.remove') }}</button>
                    </div>
                  </div>

                  <div v-if="ag.ownerSessionId === snapshot.mySessionId && editingReposAgentId === ag.id" class="rc-card-repo-editor">
                    <div v-if="editingDeviceRepos.length > 6" class="rc-multi-search-row">
                      <input
                        v-model="editingReposQuery"
                        type="text"
                        class="rc-multi-search"
                        :placeholder="t('roomChat.repoSearchPlaceholder')"
                      />
                    </div>
                    <div v-if="editingDeviceRepos.length === 0" class="rc-multi-empty">{{ t('roomChat.repoEmpty') }}</div>
                    <div v-else-if="filteredEditingRepos.length === 0" class="rc-multi-empty">{{ t('roomChat.repoNoMatch') }}</div>
                    <div v-else class="rc-multi-list">
                      <button
                        v-for="r in filteredEditingRepos"
                        :key="r"
                        type="button"
                        class="rc-multi-option"
                        :class="{ 'is-selected': editingReposDraft.includes(r) }"
                        @click="toggleEditingRepo(r)"
                      >
                        <span class="rc-multi-checkbox" :class="{ 'is-checked': editingReposDraft.includes(r) }">
                          <svg v-if="editingReposDraft.includes(r)" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                            <polyline points="3.5 8.5 6.5 11.5 12.5 4.5" />
                          </svg>
                        </span>
                        <span class="rc-multi-option-name">{{ r }}</span>
                        <span v-if="editingReposDraft.length > 1 && editingReposDraft[0] === r" class="rc-primary-tag">{{ t('roomChat.repoPrimaryTag') }}</span>
                      </button>
                    </div>
                    <div v-if="editingReposDraft.length > 1" class="rc-multi-hint">{{ t('roomChat.repoMultiHint') }}</div>
                    <div class="rc-card-repo-editor-foot">
                      <button
                        v-if="editingReposDraft.length > 0"
                        type="button"
                        class="rc-multi-text-btn"
                        @click="editingReposDraft = []"
                      >
                        {{ t('roomChat.repoClearAll') }}
                      </button>
                      <div class="rc-card-repo-editor-actions">
                        <button type="button" class="rc-reset-btn" @click="editingReposAgentId = ''">{{ t('common.cancel') }}</button>
                        <button type="button" class="rc-card-repo-save-btn" :disabled="savingAgentRepos" @click="handleSaveAgentRepos(ag)">
                          {{ savingAgentRepos ? t('common.saving') : t('common.save') }}
                        </button>
                      </div>
                    </div>
                  </div>
                  <div v-else class="rc-readonly-perm">
                    <span class="rc-perm-badge" :class="`is-${ag.approvalMode || 'read-only'}`">{{ permLabel(ag.approvalMode) }}</span>
                    <span class="rc-perm-note">{{ permNote(ag.approvalMode) }}</span>
                  </div>
                </div>
              </div>
            </section>

            <section class="rc-sheet-section rc-bind-panel">
              <div class="rc-sec-head">
                <span class="rc-sec-title">{{ t('roomChat.bindSection') }}</span>
              </div>
              <form class="rc-bind-form" @submit.prevent="handleBindAgent">
                <div class="rc-form-grid">
                  <label class="rc-field">
                    <span>{{ t('roomChat.selectDevice') }}</span>
                    <select v-model="bindForm.deviceId" :disabled="agentAuth.ownedDevices.length === 0" @change="handleBindDeviceChange">
                      <option v-if="agentAuth.ownedDevices.length === 0" value="">{{ t('roomChat.noOwnedDeviceOpt') }}</option>
                      <option v-for="d in agentAuth.ownedDevices" :key="d.deviceId" :value="d.deviceId">
                        {{ d.name || d.hostname || d.deviceId }} ({{ d.online ? t('common.online') : t('common.offline') }})
                      </option>
                    </select>
                  </label>

                  <label class="rc-field">
                    <span>{{ t('roomChat.mentionLabel') }}</span>
                    <input
                      v-model="bindForm.mentionName"
                      type="text"
                      :placeholder="t('roomChat.mentionPlaceholder')"
                      maxlength="32"
                    />
                  </label>
                </div>

                <div class="rc-form-grid">
                  <label class="rc-field">
                    <span>{{ t('roomChat.engineLabel') }}</span>
                    <select v-model="bindForm.engine" @change="bindForm.model = ''; bindForm.effort = ''">
                      <option v-for="eng in availableEngines" :key="eng.value" :value="eng.value">
                        {{ eng.label }} ({{ eng.value }})
                      </option>
                    </select>
                  </label>

                  <label class="rc-field">
                    <span>{{ t('roomChat.modelLabel') }}</span>
                    <select v-model="bindForm.model" @change="handleBindModelChange">
                      <option value="">
                        {{ t('roomChat.defaultModel') }}{{ currentEngineDefaultModel ? ` (${currentEngineDefaultModel})` : '' }}
                      </option>
                      <option v-for="m in selectedEngineModels" :key="m.value" :value="m.value">
                        {{ localizeModelLabel(m.label) }}
                      </option>
                    </select>
                  </label>

                  <label v-if="selectedBindEfforts.length > 0" class="rc-field">
                    <span>{{ t('roomChat.effortLabel') }}</span>
                    <select v-model="bindForm.effort">
                      <option value="">{{ t('roomChat.defaultEffort') }}</option>
                      <option v-for="ef in selectedBindEfforts" :key="ef" :value="ef">
                        {{ effortLabel(ef) }}
                      </option>
                    </select>
                  </label>

                  <label class="rc-field">
                    <span>{{ t('roomChat.maxRepliesLabel') }}</span>
                    <input
                      v-model.number="bindForm.maxReplies"
                      type="number"
                      min="0"
                      step="1"
                      :placeholder="t('roomChat.maxRepliesPlaceholder')"
                    />
                  </label>

                  <div class="rc-field is-full">
                    <div class="rc-field-label-row">
                      <span>{{ t('roomChat.repoLabel') }}</span>
                      <button
                        type="button"
                        class="rc-quick-add-repo-btn"
                        :disabled="!bindForm.deviceId"
                        :title="t('roomChat.addProjectTitle')"
                        @click="openRoomAddProject"
                      >
                        {{ t('roomChat.addProjectBtn') }}
                      </button>
                    </div>

                    <div
                      class="rc-multi-trigger"
                      :class="{ 'is-open': showBindRepoPicker }"
                      role="button"
                      tabindex="0"
                      :aria-expanded="showBindRepoPicker"
                      @click="showBindRepoPicker = !showBindRepoPicker"
                      @keydown.enter.prevent="showBindRepoPicker = !showBindRepoPicker"
                      @keydown.space.prevent="showBindRepoPicker = !showBindRepoPicker"
                    >
                      <div class="rc-multi-chips">
                        <span v-if="bindForm.repoNames.length === 0" class="rc-multi-placeholder">
                          {{ t('roomChat.noRepoOpt') }}
                        </span>
                        <span
                          v-for="(repo, idx) in bindForm.repoNames"
                          :key="repo"
                          class="rc-repo-chip"
                          :class="{ 'is-primary': bindForm.repoNames.length > 1 && idx === 0 }"
                        >
                          <span class="rc-repo-chip-name">{{ repo }}</span>
                          <span v-if="bindForm.repoNames.length > 1 && idx === 0" class="rc-chip-primary-badge">{{ t('roomChat.repoPrimaryTag') }}</span>
                          <button
                            type="button"
                            class="rc-repo-chip-remove"
                            :aria-label="t('common.remove')"
                            @click.stop="removeBindRepo(repo)"
                          >
                            ×
                          </button>
                        </span>
                      </div>
                      <div class="rc-multi-trigger-right">
                        <span v-if="bindForm.repoNames.length > 1" class="rc-multi-count">
                          {{ t('roomChat.repoSelectedCount', { count: bindForm.repoNames.length }) }}
                        </span>
                        <svg class="rc-multi-chevron" :class="{ 'is-open': showBindRepoPicker }" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                          <path d="m6 9 6 6 6-6" />
                        </svg>
                      </div>
                    </div>

                    <div v-if="showBindRepoPicker" class="rc-multi-panel">
                      <div v-if="availableRepos.length > 6" class="rc-multi-search-row">
                        <input
                          v-model="bindRepoQuery"
                          type="text"
                          class="rc-multi-search"
                          :placeholder="t('roomChat.repoSearchPlaceholder')"
                          @click.stop
                        />
                      </div>
                      <div v-if="availableRepos.length === 0" class="rc-multi-empty">{{ t('roomChat.repoEmpty') }}</div>
                      <div v-else-if="filteredBindRepos.length === 0" class="rc-multi-empty">{{ t('roomChat.repoNoMatch') }}</div>
                      <div v-else class="rc-multi-list">
                        <button
                          v-for="r in filteredBindRepos"
                          :key="r"
                          type="button"
                          class="rc-multi-option"
                          :class="{ 'is-selected': bindForm.repoNames.includes(r) }"
                          @click="toggleBindRepo(r)"
                        >
                          <span class="rc-multi-checkbox" :class="{ 'is-checked': bindForm.repoNames.includes(r) }">
                            <svg v-if="bindForm.repoNames.includes(r)" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                              <polyline points="3.5 8.5 6.5 11.5 12.5 4.5" />
                            </svg>
                          </span>
                          <span class="rc-multi-option-name">{{ r }}</span>
                          <span v-if="bindForm.repoNames.length > 1 && bindForm.repoNames[0] === r" class="rc-primary-tag">{{ t('roomChat.repoPrimaryTag') }}</span>
                        </button>
                      </div>
                      <div class="rc-multi-panel-foot">
                        <button
                          v-if="bindForm.repoNames.length > 0"
                          type="button"
                          class="rc-multi-text-btn"
                          @click="clearBindRepos"
                        >
                          {{ t('roomChat.repoClearAll') }}
                        </button>
                        <span v-else class="rc-multi-foot-spacer"></span>
                        <button type="button" class="rc-multi-done-btn" @click="showBindRepoPicker = false">{{ t('roomChat.repoDone') }}</button>
                      </div>
                    </div>

                    <div v-if="bindForm.repoNames.length > 1" class="rc-multi-hint">{{ t('roomChat.repoMultiHint') }}</div>
                  </div>
                </div>

                <div class="rc-field">
                  <span>{{ t('roomChat.permLabel') }}</span>
                  <div class="rc-perm-segmented is-full" role="group" :aria-label="t('roomChat.permLabel')">
                    <button
                      v-for="opt in permOptions"
                      :key="opt.value"
                      type="button"
                      class="rc-perm-pill"
                      :class="{ 'is-active': bindForm.approvalMode === opt.value, 'is-warn': opt.value === 'auto' }"
                      @click="bindForm.approvalMode = opt.value"
                    >
                      <span>{{ opt.label }}</span>
                      <small>{{ opt.sub }}</small>
                    </button>
                  </div>
                </div>

                <div class="rc-safe-hint" :class="{ 'is-warn': bindForm.approvalMode === 'auto' }">
                  {{ permHint(bindForm.approvalMode) }}
                </div>

                <button type="submit" class="rc-bind-submit" :disabled="binding || !bindForm.mentionName.trim()">
                  {{ binding ? t('roomChat.bindingBtn') : t('roomChat.bindSubmitBtn') }}
                </button>
              </form>
            </section>

            <div class="rc-sheet-footer">
              <span class="rc-collab-foot">{{ t('roomChat.footerStats', { members: snapshot.members.length, agents: snapshot.agents.length }) }}</span>
              <div class="rc-sheet-footer-actions">
                <template v-if="canDissolveRoom && confirmDissolve">
                  <button
                    type="button"
                    class="rc-dissolve-confirm-btn"
                    :disabled="dissolving"
                    @click="handleDissolveRoom"
                  >
                    {{ dissolving ? t('roomChat.dissolving') : t('roomChat.confirmDissolve') }}
                  </button>
                  <button
                    type="button"
                    class="rc-dissolve-cancel-btn"
                    :disabled="dissolving"
                    @click="confirmDissolve = false"
                  >
                    {{ t('common.cancel') }}
                  </button>
                </template>
                <template v-else>
                  <button
                    v-if="canDissolveRoom"
                    type="button"
                    class="rc-dissolve-btn"
                    @click="confirmDissolve = true"
                  >
                    {{ t('roomChat.dissolveBtn') }}
                  </button>
                  <button type="button" class="rc-leave-btn" @click="handleLeaveRoom">{{ t('roomChat.leaveBtn') }}</button>
                </template>
              </div>
            </div>
          </div>
        </section>
      </div>
    </Transition>

    <CreateProjectModal
      v-model="showRoomAddProjectModal"
      :device-id="bindForm.deviceId"
      :devices="agentAuth.ownedDevices"
      :lock-device="true"
      @created="handleRoomProjectCreated"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { getAgentEngines, getAgentTasks, uploadAgentAsset, type EngineInfo } from '@agent/api/agent'
import {
  bindRoomAgent,
  dissolveRoom,
  getRoomDetail,
  leaveRoom,
  removeRoomAgent,
  sendRoomMessage,
  updateRoomAgent,
  type RoomAgent,
  type RoomApprovalMode,
  type RoomAttachment,
  type RoomReasoningEffort,
  type RoomMessage,
  type RoomSnapshot
} from '@agent/api/rooms'
import { renderMarkdown } from '@agent/utils/agentChat'
import { toast } from '@agent/utils/toast'
import SettingsMenuButton from '@agent/components/common/SettingsMenuButton.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'
import ImagePreviewLightbox from '@agent/components/common/ImagePreviewLightbox.vue'
import CreateProjectModal from '@agent/components/common/CreateProjectModal.vue'
import { t } from '@agent/i18n'
import { localizeModelLabel } from '@agent/utils/engineI18n'
import { formatRoomMessageContent, formatRoomMessageError, formatRoomSenderName, formatRoomSystemMessage } from '@agent/utils/roomI18n'

interface PendingRoomImage {
  id: string
  name: string
  size: number
  type: string
  previewUrl: string
  url?: string
  key?: string
  status: 'uploading' | 'done' | 'error'
  errorMessage?: string
  rawFile: File
}

const route = useRoute()
const router = useRouter()
const agentAuth = useAgentAuthStore()

const roomId = computed(() => String(route.params.id || ''))
const snapshot = ref<RoomSnapshot | null>(null)
const loadError = ref('')
const draft = ref('')
const sending = ref(false)
const showManageDrawer = ref(false)
const showRoomAddProjectModal = ref(false)
const binding = ref(false)
const confirmDissolve = ref(false)
const dissolving = ref(false)
const canDissolveRoom = computed(() => snapshot.value?.myRole === 'owner' || agentAuth.isAdmin)

const messagesScrollRef = ref<HTMLElement | null>(null)
const composerRef = ref<HTMLTextAreaElement | null>(null)
const imageInputRef = ref<HTMLInputElement | null>(null)
const pendingImages = ref<PendingRoomImage[]>([])
const previewImageUrl = ref('')
const previewImageTitle = ref('')
const copiedMsgId = ref('')
let copyMsgTimer: ReturnType<typeof setTimeout> | null = null

const hasUploadingImages = computed(() => pendingImages.value.some((i) => i.status === 'uploading'))
const readyAttachments = computed<RoomAttachment[]>(() =>
  pendingImages.value
    .filter((i) => i.status === 'done' && (i.key || i.url))
    .map((i) => ({
      name: i.name,
      key: i.key,
      url: i.url,
      previewUrl: i.url,
      size: i.size,
      type: i.type,
    }))
)
const canSend = computed(() =>
  !sending.value &&
  !hasUploadingImages.value &&
  Boolean(draft.value.trim() || readyAttachments.value.length > 0)
)

const showMentionMenu = ref(false)
const mentionQuery = ref('')
const mentionMenuIndex = ref(0)

const availableEngines = ref<EngineInfo[]>([
  { label: 'Claude Code', value: 'claude', desc: '', model: '', balance: '', available: true },
  { label: 'OpenAI Codex', value: 'codex', desc: '', model: '', balance: '', available: true },
  { label: 'Antigravity', value: 'antigravity', desc: '', model: '', balance: '', available: true },
  { label: 'DeepSeek', value: 'deepseek', desc: '', model: '', balance: '', available: true },
  { label: 'CodeBuddy', value: 'codebuddy', desc: '', model: '', balance: '', available: true },
])
const availableRepos = ref<string[]>([])

const permOptions = computed<Array<{ value: RoomApprovalMode; label: string; sub: string }>>(() => [
  { value: 'read-only', label: t('roomChat.permReadOnly'), sub: t('roomChat.permReadOnlySub') },
  { value: 'ask', label: t('roomChat.permAsk'), sub: t('roomChat.permAskSub') },
  { value: 'auto', label: t('roomChat.permAuto'), sub: t('roomChat.permAutoSub') },
])

function permLabel(mode?: string): string {
  if (mode === 'ask') return t('roomChat.permAsk')
  if (mode === 'auto') return t('roomChat.permAuto')
  return t('roomChat.permReadOnly')
}

function permNote(mode?: string): string {
  if (mode === 'ask') return t('roomChat.permNoteAsk')
  if (mode === 'auto') return t('roomChat.permNoteAuto')
  return t('roomChat.permNote')
}

function permHint(mode?: string): string {
  if (mode === 'ask') return t('roomChat.permHintAsk')
  if (mode === 'auto') return t('roomChat.permHintAuto')
  return t('roomChat.safeHint')
}

const bindForm = ref({
  deviceId: '',
  mentionName: '',
  engine: 'claude',
  model: '',
  effort: '' as RoomReasoningEffort,
  repoNames: [] as string[],
  approvalMode: 'read-only' as RoomApprovalMode,
  maxReplies: 0,
})

const showBindRepoPicker = ref(false)
const bindRepoQuery = ref('')
const deviceReposMap = ref<Record<string, string[]>>({})
const editingReposAgentId = ref('')
const editingReposDraft = ref<string[]>([])
const editingReposQuery = ref('')
const savingAgentRepos = ref(false)

function agentRepos(ag: RoomAgent): string[] {
  const raw = Array.isArray(ag.repoNames) && ag.repoNames.length > 0
    ? ag.repoNames
    : (ag.repoName ? [ag.repoName] : [])
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of raw) {
    const s = (item || '').trim()
    if (s && !seen.has(s)) {
      seen.add(s)
      out.push(s)
    }
  }
  return out
}

const filteredBindRepos = computed(() => {
  const q = bindRepoQuery.value.trim().toLowerCase()
  if (!q) return availableRepos.value
  return availableRepos.value.filter((r) => r.toLowerCase().includes(q))
})

const editingDeviceRepos = computed(() => {
  if (!editingReposAgentId.value || !snapshot.value) return []
  const ag = snapshot.value.agents.find((a) => a.id === editingReposAgentId.value)
  if (!ag) return []
  const cached = deviceReposMap.value[ag.deviceId] || (ag.deviceId === bindForm.value.deviceId ? availableRepos.value : [])
  const merged = [...cached]
  for (const r of editingReposDraft.value) {
    if (r && !merged.includes(r)) merged.push(r)
  }
  return merged
})

const filteredEditingRepos = computed(() => {
  const q = editingReposQuery.value.trim().toLowerCase()
  if (!q) return editingDeviceRepos.value
  return editingDeviceRepos.value.filter((r) => r.toLowerCase().includes(q))
})

function toggleBindRepo(repo: string) {
  const idx = bindForm.value.repoNames.indexOf(repo)
  if (idx >= 0) {
    bindForm.value.repoNames.splice(idx, 1)
  } else {
    bindForm.value.repoNames.push(repo)
  }
}

function removeBindRepo(repo: string) {
  const idx = bindForm.value.repoNames.indexOf(repo)
  if (idx >= 0) {
    bindForm.value.repoNames.splice(idx, 1)
  }
}

function clearBindRepos() {
  bindForm.value.repoNames = []
}

function toggleEditingRepo(repo: string) {
  const idx = editingReposDraft.value.indexOf(repo)
  if (idx >= 0) {
    editingReposDraft.value.splice(idx, 1)
  } else {
    editingReposDraft.value.push(repo)
  }
}

const selectedEngineInfo = computed(() =>
  availableEngines.value.find((e) => e.value === bindForm.value.engine)
)
const selectedEngineModels = computed(() => selectedEngineInfo.value?.models || [])
const currentEngineDefaultModel = computed(() => selectedEngineInfo.value?.model || '')

function modelsForEngine(engineValue: string) {
  return availableEngines.value.find((e) => e.value === engineValue)?.models || []
}

function effortsForAgent(engineValue: string, modelValue?: string): string[] {
  const eng = availableEngines.value.find((e) => e.value === engineValue)
  const models = eng?.models || []
  const targetModel = (modelValue || eng?.model || '').trim().toLowerCase()
  const matched = targetModel
    ? models.find((m) => m.value.toLowerCase() === targetModel)
    : models[0]
  if (matched) {
    if (matched.effortMode === 'none') return []
    if (matched.efforts && matched.efforts.length > 0) return matched.efforts
  }
  if (engineValue === 'antigravity' || engineValue === 'codex') {
    return ['low', 'medium', 'high', 'xhigh']
  }
  return []
}

const selectedBindEfforts = computed(() =>
  effortsForAgent(bindForm.value.engine, bindForm.value.model)
)

function handleBindModelChange() {
  const allowed = effortsForAgent(bindForm.value.engine, bindForm.value.model)
  if (bindForm.value.effort && !allowed.includes(bindForm.value.effort)) {
    bindForm.value.effort = ''
  }
}

function effortLabel(effort?: string): string {
  switch ((effort || '').trim().toLowerCase()) {
    case 'low': return t('engine.effortLow')
    case 'medium': return t('engine.effortMedium')
    case 'high': return t('engine.effortHigh')
    case 'xhigh': return t('engine.effortXhigh')
    case 'max': return t('engine.effortMax')
    default: return t('roomChat.defaultEffort')
  }
}

const onlineAgentsCount = computed(() => (snapshot.value?.agents || []).filter((a) => a.online).length)

const filteredMentionAgents = computed(() => {
  const list = snapshot.value?.agents || []
  const q = mentionQuery.value.toLowerCase()
  if (!q) return list
  return list.filter((a) => a.mentionName.toLowerCase().includes(q) || (a.ownerName || '').toLowerCase().includes(q))
})

let sseSource: EventSource | null = null
let fallbackTimer: any = null

function rowClass(msg: RoomMessage): string {
  if (msg.kind === 'system') return 'is-system'
  if (msg.kind === 'user') return 'is-user'
  return 'is-agent'
}

const LOCAL_DATE_FMT = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

const LOCAL_TIME_FMT = new Intl.DateTimeFormat(undefined, {
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})

function formatTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  if (LOCAL_DATE_FMT.format(d) === LOCAL_DATE_FMT.format(new Date())) {
    return LOCAL_TIME_FMT.format(d)
  }
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${mm}-${dd} ${LOCAL_TIME_FMT.format(d)}`
}

const hasUnreadNewMessages = ref(false)

function isNearBottom(): boolean {
  const el = messagesScrollRef.value
  if (!el) return true
  return el.scrollHeight - el.scrollTop - el.clientHeight < 120
}

function handleMessagesScroll() {
  if (hasUnreadNewMessages.value && isNearBottom()) {
    hasUnreadNewMessages.value = false
  }
}

function jumpToLatestMessages() {
  hasUnreadNewMessages.value = false
  scrollToBottom()
}

function scrollToBottom() {
  hasUnreadNewMessages.value = false
  nextTick(() => {
    const el = messagesScrollRef.value
    if (el) {
      el.scrollTop = el.scrollHeight
    }
  })
}

async function fetchSnapshot() {
  if (!roomId.value || !agentAuth.authenticated) return
  try {
    const prevCount = snapshot.value?.messages.length || 0
    const shouldStick = prevCount === 0 || isNearBottom()
    const next = await getRoomDetail(roomId.value)
    snapshot.value = next
    loadError.value = ''
    if (next.messages.length > prevCount) {
      if (shouldStick) {
        scrollToBottom()
      } else {
        hasUnreadNewMessages.value = true
      }
    }
  } catch (e: any) {
    loadError.value = e?.message || t('roomChat.loadFail')
  }
}

function connectSSE() {
  closeSSE()
  if (!roomId.value || !agentAuth.authenticated || typeof EventSource === 'undefined') return
  const src = new EventSource(`/api/agent/rooms/stream?id=${encodeURIComponent(roomId.value)}`, { withCredentials: true })
  src.addEventListener('snapshot', (ev: MessageEvent) => {
    try {
      const prevCount = snapshot.value?.messages.length || 0
      const shouldStick = prevCount === 0 || isNearBottom()
      const parsed = JSON.parse(ev.data) as RoomSnapshot
      snapshot.value = parsed
      loadError.value = ''
      if (parsed.messages.length > prevCount) {
        if (shouldStick) {
          scrollToBottom()
        } else {
          hasUnreadNewMessages.value = true
        }
      }
    } catch {}
  })
  src.onerror = () => {
    // EventSource 会自动重连，同时保留兜底定时刷新
  }
  sseSource = src
}

function closeSSE() {
  if (sseSource) {
    sseSource.close()
    sseSource = null
  }
}

function resizeComposer() {
  const el = composerRef.value
  if (!el) return
  el.style.height = 'auto'
  const nextHeight = Math.min(Math.max(el.scrollHeight, 38), 120)
  el.style.height = `${nextHeight}px`
}

function insertMention(name: string) {
  const token = `@${name} `
  if (!draft.value.endsWith(' ') && draft.value.length > 0) {
    draft.value += ' '
  }
  draft.value += token
  showMentionMenu.value = false
  nextTick(() => {
    resizeComposer()
    composerRef.value?.focus()
  })
}

function handleDraftInput() {
  resizeComposer()
  const el = composerRef.value
  const pos = el?.selectionStart ?? draft.value.length
  const before = draft.value.slice(0, pos)
  const match = before.match(/(?:^|\s)@([\p{L}\p{N}_\-]*)$/u)
  if (match) {
    mentionQuery.value = match[1] || ''
    mentionMenuIndex.value = 0
    showMentionMenu.value = true
  } else {
    showMentionMenu.value = false
  }
}

function applyMentionAutocomplete(mentionName: string) {
  const el = composerRef.value
  const pos = el?.selectionStart ?? draft.value.length
  const before = draft.value.slice(0, pos)
  const after = draft.value.slice(pos)
  const replaced = before.replace(/@[\p{L}\p{N}_\-]*$/u, `@${mentionName} `)
  draft.value = replaced + after
  showMentionMenu.value = false
  nextTick(() => {
    resizeComposer()
    if (composerRef.value) {
      composerRef.value.focus()
      composerRef.value.setSelectionRange(replaced.length, replaced.length)
    }
  })
}

function handleComposerKeydown(e: KeyboardEvent) {
  if (showMentionMenu.value && filteredMentionAgents.value.length > 0) {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      mentionMenuIndex.value = (mentionMenuIndex.value + 1) % filteredMentionAgents.value.length
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      mentionMenuIndex.value = (mentionMenuIndex.value - 1 + filteredMentionAgents.value.length) % filteredMentionAgents.value.length
      return
    }
    if (e.key === 'Enter' || e.key === 'Tab') {
      e.preventDefault()
      const picked = filteredMentionAgents.value[mentionMenuIndex.value]
      if (picked) applyMentionAutocomplete(picked.mentionName)
      return
    }
    if (e.key === 'Escape') {
      showMentionMenu.value = false
      return
    }
  }
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    void handleSend()
  }
}

async function handleSend() {
  const text = draft.value.trim()
  const atts = readyAttachments.value
  if ((!text && atts.length === 0) || sending.value || hasUploadingImages.value || !roomId.value) return
  if (pendingImages.value.some((i) => i.status === 'error')) {
    toast.error(t('roomChat.uploadErrBeforeSend'))
    return
  }
  sending.value = true
  showMentionMenu.value = false
  try {
    const snap = await sendRoomMessage(roomId.value, text, undefined, atts.length > 0 ? atts : undefined)
    snapshot.value = snap
    draft.value = ''
    nextTick(() => resizeComposer())
    for (const img of pendingImages.value) {
      if (img.previewUrl.startsWith('blob:')) {
        try { URL.revokeObjectURL(img.previewUrl) } catch {}
      }
    }
    pendingImages.value = []
    scrollToBottom()
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.sendFail'))
  } finally {
    sending.value = false
  }
}

function resolveAttachmentSrc(att: RoomAttachment): string {
  if (att.url) return att.url
  if (att.previewUrl) return att.previewUrl
  if (att.key) return `/api/agent/assets/view?key=${encodeURIComponent(att.key)}`
  return ''
}

function openImagePreview(url: string, title: string) {
  if (!url) return
  previewImageUrl.value = url
  previewImageTitle.value = title || t('lightbox.previewTitle')
}

function closeImagePreview() {
  previewImageUrl.value = ''
  previewImageTitle.value = ''
}

async function copyTextToClipboard(text?: string): Promise<boolean> {
  if (!text) return false
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {}
  try {
    const input = document.createElement('textarea')
    input.value = text
    input.setAttribute('readonly', '')
    input.style.position = 'fixed'
    input.style.top = '-9999px'
    input.style.left = '-9999px'
    input.style.opacity = '0'
    document.body.appendChild(input)
    input.select()
    input.setSelectionRange(0, text.length)
    const ok = document.execCommand('copy')
    document.body.removeChild(input)
    return ok
  } catch {
    return false
  }
}

async function copyMessageContent(content: string, id: string) {
  const copied = await copyTextToClipboard(content)
  if (!copied) {
    toast.info(t('chat.copyMsgFailed'))
    return
  }
  copiedMsgId.value = id
  if (copyMsgTimer) clearTimeout(copyMsgTimer)
  copyMsgTimer = setTimeout(() => {
    copiedMsgId.value = ''
  }, 1500)
  toast.success(t('roomChat.copyReplyOk'))
}

async function handleMarkdownClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null
  if (!target) return
  const copyBtn = target.closest('.btn-copy-code, [data-action="copy-code"]') as HTMLElement | null
  if (copyBtn) {
    e.stopPropagation()
    e.preventDefault()
    const codeBlock = copyBtn.closest('.chat-code-block')
    const codeEl = codeBlock?.querySelector('pre code') || codeBlock?.querySelector('pre')
    const codeText = codeEl?.textContent || ''
    if (!codeText) return
    const copied = await copyTextToClipboard(codeText)
    if (!copied) {
      toast.info(t('chat.copyCodeFailed'))
      return
    }
    if (!copyBtn.dataset.origText) {
      copyBtn.dataset.origText = copyBtn.textContent?.trim() || t('chat.copyBtn')
    }
    const existingTimer = Number(copyBtn.dataset.copyTimer || 0)
    if (existingTimer) clearTimeout(existingTimer)
    copyBtn.textContent = t('chat.copiedBtn')
    copyBtn.classList.add('is-copied')
    const timer = window.setTimeout(() => {
      copyBtn.textContent = copyBtn.dataset.origText || t('chat.copyBtn')
      copyBtn.classList.remove('is-copied')
      delete copyBtn.dataset.copyTimer
    }, 1500)
    copyBtn.dataset.copyTimer = String(timer)
    return
  }
  if (target.tagName === 'IMG') {
    const img = target as HTMLImageElement
    openImagePreview(img.currentSrc || img.src, img.alt || t('chat.imageAlt'))
  }
}

function triggerImagePicker() {
  imageInputRef.value?.click()
}

function handleImageFileChange(e: Event) {
  const input = e.target as HTMLInputElement
  if (input.files && input.files.length > 0) {
    addImageFiles(Array.from(input.files))
    input.value = ''
  }
}

function handleComposerPaste(e: ClipboardEvent) {
  const items = e.clipboardData?.items
  if (!items) return
  const files: File[] = []
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (item.kind === 'file' && item.type.startsWith('image/')) {
      const f = item.getAsFile()
      if (f) files.push(f)
    }
  }
  if (files.length > 0) {
    e.preventDefault()
    addImageFiles(files)
  }
}

function handleComposerDrop(e: DragEvent) {
  const files = Array.from(e.dataTransfer?.files || [])
  if (files.length > 0) {
    addImageFiles(files)
  }
}

function addImageFiles(files: File[]) {
  const imageFiles = files.filter((f) => f.type.startsWith('image/') || /\.(png|jpe?g|gif|webp|bmp)$/i.test(f.name))
  if (imageFiles.length === 0) {
    toast.warning(t('roomChat.onlyImagesWarn'))
    return
  }
  for (const file of imageFiles) {
    if (pendingImages.value.length >= 6) {
      toast.warning(t('roomChat.maxImagesWarn'))
      break
    }
    const item: PendingRoomImage = reactive({
      id: `rimg_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
      name: file.name || `screenshot_${Date.now()}.png`,
      size: file.size,
      type: file.type || 'image/png',
      previewUrl: URL.createObjectURL(file),
      status: 'uploading',
      rawFile: file,
    })
    pendingImages.value.push(item)
    void uploadPendingImage(item)
  }
}

async function uploadPendingImage(item: PendingRoomImage) {
  item.status = 'uploading'
  item.errorMessage = ''
  try {
    const res = await uploadAgentAsset(item.rawFile, roomId.value ? `room_${roomId.value}` : 'room')
    item.key = res.key
    item.url = res.url || res.previewUrl
    item.status = 'done'
  } catch (err: any) {
    item.status = 'error'
    item.errorMessage = err?.message || t('roomChat.uploadFailed')
  }
}

function handlePendingImageClick(item: PendingRoomImage) {
  if (item.status === 'error') {
    void uploadPendingImage(item)
    return
  }
  openImagePreview(item.url || item.previewUrl, item.name)
}

function removePendingImage(idx: number) {
  const item = pendingImages.value[idx]
  if (item?.previewUrl?.startsWith('blob:')) {
    try { URL.revokeObjectURL(item.previewUrl) } catch {}
  }
  pendingImages.value.splice(idx, 1)
}

async function copyInviteLink() {
  if (!snapshot.value) return
  const code = snapshot.value.room.inviteCode
  const url = `${window.location.origin}/rooms?join=${encodeURIComponent(code)}`
  try {
    await navigator.clipboard.writeText(t('roomChat.inviteText', { name: snapshot.value.room.name, code, url }))
    toast.success(t('roomChat.inviteCopied'))
  } catch {
    toast.info(t('roomChat.inviteFallback', { code }))
  }
}

async function loadDeviceCapabilities() {
  const devId = bindForm.value.deviceId
  if (!devId) return
  try {
    const [engRes, taskRes] = await Promise.all([
      getAgentEngines(false, undefined, devId),
      getAgentTasks(false, devId),
    ])
    if (engRes.engines?.length) {
      availableEngines.value = engRes.engines.filter((e) => e.available !== false)
      if (!availableEngines.value.some((e) => e.value === bindForm.value.engine) && availableEngines.value[0]) {
        bindForm.value.engine = availableEngines.value[0].value
      }
    }
    const repos = taskRes.availableRepos || []
    availableRepos.value = repos
    deviceReposMap.value = { ...deviceReposMap.value, [devId]: repos }
  } catch {}
}

function handleBindDeviceChange() {
  bindForm.value.repoNames = []
  bindRepoQuery.value = ''
  showBindRepoPicker.value = false
  void loadDeviceCapabilities()
}

async function ensureDeviceRepos(devId: string) {
  if (!devId || deviceReposMap.value[devId]) return
  try {
    const taskRes = await getAgentTasks(false, devId)
    deviceReposMap.value = { ...deviceReposMap.value, [devId]: taskRes.availableRepos || [] }
  } catch {}
}

function toggleEditAgentRepos(ag: RoomAgent) {
  if (editingReposAgentId.value === ag.id) {
    editingReposAgentId.value = ''
    return
  }
  editingReposAgentId.value = ag.id
  editingReposDraft.value = [...agentRepos(ag)]
  editingReposQuery.value = ''
  void ensureDeviceRepos(ag.deviceId)
}

async function handleSaveAgentRepos(ag: RoomAgent) {
  if (!roomId.value || savingAgentRepos.value) return
  savingAgentRepos.value = true
  try {
    const repos = [...editingReposDraft.value]
    const snap = await updateRoomAgent(roomId.value, {
      agentId: ag.id,
      repoName: repos[0] || '',
      repoNames: repos,
    })
    snapshot.value = snap
    editingReposAgentId.value = ''
    toast.success(t('roomChat.repoUpdated', { name: ag.mentionName }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.repoUpdateFail'))
  } finally {
    savingAgentRepos.value = false
  }
}

function openManageDrawer() {
  if (!agentAuth.ownedDevices.some(d => d.deviceId === bindForm.value.deviceId)) {
    bindForm.value.deviceId = (agentAuth.isDeviceOwner(agentAuth.selectedDeviceId) ? agentAuth.selectedDeviceId : '') || agentAuth.ownedDevices[0]?.deviceId || ''
  }
  showManageDrawer.value = true
  void loadDeviceCapabilities()
}

function openRoomAddProject() {
  if (!bindForm.value.deviceId) {
    toast.warning(t('roomChat.selectOnlineDevice'))
    return
  }
  showRoomAddProjectModal.value = true
}

function handleRoomProjectCreated(payload: { project: string; path?: string; deviceId?: string }) {
  const name = (payload?.project || '').trim()
  if (!name) return
  if (!availableRepos.value.includes(name)) {
    availableRepos.value = [name, ...availableRepos.value]
  }
  if (bindForm.value.deviceId) {
    const cur = deviceReposMap.value[bindForm.value.deviceId] || availableRepos.value
    if (!cur.includes(name)) {
      deviceReposMap.value = { ...deviceReposMap.value, [bindForm.value.deviceId]: [name, ...cur] }
    }
  }
  if (!bindForm.value.repoNames.includes(name)) {
    bindForm.value.repoNames.push(name)
  }
  toast.success(t('roomChat.projectAdded', { name }))
  void loadDeviceCapabilities()
}

async function handleBindAgent() {
  if (!roomId.value || !bindForm.value.deviceId || !bindForm.value.mentionName.trim() || binding.value) return
  binding.value = true
  try {
    const selectedRepos = [...bindForm.value.repoNames]
    const snap = await bindRoomAgent(roomId.value, {
      deviceId: bindForm.value.deviceId,
      mentionName: bindForm.value.mentionName.trim(),
      engine: bindForm.value.engine,
      model: bindForm.value.model || undefined,
      effort: bindForm.value.effort || undefined,
      repoName: selectedRepos[0] || '',
      repoNames: selectedRepos,
      approvalMode: bindForm.value.approvalMode,
      maxReplies: Math.max(0, Math.floor(Number(bindForm.value.maxReplies) || 0)),
    })
    snapshot.value = snap
    bindForm.value.mentionName = ''
    bindForm.value.model = ''
    bindForm.value.effort = ''
    bindForm.value.repoNames = []
    bindForm.value.approvalMode = 'read-only'
    showBindRepoPicker.value = false
    bindRepoQuery.value = ''
    toast.success(t('roomChat.boundSuccess'))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.bindFail'))
  } finally {
    binding.value = false
  }
}

async function handleUpdateAgentApprovalMode(ag: RoomAgent, mode: RoomApprovalMode) {
  if (!roomId.value || (ag.approvalMode || 'read-only') === mode) return
  try {
    const snap = await updateRoomAgent(roomId.value, { agentId: ag.id, approvalMode: mode })
    snapshot.value = snap
    toast.success(t('roomChat.permSwitched', { name: ag.mentionName, mode: permLabel(mode) }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.permSwitchFail'))
  }
}

async function handleUpdateAgentModel(ag: RoomAgent, model: string) {
  if (!roomId.value) return
  try {
    const snap = await updateRoomAgent(roomId.value, { agentId: ag.id, model })
    snapshot.value = snap
    toast.success(t('roomChat.modelSwitched', { name: ag.mentionName, model: model || t('roomChat.defaultModel') }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.modelSwitchFail'))
  }
}

async function handleUpdateAgentEffort(ag: RoomAgent, effort: string) {
  if (!roomId.value) return
  try {
    const snap = await updateRoomAgent(roomId.value, { agentId: ag.id, effort: effort as RoomReasoningEffort })
    snapshot.value = snap
    toast.success(t('roomChat.effortSwitched', { name: ag.mentionName, effort: effort ? effortLabel(effort) : t('roomChat.defaultEffort') }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.effortSwitchFail'))
  }
}

async function handleUpdateAgentMaxReplies(ag: RoomAgent, raw: string) {
  if (!roomId.value) return
  const parsed = Math.max(0, Math.floor(Number(raw) || 0))
  try {
    const snap = await updateRoomAgent(roomId.value, { agentId: ag.id, maxReplies: parsed })
    snapshot.value = snap
    toast.success(parsed > 0 ? t('roomChat.maxRepliesSet', { name: ag.mentionName, max: parsed }) : t('roomChat.maxRepliesUnlimited', { name: ag.mentionName }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.maxRepliesFail'))
  }
}

async function handleResetAgentReplyCount(ag: RoomAgent) {
  if (!roomId.value) return
  try {
    const snap = await updateRoomAgent(roomId.value, { agentId: ag.id, resetReplyCount: true })
    snapshot.value = snap
    toast.success(t('roomChat.countReset', { name: ag.mentionName }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.resetFail'))
  }
}

async function handleRemoveAgent(ag: RoomAgent) {
  if (!roomId.value) return
  try {
    const snap = await removeRoomAgent(roomId.value, ag.id)
    snapshot.value = snap
    toast.success(t('roomChat.removedAgent', { name: ag.mentionName }))
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.removeFail'))
  }
}

async function handleLeaveRoom() {
  if (!roomId.value) return
  try {
    await leaveRoom(roomId.value)
    closeSSE()
    toast.success(t('roomChat.leftRoom'))
    router.push('/rooms')
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.leaveFail'))
  }
}

async function handleDissolveRoom() {
  if (!roomId.value || !canDissolveRoom.value || dissolving.value) return
  dissolving.value = true
  try {
    await dissolveRoom(roomId.value)
    closeSSE()
    confirmDissolve.value = false
    showManageDrawer.value = false
    toast.success(t('roomChat.dissolvedRoom'))
    router.push('/rooms')
  } catch (e: any) {
    toast.error(e?.message || t('roomChat.dissolveFail'))
  } finally {
    dissolving.value = false
  }
}

watch(showManageDrawer, (open) => {
  if (!open) {
    confirmDissolve.value = false
    showBindRepoPicker.value = false
    editingReposAgentId.value = ''
  }
})

async function onPaired() {
  await agentAuth.ensureSession(true)
  await fetchSnapshot()
  connectSSE()
}

watch(roomId, async () => {
  hasUnreadNewMessages.value = false
  if (agentAuth.authenticated) {
    await fetchSnapshot()
    connectSSE()
  }
})

onMounted(async () => {
  await agentAuth.ensureSession()
  if (agentAuth.authenticated) {
    await fetchSnapshot()
    scrollToBottom()
    connectSSE()
    fallbackTimer = setInterval(() => {
      if (!sseSource || sseSource.readyState === EventSource.CLOSED) {
        void fetchSnapshot()
      }
    }, 8000)
  }
})

onUnmounted(() => {
  closeSSE()
  if (fallbackTimer) clearInterval(fallbackTimer)
  if (copyMsgTimer) {
    clearTimeout(copyMsgTimer)
    copyMsgTimer = null
  }
  for (const img of pendingImages.value) {
    if (img.previewUrl?.startsWith('blob:')) {
      try { URL.revokeObjectURL(img.previewUrl) } catch {}
    }
  }
})
</script>

<style scoped>
.room-chat-page {
  height: 100vh;
  height: 100dvh;
  width: 100%;
  max-width: 100vw;
  overflow-x: hidden;
  display: flex;
  flex-direction: column;
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
}

.rc-new-msg-bar {
  display: flex;
  justify-content: center;
  padding: 0 14px 8px;
  margin-top: -36px;
  pointer-events: none;
  z-index: 20;
}

.rc-new-msg-pill {
  pointer-events: auto;
  border: 1px solid transparent;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
  border-radius: var(--agent-radius-pill, 999px);
  padding: 5px 14px;
  font-size: 12px;
  font-weight: 600;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.16);
  cursor: pointer;
}

.rc-header {
  position: sticky;
  top: 0;
  z-index: 20;
  flex-shrink: 0;
  background: rgba(var(--agent-surface-rgb, 255, 255, 255), 0.88);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border-bottom: 1px solid var(--agent-border, #e4e4e7);
}

.rc-header-inner {
  max-width: 960px;
  margin: 0 auto;
  padding: 10px 14px;
  display: flex;
  align-items: center;
  gap: 10px;
}

.rc-icon-btn {
  flex-shrink: 0;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-soft, #f3f4f6);
  color: inherit;
  border-radius: 10px;
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  cursor: pointer;
}

.rc-icon-btn svg {
  width: 16px;
  height: 16px;
}

.rc-title-block {
  flex: 1;
  min-width: 0;
}

.rc-title {
  font-size: 15px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rc-subtitle {
  font-size: 12px;
  color: var(--agent-text-muted, #71717a);
  display: flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.rc-header-actions {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}

.rc-pill-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  border: 1px solid var(--agent-border, #e4e4e7);
  background: var(--agent-soft, #f1f2f4);
  color: inherit;
  border-radius: var(--agent-radius-pill, 999px);
  padding: 6px 11px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.rc-pill-icon {
  width: 14px;
  height: 14px;
  flex-shrink: 0;
  display: none;
}

.rc-pill-text-short {
  display: none;
}

.rc-pill-btn.is-primary {
  background: var(--agent-cta-bg, #18181b);
  border-color: transparent;
  color: var(--agent-cta-text, #ffffff);
}

.rc-pill-btn.is-primary:hover {
  background: var(--agent-cta-bg-hover, #27272a);
}

.rc-agent-bar {
  max-width: 960px;
  margin: 0 auto;
  padding: 0 14px 10px;
  display: flex;
  gap: 6px;
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  scrollbar-width: none;
}

.rc-agent-bar::-webkit-scrollbar {
  display: none;
}

.rc-agent-chip {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-canvas, #f9fafb);
  color: inherit;
  border-radius: 999px;
  padding: 4px 10px;
  font-size: 12px;
  cursor: pointer;
}

.rc-agent-chip.is-mine {
  border-color: var(--theme-primary-border, #c7d2fe);
}

.rc-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #9ca3af;
}

.rc-agent-chip.is-online .rc-dot,
.rc-dot.is-online {
  background: #10b981;
}

.rc-mode-tag {
  font-size: 10.5px;
  padding: 1px 5px;
  border-radius: 6px;
  background: var(--agent-soft, #e5e7eb);
  color: var(--agent-text-muted, #6b7280);
}

.rc-messages-scroll {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 16px 14px;
  -webkit-overflow-scrolling: touch;
}

.rc-messages-inner {
  max-width: 900px;
  width: 100%;
  min-width: 0;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.rc-msg-row {
  min-width: 0;
  max-width: 100%;
}

.rc-onboard-banner {
  background: var(--agent-surface, #ffffff);
  border: 1px dashed var(--agent-border-strong, #cbd5e1);
  border-radius: 12px;
  padding: 16px;
  text-align: center;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}

.rc-onboard-btn {
  border: none;
  border-radius: var(--agent-radius-pill, 999px);
  padding: 7px 14px;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}

.rc-msg-row.is-system {
  display: flex;
  justify-content: center;
}

.rc-system-pill {
  font-size: 12px;
  color: var(--agent-text-muted, #71717a);
  background: var(--agent-soft, #f1f2f4);
  padding: 4px 12px;
  border-radius: var(--agent-radius-pill, 999px);
}

.rc-user-bubble-wrap {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  min-width: 0;
  max-width: 100%;
}

.rc-sender-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  max-width: 100%;
  font-size: 12px;
  color: var(--agent-text-muted, #71717a);
  margin-bottom: 4px;
}

.rc-user-bubble {
  max-width: min(80%, 640px);
  background: var(--theme-primary, #2563eb);
  color: #ffffff;
  border-radius: 18px 18px 4px 18px;
  padding: 10px 14px;
  font-size: 14.5px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-word;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.18);
}

.rc-agent-bubble-wrap {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  min-width: 0;
  max-width: 100%;
}

.rc-agent-badge {
  font-weight: 600;
  color: var(--agent-blue-text, #2563eb);
}

.rc-engine-pill,
.rc-repo-pill {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
}

.rc-agent-card {
  max-width: min(92%, 780px);
  min-width: 0;
  box-sizing: border-box;
  overflow-x: hidden;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 6px 16px 16px 16px;
  padding: 14px 18px;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.04);
}

.rc-markdown-body {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
  word-break: break-word;
}

.rc-markdown-body :deep(pre),
.rc-markdown-body :deep(.chat-table-wrapper) {
  max-width: 100%;
  overflow-x: auto;
}

.rc-msg-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 4px;
  padding-left: 2px;
}

.rc-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--agent-text-quiet, #94a3b8);
  font-size: 11.5px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.rc-copy-btn svg {
  width: 12.5px;
  height: 12.5px;
}

.rc-copy-btn:hover {
  color: var(--agent-blue-text, #2563eb);
  background: var(--agent-blue-surface, #eff6ff);
  border-color: var(--agent-blue-border, #bfdbfe);
}

.rc-copy-btn.is-copied {
  color: #10b981;
  background: var(--agent-green-surface, #ecfdf5);
  border-color: var(--agent-green-border, #a7f3d0);
}

.rc-status-line {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-status-line.is-approval {
  color: var(--agent-amber-text, #b45309);
}

.rc-status-line.is-failed {
  color: var(--agent-red-text, #dc2626);
}

.rc-live-log {
  margin-top: 8px;
  padding: 6px 10px;
  border-radius: 8px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e5e7eb);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--agent-text-muted, #6b7280);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 5.2em;
  overflow: hidden;
}

.rc-spinner {
  width: 14px;
  height: 14px;
  border: 2px solid var(--agent-border, #d1d5db);
  border-top-color: var(--theme-primary, #4f46e5);
  border-radius: 50%;
  animation: rc-spin 0.8s linear infinite;
}

@keyframes rc-spin {
  to { transform: rotate(360deg); }
}

.rc-composer-wrap {
  flex-shrink: 0;
  background: var(--agent-surface, #ffffff);
  border-top: 1px solid var(--agent-border, #e5e7eb);
  padding: 10px 14px calc(10px + env(safe-area-inset-bottom));
}

.rc-composer-inner {
  position: relative;
  max-width: 900px;
  margin: 0 auto;
  display: flex;
  align-items: flex-end;
  gap: 8px;
}

.rc-mention-popup {
  position: absolute;
  bottom: calc(100% + 8px);
  left: 0;
  width: min(360px, 100%);
  max-height: 220px;
  overflow-y: auto;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #d1d5db);
  border-radius: 12px;
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.14);
  padding: 4px;
  z-index: 30;
}

.rc-mention-option {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  border: none;
  background: transparent;
  color: inherit;
  padding: 8px 10px;
  border-radius: 8px;
  cursor: pointer;
  text-align: left;
  font-size: 13px;
}

.rc-mention-option.is-active,
.rc-mention-option:hover {
  background: var(--agent-soft, #eef2ff);
}

.rc-opt-name {
  font-weight: 600;
}

.rc-opt-meta {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-msg-images {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 6px;
}

.rc-msg-images.is-right {
  justify-content: flex-end;
}

.rc-msg-image-btn {
  padding: 0;
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 12px;
  overflow: hidden;
  background: var(--agent-surface, #ffffff);
  cursor: zoom-in;
  display: block;
}

.rc-msg-image {
  display: block;
  max-width: 220px;
  max-height: 200px;
  object-fit: cover;
}

.rc-pending-images {
  max-width: 900px;
  margin: 0 auto 8px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rc-pending-tile {
  position: relative;
  width: 60px;
  height: 60px;
  border-radius: 10px;
  overflow: hidden;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f8fafc);
  cursor: pointer;
}

.rc-pending-tile img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.rc-pending-tile.is-error {
  border-color: var(--agent-red-border, #fca5a5);
}

.rc-tile-overlay {
  position: absolute;
  inset: 0;
  background: rgba(15, 23, 42, 0.45);
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  font-size: 11px;
  font-weight: 600;
}

.rc-tile-overlay.is-error {
  background: rgba(220, 38, 38, 0.72);
}

.rc-tile-remove {
  position: absolute;
  top: 3px;
  right: 3px;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  border: none;
  background: rgba(15, 23, 42, 0.72);
  color: #ffffff;
  font-size: 12px;
  line-height: 18px;
  padding: 0;
  cursor: pointer;
}

.rc-hidden-input {
  display: none;
}

.rc-attach-btn {
  width: 38px;
  height: 38px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text-secondary, #374151);
  border-radius: 11px;
  cursor: pointer;
}

.rc-attach-btn:hover {
  border-color: var(--theme-primary, #4f46e5);
  color: var(--theme-primary, #4f46e5);
}

.rc-textarea {
  flex: 1;
  min-width: 0;
  width: 100%;
  min-height: 38px;
  max-height: 120px;
  overflow-y: auto;
  box-sizing: border-box;
  resize: none;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-canvas, #f9fafb);
  color: var(--agent-text, #111827);
  border-radius: 12px;
  padding: 8px 12px;
  font-size: 14px;
  font-family: inherit;
  line-height: 1.45;
  outline: none;
}

.rc-textarea:focus {
  border-color: var(--theme-primary, #4f46e5);
}

.rc-send-btn {
  flex-shrink: 0;
  white-space: nowrap;
  height: 38px;
  border: none;
  border-radius: var(--agent-radius-sm, 8px);
  padding: 0 18px;
  background: var(--theme-primary, #2563eb);
  color: #ffffff;
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease;
}

.rc-send-btn:hover:not(:disabled) {
  background: var(--theme-primary-hover, #1d4ed8);
}

.rc-send-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.rc-sheet-mask {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(15, 23, 42, 0.45);
  backdrop-filter: blur(6px);
  -webkit-backdrop-filter: blur(6px);
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  align-items: center;
}

.rc-sheet-panel {
  width: min(640px, 100vw);
  max-height: 86vh;
  background: var(--agent-surface, #ffffff);
  border-top: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 22px 22px 0 0;
  display: flex;
  flex-direction: column;
  box-shadow: 0 -14px 40px rgba(15, 23, 42, 0.18);
  overflow: hidden;
}

.rc-sheet-handle {
  width: 38px;
  height: 4px;
  border-radius: 999px;
  background: var(--agent-border-strong, #cbd5e1);
  margin: 10px auto 4px;
  flex-shrink: 0;
}

.rc-sheet-head {
  padding: 10px 20px 14px;
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.rc-sheet-head h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}

.rc-sheet-sub {
  margin: 3px 0 0;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-close-btn {
  width: 30px;
  height: 30px;
  border-radius: 999px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
  font-size: 13px;
  display: grid;
  place-items: center;
  cursor: pointer;
  flex-shrink: 0;
}

.rc-sheet-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px 20px calc(20px + env(safe-area-inset-bottom, 0px));
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.rc-sheet-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.rc-sec-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.rc-sec-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #374151);
}

.rc-sec-hint {
  font-size: 12px;
  color: #10b981;
  font-weight: 500;
}

.rc-members-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rc-member-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 11px;
  border-radius: 999px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e5e7eb);
  font-size: 12.5px;
  font-weight: 500;
}

.rc-member-pill.is-me {
  border-color: var(--theme-primary-border, #c7d2fe);
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
}

.rc-member-pill small {
  font-size: 10.5px;
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--agent-soft, #e5e7eb);
  color: var(--agent-text-muted, #6b7280);
}

.rc-model-pill {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--theme-primary-light, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
}

.rc-effort-pill {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}

.rc-quota-pill {
  font-size: 11px;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text-muted, #6b7280);
}

.rc-quota-pill.is-exhausted {
  background: rgba(239, 68, 68, 0.12);
  color: var(--agent-red-text, #dc2626);
}

.rc-quota-input-wrap {
  height: 32px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0 8px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-muted, #6b7280);
  border-radius: 9px;
  font-size: 12px;
  white-space: nowrap;
}

.rc-quota-input {
  width: 44px;
  border: none;
  background: transparent;
  color: var(--agent-text, #111827);
  font-size: 12px;
  font-weight: 600;
  text-align: center;
  outline: none;
}

.rc-reset-btn {
  height: 32px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  border-radius: 9px;
  padding: 0 10px;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
}

.rc-card-model-select,
.rc-card-effort-select {
  -webkit-appearance: none;
  appearance: none;
  width: 176px;
  height: 32px;
  border: 1px solid var(--agent-border, #d1d5db);
  background-color: var(--agent-surface, #ffffff);
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 24 24' fill='none' stroke='%236b7280' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 9px center;
  color: var(--agent-text, #111827);
  border-radius: 9px;
  padding: 0 26px 0 10px;
  font-size: 12px;
  line-height: 30px;
  text-overflow: ellipsis;
  cursor: pointer;
  outline: none;
}

.rc-card-effort-select {
  width: 128px;
}

.rc-card-model-select:focus,
.rc-card-effort-select:focus {
  border-color: var(--theme-primary, #4f46e5);
}

.rc-empty-card {
  border: 1px dashed var(--agent-border-strong, #cbd5e1);
  background: var(--agent-canvas, #f8fafc);
  border-radius: 12px;
  padding: 14px;
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
  text-align: center;
}

.rc-agent-cards {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rc-bound-agent-card {
  min-width: 0;
  box-sizing: border-box;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.rc-bound-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.rc-bound-id {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
  max-width: 100%;
  font-size: 13.5px;
}

.rc-bound-mention {
  color: var(--theme-primary-text, #4338ca);
}

.rc-owner-label,
.rc-readonly-perm {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-owner-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  min-width: 0;
}

.rc-owner-actions {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
}

.rc-perm-segmented {
  display: inline-flex;
  gap: 4px;
  padding: 3px;
  border-radius: 10px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
}

.rc-perm-segmented.is-full {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.rc-perm-pill {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  border-radius: 7px;
  padding: 5px 10px;
  font-size: 12px;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 1px;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.rc-perm-pill small {
  font-size: 11px;
  opacity: 0.85;
}

.rc-perm-pill.is-active {
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
  font-weight: 600;
}

.rc-perm-pill.is-warn.is-active {
  background: var(--agent-amber-text, #d97706);
  color: #ffffff;
}

.rc-perm-badge {
  display: inline-block;
  padding: 2px 9px;
  border-radius: 999px;
  background: var(--agent-soft, #eef2ff);
  color: var(--theme-primary-text, #4338ca);
  font-size: 11.5px;
  font-weight: 500;
  margin-right: 6px;
}

.rc-perm-badge.is-ask {
  background: rgba(37, 99, 235, 0.1);
  color: var(--agent-blue-text, #2563eb);
}

.rc-perm-badge.is-auto {
  background: rgba(217, 119, 6, 0.12);
  color: var(--agent-amber-text, #b45309);
}

.rc-safe-hint {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 10px;
  padding: 8px 11px;
  line-height: 1.45;
}

.rc-safe-hint.is-warn {
  border-color: rgba(217, 119, 6, 0.35);
  background: rgba(217, 119, 6, 0.06);
  color: var(--agent-amber-text, #b45309);
}

.rc-perm-note {
  opacity: 0.8;
}

.rc-remove-btn {
  height: 32px;
  border: 1px solid var(--agent-red-border, #fca5a5);
  background: transparent;
  color: var(--agent-red-text, #dc2626);
  border-radius: 9px;
  padding: 0 12px;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
}

.rc-bind-panel {
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 16px;
  padding: 14px;
}

.rc-bind-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.rc-form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.rc-form-grid.is-three {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.rc-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-field.is-full {
  grid-column: 1 / -1;
}

.rc-field-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.rc-field-label-row label {
  margin: 0;
  color: inherit;
  font-size: inherit;
}

.rc-quick-add-repo-btn {
  border: none;
  background: transparent;
  padding: 0;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--theme-primary, #2563eb);
  cursor: pointer;
  white-space: nowrap;
  transition: opacity 0.15s ease;
}

.rc-quick-add-repo-btn:hover:not(:disabled) {
  text-decoration: underline;
}

.rc-quick-add-repo-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.rc-repo-pill.is-primary {
  background: rgba(37, 99, 235, 0.1);
  color: var(--theme-primary, #2563eb);
  font-weight: 500;
}

.rc-card-repo-btn {
  height: 32px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  border-radius: 9px;
  padding: 0 10px;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.rc-card-repo-btn:hover,
.rc-card-repo-btn.is-active {
  border-color: var(--theme-primary, #2563eb);
  color: var(--theme-primary, #2563eb);
  background: rgba(37, 99, 235, 0.06);
}

.rc-card-repo-count {
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  border-radius: 999px;
  background: rgba(37, 99, 235, 0.12);
  color: var(--theme-primary, #2563eb);
  font-size: 11px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.rc-card-repo-editor {
  margin-top: 2px;
  padding: 10px;
  border-radius: 11px;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-surface, #ffffff);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rc-card-repo-editor-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--agent-border, #e5e7eb);
}

.rc-card-repo-editor-actions {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.rc-card-repo-save-btn {
  height: 32px;
  border: none;
  border-radius: 9px;
  padding: 0 12px;
  background: var(--theme-primary, #2563eb);
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.rc-card-repo-save-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.rc-multi-trigger {
  width: 100%;
  min-height: 38px;
  box-sizing: border-box;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  border-radius: 10px;
  padding: 5px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  cursor: pointer;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.rc-multi-trigger:hover {
  border-color: var(--agent-border-strong, #cbd5e1);
}

.rc-multi-trigger.is-open,
.rc-multi-trigger:focus-visible {
  outline: none;
  border-color: var(--theme-primary, #2563eb);
  box-shadow: 0 0 0 3px var(--theme-primary-focus, rgba(37, 99, 235, 0.14));
}

.rc-multi-chips {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
}

.rc-multi-placeholder {
  font-size: 13px;
  color: var(--agent-text-muted, #6b7280);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rc-repo-chip {
  max-width: 100%;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px 2px 8px;
  border-radius: 7px;
  background: var(--agent-soft, #f3f4f6);
  border: 1px solid var(--agent-border, #e5e7eb);
  color: var(--agent-text, #111827);
  font-size: 12px;
  line-height: 1.3;
}

.rc-repo-chip.is-primary {
  background: rgba(37, 99, 235, 0.08);
  border-color: rgba(37, 99, 235, 0.25);
  color: var(--theme-primary, #2563eb);
}

.rc-repo-chip-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rc-chip-primary-badge {
  font-size: 10.5px;
  font-weight: 600;
  padding: 0 4px;
  border-radius: 4px;
  background: rgba(37, 99, 235, 0.14);
  color: var(--theme-primary, #2563eb);
  flex-shrink: 0;
}

.rc-repo-chip-remove {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  width: 16px;
  height: 16px;
  padding: 0;
  border-radius: 999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  line-height: 1;
  cursor: pointer;
  flex-shrink: 0;
}

.rc-repo-chip-remove:hover {
  background: rgba(15, 23, 42, 0.08);
  color: var(--agent-text, #111827);
}

.rc-multi-trigger-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.rc-multi-count {
  font-size: 11px;
  font-weight: 600;
  color: var(--theme-primary, #2563eb);
  white-space: nowrap;
}

.rc-multi-chevron {
  width: 14px;
  height: 14px;
  color: var(--agent-text-muted, #6b7280);
  transition: transform 0.16s ease;
}

.rc-multi-chevron.is-open {
  transform: rotate(180deg);
}

.rc-multi-panel {
  margin-top: 2px;
  border: 1px solid var(--agent-border, #d1d5db);
  background: var(--agent-surface, #ffffff);
  border-radius: 10px;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  box-shadow: 0 6px 18px rgba(15, 23, 42, 0.08);
}

.rc-multi-search-row {
  display: flex;
}

.rc-field input.rc-multi-search,
.rc-multi-search {
  width: 100%;
  height: 32px;
  box-sizing: border-box;
  border: 1px solid var(--agent-border, #e5e7eb);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
  border-radius: 8px;
  padding: 0 9px;
  font-size: 12.5px;
  outline: none;
}

.rc-multi-search:focus {
  border-color: var(--theme-primary, #2563eb);
}

.rc-multi-list {
  max-height: 184px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.rc-multi-option {
  width: 100%;
  border: none;
  background: transparent;
  color: var(--agent-text, #111827);
  border-radius: 8px;
  padding: 7px 8px;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.12s ease;
}

.rc-multi-option:hover {
  background: var(--agent-soft, #f3f4f6);
}

.rc-multi-option.is-selected {
  background: rgba(37, 99, 235, 0.07);
}

.rc-multi-checkbox {
  width: 16px;
  height: 16px;
  border-radius: 5px;
  border: 1.5px solid var(--agent-border-strong, #cbd5e1);
  background: var(--agent-surface, #ffffff);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  transition: background-color 0.12s ease, border-color 0.12s ease;
}

.rc-multi-checkbox.is-checked {
  border-color: var(--theme-primary, #2563eb);
  background: var(--theme-primary, #2563eb);
  color: #ffffff;
}

.rc-multi-checkbox svg {
  width: 11px;
  height: 11px;
}

.rc-multi-option-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rc-primary-tag {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(37, 99, 235, 0.12);
  color: var(--theme-primary, #2563eb);
  flex-shrink: 0;
}

.rc-multi-empty {
  padding: 12px 8px;
  text-align: center;
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-multi-panel-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--agent-border, #e5e7eb);
}

.rc-multi-foot-spacer {
  flex: 1;
}

.rc-multi-text-btn {
  border: none;
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
  font-size: 12px;
  padding: 3px 6px;
  border-radius: 6px;
  cursor: pointer;
}

.rc-multi-text-btn:hover {
  color: var(--agent-red-text, #dc2626);
  background: rgba(220, 38, 38, 0.06);
}

.rc-multi-done-btn {
  border: none;
  background: var(--theme-primary, #2563eb);
  color: #ffffff;
  font-size: 12px;
  font-weight: 600;
  padding: 4px 12px;
  border-radius: 7px;
  cursor: pointer;
}

.rc-multi-hint {
  font-size: 11.5px;
  color: var(--agent-text-muted, #6b7280);
  line-height: 1.4;
}

.rc-field select,
.rc-field input {
  width: 100%;
  height: 38px;
  box-sizing: border-box;
  border: 1px solid var(--agent-border, #d1d5db);
  background-color: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  border-radius: 10px;
  padding: 0 11px;
  font-size: 13px;
  outline: none;
}

.rc-field select {
  -webkit-appearance: none;
  appearance: none;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='14' height='14' viewBox='0 0 24 24' fill='none' stroke='%236b7280' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 10px center;
  padding-right: 30px;
  text-overflow: ellipsis;
  cursor: pointer;
}

.rc-field select:focus,
.rc-field input:focus {
  border-color: var(--theme-primary, #2563eb);
  box-shadow: 0 0 0 3px var(--theme-primary-focus, rgba(37, 99, 235, 0.14));
}

.rc-bind-submit {
  border: none;
  border-radius: var(--agent-radius-sm, 8px);
  padding: 10px 16px;
  background: var(--agent-cta-bg, #18181b);
  color: var(--agent-cta-text, #ffffff);
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease;
}

.rc-bind-submit:hover:not(:disabled) {
  background: var(--agent-cta-bg-hover, #27272a);
}

.rc-bind-submit:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.rc-sheet-footer {
  padding-top: 12px;
  border-top: 1px solid var(--agent-border, #e5e7eb);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.rc-collab-foot {
  font-size: 12px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-sheet-footer-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.rc-leave-btn,
.rc-dissolve-btn,
.rc-dissolve-confirm-btn,
.rc-dissolve-cancel-btn {
  border-radius: 999px;
  padding: 6px 14px;
  font-size: 12.5px;
  cursor: pointer;
}

.rc-leave-btn {
  border: 1px solid var(--agent-red-border, #fca5a5);
  background: transparent;
  color: var(--agent-red-text, #dc2626);
}

.rc-dissolve-btn {
  border: 1px solid var(--agent-red-border, #fca5a5);
  background: rgba(220, 38, 38, 0.08);
  color: var(--agent-red-text, #dc2626);
  font-weight: 500;
}

.rc-dissolve-confirm-btn {
  border: 1px solid #dc2626;
  background: #dc2626;
  color: #ffffff;
  font-weight: 500;
}

.rc-dissolve-cancel-btn {
  border: 1px solid var(--agent-border, #e5e7eb);
  background: transparent;
  color: var(--agent-text-muted, #6b7280);
}

.rc-dissolve-btn:disabled,
.rc-dissolve-confirm-btn:disabled,
.rc-dissolve-cancel-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.rc-sheet-enter-active,
.rc-sheet-leave-active {
  transition: opacity 0.22s ease;
}

.rc-sheet-enter-active .rc-sheet-panel,
.rc-sheet-leave-active .rc-sheet-panel {
  transition: transform 0.24s cubic-bezier(0.22, 1, 0.36, 1);
}

.rc-sheet-enter-from,
.rc-sheet-leave-to {
  opacity: 0;
}

.rc-sheet-enter-from .rc-sheet-panel,
.rc-sheet-leave-to .rc-sheet-panel {
  transform: translateY(100%);
}

.rc-center-msg {
  padding: 48px 16px;
  text-align: center;
  font-size: 13.5px;
  color: var(--agent-text-muted, #6b7280);
}

.rc-center-msg.is-error {
  color: var(--agent-red-text, #dc2626);
}

.rc-pair-wrap {
  max-width: 460px;
  margin: 32px auto;
  padding: 0 16px;
}

@media (max-width: 640px) {
  .rc-header-inner {
    padding: 8px 10px;
    gap: 8px;
  }
  .rc-icon-btn {
    width: 32px;
    height: 32px;
  }
  .rc-title {
    font-size: 15px;
  }
  .rc-subtitle {
    font-size: 12px;
  }
  .rc-header-actions {
    gap: 6px;
  }
  .rc-pill-icon {
    display: block;
  }
  .rc-pill-text-full {
    display: none;
  }
  .rc-pill-text-short {
    display: inline;
  }
  .rc-invite-btn {
    width: 32px;
    height: 32px;
    padding: 0;
    border-radius: 10px;
  }
  .rc-manage-btn {
    height: 32px;
    padding: 0 10px;
    font-size: 12px;
    font-weight: 600;
  }
  .rc-agent-bar {
    padding: 0 10px 8px;
  }
  .rc-messages-scroll {
    padding: 12px 10px 16px;
  }
  .rc-user-bubble {
    max-width: 88%;
    padding: 9px 12px;
    font-size: 14px;
  }
  .rc-agent-card {
    max-width: 100%;
    width: 100%;
    padding: 12px 14px;
  }
  .rc-msg-image {
    max-width: min(220px, 72vw);
  }
  .rc-composer-wrap {
    padding: 8px 10px calc(8px + env(safe-area-inset-bottom));
  }
  .rc-composer-inner {
    gap: 6px;
    align-items: flex-end;
  }
  .rc-attach-btn {
    width: 38px;
    height: 38px;
  }
  .rc-textarea {
    min-height: 38px;
    padding: 7px 10px;
    font-size: 16px;
    line-height: 1.4;
  }
  .rc-send-btn {
    height: 38px;
    padding: 0 14px;
    font-size: 13.5px;
  }
}

@media (max-width: 600px) {
  .rc-sheet-head {
    padding: 10px 14px 12px;
  }
  .rc-sheet-body {
    padding: 14px 14px calc(18px + env(safe-area-inset-bottom, 0px));
  }
  .rc-bound-agent-card {
    padding: 11px 12px;
  }
  .rc-form-grid,
  .rc-form-grid.is-three {
    grid-template-columns: 1fr;
  }
  .rc-owner-controls {
    flex-direction: column;
    align-items: stretch;
    gap: 8px;
  }
  .rc-owner-controls .rc-perm-segmented {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    width: 100%;
    box-sizing: border-box;
  }
  .rc-owner-actions {
    width: 100%;
    margin-left: 0;
    justify-content: flex-start;
    gap: 6px;
  }
  .rc-card-model-select {
    flex: 1 1 140px;
    width: auto;
    min-width: 0;
    max-width: 100%;
  }
  .rc-card-effort-select {
    flex: 1 1 110px;
    width: auto;
    min-width: 0;
    max-width: 100%;
  }
  .rc-remove-btn {
    margin-left: auto;
  }
}
</style>
