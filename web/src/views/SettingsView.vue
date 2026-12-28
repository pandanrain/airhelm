<template>
  <div class="settings-page">
    <header class="settings-topbar">
      <div class="settings-topbar-inner">
        <button
          type="button"
          class="settings-back-btn"
          :aria-label="t('nav.backToConsole')"
          @click="goBack"
        >
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <polyline points="15 18 9 12 15 6" />
          </svg>
          <span>{{ t('nav.backToConsole') }}</span>
        </button>
        <h1 class="settings-topbar-title">{{ t('settingsPage.title') }}</h1>
        <div class="settings-topbar-spacer" aria-hidden="true"></div>
      </div>
    </header>

    <div class="settings-shell">
      <nav class="settings-nav" :aria-label="t('settingsPage.title')">
        <button
          v-for="item in navItems"
          :key="item.key"
          type="button"
          class="settings-nav-btn"
          :class="{ 'is-active': activeTab === item.key }"
          @click="selectTab(item.key)"
        >
          <span class="settings-nav-icon" aria-hidden="true">{{ item.icon }}</span>
          <span class="settings-nav-label">{{ item.label }}</span>
          <span v-if="item.badge" class="settings-nav-badge"></span>
        </button>
        <div class="settings-nav-footer">
          <button
            type="button"
            class="settings-nav-btn settings-nav-link-item"
            @click="router.push('/site')"
          >
            <span class="settings-nav-icon" aria-hidden="true">🌐</span>
            <span class="settings-nav-label">{{ t('settingsPage.navSite') }}</span>
          </button>
          <a
            :href="githubIssuesUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="settings-nav-btn settings-nav-link-item"
          >
            <span class="settings-nav-icon" aria-hidden="true">💬</span>
            <span class="settings-nav-label">{{ t('settingsPage.navIssues') }}</span>
          </a>
        </div>
      </nav>

      <main class="settings-main">
        <!-- 1. General -->
        <section v-if="activeTab === 'general'" class="settings-panel">
          <div class="settings-card">
            <div class="settings-card-head">
              <h2 class="settings-card-title">{{ t('settingsPage.appearanceTitle') }}</h2>
              <p class="settings-card-desc">{{ t('settingsPage.appearanceDesc') }}</p>
            </div>

            <div class="settings-row">
              <div class="settings-row-info">
                <div class="settings-row-label">{{ t('settings.theme') }}</div>
              </div>
              <div class="settings-segmented" role="group" :aria-label="t('settings.theme')">
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': agentTheme === 'light' }"
                  @click="setTheme('light')"
                >
                  {{ t('settings.themeLight') }}
                </button>
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': agentTheme === 'dark' }"
                  @click="setTheme('dark')"
                >
                  {{ t('settings.themeDark') }}
                </button>
              </div>
            </div>

            <div class="settings-row">
              <div class="settings-row-info">
                <div class="settings-row-label">{{ t('settings.language') }}</div>
              </div>
              <div class="settings-segmented" role="group" :aria-label="t('settings.language')">
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': locale === 'zh' }"
                  @click="chooseLocale('zh')"
                >
                  简体中文
                </button>
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': locale === 'en' }"
                  @click="chooseLocale('en')"
                >
                  English
                </button>
              </div>
            </div>
          </div>

          <div class="settings-card">
            <div class="settings-card-head">
              <h2 class="settings-card-title">{{ t('settingsPage.aboutTitle') }}</h2>
            </div>

            <div class="settings-meta-list">
              <div class="settings-meta-row">
                <span class="settings-meta-key">{{ t('settingsPage.versionLabel') }}</span>
                <span class="settings-meta-val font-mono">{{ displayVersion }}</span>
              </div>
              <div v-if="isDesktopApp" class="settings-meta-row">
                <span class="settings-meta-key">{{ t('settingsPage.modeLabel') }}</span>
                <span class="settings-meta-val">
                  {{ desktopState?.mode === 'remote' ? t('settingsPage.modeRemote') : t('settingsPage.modeLocal') }}
                </span>
              </div>
              <div class="settings-meta-row">
                <span class="settings-meta-key">{{ t('settingsPage.endpointLabel') }}</span>
                <span class="settings-meta-val font-mono">{{ currentOrigin }}</span>
              </div>
            </div>

            <div class="settings-card-actions">
              <button type="button" class="settings-btn" @click="router.push('/site')">
                {{ t('settingsPage.openSite') }}
              </button>
              <button type="button" class="settings-btn" @click="router.push('/about')">
                {{ t('settingsPage.openGuide') }}
              </button>
              <a
                :href="githubIssuesUrl"
                target="_blank"
                rel="noopener noreferrer"
                class="settings-btn"
              >
                {{ t('settingsPage.openIssues') }}
              </a>
            </div>
          </div>
        </section>

        <!-- 2. Devices -->
        <section v-else-if="activeTab === 'devices'" class="settings-panel">
          <div v-if="agentAuth.authenticated" class="settings-card">
            <DeviceManagerSheet
              :embedded="true"
              :available-repos="availableRepos"
              :available-engines="availableEngines"
              @select="handleSelectDevice"
              @pair="showPairModal = true"
            />
          </div>
          <div v-else class="settings-empty-card">
            <p>{{ t('settingsPage.notPairedHint') }}</p>
            <button type="button" class="settings-btn is-primary" @click="selectTab('pairing')">
              {{ t('settingsPage.goPair') }}
            </button>
          </div>
        </section>

        <!-- 3. Phone Pairing -->
        <section v-else-if="activeTab === 'pairing'" class="settings-panel">
          <!-- Phone Pairing Card (Desktop App & Authenticated Web Console) -->
          <div v-if="isDesktopApp || agentAuth.authenticated" class="settings-card">
            <div class="settings-card-head">
              <div class="settings-card-head-row">
                <div>
                  <h2 class="settings-card-title">{{ t('settingsPage.phonePairTitle') }}</h2>
                  <p class="settings-card-desc">{{ t('settingsPage.phonePairDesc') }}</p>
                </div>
                <button
                  type="button"
                  class="settings-btn is-primary"
                  :disabled="phonePairLoading"
                  @click="requestPhonePairCode"
                >
                  {{ phonePairLoading ? t('settingsPage.phonePairLoading') : (phonePairResult ? t('settingsPage.phonePairRefresh') : t('settingsPage.phonePairBtn')) }}
                </button>
              </div>
            </div>

            <p v-if="phonePairError" role="alert" class="settings-alert is-error">{{ phonePairError }}</p>

            <div v-if="phonePairResult" class="desktop-pair-panel">
              <img
                v-if="phonePairResult.qrDataUrl"
                :src="phonePairResult.qrDataUrl"
                alt="Phone pairing QR code"
                class="desktop-pair-qr"
              />
              <div class="desktop-pair-info">
                <div class="desktop-pair-code font-mono">{{ phonePairResult.shortCode }}</div>
                <div class="desktop-pair-countdown">
                  {{ phonePairRemaining > 0 ? t('settingsPage.phonePairExpires', { time: formatCountdown(phonePairRemaining) }) : t('settingsPage.phonePairExpired') }}
                </div>
                <div v-if="phonePairResult.pairUrl" class="desktop-pair-url font-mono">
                  {{ phonePairResult.pairUrl }}
                </div>
                <div class="desktop-pair-actions">
                  <button
                    type="button"
                    class="settings-btn"
                    :disabled="!phonePairResult.shortCode"
                    @click="copyPhonePairCode"
                  >
                    {{ t('settingsPage.phonePairCopyCode') }}
                  </button>
                  <button
                    v-if="phonePairResult.pairUrl"
                    type="button"
                    class="settings-btn"
                    @click="copyPhonePairUrl"
                  >
                    {{ t('settingsPage.phonePairCopyUrl') }}
                  </button>
                </div>
              </div>
            </div>
          </div>

          <!-- Unpaired Web Browser Fallback -->
          <div v-else class="settings-card">
            <AgentPairCard
              :modal-mode="false"
              @paired="onPairedSuccess"
            />
          </div>
        </section>

        <!-- 4. Workspace -->
        <section v-else-if="activeTab === 'workspace'" class="settings-panel">
          <template v-if="agentAuth.authenticated">
            <DeviceConfigModal
              v-if="agentAuth.ownedDevices.length > 0"
              :embedded="true"
              section="workspace"
              :device-id="selectedOwnedDeviceId"
              :devices="agentAuth.ownedDevices"
              :engines="engineOptions"
            />
            <div v-else class="settings-empty-card">
              <p>{{ t('settingsPage.ownerOnlyHint') }}</p>
            </div>
          </template>
          <div v-else class="settings-empty-card">
            <p>{{ t('settingsPage.notPairedHint') }}</p>
            <button type="button" class="settings-btn is-primary" @click="selectTab('pairing')">
              {{ t('settingsPage.goPair') }}
            </button>
          </div>
        </section>

        <!-- 5. Server (Desktop Connection + Remote Server Admin) -->
        <section v-else-if="activeTab === 'server' && showServerTab" class="settings-panel">
          <div v-if="isDesktopApp" class="settings-card">
            <div class="settings-card-head">
              <div class="settings-card-head-row">
                <div>
                  <h2 class="settings-card-title">{{ t('settingsPage.serverTitle') }}</h2>
                  <p class="settings-card-desc">{{ t('settingsPage.serverDesc') }}</p>
                </div>
                <span class="settings-mode-pill" :class="desktopState?.mode === 'remote' ? 'is-remote' : 'is-local'">
                  {{ desktopState?.mode === 'remote' ? t('settingsPage.modeRemote') : t('settingsPage.modeLocal') }}
                </span>
              </div>
            </div>

            <form class="server-form" @submit.prevent="handleSaveDesktopServer">
              <div class="server-field">
                <label class="server-label" for="desktop-server-url">{{ t('settingsPage.serverUrlLabel') }}</label>
                <input
                  id="desktop-server-url"
                  v-model="serverUrlInput"
                  type="text"
                  class="server-input font-mono"
                  :placeholder="t('settingsPage.serverUrlPlaceholder')"
                  autocomplete="off"
                  spellcheck="false"
                  :disabled="serverSaving"
                  @input="serverError = ''; serverSuccess = ''"
                />
              </div>

              <label v-if="isRemoteHttpInput" class="server-checkbox-row">
                <input
                  v-model="allowInsecureHttpInput"
                  type="checkbox"
                  :disabled="serverSaving"
                  @change="serverError = ''"
                />
                <span>{{ t('settingsPage.allowInsecureHttpLabel') }}</span>
              </label>
              <p v-if="isRemoteHttpInput && allowInsecureHttpInput" class="settings-alert is-warn">
                {{ t('settingsPage.allowInsecureHttpWarn') }}
              </p>

              <div class="server-field">
                <label class="server-label" for="desktop-enroll-token">{{ t('settingsPage.enrollTokenLabel') }}</label>
                <input
                  id="desktop-enroll-token"
                  v-model="enrollTokenInput"
                  type="text"
                  class="server-input font-mono"
                  :placeholder="t('settingsPage.enrollTokenPlaceholder')"
                  autocomplete="off"
                  spellcheck="false"
                  :disabled="serverSaving"
                />
              </div>

              <p v-if="serverError" role="alert" class="settings-alert is-error">{{ serverError }}</p>
              <p v-if="serverSuccess" role="status" class="settings-alert is-ok">{{ serverSuccess }}</p>

              <div class="server-form-actions">
                <button
                  v-if="desktopState?.mode === 'remote'"
                  type="button"
                  class="settings-btn"
                  :disabled="serverSaving"
                  @click="handleSwitchToLocal"
                >
                  {{ t('settingsPage.serverSwitchLocal') }}
                </button>
                <button
                  type="submit"
                  class="settings-btn is-primary"
                  :disabled="serverSaving || serverUrlInput.trim().length === 0"
                >
                  {{ serverSaving ? t('settingsPage.serverProbing') : t('settingsPage.serverProbeSave') }}
                </button>
              </div>
            </form>
          </div>

          <div v-if="isDesktopApp && desktopState?.mode !== 'remote'" class="settings-card">
            <div class="settings-card-head">
              <h2 class="settings-card-title">{{ t('settingsPage.tunnelTitle') }}</h2>
              <p class="settings-card-desc">{{ t('settingsPage.tunnelDesc') }}</p>
            </div>

            <form class="server-form" @submit.prevent="handleSaveTunnelConfig">
              <div class="settings-segmented" role="group" :aria-label="t('settingsPage.tunnelTitle')">
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': tunnelModeInput === '' }"
                  @click="tunnelModeInput = ''; tunnelError = ''; tunnelSuccess = ''"
                >
                  {{ t('settingsPage.tunnelModeOff') }}
                </button>
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': tunnelModeInput === 'tailscale' }"
                  @click="tunnelModeInput = 'tailscale'; tunnelError = ''; tunnelSuccess = ''"
                >
                  {{ t('settingsPage.tunnelModeTailscale') }}
                </button>
                <button
                  type="button"
                  class="settings-seg-btn"
                  :class="{ 'is-active': tunnelModeInput === 'cloudflared' }"
                  @click="tunnelModeInput = 'cloudflared'; tunnelError = ''; tunnelSuccess = ''"
                >
                  {{ t('settingsPage.tunnelModeCloudflared') }}
                </button>
              </div>

              <p v-if="tunnelModeInput === 'tailscale'" class="settings-card-desc">
                {{ t('settingsPage.tunnelTailscaleHint') }}
              </p>

              <template v-else-if="tunnelModeInput === 'cloudflared'">
                <div class="settings-segmented" role="group" :aria-label="t('settingsPage.tunnelCfSubmodeAria')">
                  <button
                    type="button"
                    class="settings-seg-btn"
                    :class="{ 'is-active': cfAuthMode === 'quick' }"
                    @click="cfAuthMode = 'quick'; tunnelError = ''; tunnelSuccess = ''"
                  >
                    {{ t('settingsPage.tunnelCfSubmodeQuick') }}
                  </button>
                  <button
                    type="button"
                    class="settings-seg-btn"
                    :class="{ 'is-active': cfAuthMode === 'named' }"
                    @click="cfAuthMode = 'named'; tunnelError = ''; tunnelSuccess = ''"
                  >
                    {{ t('settingsPage.tunnelCfSubmodeNamed') }}
                  </button>
                  <button
                    type="button"
                    class="settings-seg-btn"
                    :class="{ 'is-active': cfAuthMode === 'token' }"
                    @click="cfAuthMode = 'token'; tunnelError = ''; tunnelSuccess = ''"
                  >
                    {{ t('settingsPage.tunnelCfSubmodeToken') }}
                  </button>
                </div>

                <p v-if="cfAuthMode === 'quick'" class="settings-card-desc">
                  {{ t('settingsPage.tunnelCfQuickHint') }}
                </p>

                <template v-else-if="cfAuthMode === 'named'">
                  <p class="settings-card-desc">
                    {{ t('settingsPage.tunnelCfNamedHint') }}
                  </p>
                  <div class="server-field">
                    <label class="server-label" for="desktop-cf-tunnel-name">{{ t('settingsPage.tunnelCfNameLabel') }}</label>
                    <input
                      id="desktop-cf-tunnel-name"
                      v-model="cloudflaredTunnelInput"
                      type="text"
                      class="server-input font-mono"
                      :placeholder="t('settingsPage.tunnelCfNamePlaceholder')"
                      autocomplete="off"
                      spellcheck="false"
                      :disabled="tunnelSaving"
                    />
                  </div>
                  <div class="server-field">
                    <label class="server-label" for="desktop-tunnel-public-url">{{ t('settingsPage.tunnelPublicUrlRequiredLabel') }}</label>
                    <input
                      id="desktop-tunnel-public-url"
                      v-model="tunnelPublicUrlInput"
                      type="text"
                      class="server-input font-mono"
                      :placeholder="t('settingsPage.tunnelPublicUrlPlaceholder')"
                      autocomplete="off"
                      spellcheck="false"
                      :disabled="tunnelSaving"
                    />
                  </div>
                </template>

                <template v-else>
                  <p class="settings-card-desc">
                    {{ t('settingsPage.tunnelCfTokenHint') }}
                  </p>
                  <div class="server-field">
                    <label class="server-label" for="desktop-cf-token">{{ t('settingsPage.tunnelCfTokenLabel') }}</label>
                    <input
                      id="desktop-cf-token"
                      v-model="cloudflaredTokenInput"
                      type="password"
                      class="server-input font-mono"
                      :placeholder="t('settingsPage.tunnelCfTokenPlaceholder')"
                      autocomplete="off"
                      spellcheck="false"
                      :disabled="tunnelSaving"
                    />
                  </div>
                  <div class="server-field">
                    <label class="server-label" for="desktop-tunnel-public-url">{{ t('settingsPage.tunnelPublicUrlLabel') }}</label>
                    <input
                      id="desktop-tunnel-public-url"
                      v-model="tunnelPublicUrlInput"
                      type="text"
                      class="server-input font-mono"
                      :placeholder="t('settingsPage.tunnelPublicUrlPlaceholder')"
                      autocomplete="off"
                      spellcheck="false"
                      :disabled="tunnelSaving"
                    />
                  </div>
                </template>
              </template>

              <p v-if="tunnelError" role="alert" class="settings-alert is-error">{{ tunnelError }}</p>
              <p v-if="tunnelSuccess" role="status" class="settings-alert is-ok">{{ tunnelSuccess }}</p>

              <div class="server-form-actions">
                <button
                  type="submit"
                  class="settings-btn is-primary"
                  :disabled="tunnelSaving"
                >
                  {{ tunnelSaving ? t('settingsPage.tunnelSaving') : t('settingsPage.tunnelSaveBtn') }}
                </button>
              </div>
            </form>
          </div>

        </section>

        <!-- 6. Notifications -->
        <section v-else-if="activeTab === 'notifications'" class="settings-panel">
          <template v-if="agentAuth.authenticated">
            <NotificationCenterDrawer
              :embedded="true"
              :tasks="recentTasks"
              @open-task="openTaskFromSettings"
            >
              <template #after-push>
                <DeviceConfigModal
                  v-if="agentAuth.ownedDevices.length > 0"
                  :embedded="true"
                  section="webhooks"
                  :device-id="selectedOwnedDeviceId"
                  :devices="agentAuth.ownedDevices"
                  :engines="engineOptions"
                />
              </template>
            </NotificationCenterDrawer>
          </template>
          <div v-else class="settings-empty-card">
            <p>{{ t('settingsPage.notPairedHint') }}</p>
            <button type="button" class="settings-btn is-primary" @click="selectTab('pairing')">
              {{ t('settingsPage.goPair') }}
            </button>
          </div>
        </section>

        <!-- 7. Usage -->
        <section v-else-if="activeTab === 'usage'" class="settings-panel">
          <template v-if="agentAuth.authenticated">
            <div v-if="agentAuth.devices.length > 1" class="settings-device-bar">
              <label class="settings-device-label" for="usage-device-select">{{ t('settingsPage.deviceSelectLabel') }}</label>
              <select
                id="usage-device-select"
                v-model="diagDeviceId"
                class="settings-device-select"
              >
                <option
                  v-for="dev in agentAuth.devices"
                  :key="dev.deviceId"
                  :value="dev.deviceId"
                >
                  {{ deviceDisplayName(dev) }} ({{ dev.online ? t('common.online') : t('common.offline') }})
                </option>
              </select>
            </div>
            <DeviceDoctorDrawer
              :embedded="true"
              mode="usage"
              :device="diagDevice"
            />
          </template>
          <div v-else class="settings-empty-card">
            <p>{{ t('settingsPage.notPairedHint') }}</p>
            <button type="button" class="settings-btn is-primary" @click="selectTab('pairing')">
              {{ t('settingsPage.goPair') }}
            </button>
          </div>
        </section>

        <!-- 8. Diagnostics -->
        <section v-else-if="activeTab === 'diagnostics'" class="settings-panel">
          <template v-if="agentAuth.authenticated">
            <div v-if="agentAuth.devices.length > 1" class="settings-device-bar">
              <label class="settings-device-label" for="diag-device-select">{{ t('settingsPage.deviceSelectLabel') }}</label>
              <select
                id="diag-device-select"
                v-model="diagDeviceId"
                class="settings-device-select"
              >
                <option
                  v-for="dev in agentAuth.devices"
                  :key="dev.deviceId"
                  :value="dev.deviceId"
                >
                  {{ deviceDisplayName(dev) }} ({{ dev.online ? t('common.online') : t('common.offline') }})
                </option>
              </select>
            </div>
            <DeviceDoctorDrawer
              :embedded="true"
              mode="diagnostics"
              :device="diagDevice"
            />
          </template>
          <div v-else class="settings-empty-card">
            <p>{{ t('settingsPage.notPairedHint') }}</p>
            <button type="button" class="settings-btn is-primary" @click="selectTab('pairing')">
              {{ t('settingsPage.goPair') }}
            </button>
          </div>
        </section>
      </main>
    </div>

    <!-- Bind Code / Pair Modal -->
    <transition name="sheet-fade">
      <div v-if="showPairModal" class="platform-sheet-mask" style="align-items:center;justify-content:center;padding:16px;" @click="showPairModal = false">
        <div style="width:100%;max-width:440px;" @click.stop>
          <AgentPairCard
            :modal-mode="true"
            @paired="onPairedSuccess"
            @close="showPairModal = false"
          />
        </div>
      </div>
    </transition>
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  getAgentEngines,
  getAgentProjects,
  getAgentTasks,
  startAgentPairSync,
  type AgentTask,
  type EngineInfo,
} from '@agent/api/agent'
import { deviceDisplayName, useAgentAuthStore } from '@agent/stores/agentAuth'
import { agentTheme, toggleAgentTheme } from '@agent/theme'
import { locale, setLocale, t, type AirhelmLocale } from '@agent/i18n'
import { toast } from '@agent/utils/toast'
import '@agent/views/TasksView.css'

