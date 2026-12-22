<template>
  <div class="m-codex-home">
    <!-- 1. 顶部极简导航栏 -->
    <header class="home-navbar">
      <div class="navbar-inner">
        <button
          v-if="agentAuth.authenticated"
          type="button"
          class="btn-nav-action btn-nav-rooms"
          :title="t('nav.rooms')"
          :aria-label="t('nav.rooms')"
          @click="router.push('/rooms')"
        >
          <svg class="nav-rooms-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M14 10a2 2 0 0 1-2 2H6l-4 4V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2z" />
            <path d="M14 8h6a2 2 0 0 1 2 2v11l-4-4h-6a2 2 0 0 1-2-2v-3" />
          </svg>
        </button>

        <!-- 中间平台下拉切换器 (Codex ▾ / Antigravity ▾ / DeepSeek ▾ / CodeBuddy ▾) -->
        <button v-if="agentAuth.authenticated" type="button" class="platform-center-selector" @click="showPlatformSheet = true">
          <AgentPlatformLogo :platform="platformFilter" :icon="currentPlatformIcon" :size="28" class="nav-platform-logo" />
          <span class="platform-current-text">{{ currentPlatformName }}</span>
          <svg class="chevron-down-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="6 9 12 15 18 9"></polyline>
          </svg>
        </button>

        <!-- 右侧工具区：统一数据源入口 + 通知提醒 + 主题切换 -->
        <div class="navbar-right">
          <button
            v-if="agentAuth.authenticated && sourcePlugins.length > 0"
            type="button"
            class="btn-nav-action btn-nav-sources"
            :title="sourcesButtonTitle"
            :aria-label="sourcesButtonTitle"
            @click="openSourceDrawer()"
          >
            <svg class="nav-sources-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <polyline points="22 12 16 12 14 15 10 15 8 12 2 12"></polyline>
              <path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"></path>
            </svg>
            <span v-if="sourceTotalCount > 0" class="nav-badge is-source">{{ sourceTotalCount }}</span>
          </button>
          <button
            v-if="agentAuth.authenticated"
            type="button"
            class="btn-nav-action btn-nav-alerts"
            :class="{ 'is-active': alertsBellActive }"
            :title="alertsBellTitle"
            :aria-label="alertsBellTitle"
            @click="handleAlertBellClick"
          >
            <svg class="nav-bell-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/>
              <path d="M13.73 21a2 2 0 0 1-3.46 0"/>
            </svg>
            <span v-if="alertsBellDotClass" class="nav-alert-dot" :class="alertsBellDotClass" aria-hidden="true"></span>
          </button>
          <div ref="settingsMenuRef" class="nav-settings-wrap">
            <button
              type="button"
              class="btn-nav-action btn-nav-settings"
              :class="{ 'is-open': showSettingsMenu }"
              :title="t('nav.settings')"
              :aria-label="t('nav.settings')"
              aria-haspopup="menu"
              :aria-expanded="showSettingsMenu"
              @click.stop="toggleSettingsMenu"
            >
              <svg class="nav-settings-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <circle cx="12" cy="12" r="3" />
                <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
              </svg>
            </button>

            <transition name="nav-pop">
              <div v-if="showSettingsMenu" class="nav-settings-popover" role="menu" @click.stop>
                <button
                  type="button"
                  class="nav-settings-item"
                  role="menuitem"
                  @click="handleToggleThemeFromMenu"
                >
                  <span class="nav-settings-item-left">
                    <svg v-if="agentTheme === 'dark'" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" aria-hidden="true">
                      <circle cx="12" cy="12" r="4" />
                      <path d="M12 2v2m0 16v2M2 12h2m16 0h2M4.9 4.9l1.4 1.4m11.4 11.4 1.4 1.4m0-14.2-1.4 1.4M6.3 17.7l-1.4 1.4" />
                    </svg>
                    <svg v-else viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <path d="M20.9 13.1A9 9 0 0 1 10.9 3a9 9 0 1 0 10 10.1Z" />
                    </svg>
                    <span>{{ t('settings.theme') }}</span>
                  </span>
                  <span class="nav-settings-item-meta">{{ agentTheme === 'dark' ? t('settings.themeDark') : t('settings.themeLight') }}</span>
                </button>

                <button
                  type="button"
                  class="nav-settings-item"
                  role="menuitem"
                  @click="handleToggleLocaleFromMenu"
                >
                  <span class="nav-settings-item-left">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <circle cx="12" cy="12" r="10" />
                      <line x1="2" y1="12" x2="22" y2="12" />
                      <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
                    </svg>
                    <span>{{ t('settings.language') }}</span>
                  </span>
                  <span class="nav-settings-item-meta">{{ t('settings.langValue') }}</span>
                </button>

                <button
                  v-if="agentAuth.authenticated && agentAuth.isDeviceOwner(selectedDeviceId)"
                  type="button"
                  class="nav-settings-item"
                  role="menuitem"
                  @click="openDeviceConfigModal"
                >
                  <span class="nav-settings-item-left">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <line x1="4" y1="21" x2="4" y2="14" />
                      <line x1="4" y1="10" x2="4" y2="3" />
                      <line x1="12" y1="21" x2="12" y2="12" />
                      <line x1="12" y1="8" x2="12" y2="3" />
                      <line x1="20" y1="21" x2="20" y2="16" />
                      <line x1="20" y1="12" x2="20" y2="3" />
                      <line x1="1" y1="14" x2="7" y2="14" />
                      <line x1="9" y1="8" x2="15" y2="8" />
                      <line x1="17" y1="16" x2="23" y2="16" />
                    </svg>
                    <span>{{ t('settings.deviceConfig') }}</span>
                  </span>
                  <span class="nav-settings-item-meta">{{ t('settings.deviceConfigMeta') }}</span>
                </button>
              </div>
            </transition>
          </div>
        </div>
      </div>
    </header>

    <div v-if="agentAuth.authenticated" class="codex-subbar">
      <div class="device-toolbar" role="group" :aria-label="t('tasks.deviceToolbarAria')">
        <button
          type="button"
          class="subbar-pill subbar-filter-pill"
          :class="{ 'is-active': hasNonDefaultSessionScope }"
          aria-haspopup="dialog"
          :aria-expanded="showFilterSheet"
          @click="showFilterSheet = true"
        >
          <span>{{ sessionFilterPillLabel }}</span>
          <svg class="subbar-pill-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <polyline points="6 9 12 15 18 9"></polyline>
          </svg>
        </button>
        <div
          v-for="device in agentAuth.devices"
          :key="device.deviceId"
          class="subbar-pill is-device"
          :class="{ 'is-online': device.online, 'is-active': device.deviceId === selectedDeviceId }"
        >
          <button
            v-if="agentAuth.isDeviceOwner(device.deviceId)"
            type="button"
            class="btn-device-status-icon"
            :aria-label="t('tasks.deviceStatusHealthAria', { name: deviceDisplayName(device), status: device.online ? t('common.online') : t('common.offline') })"
            @click="openDoctorDrawer(device)"
          >
            <span class="device-dot"></span>
          </button>
          <span
            v-else
            class="btn-device-status-icon"
            :aria-label="t('tasks.deviceStatusAria', { name: deviceDisplayName(device), status: device.online ? t('common.online') : t('common.offline') })"
          >
            <span class="device-dot"></span>
          </span>
          <button
            type="button"
            class="btn-device-switch-body"
            :aria-pressed="device.deviceId === selectedDeviceId"
            :title="device.grant?.role === 'share' ? t('tasks.shareTitle', { name: deviceDisplayName(device), ceiling: device.grant.approvalCeiling || 'read-only' }) : deviceDisplayName(device)"
            @click="selectDevice(device.deviceId)"
          >
            <span class="device-name">{{ deviceDisplayName(device) }}</span>
            <span v-if="device.grant?.role === 'share'" class="device-share-pill font-mono">{{ t('tasks.shareBadge') }}</span>
          </button>
        </div>
        <button
          type="button"
          class="subbar-pill"
          aria-haspopup="dialog"
          :aria-expanded="showDevicesSheet"
          @click="showDevicesSheet = true"
        >
          <span>{{ t('tasks.devicesBtn') }}</span>
          <span v-if="agentAuth.devices.some(d => d.updateAvailable)" class="devices-update-dot" aria-hidden="true"></span>
        </button>
      </div>
    </div>

    <!-- 3. 会话初始化占位 / 未配对设备引导页 -->
    <div v-if="!agentAuth.initialized" class="codex-body-scroll">
      <div class="codex-body-inner" style="display:flex;justify-content:center;padding-top:80px;color:var(--agent-text-quiet, #9ca3af);font-size:13px;">
        {{ t('common.checkingSession') }}
      </div>
    </div>

    <div v-else-if="!agentAuth.authenticated" class="codex-body-scroll">
      <div class="codex-body-inner is-pairing">
        <AgentPairCard :pair-code="pendingPairCode" @paired="onPairedSuccess" />
      </div>
    </div>

    <!-- 4. 主体滚动区 (严格对齐 Codex 原生截图：Pinned > / Projects / Recents >) -->
    <div v-else ref="scrollContainerRef" class="codex-body-scroll">
      <div class="codex-body-inner">
        <div v-if="hasNonDefaultSessionScope" class="active-filter-banner">
          <button type="button" class="active-filter-summary" @click="showFilterSheet = true">
            <span>{{ activeFilterSummaryText }}</span>
          </button>
          <button type="button" class="active-filter-reset" @click="clearTaskFilters">{{ t('common.reset') }}</button>
        </div>
        <!-- A. Pinned 置顶区域 (仅在存在置顶会话时展示，无置顶时彻底隐藏不占位) -->
        <div v-if="pinnedTasks.length > 0" class="codex-section pinned-section">
          <div class="section-accordion-header" @click="isPinnedExpanded = !isPinnedExpanded">
            <span class="section-title">{{ t('section.pinned') }}</span>
            <svg
              class="chevron-arrow-svg"
              :class="{ 'is-expanded': isPinnedExpanded }"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
            >
              <polyline points="9 18 15 12 9 6"></polyline>
            </svg>
          </div>

          <div v-if="isPinnedExpanded" class="accordion-items-list">
            <div
              v-for="task in pinnedTasks"
              :key="task.id"
              class="session-single-row"
              @pointerdown="onRowPointerDown(task, $event)"
              @pointermove="onRowPointerMove"
              @pointerup="clearRowLongPress"
              @pointercancel="clearRowLongPress"
              @pointerleave="clearRowLongPress"
              @contextmenu.prevent="openRowActionSheet(task)"
              @click="handleRowClick(task)"
            >
              <span class="row-title">{{ formatTaskTitle(task) }}</span>
              <!-- 任务状态提示：进行中旋转弧线，完成有未读蓝色小圆点 (对齐图 1 & 图 2) -->
              <div v-if="isTaskRunning(task)" class="session-status-spinner" :title="t('section.runningTitle')"></div>
              <div v-else-if="isTaskUnread(task)" class="session-status-dot" :title="t('section.unreadTitle')"></div>
            </div>
          </div>
        </div>

        <!-- B. Projects 区域 (对齐截图：Projects 标题 + 文件夹列表 + 右侧 ✎ 图标) -->
        <div class="codex-section projects-section">
          <div class="section-static-header projects-section-header">
            <span class="section-title">{{ t('section.projects') }}</span>
            <button
              v-if="agentAuth.authenticated && agentAuth.isDeviceOwner(selectedDeviceId)"
              type="button"
              class="btn-section-add-project"
              :title="t('section.createProject')"
              :aria-label="t('section.createProject')"
              @click="openAddProjectModal"
            >
              <svg class="add-project-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <line x1="12" y1="5" x2="12" y2="19" />
                <line x1="5" y1="12" x2="19" y2="12" />
              </svg>
            </button>
          </div>

          <div class="projects-folder-list">
            <!-- 1. 有会话的活跃项目直接在上层展示 -->
            <div
              v-for="proj in activeProjectGroups"
              :key="proj.repoName"
              class="project-folder-group"
            >
              <!-- 文件夹行 (左侧 outline 文件夹 + 项目名，右侧 ✎ 图标) -->
              <div
                class="project-folder-row"
                :class="{ 'is-open': isProjectExpanded(proj.repoName) }"
                @click="toggleProjectExpand(proj.repoName)"
              >
                <div class="folder-row-left">
                  <svg class="folder-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"></path>
                  </svg>
                  <span class="folder-name">{{ proj.isUnassigned ? t('section.unassignedProject') : proj.repoName }}</span>
                  <span v-if="proj.runningCount > 0" class="folder-running-dot" :title="t('section.runningTasksTip')"></span>
                </div>

                <div v-if="viewMode === 'active'" class="folder-row-right">
                  <button
                    type="button"
                    class="btn-folder-compose"
                    :title="t('section.composeOnRepo', { repo: proj.isUnassigned ? t('section.unassignedProject') : proj.repoName })"
                    @click.stop="startChatOnProject(proj.repoName)"
                  >
                    <svg class="compose-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                      <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path>
                      <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"></path>
                    </svg>
                  </button>
                </div>
              </div>

              <!-- 展开时的会话列表 (单行文本纯净展示，点击进入详情) -->
              <div v-if="isProjectExpanded(proj.repoName)" class="project-sessions-list">
                <template v-if="proj.tasks.length > 0">
                  <template v-for="task in visibleProjectTasks(proj)" :key="task.id">
                    <div
                      class="project-session-item"
                      @pointerdown="onRowPointerDown(task, $event)"
                      @pointermove="onRowPointerMove"
                      @pointerup="clearRowLongPress"
                      @pointercancel="clearRowLongPress"
                      @pointerleave="clearRowLongPress"
                      @contextmenu.prevent="openRowActionSheet(task)"
                      @click="handleRowClick(task)"
                    >
                      <span class="session-item-title">{{ formatTaskTitle(task) }}</span>
                      <button
                        v-if="getChildTasks(task.id).length > 0"
                        type="button"
                        class="orch-children-pill"
                        :class="{ 'is-running': hasRunningChild(task.id) }"
                        :title="hasRunningChild(task.id) ? t('section.collabRunningCount', { count: getChildTasks(task.id).length }) : t('section.collabCount', { count: getChildTasks(task.id).length })"
                        @click.stop="toggleOrchChildren(task.id)"
                      >
                        <span>🤝 {{ hasRunningChild(task.id) ? t('section.collabRunning') : '' }}{{ getChildTasks(task.id).length }}</span>
                      </button>
                      <!-- 任务状态提示：进行中旋转弧线，完成有未读蓝色小圆点 (对齐图 1 & 图 2) -->
                      <div v-if="isTaskRunning(task) || hasRunningChild(task.id)" class="session-status-spinner" :title="t('section.runningTitle')"></div>
                      <div v-else-if="isTaskUnread(task)" class="session-status-dot" :title="t('section.unreadTitle')"></div>
                    </div>
                    <div v-if="expandedOrchParents[task.id] && getChildTasks(task.id).length > 0" class="orch-children-sublist">
                      <div
                        v-for="child in getChildTasks(task.id)"
                        :key="child.id"
                        class="orch-child-row"
                        @click.stop="handleRowClick(child)"
                      >
                        <span class="orch-child-badge">{{ child.orchLabel || child.engine }}</span>
                        <span class="orch-child-title">{{ formatTaskTitle(child) }}</span>
                        <span v-if="child.orchRound" class="orch-child-round">{{ child.orchRound }}/{{ child.orchMaxRounds || 6 }}</span>
                        <div v-if="isTaskRunning(child)" class="session-status-spinner is-sm" :title="t('section.runningTitle')"></div>
                      </div>
                    </div>
                  </template>
                  <button
                    v-if="hasMoreProjectSessions(proj)"
                    type="button"
                    class="btn-load-more-project-sessions"
                    @click.stop="loadMoreProjectSessions(proj.repoName)"
                  >
                    {{ t('section.more', { count: remainingProjectSessions(proj) }) }}
                  </button>
                </template>
                <div v-else class="project-empty-placeholder" @click="startChatOnProject(proj.repoName)">
                  <span>{{ t('section.noSessions') }}</span>
                </div>
              </div>
            </div>

            <div v-if="activeProjectGroups.length === 0" class="section-empty-hint">
              <span>{{ hasActiveTaskFilters ? t('section.noMatchingSessions') : (viewMode === 'archived' ? t('section.noArchivedSessions') : t('section.noProjectSessions')) }}</span>
            </div>

            <!-- 2. 无会话的项目极简折叠展开 (点击『More (N)』展开/收起) -->
            <div v-if="viewMode === 'active' && !hasActiveTaskFilters && emptyProjectGroups.length > 0" class="empty-projects-accordion">
              <button
                type="button"
                class="btn-toggle-more-projects"
                @click="toggleEmptyProjectsExpand"
              >
                <span>{{ emptyProjectsExpanded ? t('section.collapse') : t('section.more', { count: emptyProjectGroups.length }) }}</span>
                <span class="more-arrow">{{ emptyProjectsExpanded ? '▴' : '▾' }}</span>
              </button>

              <div v-if="emptyProjectsExpanded" class="empty-projects-sublist">
                <div
                  v-for="proj in emptyProjectGroups"
                  :key="proj.repoName"
                  class="project-folder-group is-empty-group"
                >
                  <div
                    class="project-folder-row"
                    :class="{ 'is-open': isProjectExpanded(proj.repoName) }"
                    @click="toggleProjectExpand(proj.repoName)"
                  >
                    <div class="folder-row-left">
                      <svg class="folder-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                        <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"></path>
                      </svg>
                      <span class="folder-name">{{ proj.isUnassigned ? t('section.unassignedProject') : proj.repoName }}</span>
                    </div>

                    <div class="folder-row-right">
                      <button
                        type="button"
                        class="btn-folder-compose"
                        :title="t('section.composeOnRepo', { repo: proj.isUnassigned ? t('section.unassignedProject') : proj.repoName })"
                        @click.stop="startChatOnProject(proj.repoName)"
                      >
                        <svg class="compose-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                          <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path>
                          <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"></path>
                        </svg>
                      </button>
                    </div>
                  </div>

                  <div v-if="isProjectExpanded(proj.repoName)" class="project-sessions-list">
                    <div class="project-empty-placeholder" @click="startChatOnProject(proj.repoName)">
                      <span>{{ t('section.noSessions') }}</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- C. Recents 区域 (仅在活跃视图下展示；归档视图下专注于展示有归档会话的项目) -->
        <div v-if="viewMode === 'active'" class="codex-section recents-section">
          <div class="section-accordion-header recents-header" @click="isRecentsExpanded = !isRecentsExpanded">
            <div class="recents-header-left">
              <span class="section-title">{{ t('section.recents') }}</span>
              <svg
                class="chevron-arrow-svg"
                :class="{ 'is-expanded': isRecentsExpanded }"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2.5"
              >
                <polyline points="9 18 15 12 9 6"></polyline>
              </svg>
            </div>
            <div class="recents-header-right">
              <button
                type="button"
                class="btn-folder-compose"
                :title="t('section.newSession')"
                @click.stop="startChatGlobal"
              >
                <svg class="compose-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path>
                  <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"></path>
                </svg>
              </button>
            </div>
          </div>

          <div v-if="isRecentsExpanded" class="accordion-items-list">
            <template v-for="task in recentTasks" :key="task.id">
              <div
                class="session-single-row"
                @pointerdown="onRowPointerDown(task, $event)"
                @pointermove="onRowPointerMove"
                @pointerup="clearRowLongPress"
                @pointercancel="clearRowLongPress"
                @pointerleave="clearRowLongPress"
                @contextmenu.prevent="openRowActionSheet(task)"
                @click="handleRowClick(task)"
              >
                <span class="row-title">{{ formatTaskTitle(task) }}</span>
                <button
                  v-if="getChildTasks(task.id).length > 0"
                  type="button"
                  class="orch-children-pill"
                  :class="{ 'is-running': hasRunningChild(task.id) }"
                  :title="hasRunningChild(task.id) ? t('section.collabRunningCount', { count: getChildTasks(task.id).length }) : t('section.collabCount', { count: getChildTasks(task.id).length })"
                  @click.stop="toggleOrchChildren(task.id)"
                >
                  <span>🤝 {{ hasRunningChild(task.id) ? t('section.collabRunning') : '' }}{{ getChildTasks(task.id).length }}</span>
                </button>
                <!-- 任务状态提示：进行中旋转弧线，完成有未读蓝色小圆点 (对齐图 1 & 图 2) -->
                <div v-if="isTaskRunning(task) || hasRunningChild(task.id)" class="session-status-spinner" :title="t('section.runningTitle')"></div>
                <div v-else-if="isTaskUnread(task)" class="session-status-dot" :title="t('section.unreadTitle')"></div>
              </div>
              <div v-if="expandedOrchParents[task.id] && getChildTasks(task.id).length > 0" class="orch-children-sublist">
                <div
                  v-for="child in getChildTasks(task.id)"
                  :key="child.id"
                  class="orch-child-row"
                  @click.stop="handleRowClick(child)"
                >
                  <span class="orch-child-badge">{{ child.orchLabel || child.engine }}</span>
                  <span class="orch-child-title">{{ formatTaskTitle(child) }}</span>
                  <span v-if="child.orchRound" class="orch-child-round">{{ child.orchRound }}/{{ child.orchMaxRounds || 6 }}</span>
                  <div v-if="isTaskRunning(child)" class="session-status-spinner is-sm" :title="t('section.runningTitle')"></div>
                </div>
              </div>
            </template>
            <div v-if="recentTasks.length === 0" class="section-empty-hint">
              <span>{{ hasActiveTaskFilters ? t('section.noMatchingSessions') : t('section.noRecentSessions') }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 5. 底部复合输入卡片 (与会话详情完全对齐，外侧附带选项目与环境贴片) -->
    <ChatInputBar
      v-if="agentAuth.authenticated"
      ref="chatInputBarRef"
      v-model="claimInput"
      :task-id="pendingTaskId"
      :repo-name="selectedRepo"
      :placeholder="selectedRepo ? t('composer.workOn', { repo: selectedRepo }) : t('composer.ask', { platform: currentPlatformName })"
      :is-task-running="false"
      :action-submitting="submitting"
      :engine-label="currentEngineLabel"
      :files="selectedFiles"
      @send="handleClaim"
      @open-engine-selector="showEngineSheet = true"
      @files-added="handleFilesAdded"
      @remove-file="removeFile"
      @preview-image="openImagePreview"
    >
      <template #top>
        <div class="input-top-repo-strip">
          <div
            role="button"
            tabindex="0"
            class="compose-repo-badge"
            :class="{ 'has-selected': !!selectedRepo }"
            :title="t('composer.selectRepo')"
            @click="showRepoPickerSheet = true"
            @keydown.enter.prevent="showRepoPickerSheet = true"
          >
            <span class="repo-badge-icon">📁</span>
            <span class="repo-badge-name">{{ selectedRepo || t('composer.selectRepo') }}</span>
            <button
              v-if="selectedRepo"
              type="button"
              class="btn-clear-repo-inline"
              :title="t('composer.clearRepo')"
              @click.stop="chooseRepo('')"
            >✕</button>
            <span v-else class="repo-badge-arrow">▾</span>
          </div>
          <div
            v-if="selectedRepo && selectedRepo !== '未指定仓库'"
            ref="envMenuRef"
            class="compose-env-wrap"
          >
            <div
              class="compose-env-badge"
              :class="{ 'is-prod': selectedEnv === 'prod', 'is-test': selectedEnv === 'test', 'is-open': showEnvMenu }"
            >
              <button
                type="button"
                class="compose-env-toggle"
                aria-haspopup="menu"
                :aria-expanded="showEnvMenu"
                :aria-label="selectedEnv ? t('env.ariaCurrent', { label: selectedEnvLabel }) : t('env.ariaSet')"
                @click.stop="toggleEnvMenu"
              >
                <span v-if="selectedEnv" class="env-dot" aria-hidden="true"></span>
                <span class="env-text font-mono">{{ selectedEnvLabel }}</span>
              </button>
              <button
                v-if="selectedEnv"
                type="button"
                class="compose-env-clear"
                :aria-label="t('env.clear')"
                @click.stop="selectEnvOption('')"
              ><span aria-hidden="true">×</span></button>
            </div>

            <transition name="env-pop">
              <div v-if="showEnvMenu" class="compose-env-popover" role="menu" @click.stop>
                <button
                  v-for="opt in envScopeOptions"
                  :key="opt.value || 'default'"
                  type="button"
                  class="compose-env-option"
                  :class="{ 'is-active': selectedEnv === opt.value }"
                  role="menuitemradio"
                  :aria-checked="selectedEnv === opt.value"
                  @click="selectEnvOption(opt.value)"
                >
                  <span class="compose-env-option-main">
                    <span class="compose-env-option-dot" :class="opt.dotClass" aria-hidden="true"></span>
                    <span class="compose-env-option-title font-mono">{{ opt.label }}</span>
                  </span>
                  <span class="compose-env-option-desc">{{ opt.desc }}</span>
                </button>
              </div>
            </transition>
          </div>
          <button
            type="button"
            class="compose-safety-badge"
            :class="`is-${selectedApprovalMode}`"
            :title="composerApprovalCeiling === 'read-only' ? t('composer.safetyLocked') : t('composer.safetyCycle', { mode: selectedApprovalMode })"
            @click="cycleApprovalMode"
          >
            <span class="safety-dot" aria-hidden="true"></span>
            <span class="font-mono">{{ selectedApprovalMode === 'ask' ? 'Ask' : selectedApprovalMode === 'read-only' ? 'Read-only' : 'Auto' }}</span>
          </button>
          <span
            v-if="!composerReadiness.ready"
            class="compose-readiness-pill"
            :class="`is-${composerReadiness.level}`"
            role="status"
          >{{ composerReadiness.message }}</span>
        </div>
      </template>
    </ChatInputBar>

    <!-- 平台切换 Action Sheet (Codex / Antigravity / DeepSeek / CodeBuddy 官方徽标) -->
    <transition name="sheet-fade">
      <div v-if="showPlatformSheet" class="platform-sheet-mask" @click="showPlatformSheet = false">
        <div class="platform-sheet-content" @click.stop>
          <div class="sheet-indicator-bar"></div>
          <div class="sheet-header">
            <span class="sheet-title">{{ t('tasks.selectPlatform') }}</span>
          </div>
          <div class="sheet-options-list">
            <button
              v-for="opt in platformOptions"
              :key="opt.value"
              type="button"
              class="sheet-option-item"
              :class="{ 'is-selected': platformFilter === opt.value }"
              @click="onSelectPlatform(opt.value)"
            >
              <div class="opt-left">
                <AgentPlatformLogo :platform="opt.value" :icon="opt.icon" :size="44" />
                <div class="opt-info">
                  <span class="opt-label">{{ opt.label }}</span>
                  <span class="opt-desc">{{ opt.desc }}</span>
                </div>
              </div>
              <svg v-if="platformFilter === opt.value" class="check-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
                <polyline points="20 6 9 17 4 12"></polyline>
              </svg>
            </button>
          </div>
        </div>
      </div>
    </transition>

    <!-- 弹窗/抽屉组件挂载 -->
    <EngineSelectorSheet
      v-model="showEngineSheet"
      :current-engine="selectedEngine"
      :engine-options="engineOptions"
      :refreshing-engine="refreshingEngine"
      :status-message="engineStatusMessage"
      @select-engine="selectEngine"
      @select-model="selectModelForEngine"
      @refresh="loadEngines(true, $event)"
    />

    <RepoSelectorSheet
      v-model="showRepoPickerSheet"
      :current-repo="selectedRepo"
      :all-repos="allRepos"
      :repo-details="repoDetails"
      @select="chooseRepo"
    />

    <SourceInboxDrawer
      v-model:visible="showSourceDrawer"
      :plugins="sourcePlugins"
      :initial-plugin-id="activeSourcePluginId"
      :device-id="selectedDeviceId"
      @dispatch="applySourceToComposer"
      @preview-image="openImagePreview"
    />

    <DeviceDoctorDrawer
      v-model:visible="showDoctorDrawer"
      :device="doctorDevice"
      @refreshed="refreshVisibleState"
    />

    <ImagePreviewLightbox
      v-if="previewImageUrl"
      :image-url="previewImageUrl"
      :title="previewImageTitle"
      @close="closeImagePreview"
    />

    <transition name="sheet-fade">
      <DeviceManagerSheet
        v-if="showDevicesSheet"
        :available-repos="allRepos"
        :available-engines="engineOptions.map(e => e.value)"
        @close="showDevicesSheet = false"
        @select="selectDevice"
        @pair="openPairModal('')"
      />
    </transition>

    <!-- 会话视图与搜索 Action Sheet -->
    <transition name="sheet-fade">
      <div v-if="showFilterSheet" class="platform-sheet-mask" @click="showFilterSheet = false">
        <div class="platform-sheet-content" @click.stop>
          <div class="sheet-indicator-bar"></div>
          <div class="sheet-header filter-sheet-header">
            <span class="sheet-title">{{ t('tasks.sessionsAndSearch') }}</span>
            <button
              v-if="hasNonDefaultSessionScope"
              type="button"
              class="btn-sheet-reset"
              @click="clearTaskFilters"
            >{{ t('common.reset') }}</button>
          </div>
          <div class="filter-sheet-search-box">
            <input
              v-model="searchQuery"
              type="search"
              class="filter-sheet-search-input"
              :placeholder="t('tasks.searchPlaceholder')"
              :aria-label="t('tasks.searchAria')"
              @keydown.enter="showFilterSheet = false"
            />
            <button
              v-if="searchQuery"
              type="button"
              class="filter-sheet-search-clear"
              :aria-label="t('tasks.clearSearch')"
              @click="searchQuery = ''"
            >✕</button>
          </div>
          <div class="sheet-options-list">
            <button
              v-for="opt in sessionViewOptions"
              :key="opt.value"
              type="button"
              class="sheet-option-item"
              :class="{ 'is-selected': sessionView === opt.value }"
              @click="onSelectSessionView(opt.value)"
            >
              <div class="opt-info">
                <span class="opt-label">{{ opt.label }}</span>
                <span class="opt-desc">{{ opt.desc }}</span>
              </div>
              <div class="filter-option-right">
                <span class="filter-option-count">{{ opt.count }}</span>
                <svg v-if="sessionView === opt.value" class="check-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
                  <polyline points="20 6 9 17 4 12"></polyline>
                </svg>
              </div>
            </button>
          </div>
        </div>
      </div>
    </transition>

    <!-- 长按会话快捷操作 Action Sheet -->
    <transition name="sheet-fade">
      <div
        v-if="actionSheetTask"
        class="platform-sheet-mask session-action-sheet"
        @contextmenu.prevent
        @click="actionSheetTask = null"
      >
        <div class="platform-sheet-content" @click.stop>
          <div class="sheet-indicator-bar"></div>
          <div class="sheet-header">
            <span class="sheet-title">{{ formatTaskTitle(actionSheetTask) }}</span>
            <span v-if="actionSheetTask.repoName" class="action-sheet-subtitle">{{ actionSheetTask.repoName }}</span>
          </div>
          <div class="sheet-options-list">
            <button type="button" class="sheet-option-item" @click="handleSheetPin">
              <span class="opt-label">{{ actionSheetTask.isPinned ? t('tasks.unpinSession') : t('tasks.pinSession') }}</span>
              <span class="action-sheet-icon">{{ actionSheetTask.isPinned ? t('detail.unpin') : t('detail.pin') }}</span>
            </button>
            <button type="button" class="sheet-option-item" @click="handleSheetRename">
              <span class="opt-label">{{ t('tasks.renameSession') }}</span>
              <span class="action-sheet-icon">{{ t('common.edit') }}</span>
            </button>
            <button type="button" class="sheet-option-item" @click="handleSheetArchive">
              <span class="opt-label">{{ actionSheetTask.isArchived ? t('tasks.restoreToActive') : t('tasks.moveToArchived') }}</span>
              <span class="action-sheet-icon">{{ actionSheetTask.isArchived ? t('common.restore') : t('common.archive') }}</span>
            </button>
            <button
              v-if="agentAuth.isDeviceOwner(actionSheetTask.deviceId)"
              type="button"
              class="sheet-option-item"
              @click="handleSheetDelete"
            >
              <span class="opt-label action-sheet-danger">{{ actionSheetTask.isExternalMirror ? t('tasks.removeFromConsole') : t('tasks.deleteSession') }}</span>
              <span class="action-sheet-icon action-sheet-danger">{{ t('common.delete') }}</span>
            </button>
          </div>
        </div>
      </div>
    </transition>

    <TaskActionModals
      v-model:show-rename="showHomeRenameModal"
      v-model:show-delete="showHomeDeleteModal"
      :native-mirror="modalTargetTask?.isExternalMirror"
      :initial-title="modalTargetTask ? formatTaskTitle(modalTargetTask) : ''"
      :renaming="homeModalRenaming"
      :deleting="homeModalDeleting"
      @confirm-rename="handleConfirmHomeRename"
      @confirm-archive="handleConfirmHomeArchive"
      @confirm-delete="handleConfirmHomeDelete"
    />

    <!-- 创建/添加本地项目弹窗（Codex 风格） -->
    <CreateProjectModal
      v-model="showAddProjectModal"
      :device-id="selectedDeviceId"
      :devices="agentAuth.ownedDevices"
      @created="onProjectCreated"
    />

    <!-- 设备配置弹窗（一档可热生效配置） -->
    <DeviceConfigModal
      v-model="showDeviceConfigModal"
      :device-id="selectedDeviceId"
      :devices="agentAuth.ownedDevices"
      :engines="engineOptions"
      @saved="onDeviceConfigSaved"
    />

    <!-- 通知中心抽屉 -->
    <NotificationCenterDrawer
      v-model="showNotificationDrawer"
      :tasks="tasks"
      :is-task-unread="isTaskUnread"
      :format-task-title="formatTaskTitle"
      @open-task="openTask"
    />

    <!-- 扫码/短码配对新设备弹窗 -->
    <transition name="sheet-fade">
      <div v-if="showPairModal" class="platform-sheet-mask" style="align-items:center;justify-content:center;padding:16px;" @click="closePairModal">
        <div style="width:100%;max-width:440px;" @click.stop>
          <AgentPairCard
            :pair-code="pendingPairCode"
            :modal-mode="true"
            @paired="onPairedSuccess"
            @close="closePairModal"
          />
        </div>
      </div>
    </transition>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, onActivated, onDeactivated, watch, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentTasksPage } from '@agent/composables/useAgentTasksPage'
