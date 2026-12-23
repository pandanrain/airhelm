<template>
  <div class="site-page">
    <!-- Top Navigation -->
    <header class="site-nav">
      <div class="site-nav-inner">
        <a href="#top" class="brand-link" @click.prevent="scrollToTop">
          <span class="brand-mark" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v4M12 18v4M2 12h4M18 12h4M4.93 4.93l2.83 2.83M16.24 16.24l2.83 2.83M19.07 4.93l-2.83 2.83M7.76 16.24l-2.83 2.83" />
            </svg>
          </span>
          <span class="brand-name">Airhelm</span>
        </a>

        <nav class="nav-links" aria-label="Primary">
          <a href="#console-stage" class="nav-link">{{ t('site.navCapabilities') }}</a>
          <a href="#mobile-reel" class="nav-link">{{ t('site.navMobile') }}</a>
          <a href="#team-control" class="nav-link">{{ t('site.navMoreScreens') }}</a>
          <a href="#compare" class="nav-link">{{ t('site.navCompare') }}</a>
          <a href="#editions" class="nav-link">{{ t('site.navEditions') }}</a>
        </nav>

        <div class="nav-actions">
          <button
            type="button"
            class="icon-pill"
            :title="t('settings.switchLanguageTitle')"
            :aria-label="t('settings.switchLanguageAria')"
            @click="toggleLocale"
          >
            {{ locale === 'zh' ? 'EN' : '中' }}
          </button>
          <button
            type="button"
            class="icon-pill"
            :title="isDark ? t('settings.switchToLight') : t('settings.switchToDark')"
            :aria-label="t('settings.themeDarkModeAria')"
            @click="toggleTheme"
          >
            <svg v-if="isDark" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
            </svg>
            <svg v-else viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
            </svg>
          </button>
          <a
            :href="githubRepoUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="nav-github-link"
            aria-label="GitHub"
          >
            <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
              <path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z" />
            </svg>
            <span>GitHub</span>
          </a>
          <router-link to="/" class="btn-outline sm">{{ t('site.navConsole') }}</router-link>
        </div>
      </div>
    </header>

    <main id="top">
      <!-- Hero + Full-Width Interactive 6-Capability Console -->
      <section class="hero-section">
        <div class="hero-header">
          <h1 class="hero-title">
            {{ t('site.heroTitleLine1') }}<br />
            <span class="hero-title-muted">{{ t('site.heroTitleLine2') }}</span>
          </h1>

          <p class="hero-sub">{{ t('site.heroSub') }}</p>

          <div class="hero-cta-row">
            <a :href="primaryDownloadUrl" class="btn-solid lg">
              <span>{{ isWindows ? t('site.heroPrimaryCtaWin') : t('site.heroPrimaryCta') }}</span>
              <span aria-hidden="true">↓</span>
            </a>
            <router-link :to="{ path: '/about', query: { tab: 'cli' } }" class="btn-outline lg">
              {{ t('site.heroSecondaryCta') }}
            </router-link>
          </div>

          <div class="hero-platform-row">
            <a :href="macArmDownloadUrl">{{ t('site.heroPlatformMacArm') }}</a>
            <span class="platform-sep" aria-hidden="true">·</span>
            <a :href="macIntelDownloadUrl">{{ t('site.heroPlatformMacIntel') }}</a>
            <span class="platform-sep" aria-hidden="true">·</span>
            <a :href="winDownloadUrl">{{ t('site.heroPlatformWin') }}</a>
            <span class="platform-sep" aria-hidden="true">·</span>
            <router-link :to="{ path: '/about', query: { tab: 'cli' } }">{{ t('site.heroPlatformCli') }}</router-link>
          </div>

          <div class="hero-cmd-pill">
            <span class="cmd-label">{{ t('site.heroCliLabel') }}</span>
            <span class="cmd-prompt">$</span>
            <code class="cmd-code">airhelm up -d --tunnel=tailscale</code>
            <button type="button" class="cmd-copy-btn" @click="copyInstallCmd">
              {{ copiedInstall ? t('site.heroCopiedCmd') : t('site.heroCopyCmd') }}
            </button>
          </div>
        </div>

        <!-- Full-Width Interactive 6-Capability Airhelm Console -->
        <div id="console-stage" class="console-stage">
          <div class="cap-tabs" role="tablist" aria-label="Airhelm capabilities">
            <button
              v-for="tab in capTabs"
              :key="tab.id"
              type="button"
              role="tab"
              class="cap-tab"
              :class="{ active: activeCap === tab.id }"
              :aria-selected="activeCap === tab.id"
              @click="activeCap = tab.id"
            >
              {{ t(tab.labelKey) }}
            </button>
          </div>

          <div class="app-window">
            <div class="app-titlebar">
              <div class="traffic-lights" aria-hidden="true">
                <span class="tl red" />
                <span class="tl yellow" />
                <span class="tl green" />
              </div>
              <div class="app-urlbar">
                <span class="online-dot" />
                <span>airhelm · MacBook-Pro.local · 5 engines online</span>
              </div>
              <div class="app-titlebar-meta">
                <span class="meta-chip">Worktree Isolated</span>
                <span class="meta-chip ok">0 B uploaded</span>
              </div>
            </div>

            <div class="app-shell">
              <!-- Shared Left Sidebar -->
              <aside class="app-sidebar">
                <div class="sb-section-label">DEVICES</div>
                <div class="sb-device active">
                  <span class="online-dot" />
                  <span class="sb-device-name">MacBook-Pro.local</span>
                  <span class="sb-badge">3</span>
                </div>
                <div class="sb-device">
                  <span class="online-dot" />
                  <span class="sb-device-name">qa-linux.intranet</span>
                  <span class="sb-badge">1</span>
                </div>

                <div class="sb-section-label">PROJECTS</div>
                <div class="sb-tree">
                  <div class="sb-repo">
                    <span class="sb-repo-name">rate-limiter</span>
                    <span class="sb-branch">airhelm/token-bucket</span>
                  </div>
                  <div class="sb-session" :class="{ active: activeCap === 'approval' || activeCap === 'diff' }" @click="activeCap = 'approval'">
                    <span class="sb-s-title">Refactor rate limiter to token bucket</span>
                    <span class="sb-s-meta">Claude Sonnet 4.6 · {{ approvalState === 'pending' ? 'Ask' : 'Done' }}</span>
                  </div>
                  <div class="sb-repo">
                    <span class="sb-repo-name">order-service</span>
                    <span class="sb-branch">airhelm/lock-order</span>
                  </div>
                  <div class="sb-session" :class="{ active: activeCap === 'rooms' }" @click="activeCap = 'rooms'">
                    <span class="sb-s-title">#order-refactor-war-room</span>
                    <span class="sb-s-meta">3 members · 2 agents</span>
                  </div>
                  <div class="sb-session" :class="{ active: activeCap === 'engines' }" @click="activeCap = 'engines'">
                    <span class="sb-s-title">Fix checkout VAT rounding</span>
                    <span class="sb-s-meta">Codex · CLI Synced</span>
                  </div>
                </div>

                <div class="sb-footer">
                  <button type="button" class="sb-nav-btn" :class="{ active: activeCap === 'doctor' }" @click="activeCap = 'doctor'">
                    Doctor · Worktrees & Stats
                  </button>
                  <button type="button" class="sb-nav-btn" :class="{ active: activeCap === 'plugins' }" @click="activeCap = 'plugins'">
                    Sources · 3 Local Plugins
                  </button>
                </div>
              </aside>

              <!-- Main Interactive Workspace -->
              <div class="app-main">
                <!-- TAB 1: Approval Gate + Synced Live Phone Motion -->
                <div v-if="activeCap === 'approval'" class="pane-split">
                  <div class="pane-thread">
                    <div class="pane-head">
                      <div>
                        <strong>Refactor rate limiter to token bucket</strong>
                        <span class="pane-sub">MacBook-Pro.local · rate-limiter · Claude Sonnet 4.6</span>
                      </div>
                      <span class="status-pill" :class="approvalState === 'pending' ? 'warn' : approvalState === 'approved' ? 'ok' : 'neutral'">
                        {{ approvalState === 'pending' ? 'WAITING_APPROVAL' : approvalState === 'approved' ? 'Completed' : approvalState === 'readonly' ? 'Read-only' : 'Rejected' }}
                      </span>
                    </div>

                    <div class="thread-stream">
                      <div class="msg-user">
                        Refactor rate limiter to use token bucket and add unit tests in <code>limiter/token_bucket_test.go</code>
                      </div>
                      <div class="msg-agent">
                        <p>{{ t('site.demoApprovalAnalysis') }}</p>
                        <div class="trace-pills">
                          <span>✓ Read limiter/window.go</span>
                          <span>✓ Branch airhelm/rate-limiter-gate</span>
                        </div>
                      </div>

                      <div v-if="approvalState === 'pending'" class="approval-card">
                        <div class="approval-kicker">APPROVAL REQUIRED</div>
                        <p class="approval-text">{{ t('site.demoApprovalSummary') }}</p>
                        <label class="approval-rule">
                          <input v-model="rememberRule" type="checkbox" />
                          <span>{{ t('site.demoApprovalRule') }}</span>
                        </label>
                        <div class="approval-actions">
                          <button type="button" class="act-btn primary" @click="approvalState = 'approved'">
                            {{ t('site.demoApproveBtn') }}
                          </button>
                          <button type="button" class="act-btn" @click="approvalState = 'readonly'">
                            {{ t('site.demoReadonlyBtn') }}
                          </button>
                          <button type="button" class="act-btn danger" @click="approvalState = 'rejected'">
                            {{ t('site.demoRejectBtn') }}
                          </button>
                        </div>
                      </div>

                      <div v-else class="approval-result">
                        <div class="approval-result-head">
                          <strong v-if="approvalState === 'approved'">✓ {{ t('site.demoApprovedTitle') }}</strong>
                          <strong v-else-if="approvalState === 'readonly'">✓ {{ t('site.demoReadonlyTitle') }}</strong>
                          <strong v-else>✕ {{ t('site.demoRejectedTitle') }}</strong>
                          <button type="button" class="mini-reset" @click="approvalState = 'pending'">{{ t('common.reset') }}</button>
                        </div>
                        <pre v-if="approvalState === 'approved'" class="mini-code">ok  rate-limiter/limiter  0.142s