const DeviceManagerSheet = defineAsyncComponent(() => import('@agent/components/tasks/DeviceManagerSheet.vue'))
const DeviceConfigModal = defineAsyncComponent(() => import('@agent/components/tasks/DeviceConfigModal.vue'))
const NotificationCenterDrawer = defineAsyncComponent(() => import('@agent/components/tasks/NotificationCenterDrawer.vue'))
const DeviceDoctorDrawer = defineAsyncComponent(() => import('@agent/components/tasks/DeviceDoctorDrawer.vue'))
const AgentPairCard = defineAsyncComponent(() => import('@agent/components/common/AgentPairCard.vue'))

type SettingsTab = 'general' | 'devices' | 'pairing' | 'workspace' | 'server' | 'notifications' | 'usage' | 'diagnostics'
const VALID_TABS: SettingsTab[] = ['general', 'devices', 'pairing', 'workspace', 'server', 'notifications', 'usage', 'diagnostics']

interface DesktopState {
  mode: 'local' | 'remote'
  serverUrl: string
  tunnelMode?: string
  cloudflaredToken?: string
  cloudflaredTunnel?: string
  publicUrl?: string
  mobileUrl?: string
  tunnelNote?: string
  allowInsecureHttp?: boolean
  version: string
  platform?: string
}