import { toast } from '@agent/utils/toast'
import { agentTheme, toggleAgentTheme } from '@agent/theme'
import { toggleLocale, t } from '@agent/i18n'

defineOptions({ name: 'TasksView' })

const route = useRoute()
const router = useRouter()

import SourceInboxDrawer from '@agent/components/tasks/SourceInboxDrawer.vue'
import DeviceDoctorDrawer from '@agent/components/tasks/DeviceDoctorDrawer.vue'
import DeviceManagerSheet from '@agent/components/tasks/DeviceManagerSheet.vue'
import DeviceConfigModal from '@agent/components/tasks/DeviceConfigModal.vue'
import NotificationCenterDrawer from '@agent/components/tasks/NotificationCenterDrawer.vue'
import { deviceDisplayName } from '@agent/stores/agentAuth'
import EngineSelectorSheet from '@agent/components/common/EngineSelectorSheet.vue'
import RepoSelectorSheet from '@agent/components/common/RepoSelectorSheet.vue'
import ImagePreviewLightbox from '@agent/components/common/ImagePreviewLightbox.vue'
import AgentPlatformLogo from '@agent/components/common/AgentPlatformLogo.vue'
import AgentPairCard from '@agent/components/common/AgentPairCard.vue'
import TaskActionModals from '@agent/components/common/TaskActionModals.vue'
import CreateProjectModal from '@agent/components/common/CreateProjectModal.vue'
import ChatInputBar, { type AttachedFile } from '@agent/components/detail/ChatInputBar.vue'
import type { AgentTask } from '@agent/api/agent'
import {
  canUseBrowserNotifications,
  getNotificationPermission,
  isIOSHomeScreenRequired,
  taskAlertsEnabled,
  webPushSubscribed
} from '@agent/utils/notifications'