1 files changed  +36 -0  (isolated worktree)</pre>
                      </div>
                    </div>
                  </div>

                  <!-- Synchronized Phone Motion Frame (No click-to-zoom) -->
                  <div class="pane-phone-col">
                    <span class="phone-col-label">{{ t('site.demoRealPhoneLabel') }}</span>
                    <div class="mini-real-phone" aria-hidden="true">
                      <img
                        :src="approvalState === 'approved' ? screenDone : screenApproval"
                        alt=""
                        class="mini-real-img"
                      />
                    </div>
                  </div>
                </div>

                <!-- TAB 2: Multi-Engine, Model/Effort Picker & Native Session Sync -->
                <div v-else-if="activeCap === 'engines'" class="pane-single">
                  <div class="pane-head">
                    <div>
                      <strong>{{ t('site.demoEnginesTitle') }}</strong>
                      <span class="pane-sub">{{ t('site.demoEnginesSub') }}</span>
                    </div>
                    <span class="status-pill ok">CLI ↔ PWA {{ t('site.demoSyncedBadge') }}</span>
                  </div>

                  <div class="engines-workspace">
                    <div class="engine-list">
                      <button
                        v-for="eng in demoEngines"
                        :key="eng.id"
                        type="button"
                        class="engine-row"
                        :class="{ active: selectedEngineId === eng.id }"
                        @click="selectedEngineId = eng.id"
                      >
                        <div class="engine-row-left">
                          <img v-if="eng.icon" :src="eng.icon" alt="" class="engine-row-icon" />
                          <span v-else class="engine-dot claude" />
                          <div>
                            <div class="engine-row-name">{{ eng.name }}</div>
                            <div class="engine-row-model">{{ eng.model }}</div>
                          </div>
                        </div>
                        <div class="engine-row-right">
                          <div class="quota-bar"><span :style="{ width: eng.pct + '%' }" /></div>
                          <span class="quota-label">{{ eng.quota }}</span>
                        </div>
                      </button>
                    </div>

                    <div class="engine-detail-panel">
                      <div class="detail-box">
                        <span class="detail-label">{{ t('site.demoEffortLabel') }}</span>
                        <div class="effort-row">
                          <button
                            v-for="lvl in ['Medium', 'High', 'Max']"
                            :key="lvl"
                            type="button"
                            class="effort-btn"
                            :class="{ active: selectedEffort === lvl }"
                            @click="selectedEffort = lvl"
                          >
                            {{ lvl }}
                          </button>
                        </div>
                      </div>

                      <div class="detail-box">
                        <span class="detail-label">{{ t('site.demoNativeSyncLabel') }}</span>
                        <div class="sync-diagram">
                          <div class="sync-node">
                            <strong>Desktop CLI</strong>
                            <span>claude / codex native thread</span>
                          </div>
                          <span class="sync-arrow">⇄</span>
                          <div class="sync-node">
                            <strong>Mobile PWA</strong>
                            <span>Live SSE + Queue / Steer</span>
                          </div>
                        </div>
                      </div>

                      <div class="detail-box">
                        <span class="detail-label">External Engine SDK</span>
                        <code class="sdk-path">~/.airhelm/engines/* (opencode / aider / gemini-cli)</code>
                        <p class="sdk-hint">{{ t('site.demoSdkHint') }}</p>
                      </div>
                    </div>
                  </div>
                </div>

                <!-- TAB 3: Multi-Agent Rooms & Orchestration -->
                <div v-else-if="activeCap === 'rooms'" class="pane-split">
                  <div class="pane-thread">
                    <div class="pane-head">
                      <div>
                        <strong>#order-refactor-war-room</strong>
                        <span class="pane-sub">3 members · 2 agents online · Invite: ABCD-2345</span>
                      </div>
                      <span class="status-pill ok">Multi-Host</span>
                    </div>

                    <div class="thread-stream">
                      <div class="msg-user">
                        <strong>@dev-claude @qa-codex</strong> {{ t('site.demoRoomPrompt') }}
                      </div>
                      <div class="room-reply">
                        <div class="room-reply-head">
                          <span class="agent-mention">@dev-claude</span>
                          <span class="room-meta">MacBook-Pro.local · order-service · Read-only · 2/20</span>
                        </div>
                        <p>{{ t('site.demoRoomReply1') }}</p>
                      </div>
                      <div class="room-reply">
                        <div class="room-reply-head">
                          <span class="agent-mention">@qa-codex</span>
                          <span class="room-meta">qa-linux.intranet · load-tests · Ask · 1/15</span>
                        </div>
                        <p>{{ t('site.demoRoomReply2') }}</p>
                      </div>
                    </div>
                  </div>

                  <div class="pane-inspector">
                    <div class="insp-title">MOUNTED AGENTS (2)</div>
                    <div class="insp-card">
                      <div class="insp-head">
                        <strong>@dev-claude</strong>
                        <span class="insp-badge">Read-only</span>
                      </div>
                      <div class="insp-sub">MacBook-Pro.local · Claude Sonnet 4.6</div>
                      <div class="insp-cap">Replies cap: 2 / 20</div>
                    </div>
                    <div class="insp-card">
                      <div class="insp-head">
                        <strong>@qa-codex</strong>
                        <span class="insp-badge warn">Ask</span>
                      </div>
                      <div class="insp-sub">qa-linux.intranet · Codex</div>
                      <div class="insp-cap">Replies cap: 1 / 15</div>
                    </div>
                    <p class="insp-note">{{ t('site.demoRoomNote') }}</p>
                  </div>
                </div>

                <!-- TAB 4: Diff Review & Rollback -->
                <div v-else-if="activeCap === 'diff'" class="pane-split">
                  <div class="pane-thread">
                    <div class="pane-head">
                      <div>
                        <strong>rate-limiter · Unstaged Diff</strong>
                        <span class="pane-sub">2 files changed · +42 -4 · airhelm/rate-limiter-gate</span>
                      </div>
                      <div class="diff-btns">
                        <button type="button" class="mini-btn" @click="diffState = diffState === 'reverted' ? 'active' : 'reverted'">
                          {{ diffState === 'reverted' ? t('common.reset') : t('site.demoRevertFile') }}
                        </button>
                        <button type="button" class="mini-btn danger" @click="diffState = diffState === 'rolledback' ? 'active' : 'rolledback'">
                          {{ t('site.demoRollbackAll') }}
                        </button>
                      </div>
                    </div>

                    <div class="diff-viewer">
                      <div class="diff-file-head">
                        <code>limiter/token_bucket.go</code>
                        <span class="diff-stat">+36 -0</span>
                      </div>
                      <pre v-if="diffState === 'active'" class="diff-code"><span class="d-add">+ type TokenBucket struct {</span>
<span class="d-add">+   mu         sync.Mutex</span>
<span class="d-add">+   capacity   float64</span>
<span class="d-add">+   tokens     float64</span>
<span class="d-add">+   refillRate float64</span>
<span class="d-add">+ }</span>
<span class="d-ctx">  func (tb *TokenBucket) Allow() bool {</span>
<span class="d-del">-   return tb.windowCount &lt; tb.limit</span>
<span class="d-add">+   tb.mu.Lock(); defer tb.mu.Unlock()</span>
<span class="d-add">+   return tb.consumeLocked(1)</span>
<span class="d-ctx">  }</span></pre>
                      <div v-else class="diff-empty-note">
                        {{ diffState === 'reverted' ? t('site.demoRevertedNote') : t('site.demoRolledbackNote') }}
                      </div>
                    </div>
                  </div>

                  <div class="pane-phone-col">
                    <span class="phone-col-label">{{ t('site.demoRealDiffPhone') }}</span>
                    <div class="mini-real-phone" aria-hidden="true">
                      <img :src="screenDiff" alt="" class="mini-real-img" />
                    </div>
                  </div>
                </div>

                <!-- TAB 5: Device Doctor — Worktrees & 7d/30d Token Weekly Stats -->
                <div v-else-if="activeCap === 'doctor'" class="pane-single">
                  <div class="pane-head">
                    <div>
                      <strong>Device Doctor · MacBook-Pro.local</strong>
                      <span class="pane-sub">{{ t('site.demoDoctorSub') }}</span>
                    </div>
                    <div class="sub-switch">
                      <button type="button" :class="{ active: doctorSubTab === 'worktrees' }" @click="doctorSubTab = 'worktrees'">
                        Worktrees ({{ worktreesPruned ? 2 : 3 }})
                      </button>
                      <button type="button" :class="{ active: doctorSubTab === 'stats' }" @click="doctorSubTab = 'stats'">
                        7d / 30d Token Stats
                      </button>
                    </div>
                  </div>

                  <div v-if="doctorSubTab === 'worktrees'" class="doctor-body">
                    <div class="wt-summary">
                      <div><span>Quota</span><strong>{{ worktreesPruned ? '2 / 12' : '3 / 12' }}</strong></div>
                      <div><span>Disk Usage</span><strong>{{ worktreesPruned ? '164 MB' : '284 MB' }}</strong></div>
                      <div><span>Idle TTL</span><strong>72h</strong></div>
                      <button type="button" class="btn-solid sm" @click="worktreesPruned = !worktreesPruned">
                        {{ worktreesPruned ? t('common.reset') : t('site.demoPruneBtn') }}
                      </button>
                    </div>
                    <div class="wt-list">
                      <div class="wt-row">
                        <div>
                          <code>rate-limiter / airhelm/token-bucket</code>
                          <span>92 MB · Active session</span>
                        </div>
                        <span class="status-pill ok">{{ t('doctor.worktreesRunning') }}</span>
                      </div>
                      <div class="wt-row">
                        <div>
                          <code>order-service / airhelm/lock-order</code>
                          <span>72 MB · 2 modified files</span>
                        </div>
                        <span class="status-pill warn">{{ t('doctor.worktreesDirty') }}</span>
                      </div>
                      <div v-if="!worktreesPruned" class="wt-row">
                        <div>
                          <code>billing-api / airhelm/retry-409</code>
                          <span>120 MB · Idle 38h</span>
                        </div>
                        <span class="status-pill neutral">{{ t('doctor.worktreesPrunable') }}</span>
                      </div>
                    </div>
                  </div>

                  <div v-else class="doctor-body">
                    <div class="kpi-strip">
                      <div class="kpi-box"><span>Sessions (7d)</span><strong>42</strong></div>
                      <div class="kpi-box"><span>Turns</span><strong>186</strong></div>
                      <div class="kpi-box"><span>Total Tokens</span><strong>2.48M</strong></div>
                      <div class="kpi-box"><span>Est. Cost</span><strong>$18.40</strong></div>
                    </div>
                    <div class="stats-bars">
                      <div class="stat-bar-row">
                        <div class="stat-bar-head"><span>Claude Code</span><span>1.42M tokens · $11.20</span></div>
                        <div class="stat-track"><span style="width: 68%" /></div>
                      </div>
                      <div class="stat-bar-row">
                        <div class="stat-bar-head"><span>OpenAI Codex</span><span>680K tokens · $5.10</span></div>
                        <div class="stat-track"><span style="width: 34%" /></div>
                      </div>
                      <div class="stat-bar-row">
                        <div class="stat-bar-head"><span>DeepSeek</span><span>380K tokens · $2.10</span></div>
                        <div class="stat-track"><span style="width: 19%" /></div>
                      </div>
                    </div>
                  </div>
                </div>

                <!-- TAB 6: Local Source Plugins -->
                <div v-else class="pane-single">
                  <div class="pane-head">
                    <div>
                      <strong>Source Inbox · Local Plugins</strong>
                      <span class="pane-sub">~/.airhelm/plugins · Strict CSP Sandbox · {{ t('site.demoPluginSub') }}</span>
                    </div>
                    <span class="status-pill ok">Intranet Only</span>
                  </div>

                  <div class="plugin-list">
                    <div class="plugin-item">
                      <div class="plugin-item-main">
                        <span class="plugin-source">GitHub Issues / PRs</span>
                        <strong>#412 Fix concurrent deadlock in order lock manager</strong>
                        <p>labels: bug, p0 · repo: order-service · local gh CLI auth</p>
                      </div>
                      <span class="plugin-cta">{{ t('sources.sendToAgent') }} →</span>
                    </div>
                    <div class="plugin-item">
                      <div class="plugin-item-main">
                        <span class="plugin-source">{{ t('site.demoZentaoSource') }}</span>
                        <strong>{{ t('site.demoZentaoTitle') }}</strong>
                        <p>{{ t('site.demoZentaoMeta') }}</p>
                      </div>
                      <span class="plugin-cta">{{ t('sources.sendToAgent') }} →</span>
                    </div>
                    <div class="plugin-item">
                      <div class="plugin-item-main">
                        <span class="plugin-source">{{ t('site.demoFeishuSource') }}</span>
                        <strong>{{ t('site.demoFeishuTitle') }}</strong>
                        <p>{{ t('site.demoFeishuMeta') }}</p>
                      </div>
                      <span class="plugin-cta">{{ t('sources.sendToAgent') }} →</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- Real Animated GIF Mobile Walkthrough (5 real screens compiled to looping .gif) -->
      <section id="mobile-reel" class="section-block">
        <div class="mobile-split">
          <div class="mobile-copy">
            <span class="section-kicker">{{ t('site.mobileKicker') }}</span>
            <h2 class="story-title">{{ t('site.mobileTitle') }}</h2>
            <p class="story-desc">{{ t('site.mobileDesc') }}</p>

            <div class="mobile-shot-list">
              <div
                v-for="(shot, idx) in screenshots"
                :key="shot.id"
                class="mobile-shot-item"
              >
                <span class="shot-num">0{{ idx + 1 }}</span>
                <div class="shot-item-copy">
                  <strong>{{ t(shot.tabKey) }}</strong>
                  <span>{{ t(shot.descKey) }}</span>
                </div>
              </div>
            </div>
          </div>

          <!-- Animated Real Phone GIF Frame -->
          <div class="mobile-studio">
            <div class="real-phone hero-frame">
              <div class="phone-notch" aria-hidden="true" />
              <div class="phone-reel-viewport">
                <img
                  :src="mobileWalkthroughGif"
                  :alt="t('site.mobileTitle')"
                  class="phone-gif-img"
                />
              </div>
              <div class="phone-home-bar" aria-hidden="true" />
            </div>
          </div>
        </div>
      </section>

      <!-- More Shipped Capabilities aligned with real Airhelm Mobile PWA UI -->
      <section id="more-screens" class="section-block">
        <div class="section-head">
          <span class="section-kicker">{{ t('site.moreScreensKicker') }}</span>
          <h2 class="section-title">{{ t('site.moreScreensTitle') }}</h2>
          <p class="section-sub">{{ t('site.moreScreensSub') }}</p>
        </div>

        <div class="phone-showcase-grid">
          <!-- Phone 1: Multi-Agent Subagent Orchestration (DetailView + OrchCollabPanel) -->
          <article class="phone-showcase-card">
            <div class="mock-phone">
              <div class="mock-notch" aria-hidden="true" />
              <div class="mock-screen">
                <div class="real-detail-header">
                  <span class="real-back" aria-hidden="true">‹</span>
                  <div class="real-header-copy">
                    <strong>order-service</strong>
                    <span class="real-header-sub"><i class="real-dot-green" />Local · {{ t('detail.collaborating') }}</span>
                  </div>
                  <span class="real-header-icons" aria-hidden="true">···</span>
                </div>

                <div class="real-screen-body">
                  <div class="real-user-bubble">airhelm orch spawn --role bench</div>

                  <div class="real-orch-card">
                    <div class="real-orch-head">
                      <span class="real-orch-title">🤝 {{ t('detail.collabTitle') }}</span>
                      <span class="real-orch-count">2</span>
                    </div>
                    <div class="real-orch-child">
                      <div class="real-orch-child-top">
                        <span class="real-orch-dot done" />
                        <strong>@helper-security</strong>
                        <span class="real-orch-badge done">Done</span>
                      </div>
                      <div class="real-orch-child-sub">{{ t('site.ms1Child1') }}</div>
                    </div>
                    <div class="real-orch-child">
                      <div class="real-orch-child-top">
                        <span class="real-orch-dot running" />
                        <strong>@helper-bench</strong>
                        <span class="real-orch-badge running">Run</span>
                      </div>
                      <div class="real-orch-child-sub">{{ t('site.ms1Child2') }}</div>
                    </div>
                  </div>
                </div>

                <div class="real-composer-wrap">
                  <span class="real-gate-pill"><i />Gate: Ask</span>
                  <div class="real-composer-box">
                    <span class="real-composer-ph">send / read / stop synced live...</span>
                    <div class="real-composer-bar">
                      <span class="real-c-plus">+</span>
                      <span class="real-c-engine">Claude Code · Sonnet 4.6</span>
                      <span class="real-c-send">↑</span>
                    </div>
                  </div>
                </div>
              </div>
              <div class="mock-homebar" aria-hidden="true" />
            </div>
            <div class="phone-showcase-caption">
              <h3>{{ t('site.ms1Title') }}</h3>
              <p>{{ t('site.ms1Sub') }}</p>
            </div>
          </article>

          <!-- Phone 2: NotificationCenterDrawer + Webhooks + Voice/Paste Composer -->
          <article class="phone-showcase-card">
            <div class="mock-phone">
              <div class="mock-notch" aria-hidden="true" />
              <div class="mock-screen real-sheet-backdrop">
                <div class="real-sheet-card">
                  <div class="real-sheet-handle" aria-hidden="true" />
                  <div class="real-sheet-head">
                    <div class="real-sheet-title-wrap">
                      <span class="real-bell-icon" aria-hidden="true">🔔</span>
                      <strong>{{ t('notifyDrawer.title') }}</strong>
                      <span class="real-green-pill">{{ t('site.ms2Enabled') }}</span>
                    </div>
                    <span class="real-close-x" aria-hidden="true">×</span>
                  </div>

                  <div class="real-nd-push-box">
                    <span class="real-nd-push-label">Web Push · iOS PWA</span>
                    <div class="real-nd-push-btns">
                      <span class="real-nd-btn">{{ t('site.ms2TestPush') }}</span>
                      <span class="real-nd-btn on">{{ t('site.ms2Enabled') }}</span>
                    </div>
                  </div>

                  <div class="real-nd-alert-row">
                    <div class="real-nd-alert-top">
                      <strong>rate-limiter · write lock.go</strong>
                      <span class="real-amber-tag">{{ t('notifyDrawer.alertWaitingApproval') }}</span>
                    </div>
                    <div class="real-chip-row">
                      <span>{{ t('site.ms2Feishu') }}</span>
                      <span>Slack</span>
                      <span>Discord</span>
                      <span>HMAC</span>
                    </div>
                  </div>

                  <div class="real-composer-box compact">
                    <div class="real-attach-strip">
                      <span class="real-attach-chip">🖼 err-trace.png</span>
                      <span class="real-attach-chip">中 / EN</span>
                    </div>
                    <div class="mock-voice-bar">
                      <span class="mock-voice-wave" aria-hidden="true"><i /><i /><i /><i /></span>
                      <span>{{ t('site.ms2VoiceText') }}</span>
                      <span class="real-c-send sm">↑</span>
                    </div>
                  </div>
                </div>
              </div>
              <div class="mock-homebar" aria-hidden="true" />
            </div>
            <div class="phone-showcase-caption">
              <h3>{{ t('site.ms2Title') }}</h3>
              <p>{{ t('site.ms2Sub') }}</p>
            </div>
          </article>

          <!-- Phone 3: Zero-CGO SQLite WAL Offline Queue & Per-Repo Write Lock -->
          <article class="phone-showcase-card">
            <div class="mock-phone">
              <div class="mock-notch" aria-hidden="true" />
              <div class="mock-screen">
                <div class="real-detail-header">
                  <span class="real-back" aria-hidden="true">‹</span>
                  <div class="real-header-copy">
                    <strong>order-service</strong>
                    <span class="real-header-sub"><i class="real-dot-green" />Local · SQLite WAL</span>
                  </div>
                  <span class="real-header-icons" aria-hidden="true">···</span>
                </div>

                <div class="real-screen-body">
                  <div class="real-wal-strip">
                    <strong>{{ t('site.ms3Reconnect') }}</strong>
                    <span>CGO_ENABLED=0 · 7d WAL</span>
                  </div>

                  <div class="real-queue-panel">
                    <div class="real-queue-head">
                      <span>{{ t('site.ms3LockLabel') }}</span>
                      <span class="mock-mono">1/3</span>
                    </div>
                    <div class="real-q-row active">
                      <span class="real-q-idx">#1</span>
                      <strong>{{ t('site.ms3Q1') }}</strong>
                      <span class="real-orch-badge done">Run</span>
                    </div>
                    <div class="real-q-row">
                      <span class="real-q-idx">#2</span>
                      <strong>{{ t('site.ms3Q2') }}</strong>
                      <span class="real-q-badge">Queue</span>
                    </div>
                    <div class="real-q-actions">
                      <span>{{ t('detail.queuedRunNow') }}</span>
                      <span>{{ t('composer.steer') }}</span>
                    </div>
                  </div>
                </div>

                <div class="real-composer-wrap">
                  <span class="real-gate-pill"><i />Gate: Ask</span>
                  <div class="real-composer-box">
                    <span class="real-composer-ph">Queued offline · auto-flush...</span>
                    <div class="real-composer-bar">
                      <span class="real-c-plus">+</span>
                      <span class="real-c-engine">Claude Code · Sonnet 4.6</span>
                      <span class="real-c-send">↑</span>
                    </div>
                  </div>
                </div>
              </div>
              <div class="mock-homebar" aria-hidden="true" />
            </div>
            <div class="phone-showcase-caption">
              <h3>{{ t('site.ms3Title') }}</h3>
              <p>{{ t('site.ms3Sub') }}</p>
            </div>
          </article>

          <!-- Phone 4: DeviceManagerSheet — Dark Device Pill, Tunnels & Remote Self-Update -->
          <article class="phone-showcase-card">
            <div class="mock-phone">
              <div class="mock-notch" aria-hidden="true" />
              <div class="mock-screen real-sheet-backdrop">
                <div class="real-sheet-card">
                  <div class="real-sheet-handle" aria-hidden="true" />
                  <div class="real-sheet-head">
                    <strong>{{ t('devices.sheetTitle') }}</strong>
                    <span class="real-close-x" aria-hidden="true">×</span>
                  </div>

                  <div class="real-device-pill">
                    <span class="real-dot-green" />
                    <strong>MacBook-Pro.local</strong>
                    <span class="real-device-online">{{ t('common.online') }}</span>
                  </div>

                  <div class="real-dm-card">
                    <div class="real-queue-head">
                      <span>TUNNEL & DEPLOY</span>
                      <span class="real-orch-badge done">HTTPS</span>
                    </div>
                    <div class="real-chip-row">
                      <span>Tailscale</span>
                      <span>Cloudflare</span>
                      <span>Docker</span>
                      <span>Homebrew</span>
                    </div>
                  </div>

                  <div class="real-dm-card">
                    <div class="real-queue-head">
                      <span>REMOTE UPDATE</span>
                      <span class="mock-mono">{{ remoteUpdated ? 'v1.5.0' : 'v1.4.3' }}</span>
                    </div>
                    <p class="mock-update-desc">{{ remoteUpdated ? t('site.ms4Updated') : t('site.ms4Pending') }}</p>
                    <button type="button" class="mock-update-btn" :class="{ done: remoteUpdated }" @click="remoteUpdated = !remoteUpdated">
                      {{ remoteUpdated ? '✓ v1.5.0' : t('devices.updateBtn') }}
                    </button>
                  </div>
                </div>
              </div>
              <div class="mock-homebar" aria-hidden="true" />
            </div>
            <div class="phone-showcase-caption">
              <h3>{{ t('site.ms4Title') }}</h3>
              <p>{{ t('site.ms4Sub') }}</p>
            </div>
          </article>
        </div>
      </section>

      <!-- Team Control Plane: Scoped Share Grants & Enterprise Access -->
      <section id="team-control" class="section-block">
        <div class="section-head">
          <span class="section-kicker">{{ t('site.teamKicker') }}</span>
          <h2 class="section-title">{{ t('site.teamTitle') }}</h2>
          <p class="section-sub">{{ t('site.teamSub') }}</p>
        </div>

        <div class="team-window">
          <div class="team-col">
            <div class="team-col-head">
              <strong>Share Device Access · MacBook-Pro.local</strong>
              <span class="code-chip">K9M2-7XPQ</span>
            </div>

            <div class="grant-control">
              <span class="grant-label">{{ t('devices.approvalCeilingLabel') }}</span>
              <div class="grant-pills">
                <button
                  v-for="c in (['read-only', 'ask', 'auto'] as const)"
                  :key="c"
                  type="button"
                  class="grant-pill"
                  :class="{ active: shareCeiling === c }"
                  @click="shareCeiling = c"
                >
                  {{ c }}
                </button>
              </div>
              <p class="grant-hint">
                {{ shareCeiling === 'read-only' ? t('devices.ceilingReadOnlyHint') : shareCeiling === 'ask' ? t('devices.ceilingAskHint') : t('devices.ceilingAutoHint') }}
              </p>
            </div>

            <div class="grant-meta-grid">
              <div>
                <span>Allowed Repos</span>
                <code>rate-limiter, order-service</code>
              </div>
              <div>
                <span>Allowed Engines</span>
                <code>claude, codex</code>
              </div>
              <div>
                <span>Expiration</span>
                <code>24h (auto-revoke)</code>
              </div>
              <div>
                <span>Hard Isolation</span>
                <code>No delete / No plugins / No rooms</code>
              </div>
            </div>
          </div>

          <div class="team-col">
            <div class="team-col-head">
              <strong>Authorized Browsers & Enrollment Gate</strong>
              <span class="status-pill ok">Invite-Only</span>
            </div>

            <div class="browser-list">
              <div class="browser-row">
                <div>
                  <strong>iPhone 16 Pro · PWA</strong>
                  <span>Owner · Web Push Active · just now</span>
                </div>
                <span class="insp-badge">Current</span>
              </div>
              <div class="browser-row">
                <div>
                  <strong>QA Teammate · Chrome</strong>
                  <span>Share Grant ({{ shareCeiling }}) · expires in 23h</span>
                </div>
                <span class="revoke-tag">{{ t('devices.revokeBtnLabel') }}</span>
              </div>
              <div class="browser-row">
                <div>
                  <strong>Server Enroll Token</strong>
                  <span>Single-use burned on first registration</span>
                </div>
                <span class="insp-badge">1 pending</span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- Comparison Matrix -->
      <section id="compare" class="section-block">
        <div class="section-head">
          <span class="section-kicker">{{ t('site.cmpKicker') }}</span>
          <h2 class="section-title">{{ t('site.cmpTitle') }}</h2>
          <p class="section-sub">{{ t('site.cmpSub') }}</p>
        </div>

        <div class="compare-table-wrap">
          <table class="compare-table">
            <thead>
              <tr>
                <th>{{ t('site.cmpColFeature') }}</th>
                <th>{{ t('site.cmpColSsh') }}</th>
                <th>{{ t('site.cmpColClosed') }}</th>
                <th class="col-airhelm">Airhelm v1.5.0</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in comparisonRows" :key="row.feature">
                <td class="col-feature">{{ t(row.feature) }}</td>
                <td class="col-muted">{{ t(row.ssh) }}</td>
                <td class="col-muted">{{ t(row.closed) }}</td>
                <td class="col-airhelm-val">
                  <span class="cmp-check" aria-hidden="true">✓</span>
                  <span>{{ t(row.airhelm) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Editions & Services -->
      <section id="editions" class="section-block">
        <div class="section-head">
          <span class="section-kicker">{{ t('site.editionsKicker') }}</span>
          <h2 class="section-title">{{ t('site.editionsTitle') }}</h2>
          <p class="section-sub">{{ t('site.editionsSub') }}</p>
        </div>

        <div class="pricing-grid">
          <article class="pricing-card">
            <div class="plan-top">
              <span class="plan-badge">{{ t('site.plan1Badge') }}</span>
              <h3 class="plan-name">{{ t('site.plan1Name') }}</h3>
              <div class="plan-price">{{ t('site.plan1Price') }}</div>
              <p class="plan-price-sub">{{ t('site.plan1PriceSub') }}</p>
            </div>
            <p class="plan-desc">{{ t('site.plan1Desc') }}</p>
            <ul class="plan-list">
              <li>{{ t('site.plan1F1') }}</li>
              <li>{{ t('site.plan1F2') }}</li>
              <li>{{ t('site.plan1F3') }}</li>
              <li>{{ t('site.plan1F4') }}</li>
            </ul>
            <div class="plan-actions">
              <router-link :to="{ path: '/about', query: { tab: 'desktop' } }" class="btn-solid full">{{ t('site.plan1CtaConsole') }}</router-link>
              <router-link to="/" class="btn-outline full">{{ t('site.plan1CtaGuide') }}</router-link>
            </div>
          </article>

          <article class="pricing-card featured">
            <div class="plan-top">
              <span class="plan-badge featured">{{ t('site.plan2Badge') }}</span>
              <h3 class="plan-name">{{ t('site.plan2Name') }}</h3>
              <div class="plan-price">{{ t('site.plan2Price') }}</div>
              <p class="plan-price-sub">{{ t('site.plan2PriceSub') }}</p>
            </div>
            <p class="plan-desc">{{ t('site.plan2Desc') }}</p>
            <ul class="plan-list">
              <li>{{ t('site.plan2F1') }}</li>
              <li>{{ t('site.plan2F2') }}</li>
              <li>{{ t('site.plan2F3') }}</li>
              <li>{{ t('site.plan2F4') }}</li>
            </ul>
            <div class="plan-actions">
              <div class="wechat-contact-box">
                <div class="wechat-qr-wrap">
                  <img :src="wechatQrImg" :alt="t('site.wechatQrAlt')" class="wechat-qr-img" />
                </div>
                <div class="wechat-contact-copy">
                  <strong class="wechat-contact-title"><i class="wechat-dot" aria-hidden="true" />{{ t('site.plan2Cta') }}</strong>
                  <p class="wechat-contact-hint">{{ t('site.plan2ContactHint') }}</p>
                </div>
              </div>
            </div>
          </article>

          <article class="pricing-card">
            <div class="plan-top">
              <span class="plan-badge">{{ t('site.plan3Badge') }}</span>
              <h3 class="plan-name">{{ t('site.plan3Name') }}</h3>
              <div class="plan-price">{{ t('site.plan3Price') }}</div>
              <p class="plan-price-sub">{{ t('site.plan3PriceSub') }}</p>
            </div>
            <p class="plan-desc">{{ t('site.plan3Desc') }}</p>
            <ul class="plan-list">
              <li>{{ t('site.plan3F1') }}</li>
              <li>{{ t('site.plan3F2') }}</li>
              <li>{{ t('site.plan3F3') }}</li>
              <li>{{ t('site.plan3F4') }}</li>
            </ul>
            <div class="plan-actions">
              <div class="wechat-contact-box">
                <div class="wechat-qr-wrap">
                  <img :src="wechatQrImg" :alt="t('site.wechatQrAlt')" class="wechat-qr-img" />
                </div>
                <div class="wechat-contact-copy">
                  <strong class="wechat-contact-title"><i class="wechat-dot" aria-hidden="true" />{{ t('site.plan3Cta') }}</strong>
                  <p class="wechat-contact-hint">{{ t('site.plan3ContactHint') }}</p>
                </div>
              </div>
            </div>
          </article>
        </div>
      </section>

      <!-- Security Baseline -->
      <section id="security" class="section-block">
        <div class="section-head">
          <span class="section-kicker">{{ t('site.secKicker') }}</span>
          <h2 class="section-title">{{ t('site.secTitle') }}</h2>
          <p class="section-sub">{{ t('site.secSub') }}</p>
        </div>

        <div class="security-strip">
          <div class="sec-item">
            <span class="sec-num">01</span>
            <h3>{{ t('site.sec1Title') }}</h3>
            <p>{{ t('site.sec1Desc') }}</p>
          </div>
          <div class="sec-item">
            <span class="sec-num">02</span>
            <h3>{{ t('site.sec2Title') }}</h3>
            <p>{{ t('site.sec2Desc') }}</p>
          </div>
          <div class="sec-item">
            <span class="sec-num">03</span>
            <h3>{{ t('site.sec3Title') }}</h3>
            <p>{{ t('site.sec3Desc') }}</p>
          </div>
          <div class="sec-item">
            <span class="sec-num">04</span>
            <h3>{{ t('site.sec4Title') }}</h3>
            <p>{{ t('site.sec4Desc') }}</p>
          </div>
        </div>
      </section>

      <!-- Closing CTA -->
      <section class="closing-cta">
        <h2>{{ t('site.closingTitle') }}</h2>
        <p>{{ t('site.closingSub') }}</p>
        <div class="closing-actions">
          <router-link to="/about" class="btn-solid lg">{{ t('site.closingPrimaryCta') }} →</router-link>
          <a href="#editions" class="btn-outline lg">
            {{ t('site.closingContactCta') }}
          </a>
        </div>
      </section>
    </main>

    <!-- Footer -->
    <footer class="site-footer">
      <div class="site-footer-inner">
        <div class="footer-brand">
          <span class="brand-name">Airhelm</span>
          <span class="footer-tagline">{{ t('site.footerTagline') }}</span>
        </div>
        <div class="footer-links">
          <router-link to="/">{{ t('site.footerConsole') }}</router-link>
          <router-link to="/about">{{ t('site.footerGuide') }}</router-link>
          <router-link to="/rooms">{{ t('site.footerRooms') }}</router-link>
          <a href="#editions">{{ t('site.navEditions') }}</a>
        </div>
      </div>
    </footer>

  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { locale, t, toggleLocale } from '@agent/i18n'
import { agentTheme, toggleAgentTheme } from '@agent/theme'

import mobileWalkthroughGif from '../assets/site/airhelm-mobile-walkthrough.gif'
import screenApproval from '../assets/site/screen-03-approval-gate.png'
import screenDone from '../assets/site/screen-04-approved-done.png'
import screenDiff from '../assets/site/screen-05-diff-review.png'
import wechatQrImg from '../assets/site/wechat-qr.svg'

import codexIcon from '../assets/icons/platforms/codex.png'
import antigravityIcon from '../assets/icons/platforms/antigravity.png'
import deepseekIcon from '../assets/icons/platforms/deepseek.png'
import codebuddyIcon from '../assets/icons/platforms/codebuddy.png'

interface WalkthroughStep {
  id: string
  tabKey: string
  descKey: string
}

type CapId = 'approval' | 'engines' | 'rooms' | 'diff' | 'doctor' | 'plugins'

const isDark = computed(() => agentTheme.value === 'dark')
const toggleTheme = toggleAgentTheme
const githubRepoUrl = 'https' + '://github' + '.com/pandanrain/airhelm'
const releaseDownloadBase = githubRepoUrl + '/releases/latest/download/'
const macArmDownloadUrl = releaseDownloadBase + 'Airhelm-darwin-arm64.dmg'
const macIntelDownloadUrl = releaseDownloadBase + 'Airhelm-darwin-amd64.dmg'
const winDownloadUrl = releaseDownloadBase + 'airhelm-desktop-windows-amd64.zip'
const isWindows = typeof navigator !== 'undefined' && /Win/i.test(navigator.platform || navigator.userAgent)
const primaryDownloadUrl = isWindows ? winDownloadUrl : macArmDownloadUrl

const capTabs: Array<{ id: CapId; labelKey: string }> = [
  { id: 'approval', labelKey: 'site.capApproval' },
  { id: 'engines', labelKey: 'site.capEngines' },
  { id: 'rooms', labelKey: 'site.capRooms' },
  { id: 'diff', labelKey: 'site.capDiff' },
  { id: 'doctor', labelKey: 'site.capDoctor' },
  { id: 'plugins', labelKey: 'site.capPlugins' },
]

const activeCap = ref<CapId>('approval')
const approvalState = ref<'pending' | 'approved' | 'readonly' | 'rejected'>('pending')
const rememberRule = ref(true)
const selectedEngineId = ref('claude')
const selectedEffort = ref('High')
const diffState = ref<'active' | 'reverted' | 'rolledback'>('active')
const doctorSubTab = ref<'worktrees' | 'stats'>('worktrees')
const worktreesPruned = ref(false)
const shareCeiling = ref<'read-only' | 'ask' | 'auto'>('ask')

const demoEngines = [
  { id: 'claude', name: 'Claude Code', model: 'Claude Sonnet 4.6 · Opus 4.6', pct: 78, quota: '78% · 4h reset', icon: '' },
  { id: 'codex', name: 'OpenAI Codex', model: 'GPT-5.4 Codex', pct: 64, quota: '64% · 5h reset', icon: codexIcon },
  { id: 'antigravity', name: 'Antigravity', model: 'Gemini 2.5 Pro', pct: 86, quota: '86% · Pro', icon: antigravityIcon },
  { id: 'deepseek', name: 'DeepSeek', model: 'DeepSeek Reasoner', pct: 91, quota: '¥142.80', icon: deepseekIcon },
  { id: 'codebuddy', name: 'CodeBuddy', model: 'CodeBuddy CLI', pct: 72, quota: '1,240 credits', icon: codebuddyIcon },
]

// 5-step legend matching airhelm-mobile-walkthrough.gif
const screenshots: WalkthroughStep[] = [
  { id: 'pairing', tabKey: 'site.shot1Tab', descKey: 'site.shot1Desc' },
  { id: 'home', tabKey: 'site.shot2Tab', descKey: 'site.shot2Desc' },
  { id: 'approval', tabKey: 'site.shot3Tab', descKey: 'site.shot3Desc' },
  { id: 'done', tabKey: 'site.shot4Tab', descKey: 'site.shot4Desc' },
  { id: 'diff', tabKey: 'site.shot5Tab', descKey: 'site.shot5Desc' },
]

const remoteUpdated = ref(false)

const copiedInstall = ref(false)
const installCmd = computed(() => {
  const origin = typeof window !== 'undefined' && window.location?.origin ? window.location.origin : ''
  return origin
    ? `curl -fsSL ${origin}/install.sh | sh && airhelm up -d --tunnel=tailscale`
    : 'airhelm up -d --tunnel=tailscale'
})

async function copyInstallCmd() {
  try {
    await navigator.clipboard?.writeText(installCmd.value)
  } catch {
    // ignore
  }
  copiedInstall.value = true
  window.setTimeout(() => {
    copiedInstall.value = false
  }, 1800)
}

const comparisonRows = [
  { feature: 'site.cmp1Feature', ssh: 'site.cmp1Ssh', closed: 'site.cmp1Closed', airhelm: 'site.cmp1Airhelm' },
  { feature: 'site.cmp2Feature', ssh: 'site.cmp2Ssh', closed: 'site.cmp2Closed', airhelm: 'site.cmp2Airhelm' },
  { feature: 'site.cmp3Feature', ssh: 'site.cmp3Ssh', closed: 'site.cmp3Closed', airhelm: 'site.cmp3Airhelm' },
  { feature: 'site.cmp4Feature', ssh: 'site.cmp4Ssh', closed: 'site.cmp4Closed', airhelm: 'site.cmp4Airhelm' },
  { feature: 'site.cmp5Feature', ssh: 'site.cmp5Ssh', closed: 'site.cmp5Closed', airhelm: 'site.cmp5Airhelm' },
  { feature: 'site.cmp6Feature', ssh: 'site.cmp6Ssh', closed: 'site.cmp6Closed', airhelm: 'site.cmp6Airhelm' },
  { feature: 'site.cmp7Feature', ssh: 'site.cmp7Ssh', closed: 'site.cmp7Closed', airhelm: 'site.cmp7Airhelm' },
]

function scrollToTop() {
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
}
</script>

<style scoped>
/* ============================================================================
   Airhelm Official Site — Interactive Console + Motion Reel + Complete Matrix
   ============================================================================ */