interface DesktopPairResult {
  ok: boolean
  error?: string
  shortCode?: string
  pairUrl?: string
  qrDataUrl?: string
  hostname?: string
  expiresIn?: number
}

interface DesktopServerResult {
  ok: boolean
  error?: string
  mode?: 'local' | 'remote'
  serverUrl?: string
}

interface DesktopTunnelResult {
  ok: boolean
  error?: string
  tunnelMode?: string
  mobileUrl?: string
  tunnelNote?: string
}

interface AirhelmDesktopBridge {
  getState: () => Promise<DesktopState>
  probeAndSaveServer: (serverUrl: string, enrollToken: string, redirectPath?: string, allowInsecureHttp?: boolean) => Promise<DesktopServerResult>
  saveTunnelConfig?: (tunnelMode: string, cloudflaredToken: string, publicUrl: string, cloudflaredTunnel?: string) => Promise<DesktopTunnelResult>
  requestPairCode: () => Promise<DesktopPairResult>
  syncLocale?: (lang: string) => void
}

function getDesktopBridge(): AirhelmDesktopBridge | null {
  if (typeof window === 'undefined') return null
  const bridge = (window as any).airhelmDesktop
  if (bridge && typeof bridge.getState === 'function') {
    return bridge as AirhelmDesktopBridge
  }
  return null
}