const {
  agentAuth,
  showPairModal, showDevicesSheet, pendingPairCode, openPairModal, closePairModal, onPairedSuccess,
  loading, tasks, viewMode, activeTasksCount, runningTasksCount, unreadTasksCount, archivedTasksCount, currentScopeTasksCount,
  showDoctorDrawer, openDoctorDrawer, doctorDevice, refreshVisibleState,
  selectedDeviceId, selectDevice, sessionView, selectSessionView, hasNonDefaultSessionScope,
  searchQuery, statusFilter, hasActiveTaskFilters, clearTaskFilters, composerReadiness,
  platformFilter, setPlatformFilter, currentPlatformName, currentPlatformIcon, platformOptions,
  projectGroups, activeProjectGroups, emptyProjectGroups, emptyProjectsExpanded, toggleEmptyProjectsExpand, isProjectExpanded, toggleProjectExpand, startChatOnProject, startChatGlobal,
  visibleProjectTasks, hasMoreProjectSessions, remainingProjectSessions, loadMoreProjectSessions,
  showPlatformSheet, onSelectPlatform,
  pinnedTasks, isPinnedExpanded, recentTasks, isRecentsExpanded, formatTimeAgo, getTaskStatusClass,
  expandedOrchParents, toggleOrchChildren, getChildTasks, hasRunningChild,
  openTask, quickUnarchive, toggleTaskPin, toggleTaskArchive, renameTaskSession, deleteTaskSession, formatTaskTitle, formatDisplayPath,
  isTaskRunning, isTaskUnread,
  repoDetails, allRepos, chooseRepo,
  showAddProjectModal, openAddProjectModal, onProjectCreated,
  claimInput, claimTextareaRef, isInputFocused, handleClaim, submitting,
  selectedRepo, selectedEnv, toggleSelectedEnv, setSelectedEnv, selectedApprovalMode, composerApprovalCeiling, cycleApprovalMode, selectedFiles, pendingTaskId, removeFile,
  selectedEngine, engineOptions, showEngineSheet, currentEngineLabel, selectEngine, selectModelForEngine, loadEngines, refreshingEngine, engineStatusMessage,
  sourcePlugins, showSourceDrawer, activeSourcePluginId, openSourceDrawer, applySourceToComposer,
  showRepoPickerSheet, previewImageUrl, previewImageTitle, openImagePreview, closeImagePreview
} = useAgentTasksPage()