.site-page {
  --bg: #ffffff;
  --bg-subtle: #f7f7f8;
  --bg-studio: #f2f2f4;
  --surface: #ffffff;
  --ink: #09090b;
  --ink-secondary: #52525b;
  --ink-muted: #71717a;
  --line: #e4e4e7;
  --line-strong: #d4d4d8;
  --btn-bg: #09090b;
  --btn-ink: #ffffff;
  --btn-hover: #27272a;
  --emerald: #059669;
  --emerald-soft: rgba(5, 150, 105, 0.12);
  --amber: #d97706;
  --amber-soft: rgba(217, 119, 6, 0.13);
  --red: #dc2626;
  --red-soft: rgba(220, 38, 38, 0.1);
  --blue: #2563eb;
  --blue-soft: rgba(37, 99, 235, 0.1);

  min-height: 100vh;
  background: var(--bg);
  color: var(--ink);
  font-family: -apple-system, BlinkMacSystemFont, 'Inter', 'Segoe UI', Roboto, 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', sans-serif;
  line-height: 1.55;
  -webkit-font-smoothing: antialiased;
}

:root[data-agent-theme="dark"] .site-page {
  --bg: #09090b;
  --bg-subtle: #111114;
  --bg-studio: #131316;
  --surface: #111114;
  --ink: #fafafa;
  --ink-secondary: #a1a1aa;
  --ink-muted: #71717a;
  --line: #27272a;
  --line-strong: #3f3f46;
  --btn-bg: #fafafa;
  --btn-ink: #09090b;
  --btn-hover: #e4e4e7;
  --emerald: #34d399;
  --emerald-soft: rgba(52, 211, 153, 0.14);
  --amber: #fbbf24;
  --amber-soft: rgba(251, 191, 36, 0.14);
  --red: #f87171;
  --red-soft: rgba(248, 113, 113, 0.14);
  --blue: #60a5fa;
  --blue-soft: rgba(96, 165, 250, 0.14);
}