const route = useRoute()
const router = useRouter()
const agentAuth = useAgentAuthStore()

function normalizeTab(raw: unknown): SettingsTab {
  const s = String(raw || '').toLowerCase() as SettingsTab
  return VALID_TABS.includes(s) ? s : 'general'
}

const activeTab = ref<SettingsTab>(normalizeTab(route.query.tab))

watch(
  () => route.query.tab,
  (next) => {
    activeTab.value = normalizeTab(next)
  }
)

function selectTab(tab: SettingsTab) {
  if (activeTab.value === tab) return
  activeTab.value = tab
  void router.replace({ path: '/settings', query: tab === 'general' ? {} : { tab } })
}

function goBack() {
  void router.push('/')
}

const navItems = computed(() => {
  const items: Array<{ key: SettingsTab; icon: string; label: string; badge: boolean }> = [
    { key: 'general', icon: '⚙️', label: t('settingsPage.tabGeneral'), badge: false },
    {
      key: 'devices',
      icon: '💻',
      label: t('settingsPage.tabDevices'),
      badge: agentAuth.devices.some((d) => d.updateAvailable),
    },
    { key: 'pairing', icon: '📱', label: t('settingsPage.tabPairing'), badge: false },
    { key: 'workspace', icon: '📁', label: t('settingsPage.tabWorkspace'), badge: false },
  ]
  if (showServerTab.value) {
    items.push({ key: 'server', icon: '☁️', label: t('settingsPage.tabServer'), badge: false })
  }
  items.push(
    { key: 'notifications', icon: '🔔', label: t('settingsPage.tabNotifications'), badge: false },
    { key: 'usage', icon: '📊', label: t('settingsPage.tabUsage'), badge: false },
    { key: 'diagnostics', icon: '🩺', label: t('settingsPage.tabDiagnostics'), badge: false },
  )
  return items
})