const chatInputBarRef = ref<any>(null)
const scrollContainerRef = ref<HTMLElement | null>(null)
let savedScrollTop = 0

onDeactivated(() => {
  if (scrollContainerRef.value) {
    savedScrollTop = scrollContainerRef.value.scrollTop
  }
})

onActivated(() => {
  if (savedScrollTop > 0) {
    nextTick(() => {
      if (scrollContainerRef.value) {
        scrollContainerRef.value.scrollTop = savedScrollTop
      }
    })
  }
})
const showFilterSheet = ref(false)
const showSettingsMenu = ref(false)
const showDeviceConfigModal = ref(false)
const showNotificationDrawer = ref(false)
const settingsMenuRef = ref<HTMLElement | null>(null)
const showEnvMenu = ref(false)
const envMenuRef = ref<HTMLElement | null>(null)

const envScopeOptions = computed<Array<{ value: '' | 'test' | 'prod'; label: string; desc: string; dotClass: string }>>(() => [
  { value: '', label: t('env.defaultLabel'), desc: t('env.defaultDesc'), dotClass: 'is-default' },
  { value: 'test', label: t('env.nonProdLabel'), desc: t('env.nonProdDesc'), dotClass: 'is-test' },
  { value: 'prod', label: t('env.prodReadLabel'), desc: t('env.prodReadDesc'), dotClass: 'is-prod' }
])