.site-page * { box-sizing: border-box; }

/* Nav */
.site-nav { position: sticky; top: 0; z-index: 40; background: color-mix(in srgb, var(--bg) 86%, transparent); backdrop-filter: blur(14px); -webkit-backdrop-filter: blur(14px); border-bottom: 1px solid var(--line); }
.site-nav-inner { max-width: 1160px; margin: 0 auto; padding: 0 24px; height: 60px; display: flex; align-items: center; justify-content: space-between; gap: 16px; }
.brand-link { display: inline-flex; align-items: center; gap: 9px; text-decoration: none; color: var(--ink); }
.brand-mark { width: 28px; height: 28px; border-radius: 7px; background: var(--btn-bg); color: var(--btn-ink); display: inline-flex; align-items: center; justify-content: center; }
.brand-mark svg { width: 16px; height: 16px; }
.brand-name { font-size: 15px; font-weight: 700; letter-spacing: -0.02em; }
.nav-links { display: flex; align-items: center; gap: 22px; }
.nav-link { font-size: 13.5px; font-weight: 500; color: var(--ink-secondary); text-decoration: none; }
.nav-link:hover { color: var(--ink); }
.nav-actions { display: flex; align-items: center; gap: 8px; }
.icon-pill { height: 32px; min-width: 32px; padding: 0 8px; border-radius: 7px; border: 1px solid var(--line); background: transparent; color: var(--ink-secondary); font-size: 12px; font-weight: 600; display: inline-flex; align-items: center; justify-content: center; cursor: pointer; }
.icon-pill:hover { border-color: var(--line-strong); color: var(--ink); }
.icon-pill svg { width: 15px; height: 15px; }
.nav-github-link { height: 32px; padding: 0 11px; border-radius: 7px; border: 1px solid var(--line); background: transparent; color: var(--ink); font-size: 12.5px; font-weight: 600; text-decoration: none; display: inline-flex; align-items: center; gap: 6px; transition: border-color 0.15s, background 0.15s; }
.nav-github-link:hover { border-color: var(--line-strong); background: var(--bg-subtle); }
.nav-github-link svg { width: 15px; height: 15px; flex-shrink: 0; }