function setTheme(target: 'light' | 'dark') {
  if (agentTheme.value !== target) {
    toggleAgentTheme()
  }
}

function chooseLocale(next: AirhelmLocale) {
  setLocale(next)
  getDesktopBridge()?.syncLocale?.(next)
}

const currentOrigin = computed(() => (typeof window !== 'undefined' ? window.location.origin : ''))
const githubIssuesUrl = 'https' + '://github' + '.com/pandanrain/airhelm/issues'

declare const __AIRHELM_VERSION__: string | undefined
const buildAppVersion = typeof __AIRHELM_VERSION__ !== 'undefined' && __AIRHELM_VERSION__ ? __AIRHELM_VERSION__ : 'dev'

function normalizeDisplayVersion(raw?: string): string {
  const s = (raw || '').trim()
  if (!s || s === 'dev' || s === 'pro-dev') return ''
  if (/^\d+\.\d+/.test(s)) return `v${s}`
  return s
}

// Desktop App bridge state
const isDesktopApp = ref(Boolean(getDesktopBridge()))
const desktopState = ref<DesktopState | null>(null)
const desktopVersion = computed(() => desktopState.value?.version || '')
const serverRuntimeVersion = ref('')
const displayVersion = computed(() => {
  const localVer = normalizeDisplayVersion(desktopVersion.value)
  const remoteVer = normalizeDisplayVersion(serverRuntimeVersion.value) || normalizeDisplayVersion(buildAppVersion)
  if (isDesktopApp.value && localVer) {
    if (desktopState.value?.mode === 'remote' && remoteVer && remoteVer !== localVer) {
      return `${localVer} (Server ${remoteVer})`
    }
    return localVer
  }
  return remoteVer || buildAppVersion
})

async function loadServerVersion() {
  try {
    const resp = await fetch('/api/version', { credentials: 'same-origin' })
    if (!resp.ok) return
    const data = await resp.json()
    const ver = typeof data?.version === 'string' ? data.version.trim() : ''
    if (ver) serverRuntimeVersion.value = ver
  } catch {
    // ignore network errors and fall back to build version
  }
}
const showServerTab = computed(() => isDesktopApp.value)

const serverUrlInput = ref('')
const enrollTokenInput = ref('')
const allowInsecureHttpInput = ref(false)
const serverSaving = ref(false)
const serverError = ref('')
const serverSuccess = ref('')

const tunnelModeInput = ref<'' | 'tailscale' | 'cloudflared'>('')
const cfAuthMode = ref<'quick' | 'named' | 'token'>('quick')
const cloudflaredTokenInput = ref('')
const cloudflaredTunnelInput = ref('')
const tunnelPublicUrlInput = ref('')
const tunnelSaving = ref(false)
const tunnelError = ref('')
const tunnelSuccess = ref('')

function isNonLoopbackHttp(raw: string): boolean {
  const s = raw.trim().toLowerCase()
  if (!s.startsWith('http' + '://')) return false
  try {
    const h = new URL(s).hostname.toLowerCase()
    return h !== 'localhost' && h !== '127.0.0.1' && h !== '::1'
  } catch {
    return false
  }
}

const isRemoteHttpInput = computed(() => isNonLoopbackHttp(serverUrlInput.value))

// Desktop phone pairing state
const phonePairLoading = ref(false)
const phonePairError = ref('')
const phonePairResult = ref<DesktopPairResult | null>(null)
const phonePairRemaining = ref(0)
let phonePairTimer: number | null = null

function clearPhonePairTimer() {
  if (phonePairTimer !== null) {
    window.clearInterval(phonePairTimer)
    phonePairTimer = null
  }
}

function formatCountdown(sec: number): string {
  const m = Math.floor(sec / 60)
  const s = sec % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}

async function loadDesktopState() {
  const bridge = getDesktopBridge()
  isDesktopApp.value = Boolean(bridge)
  if (!bridge) return
  try {
    const st = await bridge.getState()
    desktopState.value = st
    serverUrlInput.value = st.serverUrl || ''
    allowInsecureHttpInput.value = Boolean(st.allowInsecureHttp)
    const tm = String(st.tunnelMode || '').toLowerCase()
    tunnelModeInput.value = tm === 'tailscale' || tm === 'cloudflared' ? tm : ''
    cloudflaredTokenInput.value = st.cloudflaredToken || ''
    cloudflaredTunnelInput.value = st.cloudflaredTunnel || ''
    tunnelPublicUrlInput.value = st.publicUrl || ''
    if (st.cloudflaredToken) {
      cfAuthMode.value = 'token'
    } else if (st.cloudflaredTunnel) {
      cfAuthMode.value = 'named'
    } else {
      cfAuthMode.value = 'quick'
    }
    if (st.tunnelNote && tm) {
      tunnelError.value = t('settingsPage.tunnelStartFailed', { err: st.tunnelNote })
      tunnelSuccess.value = ''
    } else if (st.mobileUrl && tm && !tunnelError.value) {
      tunnelSuccess.value = t('settingsPage.tunnelSavedWithUrl', { url: st.mobileUrl })
    }
  } catch {
    // ignore
  }
}