const selectedEnvLabel = computed(() => {
  if (selectedEnv.value === 'test') return t('env.nonProdLabel')
  if (selectedEnv.value === 'prod') return t('env.prodReadLabel')
  return t('env.unset')
})

function toggleSettingsMenu() {
  showEnvMenu.value = false
  showSettingsMenu.value = !showSettingsMenu.value
}

function toggleEnvMenu() {
  showSettingsMenu.value = false
  showEnvMenu.value = !showEnvMenu.value
}

function selectEnvOption(env: '' | 'test' | 'prod') {
  setSelectedEnv(env)
  showEnvMenu.value = false
}

function handleToggleThemeFromMenu() {
  toggleAgentTheme()
  showSettingsMenu.value = false
}

function handleToggleLocaleFromMenu() {
  toggleLocale()
  showSettingsMenu.value = false
}

function openDeviceConfigModal() {
  showSettingsMenu.value = false
  showDeviceConfigModal.value = true
}

function onDeviceConfigSaved() {
  refreshVisibleState()
}

function handleSettingsOutsideClick(e: MouseEvent) {
  const target = e.target as Node
  if (showSettingsMenu.value) {
    const el = settingsMenuRef.value
    if (el && !el.contains(target)) {
      showSettingsMenu.value = false
    }
  }
  if (showEnvMenu.value) {
    const el = envMenuRef.value
    if (el && !el.contains(target)) {
      showEnvMenu.value = false
    }
  }
}

function handleSettingsKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (showSettingsMenu.value) showSettingsMenu.value = false
    if (showEnvMenu.value) showEnvMenu.value = false
  }
}
const sourceTotalCount = computed(() =>
  sourcePlugins.value.reduce((sum, p) => sum + (p.itemCount && p.itemCount > 0 ? p.itemCount : 0), 0)
)
const sourcesButtonTitle = computed(() => {
  if (sourcePlugins.value.length === 1) {
    return sourcePlugins.value[0].description || sourcePlugins.value[0].name || t('tasks.sourcesInbox')
  }
  return t('tasks.sourcesInboxCount', { count: sourcePlugins.value.length })
})
const alertsBellActive = computed(() => canUseBrowserNotifications() && taskAlertsEnabled.value && getNotificationPermission() === 'granted' && webPushSubscribed.value)
const alertsBellDotClass = computed(() => {
  if (alertsBellActive.value) return 'is-ok'
  if (taskAlertsEnabled.value && getNotificationPermission() === 'granted' && !webPushSubscribed.value) return 'is-warn'
  return ''
})
const alertsBellTitle = computed(() => {
  if (isIOSHomeScreenRequired()) return t('tasks.pushIosTip')
  if (!canUseBrowserNotifications()) return t('notifyDrawer.title')
  if (getNotificationPermission() === 'denied') return t('tasks.pushBlockedTip')
  if (alertsBellActive.value) return t('tasks.pushActiveTip')
  if (taskAlertsEnabled.value && getNotificationPermission() === 'granted') return t('tasks.pushNotSubscribedTip')
  return t('tasks.pushEnableTip')
})
function handleAlertBellClick() {
  showSettingsMenu.value = false
  showEnvMenu.value = false
  showNotificationDrawer.value = true
}
const actionSheetTask = ref<AgentTask | null>(null)
const modalTargetTask = ref<AgentTask | null>(null)
const showHomeRenameModal = ref(false)
const showHomeDeleteModal = ref(false)
const homeModalRenaming = ref(false)
const homeModalDeleting = ref(false)