/* Buttons */
.btn-solid, .btn-outline { display: inline-flex; align-items: center; justify-content: center; gap: 6px; border-radius: 9px; font-weight: 600; text-decoration: none; cursor: pointer; white-space: nowrap; transition: background 0.15s, border-color 0.15s; }
.btn-solid { background: var(--btn-bg); color: var(--btn-ink); border: 1px solid var(--btn-bg); }
.btn-solid:hover { background: var(--btn-hover); border-color: var(--btn-hover); }
.btn-outline { background: transparent; color: var(--ink); border: 1px solid var(--line-strong); }
.btn-outline:hover { background: var(--bg-subtle); }
.btn-solid.sm, .btn-outline.sm { font-size: 12.5px; padding: 6px 12px; }
.btn-solid.lg, .btn-outline.lg { font-size: 14.5px; padding: 11px 22px; }
.btn-solid.full, .btn-outline.full { width: 100%; font-size: 13.5px; padding: 10px 14px; }

/* Hero */
.hero-section { max-width: 1160px; margin: 0 auto; padding: 56px 24px 48px; }
.hero-header { max-width: 720px; margin: 0 auto 38px; text-align: center; }
.online-dot { width: 7px; height: 7px; border-radius: 50%; background: var(--emerald); flex-shrink: 0; }
.hero-title { margin: 0 0 16px; font-size: clamp(34px, 5vw, 56px); font-weight: 760; letter-spacing: -0.04em; line-height: 1.08; }
.hero-title-muted { color: var(--ink-secondary); }
.hero-sub { margin: 0 auto 24px; max-width: 620px; font-size: 16px; line-height: 1.65; color: var(--ink-secondary); }
.hero-cta-row { display: flex; justify-content: center; flex-wrap: wrap; gap: 12px; margin-bottom: 12px; }
.hero-platform-row { display: flex; justify-content: center; align-items: center; flex-wrap: wrap; gap: 8px; margin-bottom: 18px; font-size: 12.5px; color: var(--ink-muted); }
.hero-platform-row a { color: var(--ink-secondary); text-decoration: none; font-weight: 500; transition: color 0.15s; }
.hero-platform-row a:hover { color: var(--ink); text-decoration: underline; }
.platform-sep { opacity: 0.45; }
.hero-cmd-pill { display: inline-flex; align-items: center; gap: 10px; padding: 5px 7px 5px 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--bg-subtle); max-width: 100%; }
.cmd-label { font-size: 11px; font-weight: 650; text-transform: uppercase; letter-spacing: 0.04em; color: var(--ink-muted); padding: 2px 7px; border-radius: 5px; background: var(--surface); border: 1px solid var(--line); }
.cmd-prompt, .cmd-code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.cmd-prompt { color: var(--ink-muted); }
.cmd-copy-btn { border: 1px solid var(--line-strong); background: var(--surface); color: var(--ink); font-size: 12px; font-weight: 600; padding: 4px 10px; border-radius: 7px; cursor: pointer; }