async function requestPhonePairCode() {
  if (phonePairLoading.value) return
  phonePairLoading.value = true
  phonePairError.value = ''
  clearPhonePairTimer()
  try {
    const bridge = getDesktopBridge()
    let res: DesktopPairResult
    if (bridge) {
      res = await bridge.requestPairCode()
      if (!res?.ok) {
        phonePairError.value = res?.error || t('settingsPage.phonePairFailed')
        return
      }
    } else {
      const syncRes = await startAgentPairSync()
      res = {
        ok: true,
        shortCode: syncRes.shortCode,
        pairUrl: syncRes.syncUrl,
        qrDataUrl: syncRes.qrDataUrl,
        expiresIn: syncRes.expiresSec || 180,
      }
    }
    phonePairResult.value = res
    phonePairRemaining.value = Number(res.expiresIn) > 0 ? Number(res.expiresIn) : 180
    phonePairTimer = window.setInterval(() => {
      if (phonePairRemaining.value > 0) {
        phonePairRemaining.value -= 1
      } else {
        clearPhonePairTimer()
      }
    }, 1000)
  } catch (err: any) {
    phonePairError.value = err?.message || t('settingsPage.phonePairFailed')
  } finally {
    phonePairLoading.value = false
  }
}

function copyPhonePairCode() {
  const code = phonePairResult.value?.shortCode
  if (!code) return
  navigator.clipboard?.writeText(code).then(() => {
    toast.success(t('settingsPage.phonePairCodeCopied'))
  }).catch(() => {
    toast.error(t('common.copyFailed'))
  })
}

function copyPhonePairUrl() {
  const url = phonePairResult.value?.pairUrl
  if (!url) return
  navigator.clipboard?.writeText(url).then(() => {
    toast.success(t('settingsPage.phonePairUrlCopied'))
  }).catch(() => {
    toast.error(t('common.copyFailed'))
  })
}