let longPressTimer: number | undefined
let longPressStart = { x: 0, y: 0 }
let suppressClickTaskId = ''

function clearRowLongPress() {
  if (longPressTimer !== undefined) {
    window.clearTimeout(longPressTimer)
    longPressTimer = undefined
  }
}

function openRowActionSheet(task: AgentTask) {
  clearRowLongPress()
  actionSheetTask.value = task
}

function onRowPointerDown(task: AgentTask, e: PointerEvent) {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  suppressClickTaskId = ''
  clearRowLongPress()
  longPressStart = { x: e.clientX, y: e.clientY }
  longPressTimer = window.setTimeout(() => {
    longPressTimer = undefined
    suppressClickTaskId = task.id
    try {
      navigator.vibrate?.(12)
    } catch {}
    actionSheetTask.value = task
  }, 480)
}

function onRowPointerMove(e: PointerEvent) {
  if (longPressTimer === undefined) return
  if (Math.hypot(e.clientX - longPressStart.x, e.clientY - longPressStart.y) > 8) {
    clearRowLongPress()
  }
}

function handleRowClick(task: AgentTask) {
  if (suppressClickTaskId === task.id) {
    suppressClickTaskId = ''
    return
  }
  openTask(task)
}

async function handleSheetPin() {
  const target = actionSheetTask.value
  actionSheetTask.value = null
  if (!target) return
  await toggleTaskPin(target)
}

