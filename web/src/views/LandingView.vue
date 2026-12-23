<template>
  <div class="guide-page">
    <!-- Top Navigation (aligned with OfficialSiteView) -->
    <header class="guide-nav">
      <div class="guide-nav-inner">
        <router-link to="/site" class="brand-link">
          <span class="brand-mark" aria-hidden="true">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="4" />
              <path d="M12 2v4M12 18v4M2 12h4M18 12h4M4.93 4.93l2.83 2.83M16.24 16.24l2.83 2.83M19.07 4.93l-2.83 2.83M7.76 16.24l-2.83 2.83" />
            </svg>
          </span>
          <span class="brand-name">Airhelm</span>
        </router-link>

        <nav class="nav-links" aria-label="Guide sections">
          <a href="#setup-modes" class="nav-link">{{ t('landing.navInstall') }}</a>
          <a href="#architecture" class="nav-link">{{ t('landing.navArch') }}</a>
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
          <button
            type="button"
            class="btn-solid sm"
            :title="t('landing.enterConsoleTitle')"
            @click="openConsole"
          >
            <span>{{ t('landing.enterConsole') }}</span>
            <span aria-hidden="true">→</span>
          </button>
        </div>
      </div>
    </header>

    <main class="guide-main">
      <!-- Pending Room Join Banner -->
      <div v-if="pendingRoomJoin" class="pending-room-banner">
        <div class="pending-room-info">
          <span class="status-dot info" aria-hidden="true" />
          <span>{{ t('landing.pendingJoinPrefix') }}<strong class="font-mono">{{ pendingRoomJoin }}</strong>{{ t('landing.pendingJoinSuffix') }}</span>
        </div>
        <button type="button" class="btn-solid sm" @click="returnToRoomJoin">
          {{ t('landing.returnRoomBtn') }}
        </button>
      </div>

      <!-- 1. Hero -->
      <section class="guide-hero">

        <h1 class="hero-title">{{ t('landing.heroTitle') }}</h1>
        <p class="hero-subtitle">{{ t('landing.heroSubtitle') }}</p>
      </section>

      <!-- 2. Audience-Segmented Setup Tabs (Desktop / CLI / Team Relay) -->
      <section id="setup-modes" class="guide-section setup-section">
        <div class="mode-tabs" role="tablist" aria-label="Setup modes">
          <button
            type="button"
            role="tab"
            class="mode-tab"
            :class="{ active: activeTab === 'desktop' }"
            :aria-selected="activeTab === 'desktop'"
            @click="selectTab('desktop')"
          >
            <span>{{ t('landing.tabDesktop') }}</span>
            <span class="tab-badge">{{ t('landing.tabDesktopBadge') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="mode-tab"
            :class="{ active: activeTab === 'cli' }"
            :aria-selected="activeTab === 'cli'"
            @click="selectTab('cli')"
          >
            <span>{{ t('landing.tabCli') }}</span>
          </button>
          <button
            type="button"
            role="tab"
            class="mode-tab"
            :class="{ active: activeTab === 'team' }"
            :aria-selected="activeTab === 'team'"
            @click="selectTab('team')"
          >
            <span>{{ t('landing.tabTeam') }}</span>
          </button>
        </div>

        <!-- TAB 1: Desktop App (Recommended) -->
        <div v-if="activeTab === 'desktop'" class="tab-panel">
          <div class="desktop-card">
            <div class="desktop-card-head">
              <div>
                <span class="section-kicker">{{ t('landing.desktopKicker') }}</span>
                <h2 class="desktop-title">{{ t('landing.desktopTitle') }}</h2>
                <p class="desktop-desc">{{ t('landing.desktopDesc') }}</p>
              </div>
              <button
                type="button"
                class="btn-outline sm"
                @click="showAuthGuide = !showAuthGuide"
              >
                {{ showAuthGuide ? t('landing.desktopAuthClose') : t('landing.desktopAuthToggle') }}
              </button>
            </div>

            <div class="desktop-actions">
              <a
                :href="macArmDownloadUrl"
                class="btn-solid sm"
                target="_blank"
                rel="noopener noreferrer"
                @click="openAuthGuide('mac')"
              >
                {{ t('landing.desktopMacArm') }}
              </a>
              <a
                :href="macIntelDownloadUrl"
                class="btn-outline sm"
                target="_blank"
                rel="noopener noreferrer"
                @click="openAuthGuide('mac')"
              >
                {{ t('landing.desktopMacIntel') }}
              </a>
              <a
                :href="winDownloadUrl"
                class="btn-outline sm"
                target="_blank"
                rel="noopener noreferrer"
                @click="openAuthGuide('win')"
              >
                {{ t('landing.desktopWin') }}
              </a>
            </div>
            <p class="desktop-hint">{{ t('landing.desktopHint') }}</p>

            <!-- First-launch OS Gatekeeper / SmartScreen Guide (collapsed by default) -->
            <div v-if="showAuthGuide" class="auth-guide-box">
              <div class="auth-guide-tabs" role="tablist">
                <button
                  type="button"
                  class="auth-tab"
                  :class="{ active: authGuideOs === 'mac' }"
                  @click="authGuideOs = 'mac'"
                >
                  {{ t('landing.desktopTabMac') }}
                </button>
                <button
                  type="button"
                  class="auth-tab"
                  :class="{ active: authGuideOs === 'win' }"
                  @click="authGuideOs = 'win'"
                >
                  {{ t('landing.desktopTabWin') }}
                </button>
              </div>

              <div v-if="authGuideOs === 'mac'" class="auth-steps">
                <div class="auth-step">
                  <span class="auth-step-num font-mono">01</span>
                  <div>
                    <div class="auth-step-title">{{ t('landing.desktopMacStep1Title') }}</div>
                    <p class="auth-step-desc">{{ t('landing.desktopMacStep1Desc') }}</p>
                  </div>
                </div>
                <div class="auth-step">
                  <span class="auth-step-num font-mono">02</span>
                  <div>
                    <div class="auth-step-title">{{ t('landing.desktopMacStep2Title') }}</div>
                    <p class="auth-step-desc">{{ t('landing.desktopMacStep2Desc') }}</p>
                    <a :href="macSecuritySettingsUrl" class="btn-solid sm auth-open-btn">
                      {{ t('landing.desktopOpenMacSettings') }}
                    </a>
                  </div>
                </div>
              </div>

              <div v-else class="auth-steps">
                <div class="auth-step">
                  <span class="auth-step-num font-mono">01</span>
                  <div>
                    <div class="auth-step-title">{{ t('landing.desktopWinStep1Title') }}</div>
                    <p class="auth-step-desc">{{ t('landing.desktopWinStep1Desc') }}</p>
                  </div>
                </div>
                <div class="auth-step">
                  <span class="auth-step-num font-mono">02</span>
                  <div>
                    <div class="auth-step-title">{{ t('landing.desktopWinStep2Title') }}</div>
                    <p class="auth-step-desc">{{ t('landing.desktopWinStep2Desc') }}</p>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <!-- 2-Step Desktop + Mobile Companion Flow -->
          <div class="desktop-flow-grid">
            <article class="step-card">
              <div class="step-header">
                <span class="step-num font-mono">01</span>
                <span class="step-badge">{{ t('landing.tabDesktop') }}</span>
              </div>
              <h3 class="step-title">{{ t('landing.desktopStep1Title') }}</h3>
              <p class="step-desc">{{ t('landing.desktopStep1Desc') }}</p>
            </article>

            <article class="step-card">
              <div class="step-header">
                <span class="step-num font-mono">02</span>
                <span class="step-badge">Mobile PWA</span>
              </div>
              <h3 class="step-title">{{ t('landing.desktopStep2Title') }}</h3>
              <p class="step-desc">{{ t('landing.desktopStep2Desc') }}</p>
            </article>
          </div>
        </div>

        <!-- TAB 2: CLI / Headless Daemon -->
        <div v-else-if="activeTab === 'cli'" class="tab-panel">
          <div class="install-card">
            <div class="terminal-window">
              <div class="terminal-header">
                <div class="terminal-dots" aria-hidden="true">
                  <span class="dot red" />
                  <span class="dot yellow" />
                  <span class="dot green" />
                </div>
                <span class="terminal-title font-mono">{{ t('landing.termTitle') }}</span>
                <div class="terminal-right" />
              </div>

              <div class="terminal-body font-mono">
                <div v-if="isInviteMode" class="invite-token-inline">
                  <span class="invite-inline-label">Invite-only</span>
                  <input
                    v-model="enrollToken"
                    type="text"
                    class="invite-inline-input font-mono"
                    :placeholder="t('landing.enrollPlaceholder')"
                    autocomplete="off"
                    spellcheck="false"
                  />
                  <button
                    v-if="enrollToken"
                    type="button"
                    class="btn-clear-inline"
                    @click="enrollToken = ''"
                  >
                    {{ t('landing.clearToken') }}
                  </button>
                </div>

                <div class="terminal-line">
                  <span class="term-prompt" aria-hidden="true">$</span>
                  <code class="term-command">{{ installCommand }}</code>
                  <button
                    type="button"
                    class="btn-copy-term"
                    :class="{ copied: hasCopiedInstall }"
                    :title="t('landing.copyCmdTitle')"
                    @click="copyInstallCommand"
                  >
                    {{ hasCopiedInstall ? t('landing.copiedCmd') : t('landing.copyCmd') }}
                  </button>
                </div>

                <p class="terminal-quick-hint">
                  {{ t('landing.termHintPrefix') }}<code>airhelm</code>{{ isInviteMode ? t('landing.termHintInvite') : t('landing.termHintOpen') }}
                </p>
              </div>
            </div>

            <div class="install-features-row">
              <div class="install-feat-item">
                <span class="feat-svg-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
                    <polyline points="7 10 12 15 17 10" />
                    <line x1="12" y1="15" x2="12" y2="3" />
                  </svg>
                </span>
                <div>
                  <div class="feat-name">{{ t('landing.featRelayTitle') }}</div>
                  <div class="feat-desc">{{ t('landing.featRelayDesc') }}</div>
                </div>
              </div>

              <div class="install-feat-item">
                <span class="feat-svg-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2" />
                  </svg>
                </span>
                <div>
                  <div class="feat-name">{{ t('landing.featDaemonTitle') }}</div>
                  <div class="feat-desc">{{ t('landing.featDaemonDesc') }}</div>
                </div>
              </div>

              <div class="install-feat-item">
                <span class="feat-svg-icon" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                  </svg>
                </span>
                <div>
                  <div class="feat-name">{{ t('landing.featSandboxTitle') }}</div>
                  <div class="feat-desc">{{ t('landing.featSandboxDesc') }}</div>
                </div>
              </div>
            </div>
          </div>

          <!-- 4-Step CLI Onboarding -->
          <div class="sub-block">
            <div class="section-head">
              <span class="section-kicker">ONBOARDING</span>
              <h2 class="section-title">{{ t('landing.stepsTitle') }}</h2>
              <p class="section-sub">{{ t('landing.stepsSub') }}</p>
            </div>

            <div class="steps-grid">
              <article class="step-card">
                <div class="step-header">
                  <span class="step-num font-mono">01</span>
                  <span class="step-badge">{{ t('landing.step1Badge') }}</span>
                </div>
                <h3 class="step-title">{{ t('landing.step1Title') }}</h3>
                <p class="step-desc">
                  {{ t('landing.step1DescPrefix') }}<code>airhelm</code>{{ t('landing.step1DescSuffix') }}
                </p>
                <div class="step-cmd-box font-mono" @click="copyText(installBinaryCommand, 'step1')">
                  <span class="cmd-text">{{ installBinaryCommand }}</span>
                  <button type="button" class="btn-step-copy">
                    {{ copiedKey === 'step1' ? t('common.copiedCheck') : t('common.copy') }}
                  </button>
                </div>
              </article>

              <article class="step-card">
                <div class="step-header">
                  <span class="step-num font-mono">02</span>
                  <span class="step-badge">{{ t('landing.step2Badge') }}</span>
                </div>
                <h3 class="step-title">{{ t('landing.step2Title') }}</h3>
                <p class="step-desc">{{ t('landing.step2Desc') }}</p>
                <div class="step-cmd-box font-mono" @click="copyText(pairCommand, 'step2')">
                  <span class="cmd-text">{{ pairCommand }}</span>
                  <button type="button" class="btn-step-copy">
                    {{ copiedKey === 'step2' ? t('common.copiedCheck') : t('common.copy') }}
                  </button>
                </div>
              </article>

              <article class="step-card">
                <div class="step-header">
                  <span class="step-num font-mono">03</span>
                  <span class="step-badge">{{ t('landing.step3Badge') }}</span>
                </div>
                <h3 class="step-title">{{ t('landing.step3Title') }}</h3>
                <p class="step-desc">{{ t('landing.step3Desc') }}</p>
                <div class="step-cmd-box font-mono" @click="copyText(startCommand, 'step3')">
                  <span class="cmd-text">{{ startCommand }}</span>
                  <button type="button" class="btn-step-copy">
                    {{ copiedKey === 'step3' ? t('common.copiedCheck') : t('common.copy') }}
                  </button>
                </div>
              </article>

              <article class="step-card">
                <div class="step-header">
                  <span class="step-num font-mono">04</span>
                  <span class="step-badge">{{ t('landing.step4Badge') }}</span>
                </div>
                <h3 class="step-title">{{ t('landing.step4Title') }}</h3>
                <p class="step-desc">{{ t('landing.step4Desc') }}</p>
                <div class="step-cmd-box font-mono" @click="copyText(statusCommand, 'step4')">
                  <span class="cmd-text">{{ statusCommand }}</span>
                  <button type="button" class="btn-step-copy">
                    {{ copiedKey === 'step4' ? t('common.copiedCheck') : t('common.copy') }}
                  </button>
                </div>
              </article>
            </div>
          </div>

          <!-- CLI Quick Reference -->
          <div id="cli-ref" class="sub-block">
            <div class="section-head">
              <span class="section-kicker">CLI REFERENCE</span>
              <h2 class="section-title">{{ t('landing.cliTitle') }}</h2>
              <p class="section-sub">{{ t('landing.cliSub') }}</p>
            </div>

            <div class="commands-table-card">
              <table class="commands-table">
                <thead>
                  <tr>
                    <th class="col-cmd">{{ t('landing.cliColCmd') }}</th>
                    <th>{{ t('landing.cliColDesc') }}</th>
                    <th class="col-op">{{ t('landing.cliColOp') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="cmd in quickCommands" :key="cmd.command">
                    <td class="cmd-cell font-mono">
                      <code>{{ cmd.command }}</code>
                    </td>
                    <td class="desc-cell">{{ cmd.desc }}</td>
                    <td class="action-cell">
                      <button
                        type="button"
                        class="btn-table-copy"
                        @click="copyText(cmd.command, cmd.command)"
                      >
                        {{ copiedKey === cmd.command ? t('common.copiedCheck') : t('common.copy') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>

        <!-- TAB 3: Team / Shared Relay Server -->
        <div v-else class="tab-panel">
          <div class="desktop-card">
            <span class="section-kicker">{{ t('landing.teamKicker') }}</span>
            <h2 class="desktop-title">{{ t('landing.teamTitle') }}</h2>
            <p class="desktop-desc">{{ t('landing.teamDesc') }}</p>
          </div>

          <div class="team-steps-grid">
            <article class="step-card">
              <div class="step-header">
                <span class="step-num font-mono">01</span>
                <span class="step-badge">{{ t('landing.teamStep1Badge') }}</span>
              </div>
              <h3 class="step-title">{{ t('landing.teamStep1Title') }}</h3>
              <p class="step-desc">{{ t('landing.teamStep1Desc') }}</p>
              <div class="step-cmd-box font-mono" @click="copyText(dockerServerCmd, 'team-docker')">
                <span class="cmd-text">{{ dockerServerCmd }}</span>
                <button type="button" class="btn-step-copy">
                  {{ copiedKey === 'team-docker' ? t('common.copiedCheck') : t('common.copy') }}
                </button>
              </div>
            </article>

            <article class="step-card">
              <div class="step-header">
                <span class="step-num font-mono">02</span>
                <span class="step-badge">{{ t('landing.teamStep2Badge') }}</span>
              </div>
              <h3 class="step-title">{{ t('landing.teamStep2Title') }}</h3>
              <p class="step-desc">{{ t('landing.teamStep2Desc') }}</p>
              <div class="step-cmd-box font-mono" @click="copyText(teamInviteCmd, 'team-invite')">
                <span class="cmd-text">{{ teamInviteCmd }}</span>
                <button type="button" class="btn-step-copy">
                  {{ copiedKey === 'team-invite' ? t('common.copiedCheck') : t('common.copy') }}
                </button>
              </div>
            </article>

            <article class="step-card">
              <div class="step-header">
                <span class="step-num font-mono">03</span>
                <span class="step-badge">{{ t('landing.teamStep3Badge') }}</span>
              </div>
              <h3 class="step-title">{{ t('landing.teamStep3Title') }}</h3>
              <p class="step-desc">{{ t('landing.teamStep3Desc') }}</p>
              <div class="step-cmd-box font-mono" @click="copyText(teamConnectCmd, 'team-connect')">
                <span class="cmd-text">{{ teamConnectCmd }}</span>
                <button type="button" class="btn-step-copy">
                  {{ copiedKey === 'team-connect' ? t('common.copiedCheck') : t('common.copy') }}
                </button>
              </div>
            </article>
          </div>
        </div>
      </section>

      <!-- 3. Core Workflow & Security Architecture -->
      <section id="architecture" class="guide-section">
        <div class="section-head">
          <span class="section-kicker">ARCHITECTURE</span>
          <h2 class="section-title">{{ t('landing.archTitle') }}</h2>
          <p class="section-sub">{{ t('landing.archSub') }}</p>
        </div>

        <div class="features-grid">
          <article class="feature-card">
            <div class="feat-icon-box" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <line x1="6" y1="3" x2="6" y2="15" />
                <circle cx="18" cy="6" r="3" />
                <circle cx="6" cy="18" r="3" />
                <path d="M18 9a9 9 0 0 1-9 9" />
              </svg>
            </div>
            <h3 class="feat-card-title">{{ t('landing.arch1Title') }}</h3>
            <p class="feat-card-desc">{{ t('landing.arch1Desc') }}</p>
            <div class="feat-tags font-mono">
              <span>{{ t('landing.arch1Tag1') }}</span>
              <span>{{ t('landing.arch1Tag2') }}</span>
              <span>{{ t('landing.arch1Tag3') }}</span>
            </div>
          </article>

          <article class="feature-card">
            <div class="feat-icon-box" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <rect x="4" y="4" width="16" height="16" rx="2" />
                <rect x="9" y="9" width="6" height="6" />
                <line x1="9" y1="1" x2="9" y2="4" />
                <line x1="15" y1="1" x2="15" y2="4" />
                <line x1="9" y1="20" x2="9" y2="23" />
                <line x1="15" y1="20" x2="15" y2="23" />
                <line x1="20" y1="9" x2="23" y2="9" />
                <line x1="20" y1="14" x2="23" y2="14" />
                <line x1="1" y1="9" x2="4" y2="9" />
                <line x1="1" y1="14" x2="4" y2="14" />
              </svg>
            </div>
            <h3 class="feat-card-title">{{ t('landing.arch2Title') }}</h3>
            <p class="feat-card-desc">{{ t('landing.arch2Desc') }}</p>
            <div class="feat-tags font-mono">
              <span>{{ t('landing.arch2Tag1') }}</span>
              <span>{{ t('landing.arch2Tag2') }}</span>
              <span>{{ t('landing.arch2Tag3') }}</span>
            </div>
          </article>

          <article class="feature-card">
            <div class="feat-icon-box" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <rect x="5" y="2" width="14" height="20" rx="2" ry="2" />
                <line x1="12" y1="18" x2="12.01" y2="18" />
              </svg>
            </div>
            <h3 class="feat-card-title">{{ t('landing.arch3Title') }}</h3>
            <p class="feat-card-desc">{{ t('landing.arch3Desc') }}</p>
            <div class="feat-tags font-mono">
              <span>{{ t('landing.arch3Tag1') }}</span>
              <span>{{ t('landing.arch3Tag2') }}</span>
              <span>{{ t('landing.arch3Tag3') }}</span>
            </div>
          </article>
        </div>
      </section>

      <!-- 4. Closing CTA -->
      <section class="guide-cta">
        <h2 class="cta-title">{{ t('landing.ctaTitle') }}</h2>
        <p class="cta-desc">{{ t('landing.ctaDesc') }}</p>
        <div class="cta-actions">
          <button type="button" class="btn-solid lg" @click="openConsole">
            <span>{{ t('landing.ctaBtn') }}</span>
            <span aria-hidden="true">→</span>
          </button>
        </div>
      </section>
    </main>

    <footer class="guide-footer">
      <div class="guide-footer-inner">
        <div class="footer-brand">
          <span class="brand-name">Airhelm</span>
          <span class="footer-tagline">{{ t('site.footerTagline') }}</span>
        </div>
        <div class="footer-links">
          <router-link to="/">{{ t('site.footerConsole') }}</router-link>
          <router-link to="/rooms">{{ t('site.footerRooms') }}</router-link>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { buildBinaryOnlyInstallCommand, buildInstallCommand, buildPairCommand } from '@agent/utils/installCommand'
import { getPendingRoomJoin } from '@agent/utils/pendingRoomJoin'
import { toast } from '@agent/utils/toast'
import { locale, t, toggleLocale } from '@agent/i18n'
import { agentTheme, toggleAgentTheme } from '@agent/theme'

type SetupTab = 'desktop' | 'cli' | 'team'

const route = useRoute()
const router = useRouter()
const agentAuth = useAgentAuthStore()

const isDark = computed(() => agentTheme.value === 'dark')
const toggleTheme = toggleAgentTheme

const pendingRoomJoin = ref(getPendingRoomJoin())

function parseTab(raw: unknown): SetupTab {
  if (raw === 'cli' || raw === 'team' || raw === 'desktop') return raw
  return pendingRoomJoin.value ? 'cli' : 'desktop'
}

const activeTab = ref<SetupTab>(parseTab(route.query.tab))

watch(
  () => route.query.tab,
  (val) => {
    activeTab.value = parseTab(val)
  }
)

function selectTab(tab: SetupTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
}

const releaseDownloadBase = 'https' + '://github' + '.com/pandanrain/airhelm/releases/latest/download/'
const macArmDownloadUrl = releaseDownloadBase + 'Airhelm-darwin-arm64.dmg'
const macIntelDownloadUrl = releaseDownloadBase + 'Airhelm-darwin-amd64.dmg'
const winDownloadUrl = releaseDownloadBase + 'airhelm-desktop-windows-amd64.zip'
const macSecuritySettingsUrl = 'x-apple.systempreferences:com.apple.preference.security?General'

const showAuthGuide = ref(false)
const authGuideOs = ref<'mac' | 'win'>('mac')

function openAuthGuide(os: 'mac' | 'win') {
  authGuideOs.value = os
  showAuthGuide.value = true
}

const hasCopiedInstall = ref(false)
const copiedKey = ref('')
const enrollToken = ref('')

const isInviteMode = computed(() => agentAuth.enrollMode === 'invite')

const installBinaryCommand = computed(() => buildBinaryOnlyInstallCommand())
const pairCommand = computed(() => buildPairCommand(undefined, enrollToken.value))
const startCommand = 'airhelm up -d'
const statusCommand = 'airhelm status'
const dockerServerCmd = 'docker run -d --name airhelm-server -p 6790:6790 -v airhelm-data:/data/airhelm-server ghcr.io/pandanrain/airhelm-server:latest'
const teamInviteCmd = 'airhelm-server invite "teammate" -ttl 30m'
const teamConnectCmd = 'airhelm up -d --server https://your-relay.example.com --enroll-token <TOKEN>'
const installCommand = computed(() =>
  buildInstallCommand({
    enrollToken: enrollToken.value,
    enrollMode: agentAuth.enrollMode,
    daemon: true
  })
)

const quickCommands = computed(() => [
  { command: pairCommand.value, desc: t('landing.cliPairDesc') },
  { command: 'airhelm up -d', desc: t('landing.cliUpDesc') },
  { command: statusCommand, desc: t('landing.cliStatusDesc') },
  { command: 'airhelm doctor', desc: t('landing.cliDoctorDesc') },
  { command: 'airhelm update', desc: t('landing.cliUpdateDesc') },
  { command: 'airhelm down', desc: t('landing.cliDownDesc') },
  { command: 'airhelm restart', desc: t('landing.cliRestartDesc') }
])

function copyInstallCommand() {
  copyText(installCommand.value, 'install')
  hasCopiedInstall.value = true
  setTimeout(() => {
    hasCopiedInstall.value = false
  }, 2200)
}

function returnToRoomJoin() {
  const code = pendingRoomJoin.value
  if (code) {
    void router.push({ path: '/rooms', query: { join: code } })
  } else {
    void router.push('/rooms')
  }
}

function copyText(text: string, key: string) {
  if (navigator?.clipboard?.writeText) {
    navigator.clipboard.writeText(text).then(() => {
      copiedKey.value = key
      toast.success(t('landing.copyOk'))
      setTimeout(() => {
        if (copiedKey.value === key) {
          copiedKey.value = ''
        }
      }, 2000)
    }).catch(() => {
      fallbackCopy(text, key)
    })
  } else {
    fallbackCopy(text, key)
  }
}

function fallbackCopy(text: string, key: string) {
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  try {
    document.execCommand('copy')
    copiedKey.value = key
    toast.success(t('landing.copyOk'))
    setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 2000)
  } catch {
    toast.error(t('common.copyFailed'))
  } finally {
    document.body.removeChild(ta)
  }
}

function openConsole() {
  void router.push({ name: 'agent-tasks' })
}

async function fetchStatus() {
  try {
    await agentAuth.ensureSession()
    if (!route.query.tab && (agentAuth.enrollMode === 'invite' || pendingRoomJoin.value)) {
      activeTab.value = 'cli'
    }
  } catch {
    // 静默忽略，未绑定或离线时保持默认展示
  }
}

onMounted(() => {
  fetchStatus()
})
</script>

<style scoped>
/* ============================================================================
   Airhelm Setup & Onboarding Guide (/about) — Aligned with OfficialSiteView
   ============================================================================ */
.guide-page {
  --bg: #ffffff;
  --bg-subtle: #f7f7f8;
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
  --blue: #2563eb;
  --blue-soft: rgba(37, 99, 235, 0.1);

  width: 100%;
  min-height: 100vh;
  background: var(--bg);
  color: var(--ink);
  font-family: -apple-system, BlinkMacSystemFont, 'Inter', 'Segoe UI', Roboto, 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', sans-serif;
  line-height: 1.55;
  -webkit-font-smoothing: antialiased;
}

:root[data-agent-theme="dark"] .guide-page {
  --bg: #09090b;
  --bg-subtle: #111114;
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
  --blue: #60a5fa;
  --blue-soft: rgba(96, 165, 250, 0.14);
}

.guide-page * { box-sizing: border-box; }
.font-mono { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; }

/* Sticky Nav */
.guide-nav {
  position: sticky;
  top: 0;
  z-index: 40;
  background: color-mix(in srgb, var(--bg) 86%, transparent);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  border-bottom: 1px solid var(--line);
}

.guide-nav-inner {
  max-width: 1120px;
  margin: 0 auto;
  padding: 0 24px;
  height: 60px;
  display: flex;
  align-items: center;
  gap: 28px;
}

.brand-link {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  text-decoration: none;
  color: var(--ink);
}

.brand-mark {
  width: 28px;
  height: 28px;
  border-radius: 7px;
  background: var(--btn-bg);
  color: var(--btn-ink);
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.brand-mark svg { width: 16px; height: 16px; }
.brand-name { font-size: 15px; font-weight: 700; letter-spacing: -0.02em; }

.nav-links { display: flex; align-items: center; gap: 24px; }
.nav-link { font-size: 13.5px; font-weight: 500; color: var(--ink-secondary); text-decoration: none; white-space: nowrap; }
.nav-link:hover { color: var(--ink); }

.nav-actions { margin-left: auto; display: flex; align-items: center; gap: 8px; }
.icon-pill {
  height: 32px;
  min-width: 32px;
  padding: 0 8px;
  border-radius: 7px;
  border: 1px solid var(--line);
  background: transparent;
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 600;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.icon-pill:hover { border-color: var(--line-strong); color: var(--ink); }
.icon-pill svg { width: 15px; height: 15px; }

/* Buttons */
.btn-solid, .btn-outline {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  border-radius: 8px;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
  white-space: nowrap;
  transition: background 0.15s, border-color 0.15s;
}
.btn-solid { background: var(--btn-bg); color: var(--btn-ink); border: 1px solid var(--btn-bg); }
.btn-solid:hover { background: var(--btn-hover); border-color: var(--btn-hover); }
.btn-outline { background: transparent; color: var(--ink); border: 1px solid var(--line-strong); }
.btn-outline:hover { background: var(--bg-subtle); }
.btn-solid.sm, .btn-outline.sm { height: 32px; font-size: 12.5px; padding: 0 12px; }
.btn-solid.lg, .btn-outline.lg { font-size: 14.5px; padding: 11px 22px; border-radius: 9px; }

/* Main Container */
.guide-main {
  max-width: 1120px;
  margin: 0 auto;
  padding: 0 24px;
}

/* Pending Room Banner */
.pending-room-banner {
  margin-top: 24px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 12px 16px;
  border-radius: 12px;
  background: var(--blue-soft);
  border: 1px solid color-mix(in srgb, var(--blue) 30%, transparent);
  color: var(--ink);
  font-size: 13px;
}
.pending-room-info { display: flex; align-items: center; gap: 9px; line-height: 1.5; }

/* Status Dot */
.status-dot { width: 7px; height: 7px; border-radius: 50%; flex-shrink: 0; display: inline-block; }
.status-dot.ok { background: var(--emerald); }
.status-dot.idle { background: var(--ink-muted); }
.status-dot.info { background: var(--blue); }

/* 1. Hero */
.guide-hero {
  padding: 48px 0 24px;
}

.hero-title {
  margin: 0 0 12px;
  font-size: clamp(28px, 4vw, 40px);
  font-weight: 750;
  letter-spacing: -0.035em;
  line-height: 1.12;
  color: var(--ink);
}

.hero-subtitle {
  margin: 0;
  max-width: 720px;
  font-size: 15.5px;
  line-height: 1.65;
  color: var(--ink-secondary);
}

/* Sections */
.guide-section {
  padding: 48px 0;
  border-top: 1px solid var(--line);
}
.guide-section.setup-section {
  padding-top: 16px;
  border-top: none;
}

.sub-block {
  margin-top: 36px;
}

.section-head { margin-bottom: 20px; }
.section-kicker {
  display: inline-block;
  font-size: 11px;
  font-weight: 650;
  letter-spacing: 0.08em;
  color: var(--ink-muted);
  margin-bottom: 6px;
}
.section-title {
  margin: 0 0 6px;
  font-size: clamp(20px, 2.4vw, 24px);
  font-weight: 720;
  letter-spacing: -0.025em;
  color: var(--ink);
}
.section-sub {
  margin: 0;
  font-size: 14px;
  color: var(--ink-secondary);
}

/* Mode Switcher Tabs */
.mode-tabs {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 5px;
  border-radius: 12px;
  border: 1px solid var(--line);
  background: var(--bg-subtle);
  margin-bottom: 22px;
}

.mode-tab {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 8px 16px;
  border-radius: 8px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--ink-secondary);
  font-size: 13.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.15s, color 0.15s, border-color 0.15s;
}
.mode-tab:hover { color: var(--ink); }
.mode-tab.active {
  background: var(--surface);
  color: var(--ink);
  border-color: var(--line-strong);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.06);
}

.tab-badge {
  font-size: 10.5px;
  font-weight: 650;
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--emerald-soft);
  color: var(--emerald);
}

.tab-panel {
  display: flex;
  flex-direction: column;
}

/* 2. Desktop Launcher Card & Flow */
.desktop-card {
  border: 1px solid var(--line-strong);
  border-radius: 16px;
  background: var(--surface);
  padding: 22px 24px;
  margin-bottom: 18px;
}
.desktop-card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}
.desktop-title {
  margin: 0 0 6px;
  font-size: 18px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: var(--ink);
}
.desktop-desc {
  margin: 0;
  font-size: 13.5px;
  color: var(--ink-secondary);
  max-width: 720px;
}
.desktop-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 16px;
}
.desktop-hint {
  margin: 10px 0 0;
  font-size: 12.5px;
  color: var(--ink-muted);
}
.auth-guide-box {
  margin-top: 18px;
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.auth-guide-tabs {
  display: inline-flex;
  gap: 6px;
  padding: 3px;
  border-radius: 9px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  margin-bottom: 14px;
}
.auth-tab {
  border: none;
  background: transparent;
  color: var(--ink-secondary);
  font-size: 12px;
  font-weight: 600;
  padding: 5px 11px;
  border-radius: 6px;
  cursor: pointer;
}
.auth-tab.active {
  background: var(--surface);
  color: var(--ink);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.08);
}
.auth-steps {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.auth-step {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 16px;
  border-radius: 12px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
}
.auth-step-num {
  font-size: 12px;
  font-weight: 700;
  color: var(--ink-muted);
  padding-top: 2px;
}
.auth-step-title {
  font-size: 13.5px;
  font-weight: 650;
  color: var(--ink);
  margin-bottom: 4px;
}
.auth-step-desc {
  margin: 0;
  font-size: 12.5px;
  color: var(--ink-secondary);
  line-height: 1.55;
}
.auth-open-btn {
  margin-top: 10px;
}

.desktop-flow-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.team-steps-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
}

/* CLI Terminal Card */
.install-card {
  border: 1px solid var(--line-strong);
  border-radius: 16px;
  overflow: hidden;
  background: var(--surface);
  box-shadow: 0 16px 40px -28px rgba(0, 0, 0, 0.22);
}

.terminal-window {
  background: #0c0c0f;
  color: #fafafa;
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 11px 16px;
  background: #141418;
  border-bottom: 1px solid #27272a;
}

.terminal-dots { display: flex; gap: 6px; }
.dot { width: 10px; height: 10px; border-radius: 50%; }
.dot.red { background: #ef4444; }
.dot.yellow { background: #f59e0b; }
.dot.green { background: #22c55e; }
.terminal-title { font-size: 12px; color: #a1a1aa; }
.terminal-right { display: flex; align-items: center; gap: 8px; }

.terminal-body { padding: 18px 20px; }

.invite-token-inline {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 10px;
  padding: 6px 12px;
  border-radius: 8px;
  background: #111114;
  border: 1px solid #27272a;
}

.invite-inline-label {
  font-family: -apple-system, BlinkMacSystemFont, 'Inter', sans-serif;
  font-size: 11.5px;
  font-weight: 550;
  color: #a1a1aa;
  white-space: nowrap;
}

.invite-inline-input {
  flex: 1;
  min-width: 0;
  padding: 2px 0;
  border: none;
  background: transparent;
  color: #fafafa;
  font-size: 12.5px;
  outline: none;
}
.invite-inline-input::placeholder { color: #71717a; }

.btn-clear-inline {
  border: none;
  background: transparent;
  color: #a1a1aa;
  padding: 2px 6px;
  font-size: 11.5px;
  cursor: pointer;
}
.btn-clear-inline:hover { color: #fafafa; }

.terminal-line {
  display: flex;
  align-items: center;
  gap: 12px;
  background: #141418;
  border: 1px solid #27272a;
  border-radius: 10px;
  padding: 11px 14px;
}

.term-prompt { color: #34d399; font-weight: 700; user-select: none; }
.term-command {
  flex: 1;
  color: #e4e4e7;
  font-size: 13px;
  word-break: break-all;
}

.btn-copy-term {
  padding: 6px 12px;
  border-radius: 7px;
  border: 1px solid #3f3f46;
  background: #27272a;
  color: #fafafa;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: background 0.15s, border-color 0.15s;
}
.btn-copy-term:hover { background: #3f3f46; }
.btn-copy-term.copied { background: #059669; border-color: #10b981; color: #ffffff; }

.terminal-quick-hint {
  margin: 11px 0 0;
  font-family: -apple-system, BlinkMacSystemFont, 'Inter', sans-serif;
  font-size: 12.5px;
  color: #a1a1aa;
}
.terminal-quick-hint code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  color: #fafafa;
  background: #27272a;
  padding: 1px 6px;
  border-radius: 4px;
}

.install-features-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  background: var(--bg-subtle);
  border-top: 1px solid var(--line);
}

.install-feat-item {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 18px 20px;
  border-right: 1px solid var(--line);
}
.install-feat-item:last-child { border-right: none; }

.feat-svg-icon {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--surface);
  color: var(--ink);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.feat-svg-icon svg { width: 15px; height: 15px; }

.feat-name { font-size: 13.5px; font-weight: 650; color: var(--ink); margin-bottom: 3px; }
.feat-desc { font-size: 12.5px; color: var(--ink-secondary); line-height: 1.5; }

/* Steps Grid */
.steps-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
}

.step-card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 14px;
  padding: 20px;
  display: flex;
  flex-direction: column;
  transition: border-color 0.15s;
}
.step-card:hover { border-color: var(--line-strong); }

.step-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
}
.step-num { font-size: 13px; font-weight: 700; color: var(--ink-muted); }
.step-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  color: var(--ink-secondary);
}

.step-title { margin: 0 0 8px; font-size: 15px; font-weight: 680; color: var(--ink); }
.step-desc {
  margin: 0 0 14px;
  font-size: 13px;
  color: var(--ink-secondary);
  line-height: 1.55;
  flex: 1;
}
.step-desc:last-child { margin-bottom: 0; }
.step-desc code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
}

.step-cmd-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 7px 10px;
  cursor: pointer;
  transition: border-color 0.15s;
}
.step-cmd-box:hover { border-color: var(--line-strong); }

.cmd-text {
  font-size: 11.5px;
  color: var(--ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.btn-step-copy {
  border: 1px solid var(--line);
  background: var(--surface);
  color: var(--ink-secondary);
  border-radius: 5px;
  padding: 2px 7px;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}
.btn-step-copy:hover { border-color: var(--line-strong); color: var(--ink); }

/* Architecture Cards */
.features-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px;
}

.feature-card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 14px;
  padding: 24px;
  display: flex;
  flex-direction: column;
}

.feat-icon-box {
  width: 38px;
  height: 38px;
  border-radius: 10px;
  border: 1px solid var(--line);
  background: var(--bg-subtle);
  color: var(--ink);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 16px;
}
.feat-icon-box svg { width: 18px; height: 18px; }

.feat-card-title { margin: 0 0 8px; font-size: 16px; font-weight: 680; color: var(--ink); }
.feat-card-desc {
  margin: 0 0 18px;
  font-size: 13.5px;
  color: var(--ink-secondary);
  line-height: 1.6;
  flex: 1;
}

.feat-tags { display: flex; flex-wrap: wrap; gap: 6px; }
.feat-tags span {
  font-size: 11px;
  color: var(--ink-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  padding: 2px 8px;
  border-radius: 6px;
}

/* CLI Reference Table */
.commands-table-card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 14px;
  overflow-x: auto;
}

.commands-table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
}

.commands-table th {
  background: var(--bg-subtle);
  color: var(--ink-muted);
  font-size: 12px;
  font-weight: 650;
  padding: 12px 18px;
  border-bottom: 1px solid var(--line);
}
.commands-table th.col-cmd { width: 320px; }
.commands-table th.col-op { width: 96px; text-align: right; }

.commands-table td {
  padding: 13px 18px;
  border-bottom: 1px solid var(--line);
  font-size: 13.5px;
  vertical-align: middle;
}
.commands-table tr:last-child td { border-bottom: none; }
.commands-table tr:hover td { background: var(--bg-subtle); }

.cmd-cell code {
  color: var(--ink);
  background: var(--bg-subtle);
  border: 1px solid var(--line);
  padding: 3px 8px;
  border-radius: 6px;
  font-size: 12.5px;
  white-space: nowrap;
}

.desc-cell { color: var(--ink-secondary); }
.action-cell { text-align: right; }

.btn-table-copy {
  border: 1px solid var(--line);
  background: var(--surface);
  color: var(--ink-secondary);
  border-radius: 6px;
  padding: 4px 10px;
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}
.btn-table-copy:hover { border-color: var(--line-strong); color: var(--ink); }

/* Closing CTA & Footer */
.guide-cta {
  padding: 64px 0;
  border-top: 1px solid var(--line);
  text-align: center;
}
.cta-title {
  margin: 0 0 10px;
  font-size: clamp(22px, 3vw, 32px);
  font-weight: 720;
  letter-spacing: -0.03em;
  color: var(--ink);
}
.cta-desc {
  margin: 0 auto 24px;
  max-width: 560px;
  font-size: 15px;
  color: var(--ink-secondary);
}
.cta-actions { display: flex; justify-content: center; flex-wrap: wrap; gap: 12px; }

.guide-footer {
  border-top: 1px solid var(--line);
  padding: 26px 24px;
}
.guide-footer-inner {
  max-width: 1120px;
  margin: 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 16px;
}
.footer-brand { display: flex; align-items: center; gap: 12px; }
.footer-tagline { font-size: 13px; color: var(--ink-muted); }
.footer-links { display: flex; align-items: center; gap: 20px; }
.footer-links a { font-size: 13px; color: var(--ink-secondary); text-decoration: none; }
.footer-links a:hover { color: var(--ink); }

/* Responsive */
@media (max-width: 1024px) {
  .steps-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 860px) {
  .nav-links { display: none; }
  .install-features-row, .features-grid, .team-steps-grid, .desktop-flow-grid { grid-template-columns: 1fr; }
  .install-feat-item { border-right: none; border-bottom: 1px solid var(--line); }
  .install-feat-item:last-child { border-bottom: none; }
}

@media (max-width: 720px) {
  .auth-steps { grid-template-columns: 1fr; }
}

@media (max-width: 640px) {
  .guide-main { padding: 0 16px; }
  .guide-nav-inner { padding: 0 16px; }
  .steps-grid { grid-template-columns: 1fr; }
  .terminal-line { flex-wrap: wrap; }
  .btn-copy-term { width: 100%; }
  .commands-table th.col-op, .commands-table td.action-cell { display: none; }
}
</style>