function normalizeCfTokenInput(raw: string): string {
  let token = raw.trim().replace(/^["']|["']$/g, '').trim()
  const idx = token.indexOf('--token')
  if (idx >= 0) {
    const rest = token.slice(idx + '--token'.length).trim().replace(/^=\s*/, '')
    const first = rest.split(/\s+/)[0] || ''
    token = first.replace(/^["']|["']$/g, '')
  }
  return token
}

async function handleSaveTunnelConfig() {
  const bridge = getDesktopBridge()
  if (!bridge?.saveTunnelConfig || tunnelSaving.value) return
  tunnelError.value = ''
  tunnelSuccess.value = ''

  let normalizedToken = ''
  let normalizedTunnelName = ''
  let normalizedPublicUrl = ''
  if (tunnelModeInput.value === 'cloudflared') {
    if (cfAuthMode.value === 'token') {
      normalizedToken = normalizeCfTokenInput(cloudflaredTokenInput.value)
      if (!normalizedToken || !normalizedToken.startsWith('eyJ') || /\s/.test(normalizedToken) || normalizedToken.length < 80) {
        tunnelError.value = t('settingsPage.tunnelCfTokenInvalid')
        return
      }
      cloudflaredTokenInput.value = normalizedToken
      normalizedPublicUrl = tunnelPublicUrlInput.value.trim()
      if (normalizedPublicUrl) {
        try {
          const u = new URL(normalizedPublicUrl)
          if (u.protocol !== 'https:' && u.protocol !== 'http:') {
            tunnelError.value = t('settingsPage.tunnelPublicUrlInvalid')
            return
          }
        } catch {
          tunnelError.value = t('settingsPage.tunnelPublicUrlInvalid')
          return
        }
      }
    } else if (cfAuthMode.value === 'named') {
      normalizedTunnelName = cloudflaredTunnelInput.value.trim()
      if (!normalizedTunnelName || /\s/.test(normalizedTunnelName)) {
        tunnelError.value = t('settingsPage.tunnelCfNameInvalid')
        return
      }
      cloudflaredTunnelInput.value = normalizedTunnelName
      normalizedPublicUrl = tunnelPublicUrlInput.value.trim()
      if (!normalizedPublicUrl) {
        tunnelError.value = t('settingsPage.tunnelPublicUrlRequired')
        return
      }
      try {
        const u = new URL(normalizedPublicUrl)
        if (u.protocol !== 'https:' && u.protocol !== 'http:') {
          tunnelError.value = t('settingsPage.tunnelPublicUrlInvalid')
          return
        }
      } catch {
        tunnelError.value = t('settingsPage.tunnelPublicUrlInvalid')
        return
      }
    }
  }

  tunnelSaving.value = true
  try {
    const res = await bridge.saveTunnelConfig(
      tunnelModeInput.value,
      normalizedToken,
      normalizedPublicUrl,
      normalizedTunnelName
    )
    if (!res?.ok) {
      tunnelError.value = t('settingsPage.tunnelSaveFailed', { err: res?.error || t('common.networkError') })
      return
    }
    if (res.tunnelNote && tunnelModeInput.value) {
      tunnelError.value = t('settingsPage.tunnelStartFailed', { err: res.tunnelNote })
      toast.error(tunnelError.value)
    } else if (res.mobileUrl && tunnelModeInput.value) {
      tunnelSuccess.value = t('settingsPage.tunnelSavedWithUrl', { url: res.mobileUrl })
      toast.success(tunnelSuccess.value)
    } else {
      tunnelSuccess.value = t('settingsPage.tunnelSaved')
      toast.success(tunnelSuccess.value)
    }
    await loadDesktopState()
  } catch (err: any) {
    tunnelError.value = t('settingsPage.tunnelSaveFailed', { err: err?.message || t('common.networkError') })
  } finally {
    tunnelSaving.value = false
  }
}

async function submitDesktopServer(url: string, token: string) {
  const bridge = getDesktopBridge()
  if (!bridge || serverSaving.value) return
  serverSaving.value = true
  serverError.value = ''
  serverSuccess.value = ''
  try {
    const res = await bridge.probeAndSaveServer(url.trim(), token.trim(), undefined, isNonLoopbackHttp(url) && allowInsecureHttpInput.value)
    if (!res?.ok) {
      serverError.value = t('settingsPage.serverProbeFailed', { err: res?.error || t('common.networkError') })
      return
    }
    const isRemote = Boolean(url.trim())
    serverSuccess.value = isRemote ? t('settingsPage.serverSavedRemote') : t('settingsPage.serverSavedLocal')
    toast.success(serverSuccess.value)
    await loadDesktopState()
  } catch (err: any) {
    serverError.value = t('settingsPage.serverProbeFailed', { err: err?.message || t('common.networkError') })
  } finally {
    serverSaving.value = false
  }
}

async function handleSaveDesktopServer() {
  const trimmed = serverUrlInput.value.trim()
  if (!trimmed) {
    serverSuccess.value = ''
    serverError.value = t('settingsPage.serverUrlRequired')
    return
  }
  await submitDesktopServer(trimmed, enrollTokenInput.value)
}

async function handleSwitchToLocal() {
  serverUrlInput.value = ''
  enrollTokenInput.value = ''
  await submitDesktopServer('', '')
}

// Console context data for embedded panels
const availableRepos = ref<string[]>([])
const engineOptions = ref<EngineInfo[]>([])
const availableEngines = computed(() => engineOptions.value.map((e) => e.value))
const recentTasks = ref<AgentTask[]>([])
const showPairModal = ref(false)
const diagDeviceId = ref('')

const selectedOwnedDeviceId = computed(() => {
  const sel = agentAuth.selectedDeviceId
  if (sel && agentAuth.isDeviceOwner(sel)) return sel
  return agentAuth.ownedDevices[0]?.deviceId || ''
})

const diagDevice = computed(() => {
  const id = diagDeviceId.value || agentAuth.selectedDeviceId
  return agentAuth.devices.find((d) => d.deviceId === id) || agentAuth.devices[0] || null
})

function handleSelectDevice(deviceId: string) {
  agentAuth.selectDevice(deviceId)
  diagDeviceId.value = deviceId
}

async function onPairedSuccess() {
  showPairModal.value = false
  await agentAuth.ensureSession(true)
  void loadAuxData()
}

function openTaskFromSettings(task: AgentTask) {
  if (!task?.id) return
  void router.push(`/tasks/${task.id}`)
}

async function loadAuxData() {
  if (!agentAuth.authenticated) return
  const devId = agentAuth.selectedDeviceId || undefined
  try {
    const [projRes, engRes] = await Promise.all([
      getAgentProjects().catch(() => null),
      getAgentEngines(false, undefined, devId).catch(() => null),
    ])
    if (Array.isArray(projRes?.projects)) {
      availableRepos.value = projRes.projects
    }
    if (Array.isArray(engRes?.engines)) {
      engineOptions.value = engRes.engines
    }
  } catch {
    // ignore
  }
}

async function loadRecentTasksForNotifications() {
  if (!agentAuth.authenticated) return
  try {
    const res = await getAgentTasks(false, agentAuth.selectedDeviceId || undefined)
    recentTasks.value = Array.isArray(res?.tasks) ? res.tasks : []
  } catch {
    // ignore
  }
}

watch(activeTab, (tab) => {
  if (tab === 'notifications' && recentTasks.value.length === 0) {
    void loadRecentTasksForNotifications()
  }
})

onMounted(async () => {
  void loadDesktopState()
  void loadServerVersion()
  if (!agentAuth.initialized) {
    await agentAuth.ensureSession()
  }
  diagDeviceId.value = agentAuth.selectedDeviceId || agentAuth.devices[0]?.deviceId || ''
  void loadAuxData()
  if (activeTab.value === 'notifications') {
    void loadRecentTasksForNotifications()
  }
})

onUnmounted(() => {
  clearPhonePairTimer()
})
</script>

<style scoped>
.settings-page {
  min-height: 100vh;
  min-height: 100dvh;
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
  display: flex;
  flex-direction: column;
  overflow-x: hidden;
}

.settings-topbar {
  position: sticky;
  top: 0;
  z-index: 30;
  background: var(--agent-surface, #ffffff);
  border-bottom: 1px solid var(--agent-border, #e5e7eb);
}

.settings-topbar-inner {
  max-width: 1040px;
  margin: 0 auto;
  height: 54px;
  padding: 0 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.settings-back-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 6px 10px 6px 6px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--agent-text-secondary, #475569);
  font-size: 13px;
  font-weight: 550;
  cursor: pointer;
}

.settings-back-btn:hover {
  background: var(--agent-soft, #f3f4f6);
  color: var(--agent-text, #111827);
}

.settings-topbar-title {
  margin: 0;
  font-size: 16px;
  font-weight: 700;
  letter-spacing: -0.02em;
}

.settings-topbar-spacer {
  width: 96px;
}

.settings-shell {
  width: 100%;
  max-width: 1040px;
  margin: 0 auto;
  padding: 20px 16px 40px;
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  gap: 20px;
  align-items: start;
  box-sizing: border-box;
}

.settings-nav {
  position: sticky;
  top: 74px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.settings-nav-btn {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 10px 12px;
  border: none;
  border-radius: 10px;
  background: transparent;
  color: var(--agent-text-secondary, #475569);
  font-size: 13.5px;
  font-weight: 550;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.settings-nav-btn:hover {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text, #111827);
}

.settings-nav-btn.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  font-weight: 650;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.08);
}

.settings-nav-icon {
  font-size: 15px;
  line-height: 1;
}

.settings-nav-badge {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #f59e0b;
  margin-left: auto;
}

.settings-nav-footer {
  margin-top: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--agent-border, #e5e7eb);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.settings-nav-link-item {
  text-decoration: none;
  box-sizing: border-box;
}

.settings-main {
  min-width: 0;
}

.settings-panel {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.settings-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 14px;
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.settings-card-head {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.settings-card-head-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.settings-card-title {
  margin: 0;
  font-size: 15.5px;
  font-weight: 650;
  color: var(--agent-text, #111827);
}

.settings-card-desc {
  margin: 4px 0 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--agent-text-muted, #6b7280);
}

.settings-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--agent-border, #f1f5f9);
}

.settings-row-label {
  font-size: 13.5px;
  font-weight: 550;
  color: var(--agent-text, #111827);
}

.settings-segmented {
  display: inline-flex;
  padding: 3px;
  border-radius: 10px;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
}

.settings-seg-btn {
  padding: 5px 12px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--agent-text-muted, #64748b);
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
}

.settings-seg-btn.is-active {
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.08);
}

.settings-meta-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.settings-meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
  padding-top: 8px;
  border-top: 1px solid var(--agent-border, #f1f5f9);
}

.settings-meta-row:first-child {
  padding-top: 0;
  border-top: none;
}

.settings-meta-key {
  color: var(--agent-text-muted, #6b7280);
}

.settings-meta-val {
  color: var(--agent-text, #111827);
  font-weight: 550;
  word-break: break-all;
  text-align: right;
}

.settings-card-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  flex-wrap: wrap;
  padding-top: 4px;
}

.settings-mode-pill {
  display: inline-flex;
  align-items: center;
  height: 24px;
  padding: 0 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
  white-space: nowrap;
}

.settings-mode-pill.is-local {
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #475569);
  border: 1px solid var(--agent-border, #e2e8f0);
}

.settings-mode-pill.is-remote {
  background: rgba(16, 185, 129, 0.12);
  color: var(--agent-green-text, #15803d);
  border: 1px solid rgba(16, 185, 129, 0.28);
}

.settings-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 34px;
  padding: 0 14px;
  border-radius: 9px;
  border: 1px solid var(--agent-border-strong, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text-secondary, #374151);
  font-size: 13px;
  font-weight: 600;
  text-decoration: none;
  box-sizing: border-box;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, opacity 0.15s ease;
  -webkit-tap-highlight-color: transparent;
}

.settings-btn:not(.is-primary):hover:not(:disabled) {
  background: var(--agent-soft, #f3f4f6);
}

.settings-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.settings-btn.is-primary {
  border: none;
  background: #111827;
  color: #ffffff;
}

.settings-btn.is-primary:hover:not(:disabled) {
  background: #1f2937;
}

.settings-btn.is-primary:active:not(:disabled) {
  background: #0f172a;
}

:global([data-agent-theme='dark']) .settings-btn.is-primary {
  background: #f8fafc;
  color: #0f172a;
}

:global([data-agent-theme='dark']) .settings-btn.is-primary:hover:not(:disabled) {
  background: #e2e8f0;
}

.settings-alert {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.5;
  border-radius: 10px;
  padding: 9px 12px;
}

.settings-alert.is-error {
  color: var(--agent-red-text, #dc2626);
  background: rgba(239, 68, 68, 0.08);
  border: 1px solid rgba(239, 68, 68, 0.25);
}

.settings-alert.is-ok {
  color: var(--agent-green-text, #15803d);
  background: rgba(16, 185, 129, 0.1);
  border: 1px solid rgba(16, 185, 129, 0.28);
}

.settings-alert.is-warn {
  color: var(--agent-amber-text, #b45309);
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.28);
}

.server-checkbox-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  color: var(--agent-text-secondary, #374151);
  cursor: pointer;
}

.desktop-pair-panel {
  display: flex;
  align-items: center;
  gap: 20px;
  padding: 14px;
  border-radius: 12px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e5e7eb);
  flex-wrap: wrap;
}

.desktop-pair-qr {
  width: 152px;
  height: 152px;
  border-radius: 10px;
  background: #ffffff;
  padding: 8px;
  border: 1px solid var(--agent-border, #e5e7eb);
  object-fit: contain;
}

.desktop-pair-info {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 180px;
}

.desktop-pair-code {
  font-size: 26px;
  font-weight: 700;
  letter-spacing: 0.08em;
  color: var(--agent-text, #111827);
}

.desktop-pair-countdown {
  font-size: 12.5px;
  color: var(--agent-text-muted, #6b7280);
}

.desktop-pair-url {
  font-size: 12px;
  color: var(--agent-text-secondary, #475569);
  word-break: break-all;
  max-width: 360px;
}

.desktop-pair-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 2px;
}

.server-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.server-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.server-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #374151);
}

.server-input {
  height: 36px;
  padding: 0 11px;
  border-radius: 10px;
  border: 1px solid var(--agent-border-strong, #d1d5db);
  background: var(--agent-surface, #ffffff);
  color: var(--agent-text, #111827);
  font-size: 13px;
  outline: none;
  width: 100%;
  box-sizing: border-box;
}

.server-input:focus {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.14);
}

.server-form-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
}

.settings-empty-card {
  background: var(--agent-surface, #ffffff);
  border: 1px dashed var(--agent-border-strong, #cbd5e1);
  border-radius: 14px;
  padding: 32px 20px;
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  font-size: 13.5px;
  color: var(--agent-text-muted, #6b7280);
}

.settings-empty-card p {
  margin: 0;
}

.settings-device-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e5e7eb);
  border-radius: 12px;
  padding: 10px 14px;
}

.settings-device-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--agent-text-secondary, #374151);
}

.settings-device-select {
  height: 32px;
  padding: 0 10px;
  border-radius: 8px;
  border: 1px solid var(--agent-border-strong, #d1d5db);
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text, #111827);
  font-size: 12.5px;
  font-weight: 550;
}

.font-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

@media (max-width: 768px) {
  .settings-topbar-spacer {
    width: 32px;
  }
  .settings-shell {
    grid-template-columns: 1fr;
    padding: 12px 12px 32px;
    gap: 12px;
  }
  .settings-nav {
    position: static;
    flex-direction: row;
    overflow-x: auto;
    white-space: nowrap;
    scrollbar-width: none;
    padding-bottom: 2px;
  }
  .settings-nav-footer {
    display: none;
  }
  .settings-nav::-webkit-scrollbar {
    display: none;
  }
  .settings-nav-btn {
    width: auto;
    flex-shrink: 0;
    padding: 8px 12px;
    border: 1px solid var(--agent-border, #e5e7eb);
    background: var(--agent-surface, #ffffff);
  }
  .settings-nav-btn.is-active {
    border-color: var(--agent-text, #111827);
  }
  .settings-card {
    padding: 14px 14px;
  }
}
</style>