/* Console Stage */
.console-stage { width: 100%; }
.cap-tabs { display: flex; justify-content: center; flex-wrap: wrap; gap: 6px; margin-bottom: 16px; }
.cap-tab { padding: 8px 15px; border-radius: 999px; border: 1px solid var(--line); background: var(--bg); color: var(--ink-secondary); font-size: 13px; font-weight: 560; cursor: pointer; transition: all 0.15s; }
.cap-tab:hover { color: var(--ink); border-color: var(--line-strong); }
.cap-tab.active { background: var(--btn-bg); color: var(--btn-ink); border-color: var(--btn-bg); }
.app-window { border: 1px solid var(--line-strong); border-radius: 18px; background: var(--surface); box-shadow: 0 28px 70px -28px rgba(0, 0, 0, 0.24); overflow: hidden; }
.app-titlebar { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 11px 16px; border-bottom: 1px solid var(--line); background: var(--bg-subtle); }
.traffic-lights { display: flex; gap: 7px; }
.tl { width: 11px; height: 11px; border-radius: 50%; }
.tl.red { background: #ef4444; }
.tl.yellow { background: #f59e0b; }
.tl.green { background: #22c55e; }
.app-urlbar { display: inline-flex; align-items: center; gap: 8px; padding: 4px 14px; border-radius: 7px; border: 1px solid var(--line); background: var(--bg); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; color: var(--ink-secondary); }
.app-titlebar-meta { display: flex; gap: 8px; }
.meta-chip { font-size: 11.5px; font-weight: 550; padding: 3px 9px; border-radius: 999px; border: 1px solid var(--line); color: var(--ink-secondary); }
.meta-chip.ok { color: var(--emerald); background: var(--emerald-soft); border-color: transparent; }
.app-shell { display: grid; grid-template-columns: 236px minmax(0, 1fr); min-height: 510px; }

/* Sidebar */
.app-sidebar { border-right: 1px solid var(--line); background: var(--bg-subtle); padding: 14px 12px; display: flex; flex-direction: column; gap: 6px; }
.sb-section-label { font-size: 10.5px; font-weight: 700; letter-spacing: 0.06em; color: var(--ink-muted); padding: 8px 8px 4px; }
.sb-device { display: flex; align-items: center; gap: 8px; padding: 6px 8px; border-radius: 8px; font-size: 12.5px; color: var(--ink-secondary); }
.sb-device.active { background: var(--surface); color: var(--ink); font-weight: 600; border: 1px solid var(--line); }
.sb-device-name { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sb-badge { font-size: 11px; color: var(--ink-muted); }
.sb-tree { display: flex; flex-direction: column; gap: 4px; flex: 1; }
.sb-repo { display: flex; align-items: center; justify-content: space-between; padding: 6px 8px 2px; font-size: 12px; }
.sb-repo-name { font-weight: 650; color: var(--ink); }
.sb-branch { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10.5px; color: var(--ink-muted); }
.sb-session { padding: 7px 9px; border-radius: 8px; cursor: pointer; border: 1px solid transparent; }
.sb-session:hover, .sb-session.active { background: var(--surface); border-color: var(--line-strong); }
.sb-s-title { display: block; font-size: 12.5px; font-weight: 550; color: var(--ink); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.sb-s-meta { display: block; font-size: 11px; color: var(--ink-muted); }
.sb-footer { border-top: 1px solid var(--line); padding-top: 10px; display: flex; flex-direction: column; gap: 4px; }
.sb-nav-btn { text-align: left; padding: 7px 9px; border-radius: 7px; border: 1px solid transparent; background: transparent; color: var(--ink-secondary); font-size: 12px; font-weight: 550; cursor: pointer; }
.sb-nav-btn:hover, .sb-nav-btn.active { background: var(--surface); color: var(--ink); border-color: var(--line); }

/* App Main */
.app-main { padding: 20px 22px; background: var(--bg); }
.pane-split { display: grid; grid-template-columns: minmax(0, 1fr) 248px; gap: 20px; height: 100%; align-items: start; }
.pane-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding-bottom: 14px; margin-bottom: 16px; border-bottom: 1px solid var(--line); }
.pane-head strong { display: block; font-size: 15px; font-weight: 680; }
.pane-sub { font-size: 12px; color: var(--ink-muted); }
.status-pill { font-size: 11.5px; font-weight: 650; padding: 4px 10px; border-radius: 999px; white-space: nowrap; }
.status-pill.warn { color: var(--amber); background: var(--amber-soft); }
.status-pill.ok { color: var(--emerald); background: var(--emerald-soft); }
.status-pill.neutral { color: var(--ink-secondary); background: var(--bg-subtle); border: 1px solid var(--line); }
.thread-stream { display: flex; flex-direction: column; gap: 14px; }
.msg-user { align-self: flex-end; max-width: 85%; background: var(--blue); color: #ffffff; padding: 10px 14px; border-radius: 14px 14px 4px 14px; font-size: 13.5px; }
.msg-user code { background: rgba(255, 255, 255, 0.18); padding: 1px 5px; border-radius: 4px; font-size: 12.5px; }
.msg-agent p { margin: 0 0 8px; font-size: 13.5px; }
.trace-pills { display: flex; flex-wrap: wrap; gap: 8px; }
.trace-pills span { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; color: var(--emerald); background: var(--emerald-soft); padding: 3px 9px; border-radius: 6px; }

/* Approval Card */
.approval-card { border: 1.5px solid var(--amber); background: var(--amber-soft); border-radius: 14px; padding: 16px; }
.approval-kicker { font-size: 11px; font-weight: 750; letter-spacing: 0.05em; color: var(--amber); margin-bottom: 6px; }
.approval-text { margin: 0 0 10px; font-size: 13.5px; font-weight: 600; }
.approval-rule { display: inline-flex; align-items: center; gap: 7px; font-size: 12.5px; color: var(--ink-secondary); margin-bottom: 12px; cursor: pointer; }
.approval-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.act-btn { padding: 7px 14px; border-radius: 8px; border: 1px solid var(--line-strong); background: var(--surface); color: var(--ink); font-size: 12.5px; font-weight: 600; cursor: pointer; }
.act-btn.primary { background: var(--btn-bg); color: var(--btn-ink); border-color: var(--btn-bg); }
.act-btn.danger { color: var(--red); border-color: var(--red); }
.approval-result { border: 1px solid var(--line); background: var(--bg-subtle); border-radius: 12px; padding: 14px; }
.approval-result-head { display: flex; align-items: center; justify-content: space-between; font-size: 13.5px; }
.mini-reset { border: 1px solid var(--line-strong); background: var(--surface); color: var(--ink); font-size: 11.5px; padding: 3px 9px; border-radius: 6px; cursor: pointer; }
.mini-code { margin: 10px 0 0; padding: 10px 12px; border-radius: 8px; background: var(--bg); border: 1px solid var(--line); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; color: var(--emerald); overflow-x: auto; }

/* Non-clickable Phone Preview in Console */
.pane-phone-col { display: flex; flex-direction: column; align-items: center; gap: 8px; padding-left: 16px; border-left: 1px solid var(--line); }
.phone-col-label { font-size: 11.5px; font-weight: 600; color: var(--ink-muted); }
.mini-real-phone { width: 210px; padding: 6px; border-radius: 28px; background: #141416; border: 1px solid #2e2e33; box-shadow: 0 18px 40px -16px rgba(0, 0, 0, 0.35); }
.mini-real-img { display: block; width: 100%; height: auto; aspect-ratio: 472 / 1024; border-radius: 22px; }

/* Engines / Rooms / Diff / Doctor / Plugins */
.engines-workspace { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 0.8fr); gap: 18px; }
.engine-list { display: flex; flex-direction: column; gap: 8px; }
.engine-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 14px; border-radius: 12px; border: 1px solid var(--line); background: var(--surface); cursor: pointer; text-align: left; }
.engine-row.active { border-color: var(--ink); background: var(--bg-subtle); }
.engine-row-left { display: flex; align-items: center; gap: 10px; }
.engine-row-icon { width: 22px; height: 22px; border-radius: 5px; }
.engine-dot.claude { width: 10px; height: 10px; border-radius: 50%; background: #d97757; }
.engine-row-name { font-size: 13.5px; font-weight: 650; }
.engine-row-model { font-size: 11.5px; color: var(--ink-muted); }
.engine-row-right { display: flex; flex-direction: column; align-items: flex-end; gap: 4px; }
.quota-bar { width: 90px; height: 5px; border-radius: 999px; background: var(--line); overflow: hidden; }
.quota-bar span { display: block; height: 100%; background: var(--emerald); border-radius: 999px; }
.quota-label { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; color: var(--ink-secondary); }
.engine-detail-panel { display: flex; flex-direction: column; gap: 12px; }
.detail-box { border: 1px solid var(--line); border-radius: 12px; background: var(--bg-subtle); padding: 14px; }
.detail-label { display: block; font-size: 11.5px; font-weight: 650; color: var(--ink-muted); margin-bottom: 8px; }
.effort-row { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; }
.effort-btn { padding: 7px; border-radius: 8px; border: 1px solid var(--line); background: var(--surface); color: var(--ink-secondary); font-size: 12.5px; font-weight: 600; cursor: pointer; }
.effort-btn.active { background: var(--btn-bg); color: var(--btn-ink); border-color: var(--btn-bg); }
.sync-diagram { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.sync-node { flex: 1; border: 1px solid var(--line); background: var(--surface); border-radius: 8px; padding: 8px 10px; }
.sync-node strong { display: block; font-size: 12px; }
.sync-node span { font-size: 11px; color: var(--ink-muted); }
.sync-arrow { font-size: 16px; color: var(--emerald); font-weight: 700; }
.sdk-path { display: inline-block; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; padding: 3px 8px; border-radius: 6px; background: var(--surface); border: 1px solid var(--line); margin-bottom: 6px; }
.sdk-hint { margin: 0; font-size: 12px; color: var(--ink-secondary); }
.room-reply { border: 1px solid var(--line); background: var(--bg-subtle); border-radius: 12px; padding: 12px 14px; }
.room-reply-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 6px; }
.agent-mention { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; font-weight: 700; color: var(--blue); }
.room-meta { font-size: 11px; color: var(--ink-muted); }
.room-reply p { margin: 0; font-size: 13px; }
.pane-inspector { border-left: 1px solid var(--line); padding-left: 16px; display: flex; flex-direction: column; gap: 10px; }
.insp-title { font-size: 11px; font-weight: 700; letter-spacing: 0.06em; color: var(--ink-muted); }
.insp-card { border: 1px solid var(--line); border-radius: 10px; background: var(--bg-subtle); padding: 10px 12px; }
.insp-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; font-size: 13px; }
.insp-badge { font-size: 10.5px; font-weight: 600; padding: 2px 7px; border-radius: 999px; background: var(--emerald-soft); color: var(--emerald); }
.insp-badge.warn { background: var(--amber-soft); color: var(--amber); }
.insp-sub, .insp-cap { font-size: 11.5px; color: var(--ink-secondary); }
.insp-note { margin: 0; font-size: 12px; color: var(--ink-muted); }
.diff-btns { display: flex; gap: 6px; }
.mini-btn { padding: 5px 10px; border-radius: 7px; border: 1px solid var(--line-strong); background: var(--surface); color: var(--ink); font-size: 12px; font-weight: 600; cursor: pointer; }
.mini-btn.danger { color: var(--red); border-color: var(--red); }
.diff-viewer { border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.diff-file-head { display: flex; justify-content: space-between; padding: 9px 14px; background: var(--bg-subtle); border-bottom: 1px solid var(--line); font-size: 12.5px; }
.diff-stat { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; color: var(--emerald); font-weight: 650; }
.diff-code { margin: 0; padding: 14px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; line-height: 1.6; overflow-x: auto; background: var(--bg); }
.d-add { display: block; background: var(--emerald-soft); color: var(--emerald); padding: 0 6px; }
.d-del { display: block; background: var(--red-soft); color: var(--red); padding: 0 6px; }
.d-ctx { display: block; color: var(--ink-secondary); padding: 0 6px; }
.diff-empty-note { padding: 28px 16px; text-align: center; font-size: 13.5px; color: var(--ink-secondary); }
.sub-switch { display: inline-flex; padding: 3px; border-radius: 9px; border: 1px solid var(--line); background: var(--bg-subtle); }
.sub-switch button { border: none; background: transparent; color: var(--ink-secondary); font-size: 12px; font-weight: 600; padding: 5px 11px; border-radius: 6px; cursor: pointer; }
.sub-switch button.active { background: var(--surface); color: var(--ink); box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08); }
.wt-summary, .kpi-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-bottom: 16px; }
.wt-summary > div, .kpi-box { border: 1px solid var(--line); border-radius: 10px; background: var(--bg-subtle); padding: 12px 14px; }
.wt-summary span, .kpi-box span { display: block; font-size: 11.5px; color: var(--ink-muted); }
.wt-summary strong, .kpi-box strong { font-size: 18px; font-weight: 720; }
.wt-list, .stats-bars, .plugin-list { display: flex; flex-direction: column; gap: 10px; }
.wt-row { display: flex; align-items: center; justify-content: space-between; padding: 12px 14px; border: 1px solid var(--line); border-radius: 10px; }
.wt-row code { display: block; font-size: 13px; font-weight: 600; }
.wt-row span { font-size: 12px; color: var(--ink-muted); }
.stat-bar-row { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; }
.stat-bar-head { display: flex; justify-content: space-between; font-size: 13px; font-weight: 600; margin-bottom: 8px; }
.stat-track { height: 7px; border-radius: 999px; background: var(--bg-studio); overflow: hidden; }
.stat-track span { display: block; height: 100%; background: var(--ink); border-radius: 999px; }
.plugin-item { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 14px 16px; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); }
.plugin-source { display: inline-block; font-size: 11px; font-weight: 650; color: var(--blue); background: var(--blue-soft); padding: 2px 8px; border-radius: 999px; margin-bottom: 5px; }
.plugin-item-main strong { display: block; font-size: 14px; margin-bottom: 2px; }
.plugin-item-main p { margin: 0; font-size: 12px; color: var(--ink-muted); }
.plugin-cta { font-size: 12.5px; font-weight: 600; white-space: nowrap; }

/* Shared Section Container */
.section-block { max-width: 1160px; margin: 0 auto; padding: 64px 24px; border-top: 1px solid var(--line); }
.section-head { max-width: 660px; margin: 0 auto 38px; text-align: center; }
.section-kicker { display: inline-block; font-size: 11.5px; font-weight: 650; letter-spacing: 0.08em; text-transform: uppercase; color: var(--ink-muted); margin-bottom: 10px; }
.section-title, .story-title { margin: 0 0 12px; font-size: clamp(24px, 3vw, 34px); font-weight: 720; letter-spacing: -0.03em; line-height: 1.18; }
.section-sub, .story-desc { margin: 0; font-size: 15px; color: var(--ink-secondary); }

/* Real Animated GIF Mobile Walkthrough */
.mobile-split { display: grid; grid-template-columns: minmax(0, 1.05fr) minmax(0, 0.95fr); gap: 48px; align-items: center; }
.mobile-shot-list { margin-top: 22px; display: flex; flex-direction: column; gap: 9px; }
.mobile-shot-item { display: flex; align-items: flex-start; gap: 12px; padding: 12px 14px; border-radius: 12px; border: 1px solid var(--line); background: var(--bg); }
.shot-num { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; font-weight: 700; color: var(--ink-muted); padding-top: 2px; }
.shot-item-copy { flex: 1; }
.mobile-shot-item strong { display: block; font-size: 14px; color: var(--ink); }
.mobile-shot-item span { font-size: 12.5px; color: var(--ink-secondary); }

.mobile-studio { background: var(--bg-studio); border: 1px solid var(--line); border-radius: 24px; padding: 36px 24px; display: flex; justify-content: center; }
.real-phone.hero-frame { position: relative; width: 296px; padding: 9px; border-radius: 40px; background: #141416; border: 1px solid #2e2e33; box-shadow: 0 28px 64px -20px rgba(0, 0, 0, 0.34); }
.phone-notch { position: absolute; top: 16px; left: 50%; transform: translateX(-50%); width: 68px; height: 16px; border-radius: 999px; background: #09090b; z-index: 4; pointer-events: none; }
.phone-reel-viewport { position: relative; width: 100%; aspect-ratio: 360 / 781; border-radius: 31px; overflow: hidden; background: #ffffff; }
.phone-gif-img { display: block; width: 100%; height: 100%; object-fit: cover; }
.phone-home-bar { position: absolute; bottom: 16px; left: 50%; transform: translateX(-50%); width: 94px; height: 4px; border-radius: 999px; background: rgba(9, 9, 11, 0.25); z-index: 4; pointer-events: none; }

/* 4-Phone Mobile Screen Showcase aligned with real Airhelm PWA UI */
.phone-showcase-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 20px; align-items: start; }
.phone-showcase-card { display: flex; flex-direction: column; align-items: center; }
.mock-phone { position: relative; width: 100%; max-width: 266px; padding: 8px; border-radius: 34px; background: #141416; border: 1px solid #2e2e33; box-shadow: 0 22px 48px -22px rgba(0, 0, 0, 0.34); }
.mock-notch { position: absolute; top: 14px; left: 50%; transform: translateX(-50%); width: 58px; height: 13px; border-radius: 999px; background: #09090b; z-index: 3; }
.mock-homebar { position: absolute; bottom: 13px; left: 50%; transform: translateX(-50%); width: 80px; height: 3.5px; border-radius: 999px; background: rgba(15, 23, 42, 0.22); z-index: 3; }
.mock-screen { background: #f8fafc; color: #0f172a; border-radius: 26px; aspect-ratio: 9 / 17.8; overflow: hidden; display: flex; flex-direction: column; padding-top: 22px; }
.real-detail-header { display: flex; align-items: center; gap: 7px; padding: 6px 10px 8px; background: #ffffff; border-bottom: 1px solid #e2e8f0; }
.real-back { font-size: 16px; line-height: 1; color: #64748b; font-weight: 500; }
.real-header-copy { flex: 1; min-width: 0; }
.real-header-copy strong { display: block; font-size: 12px; font-weight: 700; color: #0f172a; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-header-sub { display: inline-flex; align-items: center; gap: 4px; font-size: 9.5px; color: #64748b; }
.real-dot-green { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: #10b981; flex-shrink: 0; }
.real-header-icons { font-size: 11px; color: #64748b; letter-spacing: 1px; }
.real-screen-body { flex: 1; padding: 9px 9px 6px; display: flex; flex-direction: column; gap: 8px; }
.real-user-bubble { align-self: flex-end; max-width: 92%; background: #2563eb; color: #ffffff; padding: 6px 9px; border-radius: 12px 12px 3px 12px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 9.5px; line-height: 1.35; }
.real-orch-card { background: #ffffff; border: 1px solid #c7d2fe; border-radius: 10px; padding: 8px; display: flex; flex-direction: column; gap: 6px; }
.real-orch-head { display: flex; align-items: center; justify-content: space-between; }
.real-orch-title { font-size: 11px; font-weight: 700; color: #1e293b; }
.real-orch-count { font-size: 9.5px; font-weight: 700; color: #4338ca; background: #eef2ff; padding: 1px 6px; border-radius: 999px; }
.real-orch-child { background: #f8fafc; border: 1px solid #e2e8f0; border-radius: 8px; padding: 6px 7px; }
.real-orch-child-top { display: flex; align-items: center; gap: 5px; margin-bottom: 2px; }
.real-orch-child-top strong { flex: 1; font-size: 10px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; color: #1e293b; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-orch-dot { width: 6px; height: 6px; border-radius: 50%; flex-shrink: 0; }
.real-orch-dot.done { background: #22c55e; }
.real-orch-dot.running { background: #3b82f6; animation: orchPulse 1.4s infinite; }
@keyframes orchPulse { 0%, 100% { opacity: 1; } 50% { opacity: 0.35; } }
.real-orch-badge { font-size: 9px; font-weight: 700; padding: 1px 5px; border-radius: 999px; }
.real-orch-badge.done { color: #059669; background: #ecfdf5; }
.real-orch-badge.running { color: #2563eb; background: #eff6ff; }
.real-orch-child-sub { font-size: 9.5px; color: #64748b; line-height: 1.3; }
.real-composer-wrap { padding: 4px 8px 16px; display: flex; flex-direction: column; gap: 5px; background: #f8fafc; }
.real-gate-pill { align-self: flex-start; display: inline-flex; align-items: center; gap: 4px; font-size: 9px; font-weight: 650; color: #b45309; background: #fef3c7; border: 1px solid #f59e0b; border-radius: 999px; padding: 1px 7px; }
.real-gate-pill i { display: inline-block; width: 5px; height: 5px; border-radius: 50%; background: #f59e0b; }
.real-composer-box { background: #ffffff; border: 1px solid #e2e8f0; border-radius: 13px; padding: 7px 8px; display: flex; flex-direction: column; gap: 6px; }
.real-composer-box.compact { margin-top: auto; }
.real-composer-ph { font-size: 9.5px; color: #94a3b8; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-composer-bar { display: flex; align-items: center; gap: 5px; }
.real-c-plus { width: 18px; height: 18px; border-radius: 50%; border: 1px solid #e2e8f0; color: #475569; font-size: 11px; display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0; }
.real-c-engine { flex: 1; font-size: 9px; font-weight: 600; color: #334155; background: #f1f5f9; border-radius: 999px; padding: 2px 7px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-c-send { width: 19px; height: 19px; border-radius: 50%; background: #0f172a; color: #ffffff; font-size: 10px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0; }
.real-c-send.sm { margin-left: auto; width: 17px; height: 17px; font-size: 9px; }
.real-sheet-backdrop { background: #e2e8f0; padding-top: 26px; }
.real-sheet-card { flex: 1; background: #ffffff; border-radius: 16px 16px 0 0; padding: 7px 9px 18px; display: flex; flex-direction: column; gap: 8px; box-shadow: 0 -4px 16px rgba(15, 23, 42, 0.08); }
.real-sheet-handle { width: 32px; height: 3.5px; border-radius: 999px; background: #cbd5e1; margin: 0 auto 2px; }
.real-sheet-head { display: flex; align-items: center; justify-content: space-between; gap: 6px; padding-bottom: 6px; border-bottom: 1px solid #f1f5f9; }
.real-sheet-head strong { font-size: 11.5px; font-weight: 700; color: #0f172a; }
.real-sheet-title-wrap { display: flex; align-items: center; gap: 5px; }
.real-bell-icon { width: 22px; height: 22px; border-radius: 7px; background: rgba(16, 185, 129, 0.14); color: #059669; font-size: 11px; display: inline-flex; align-items: center; justify-content: center; }
.real-green-pill { font-size: 9px; font-weight: 700; color: #059669; background: rgba(16, 185, 129, 0.14); padding: 1px 6px; border-radius: 999px; }
.real-close-x { font-size: 14px; line-height: 1; color: #64748b; }
.real-nd-push-box { background: #f8fafc; border: 1px solid #e2e8f0; border-radius: 10px; padding: 7px 8px; display: flex; flex-direction: column; gap: 6px; }
.real-nd-push-label { font-size: 10px; font-weight: 600; color: #334155; }
.real-nd-push-btns { display: flex; gap: 5px; }
.real-nd-btn { flex: 1; text-align: center; font-size: 9.5px; font-weight: 600; padding: 4px 6px; border-radius: 7px; background: #ffffff; border: 1px solid #e2e8f0; color: #334155; }
.real-nd-btn.on { background: #059669; border-color: #059669; color: #ffffff; }
.real-nd-alert-row { background: #ffffff; border: 1px solid #e2e8f0; border-radius: 10px; padding: 7px 8px; display: flex; flex-direction: column; gap: 6px; }
.real-nd-alert-top { display: flex; align-items: center; justify-content: space-between; gap: 4px; }
.real-nd-alert-top strong { font-size: 10px; font-weight: 650; color: #0f172a; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-amber-tag { font-size: 9px; font-weight: 700; color: #b45309; background: rgba(245, 158, 11, 0.16); padding: 1px 5px; border-radius: 5px; white-space: nowrap; }
.real-chip-row { display: flex; flex-wrap: wrap; gap: 4px; }
.real-chip-row span { font-size: 9.5px; font-weight: 600; padding: 2px 6px; border-radius: 6px; background: #f8fafc; border: 1px solid #e2e8f0; color: #334155; }
.real-attach-strip { display: flex; justify-content: space-between; gap: 4px; }
.real-attach-chip { font-size: 9px; font-weight: 600; padding: 1px 6px; border-radius: 5px; background: #f1f5f9; color: #475569; }
.mock-voice-bar { display: flex; align-items: center; gap: 6px; font-size: 9.5px; color: #0f172a; font-weight: 600; }
.mock-voice-wave { display: inline-flex; align-items: center; gap: 2px; height: 11px; }
.mock-voice-wave i { display: block; width: 2px; border-radius: 999px; background: #059669; animation: waveBounce 1.1s ease-in-out infinite; }
.mock-voice-wave i:nth-child(1) { height: 5px; animation-delay: 0s; }
.mock-voice-wave i:nth-child(2) { height: 10px; animation-delay: 0.15s; }
.mock-voice-wave i:nth-child(3) { height: 7px; animation-delay: 0.3s; }
.mock-voice-wave i:nth-child(4) { height: 11px; animation-delay: 0.45s; }
@keyframes waveBounce { 0%, 100% { transform: scaleY(0.5); } 50% { transform: scaleY(1); } }
.real-wal-strip { background: #ecfdf5; border: 1px solid #a7f3d0; border-radius: 9px; padding: 7px 8px; display: flex; flex-direction: column; gap: 2px; }
.real-wal-strip strong { font-size: 10.5px; color: #059669; }
.real-wal-strip span { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 9px; color: #475569; }
.real-queue-panel, .real-dm-card { background: #ffffff; border: 1px solid #e2e8f0; border-radius: 10px; padding: 8px; display: flex; flex-direction: column; gap: 6px; }
.real-queue-head { display: flex; align-items: center; justify-content: space-between; font-size: 9.5px; font-weight: 700; letter-spacing: 0.03em; color: #64748b; }
.mock-mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 9.5px; font-weight: 650; color: #475569; }
.real-q-row { display: flex; align-items: center; gap: 5px; padding: 5px 6px; border-radius: 7px; background: #f8fafc; border: 1px solid #e2e8f0; }
.real-q-row.active { border-color: #10b981; background: #ffffff; }
.real-q-idx { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 9px; color: #64748b; }
.real-q-row strong { flex: 1; font-size: 10px; font-weight: 600; color: #0f172a; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-q-badge { font-size: 9px; font-weight: 650; padding: 1px 5px; border-radius: 999px; background: #f1f5f9; color: #64748b; }
.real-q-actions { display: flex; gap: 5px; padding-top: 2px; }
.real-q-actions span { flex: 1; text-align: center; font-size: 9.5px; font-weight: 600; padding: 4px 5px; border-radius: 7px; border: 1px solid #e2e8f0; background: #f8fafc; color: #0f172a; }
.real-device-pill { display: flex; align-items: center; gap: 6px; padding: 7px 10px; border-radius: 999px; background: #0f172a; color: #ffffff; }
.real-device-pill strong { flex: 1; font-size: 10.5px; font-weight: 650; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.real-device-online { font-size: 9px; color: #34d399; font-weight: 600; }
.mock-update-desc { margin: 0; font-size: 10px; color: #475569; line-height: 1.4; }
.mock-update-btn { width: 100%; padding: 7px; border-radius: 8px; border: 1px solid #111827; background: #111827; color: #ffffff; font-size: 10.5px; font-weight: 650; cursor: pointer; }
.mock-update-btn.done { background: #ecfdf5; color: #059669; border-color: #a7f3d0; }
.phone-showcase-caption { margin-top: 14px; text-align: center; max-width: 252px; }
.phone-showcase-caption h3 { margin: 0 0 4px; font-size: 14.5px; font-weight: 700; color: var(--ink); }
.phone-showcase-caption p { margin: 0; font-size: 12.5px; color: var(--ink-secondary); line-height: 1.45; }

/* Dark Mode for Mobile Phone Views (Real GIF / Mini Previews / 4 PWA Screens) */
:root[data-agent-theme="dark"] .site-page .phone-reel-viewport { background: #121212; }
:root[data-agent-theme="dark"] .site-page .phone-gif-img,
:root[data-agent-theme="dark"] .site-page .mini-real-img { filter: invert(0.93) hue-rotate(180deg) contrast(1.04) saturate(1.1); }
:root[data-agent-theme="dark"] .site-page .phone-home-bar,
:root[data-agent-theme="dark"] .site-page .mock-homebar { background: rgba(255, 255, 255, 0.28); }
:root[data-agent-theme="dark"] .site-page .mock-screen { background: #0c0e13; color: #f1f5f9; }
:root[data-agent-theme="dark"] .site-page .real-detail-header { background: #141720; border-bottom-color: #242936; }
:root[data-agent-theme="dark"] .site-page .real-back,
:root[data-agent-theme="dark"] .site-page .real-header-sub,
:root[data-agent-theme="dark"] .site-page .real-header-icons { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-header-copy strong { color: #f8fafc; }
:root[data-agent-theme="dark"] .site-page .real-orch-card { background: #141720; border-color: #3730a3; }
:root[data-agent-theme="dark"] .site-page .real-orch-title { color: #f1f5f9; }
:root[data-agent-theme="dark"] .site-page .real-orch-count { color: #a5b4fc; background: rgba(99, 102, 241, 0.2); }
:root[data-agent-theme="dark"] .site-page .real-orch-child { background: #1b1f2b; border-color: #2a3040; }
:root[data-agent-theme="dark"] .site-page .real-orch-child-top strong { color: #f1f5f9; }
:root[data-agent-theme="dark"] .site-page .real-orch-child-sub { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-orch-badge.done { color: #34d399; background: rgba(16, 185, 129, 0.16); }
:root[data-agent-theme="dark"] .site-page .real-orch-badge.running { color: #60a5fa; background: rgba(59, 130, 246, 0.18); }
:root[data-agent-theme="dark"] .site-page .real-composer-wrap { background: #0c0e13; }
:root[data-agent-theme="dark"] .site-page .real-gate-pill { color: #fbbf24; background: rgba(245, 158, 11, 0.15); border-color: rgba(245, 158, 11, 0.45); }
:root[data-agent-theme="dark"] .site-page .real-composer-box { background: #141720; border-color: #272c3a; }
:root[data-agent-theme="dark"] .site-page .real-composer-ph { color: #64748b; }
:root[data-agent-theme="dark"] .site-page .real-c-plus { border-color: #2e3545; color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-c-engine { color: #cbd5e1; background: #1e2330; }
:root[data-agent-theme="dark"] .site-page .real-c-send { background: #f8fafc; color: #09090b; }
:root[data-agent-theme="dark"] .site-page .real-sheet-backdrop { background: #090b10; }
:root[data-agent-theme="dark"] .site-page .real-sheet-card { background: #141720; box-shadow: 0 -4px 18px rgba(0, 0, 0, 0.45); }
:root[data-agent-theme="dark"] .site-page .real-sheet-handle { background: #334155; }
:root[data-agent-theme="dark"] .site-page .real-sheet-head { border-bottom-color: #242936; }
:root[data-agent-theme="dark"] .site-page .real-sheet-head strong { color: #f8fafc; }
:root[data-agent-theme="dark"] .site-page .real-bell-icon,
:root[data-agent-theme="dark"] .site-page .real-green-pill { color: #34d399; background: rgba(16, 185, 129, 0.18); }
:root[data-agent-theme="dark"] .site-page .real-close-x { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-nd-push-box { background: #1b1f2b; border-color: #2a3040; }
:root[data-agent-theme="dark"] .site-page .real-nd-push-label { color: #cbd5e1; }
:root[data-agent-theme="dark"] .site-page .real-nd-btn { background: #141720; border-color: #2e3545; color: #cbd5e1; }
:root[data-agent-theme="dark"] .site-page .real-nd-btn.on { background: #059669; border-color: #059669; color: #ffffff; }
:root[data-agent-theme="dark"] .site-page .real-nd-alert-row { background: #1b1f2b; border-color: #2a3040; }
:root[data-agent-theme="dark"] .site-page .real-nd-alert-top strong { color: #f1f5f9; }
:root[data-agent-theme="dark"] .site-page .real-amber-tag { color: #fbbf24; background: rgba(245, 158, 11, 0.18); }
:root[data-agent-theme="dark"] .site-page .real-chip-row span { background: #141720; border-color: #2e3545; color: #cbd5e1; }
:root[data-agent-theme="dark"] .site-page .real-attach-chip { background: #1e2330; color: #cbd5e1; }
:root[data-agent-theme="dark"] .site-page .mock-voice-bar { color: #f1f5f9; }
:root[data-agent-theme="dark"] .site-page .real-wal-strip { background: rgba(16, 185, 129, 0.12); border-color: rgba(52, 211, 153, 0.3); }
:root[data-agent-theme="dark"] .site-page .real-wal-strip strong { color: #34d399; }
:root[data-agent-theme="dark"] .site-page .real-wal-strip span { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-queue-panel,
:root[data-agent-theme="dark"] .site-page .real-dm-card { background: #141720; border-color: #272c3a; }
:root[data-agent-theme="dark"] .site-page .real-queue-head { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .mock-mono { color: #cbd5e1; }
:root[data-agent-theme="dark"] .site-page .real-q-row { background: #1b1f2b; border-color: #2a3040; }
:root[data-agent-theme="dark"] .site-page .real-q-row.active { border-color: #10b981; background: rgba(16, 185, 129, 0.08); }
:root[data-agent-theme="dark"] .site-page .real-q-idx { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-q-row strong { color: #f1f5f9; }
:root[data-agent-theme="dark"] .site-page .real-q-badge { background: #242936; color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .real-q-actions span { border-color: #2e3545; background: #1b1f2b; color: #e2e8f0; }
:root[data-agent-theme="dark"] .site-page .real-device-pill { background: #1e2433; border: 1px solid #334155; color: #f8fafc; }
:root[data-agent-theme="dark"] .site-page .mock-update-desc { color: #94a3b8; }
:root[data-agent-theme="dark"] .site-page .mock-update-btn { background: #f8fafc; border-color: #f8fafc; color: #09090b; }
:root[data-agent-theme="dark"] .site-page .mock-update-btn.done { background: rgba(16, 185, 129, 0.15); color: #34d399; border-color: rgba(52, 211, 153, 0.35); }

/* Team Window */
.team-window { display: grid; grid-template-columns: 1.1fr 0.9fr; gap: 20px; padding: 24px; border-radius: 18px; border: 1px solid var(--line-strong); background: var(--bg-subtle); }
.team-col { border: 1px solid var(--line); border-radius: 14px; background: var(--surface); padding: 20px; }
.team-col-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 16px; font-size: 14px; }
.code-chip { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; font-weight: 700; padding: 4px 10px; border-radius: 7px; background: var(--bg-subtle); border: 1px solid var(--line-strong); }
.grant-label { display: block; font-size: 12px; font-weight: 600; color: var(--ink-muted); margin-bottom: 8px; }
.grant-pills { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; margin-bottom: 8px; }
.grant-pill { padding: 7px; border-radius: 8px; border: 1px solid var(--line); background: var(--bg); color: var(--ink-secondary); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; font-weight: 600; cursor: pointer; }
.grant-pill.active { background: var(--btn-bg); color: var(--btn-ink); border-color: var(--btn-bg); }
.grant-hint { margin: 0 0 16px; font-size: 12.5px; color: var(--ink-secondary); }
.grant-meta-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.grant-meta-grid > div { padding: 10px 12px; border-radius: 9px; background: var(--bg-subtle); border: 1px solid var(--line); }
.grant-meta-grid span { display: block; font-size: 11px; color: var(--ink-muted); margin-bottom: 3px; }
.grant-meta-grid code { font-size: 12px; color: var(--ink); }
.browser-list { display: flex; flex-direction: column; gap: 10px; }
.browser-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 14px; border-radius: 10px; border: 1px solid var(--line); background: var(--bg-subtle); }
.browser-row strong { display: block; font-size: 13px; }
.browser-row span { font-size: 11.5px; color: var(--ink-muted); }
.revoke-tag { font-size: 11.5px; font-weight: 600; color: var(--red); padding: 3px 9px; border-radius: 6px; border: 1px solid var(--red-soft); background: var(--red-soft); }

/* Comparison Table / Pricing / Security / Footer / Modal */
.compare-table-wrap { overflow-x: auto; border: 1px solid var(--line); border-radius: 16px; background: var(--surface); }
.compare-table { width: 100%; border-collapse: collapse; font-size: 13.5px; text-align: left; }
.compare-table th, .compare-table td { padding: 14px 18px; border-bottom: 1px solid var(--line); vertical-align: top; }
.compare-table tr:last-child td { border-bottom: none; }
.compare-table th { font-size: 12.5px; font-weight: 650; color: var(--ink-muted); background: var(--bg-subtle); }
.compare-table th.col-airhelm { color: var(--ink); }
.col-feature { font-weight: 600; white-space: nowrap; }
.col-muted { color: var(--ink-secondary); }
.col-airhelm-val { display: flex; align-items: flex-start; gap: 8px; font-weight: 550; }
.cmp-check { color: var(--emerald); font-weight: 700; flex-shrink: 0; }
.pricing-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 20px; align-items: stretch; }
.pricing-card { display: flex; flex-direction: column; height: 100%; padding: 28px 24px; border: 1px solid var(--line); border-radius: 18px; background: var(--surface); }
.pricing-card.featured { border-color: var(--ink); box-shadow: 0 18px 40px -24px rgba(0, 0, 0, 0.25); }
.plan-top { display: flex; flex-direction: column; align-items: flex-start; }
.plan-badge { display: inline-block; font-size: 11.5px; font-weight: 600; color: var(--ink-secondary); border: 1px solid var(--line); border-radius: 999px; padding: 3px 10px; margin-bottom: 14px; }
.plan-badge.featured { background: var(--btn-bg); color: var(--btn-ink); border-color: var(--btn-bg); }
.plan-name { margin: 0 0 6px; font-size: 18px; font-weight: 700; }
.plan-price { font-size: 28px; font-weight: 750; letter-spacing: -0.03em; margin-bottom: 4px; }
.plan-price-sub { margin: 0 0 16px; font-size: 12.5px; color: var(--ink-muted); min-height: 38px; }
.plan-desc { margin: 0 0 20px; font-size: 13.5px; color: var(--ink-secondary); min-height: 64px; }
.plan-list { list-style: none; padding: 0; margin: 0 0 24px; display: flex; flex-direction: column; gap: 10px; font-size: 13.5px; color: var(--ink-secondary); flex: 1; }
.plan-list li { position: relative; padding-left: 18px; }
.plan-list li::before { content: '✓'; position: absolute; left: 0; color: var(--emerald); font-weight: 700; }
.plan-actions { display: flex; flex-direction: column; justify-content: flex-end; gap: 8px; min-height: 92px; }
.wechat-contact-box { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border-radius: 12px; border: 1px solid var(--line); background: var(--bg-subtle); min-height: 92px; }
.wechat-qr-wrap { width: 70px; height: 70px; flex-shrink: 0; border-radius: 8px; background: #ffffff; padding: 4px; border: 1px solid var(--line); display: flex; align-items: center; justify-content: center; }
.wechat-qr-img { display: block; width: 100%; height: 100%; object-fit: contain; border-radius: 4px; }
.wechat-contact-copy { min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.wechat-contact-title { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 650; color: var(--ink); }
.wechat-dot { width: 7px; height: 7px; border-radius: 50%; background: #07c160; flex-shrink: 0; }
.wechat-contact-hint { margin: 0; font-size: 12px; line-height: 1.45; color: var(--ink-secondary); }
.security-strip { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 24px; }
.sec-item { padding-top: 16px; border-top: 1px solid var(--line-strong); }
.sec-num { display: inline-block; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; color: var(--ink-muted); margin-bottom: 8px; }
.sec-item h3 { margin: 0 0 8px; font-size: 15px; font-weight: 650; }
.sec-item p { margin: 0; font-size: 13.5px; color: var(--ink-secondary); }
.closing-cta { max-width: 1160px; margin: 0 auto; padding: 72px 24px; border-top: 1px solid var(--line); text-align: center; }
.closing-cta h2 { margin: 0 0 12px; font-size: clamp(24px, 3.2vw, 36px); font-weight: 720; letter-spacing: -0.03em; }
.closing-cta p { margin: 0 auto 24px; max-width: 560px; font-size: 15.5px; color: var(--ink-secondary); }
.closing-actions { display: flex; justify-content: center; flex-wrap: wrap; gap: 12px; }
.site-footer { border-top: 1px solid var(--line); padding: 28px 24px; }
.site-footer-inner { max-width: 1160px; margin: 0 auto; display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 16px; }
.footer-brand { display: flex; align-items: center; gap: 12px; }
.footer-tagline { font-size: 13px; color: var(--ink-muted); }
.footer-links { display: flex; align-items: center; gap: 20px; }
.footer-links a { font-size: 13px; color: var(--ink-secondary); text-decoration: none; }

@media (max-width: 1080px) {
  .phone-showcase-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 28px; }
}

@media (max-width: 980px) {
  .nav-links, .app-sidebar, .app-titlebar-meta { display: none; }
  .app-shell { grid-template-columns: 1fr; }
  .pane-split, .engines-workspace, .team-window, .mobile-split, .pricing-grid { grid-template-columns: 1fr; }
  .plan-price-sub, .plan-desc, .plan-actions { min-height: 0; }
  .pane-phone-col, .pane-inspector { border-left: none; border-top: 1px solid var(--line); padding-left: 0; padding-top: 16px; }
  .security-strip, .wt-summary, .kpi-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 640px) {
  .hero-section { padding: 36px 16px 24px; }
  .phone-showcase-grid, .grant-meta-grid, .security-strip { grid-template-columns: 1fr; }
}
</style>