function handleSheetRename() {
  const target = actionSheetTask.value
  actionSheetTask.value = null
  if (!target) return
  modalTargetTask.value = target
  showHomeRenameModal.value = true
}

async function handleSheetArchive() {
  const target = actionSheetTask.value
  actionSheetTask.value = null
  if (!target) return
  await toggleTaskArchive(target)
}

function handleSheetDelete() {
  const target = actionSheetTask.value
  actionSheetTask.value = null
  if (!target) return
  modalTargetTask.value = target
  showHomeDeleteModal.value = true
}

async function handleConfirmHomeRename(newTitle: string) {
  const target = modalTargetTask.value
  if (!target || homeModalRenaming.value) return
  homeModalRenaming.value = true
  try {
    await renameTaskSession(target, newTitle)
    showHomeRenameModal.value = false
  } catch {
  } finally {
    homeModalRenaming.value = false
  }
}

async function handleConfirmHomeArchive() {
  const target = modalTargetTask.value
  if (!target) return
  await toggleTaskArchive(target)
}

async function handleConfirmHomeDelete() {
  const target = modalTargetTask.value
  if (!target || homeModalDeleting.value) return
  homeModalDeleting.value = true
  try {
    await deleteTaskSession(target)
    showHomeDeleteModal.value = false
  } catch (err: any) {
    toast.error(err?.message || t('tasks.deleteFailed'))
  } finally {
    homeModalDeleting.value = false
  }
}

const sessionViewOptions = computed(() => [
  { value: 'all' as const, label: t('tasks.allActive'), desc: t('tasks.allActiveDesc'), count: activeTasksCount.value },
  { value: 'running' as const, label: t('tasks.runningFilter'), desc: t('tasks.runningDesc'), count: runningTasksCount.value },
  { value: 'unread' as const, label: t('tasks.unreadFilter'), desc: t('tasks.unreadDesc'), count: unreadTasksCount.value },
  { value: 'archived' as const, label: t('tasks.archivedFilter'), desc: t('tasks.archivedDesc'), count: archivedTasksCount.value }
])

const sessionFilterPillLabel = computed(() => {
  if (sessionView.value === 'archived') return t('tasks.archivedFilter')
  if (sessionView.value === 'running') return t('tasks.runningFilter')
  if (sessionView.value === 'unread') return t('tasks.unreadFilter')
  if (searchQuery.value.trim()) return t('tasks.filteredLabel')
  return t('tasks.allFilter')
})

const activeFilterSummaryText = computed(() => {
  const parts: string[] = []
  if (sessionView.value === 'archived') parts.push(t('tasks.archivedFilter'))
  else if (sessionView.value === 'running') parts.push(t('tasks.runningFilter'))
  else if (sessionView.value === 'unread') parts.push(t('tasks.unreadFilter'))
  else parts.push(t('tasks.allActive'))
  const q = searchQuery.value.trim()
  if (q) parts.push(`"${q}"`)
  return t('tasks.showingPrefix', { summary: parts.join(' · ') })
})

function onSelectSessionView(view: 'all' | 'running' | 'unread' | 'archived') {
  selectSessionView(view)
  showFilterSheet.value = false
}

watch(chatInputBarRef, (comp) => {
  if (comp) {
    claimTextareaRef.value = comp.textareaRef || comp
  }
}, { immediate: true })

function handleFilesAdded(newFiles: AttachedFile[]) {
  selectedFiles.value.push(...newFiles)
}

function checkFocusParam() {
  if (route.query.focus === '1') {
    nextTick(() => {
      claimTextareaRef.value?.focus()
      window.scrollTo({ top: document.body.scrollHeight, behavior: 'smooth' })
      router.replace({ path: route.path, query: { ...route.query, focus: undefined } })
    })
  }
}

onMounted(() => {
  if (chatInputBarRef.value?.textareaRef) {
    claimTextareaRef.value = chatInputBarRef.value.textareaRef
  }
  checkFocusParam()
  document.addEventListener('click', handleSettingsOutsideClick)
  document.addEventListener('keydown', handleSettingsKeydown)
})

onUnmounted(() => {
  document.removeEventListener('click', handleSettingsOutsideClick)
  document.removeEventListener('keydown', handleSettingsKeydown)
})

watch(() => route.query.focus, (newVal) => {
  if (newVal === '1') {
    checkFocusParam()
  }
})
</script>

<style src="./TasksView.css"></style>
