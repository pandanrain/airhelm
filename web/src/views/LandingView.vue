<template>
  <div class="agent-view-container">
    <div class="agent-view-page">
      <!-- 待加入群聊提示条 -->
      <div v-if="pendingRoomJoin" class="pending-room-banner">
        <div class="pending-room-info">
          <span class="pending-room-icon">🎉</span>
          <span>你正在加入协作群聊（邀请码：<strong class="font-mono">{{ pendingRoomJoin }}</strong>），完成本机安装并配对后会自动跳转加入。</span>
        </div>
        <button type="button" class="btn-return-room" @click="returnToRoomJoin">
          返回群聊页 →
        </button>
      </div>

      <!-- 1. 顶部 Hero Banner -->
      <header class="agent-hero-banner">
        <div class="hero-top-badge">
          <span class="pulse-dot"></span>
          <span class="badge-text font-mono">AIRHELM · REMOTE AGENT CONTROL</span>
          <span class="badge-split">|</span>
          <span class="badge-accent">本地常驻守护 · Git Worktree 隔离 · 跨引擎协同调度</span>
        </div>

        <div class="hero-title-line">
          <h1 class="hero-title">
            <span class="hero-title-icon">🤖</span>
            <span>Airhelm · 本地编码智能体控制台</span>
          </h1>

          <div class="hero-actions">
            <button
              type="button"
              class="btn-hero-console"
              title="立即打开 Airhelm 控制台"
              @click="openConsole"
            >
              <span class="btn-icon">🚀</span>
              <span>进入控制台</span>
              <span class="btn-arrow font-mono">→</span>
            </button>
          </div>
        </div>

        <p class="hero-subtitle">
          随时随地通过 Web 与手机 PWA 遥控本机 Claude Code、Codex、Antigravity、DeepSeek 与 CodeBuddy；原生会话双向同步，独立 Git Worktree 隔离执行，多 Agent 互相协同审查。
        </p>

        <!-- 凭据状态与环境统计 -->
        <div class="hero-meta-bar">
          <!-- 节点状态 -->
          <div class="meta-pill" :class="{ 'is-verified': agentStatus.active }">
            <span class="meta-icon">{{ agentStatus.active ? '🟢' : '🔴' }}</span>
            <span class="meta-label">守护节点状态</span>
            <span class="meta-val font-mono">
              {{ agentStatus.active ? `在线 (${agentStatus.clientCount} 个客户端在线)` : '未检测到在线节点' }}
            </span>
          </div>

          <!-- 驱动引擎 -->
          <div class="meta-pill">
            <span class="meta-icon">🤖</span>
            <span class="meta-label">驱动引擎</span>
            <span class="meta-val font-mono">Claude Code · Codex · Antigravity · DeepSeek · CodeBuddy</span>
          </div>

          <!-- 代码隔离 -->
          <div class="meta-pill">
            <span class="meta-icon">🛡️</span>
            <span class="meta-label">沙箱机制</span>
            <span class="meta-val font-mono">Git Worktree 独立分支 (零污染)</span>
          </div>

          <!-- 手机端设备配对状态 -->
          <div class="meta-pill" :class="{ 'is-verified': agentAuth.authenticated }">
            <span class="meta-icon">{{ agentAuth.authenticated ? '📱' : '🔗' }}</span>
            <span class="meta-label">设备配对</span>
            <span v-if="agentAuth.authenticated" class="meta-val font-mono">
              已绑定 {{ agentAuth.devices.length }} 台设备 ({{ agentAuth.onlineDevices.length }} 在线)
            </span>
            <span v-else class="meta-val">独立扫码配对</span>
            <button
              type="button"
              class="btn-meta-auth"
              @click="openConsole"
            >
              {{ agentAuth.authenticated ? '进入控制台' : '去扫码绑定' }}
            </button>
          </div>

          <!-- 准入模式（invite 时提示） -->
          <div v-if="isInviteMode" class="meta-pill is-invite">
            <span class="meta-icon">🔐</span>
            <span class="meta-label">准入模式</span>
            <span class="meta-val font-mono">邀请制 (首次接入需 Enroll Token)</span>
          </div>
        </div>
      </header>

      <!-- 2. 一键极速终端安装命令卡片 -->
      <section class="agent-install-hero-card">
        <div class="terminal-window">
          <div class="terminal-header">
            <div class="terminal-dots">
              <span class="dot dot-red"></span>
              <span class="dot dot-yellow"></span>
              <span class="dot dot-green"></span>
            </div>
            <div class="terminal-title font-mono">bash — 终端一键快速拉起常驻守护 (macOS / Linux 全平台)</div>
            <div class="terminal-actions">
              <span v-if="isInviteMode" class="term-invite-badge">🔐 邀请制准入</span>
            </div>
          </div>

          <div class="terminal-body font-mono">
            <div v-if="isInviteMode" class="invite-token-bar">
              <div class="invite-token-notice">
                当前服务端已开启 <strong>邀请制准入（invite）</strong>，新设备首次接入需要管理员签发的一次性 Enroll Token：
              </div>
              <div class="invite-token-input-row">
                <input
                  v-model="enrollToken"
                  type="text"
                  class="invite-token-input font-mono"
                  placeholder="粘贴 Enroll Token（留空则启动时在终端交互提示输入）"
                  autocomplete="off"
                  spellcheck="false"
                />
                <button
                  v-if="enrollToken"
                  type="button"
                  class="btn-clear-token"
                  @click="enrollToken = ''"
                >
                  清空
                </button>
              </div>
            </div>
            <div class="terminal-line">
              <span class="term-prompt">$</span>
              <span class="term-command">{{ installCommand }}</span>
              <button
                type="button"
                class="btn-copy-term"
                :class="{ copied: hasCopiedInstall }"
                title="复制一键安装命令"
                @click="copyInstallCommand"
              >
                <span class="copy-icon">{{ hasCopiedInstall ? '✓' : '📋' }}</span>
                <span>{{ hasCopiedInstall ? '已复制' : '复制命令' }}</span>
              </button>
            </div>
            <div class="terminal-quick-hint">
              从当前服务下载 <code>airhelm</code> 并自动拉起常驻守护；{{ isInviteMode ? '若未提前填入 Enroll Token，脚本与 CLI 会在终端交互提示输入。' : '运行后终端会显示配对二维码与 8 位短码。' }}
            </div>
          </div>
        </div>

        <div class="install-features-row">
          <div class="install-feat-item">
            <span class="feat-icon">📥</span>
            <div class="feat-content">
              <div class="feat-name">免手动配置中继</div>
              <div class="feat-desc">通过受控网关自动接入云端通信通道，免去反向代理与复杂端口映射</div>
            </div>
          </div>

          <div class="install-feat-item">
            <span class="feat-icon">⚡</span>
            <div class="feat-content">
              <div class="feat-name">毫秒级常驻守护</div>
              <div class="feat-desc">单原生二进制轻量守护，支持开机自启，静默监听远程派单与任务通知</div>
            </div>
          </div>

          <div class="install-feat-item">
            <span class="feat-icon">🛡️</span>
            <div class="feat-content">
              <div class="feat-name">物理级代码安全隔离</div>
              <div class="feat-desc">编码任务在独立 Git Worktree 分支内执行，完全隔离开发人员本地未提交改动</div>
            </div>
          </div>
        </div>
      </section>

      <!-- 3. 四步极速上手指南 -->
      <section class="agent-steps-section">
        <div class="section-header-bar">
          <div class="section-title-wrap">
            <h2 class="section-main-title">四步极速上手与配置指南</h2>
            <p class="section-sub-title">在开发机的同一终端依次执行以下命令。</p>
          </div>
        </div>

        <div class="steps-grid">
          <!-- 步骤 1 -->
          <div class="step-card">
            <div class="step-header">
              <span class="step-num font-mono">01</span>
              <span class="step-badge">安装执行节点</span>
            </div>
            <h3 class="step-title">安装 airhelm</h3>
            <p class="step-desc">
              安装器会自动下载当前系统与架构对应的 <code>airhelm</code> 二进制并加入 PATH。
            </p>
            <div class="step-cmd-box font-mono" @click="copyText(installBinaryCommand, 'step1')">
              <span class="cmd-text">{{ installBinaryCommand }}</span>
              <button type="button" class="btn-step-copy">
                {{ copiedKey === 'step1' ? '已复制 ✓' : '复制' }}
              </button>
            </div>
          </div>

          <!-- 步骤 2 -->
          <div class="step-card">
            <div class="step-header">
              <span class="step-num font-mono">02</span>
              <span class="step-badge">扫码配对</span>
            </div>
            <h3 class="step-title">手机扫码或短码绑定设备</h3>
            <p class="step-desc">
              在手机上扫码，或打开当前控制台首页输入终端显示的 8 位短码。
            </p>
            <div class="step-cmd-box font-mono" @click="copyText(pairCommand, 'step2')">
              <span class="cmd-text">{{ pairCommand }}</span>
              <button type="button" class="btn-step-copy">
                {{ copiedKey === 'step2' ? '已复制 ✓' : '复制' }}
              </button>
            </div>
          </div>

          <!-- 步骤 3 -->
          <div class="step-card">
            <div class="step-header">
              <span class="step-num font-mono">03</span>
              <span class="step-badge">启动守护进程</span>
            </div>
            <h3 class="step-title">连接当前 Agent Server</h3>
            <p class="step-desc">
              配对完成后启动节点。已有守护进程会重启并连接刚配对的服务。
            </p>
            <div class="step-cmd-box font-mono" @click="copyText(startCommand, 'step3')">
              <span class="cmd-text">{{ startCommand }}</span>
              <button type="button" class="btn-step-copy">
                {{ copiedKey === 'step3' ? '已复制 ✓' : '复制' }}
              </button>
            </div>
          </div>

          <!-- 步骤 4 -->
          <div class="step-card">
            <div class="step-header">
              <span class="step-num font-mono">04</span>
              <span class="step-badge">检查状态</span>
            </div>
            <h3 class="step-title">检查节点运行状态</h3>
            <p class="step-desc">
              确认本地守护进程正在运行，并在控制台检查设备状态。
            </p>
            <div class="step-cmd-box font-mono" @click="copyText(statusCommand, 'step4')">
              <span class="cmd-text">{{ statusCommand }}</span>
              <button type="button" class="btn-step-copy">
                {{ copiedKey === 'step4' ? '已复制 ✓' : '复制' }}
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 4. 核心工作流与安全架构 -->
      <section class="agent-features-section">
        <div class="section-header-bar">
          <div class="section-title-wrap">
            <h2 class="section-main-title">核心工作流与安全架构</h2>
            <p class="section-sub-title">从任务派发、高危审批门控到隔离执行，全链路安全可控</p>
          </div>
        </div>

        <div class="features-grid">
          <div class="feature-card">
            <div class="feat-icon-box grad-blue">🌿</div>
            <h3 class="feat-card-title">Git Worktree 物理工作区隔离</h3>
            <p class="feat-card-desc">
              基于目标分支在本地工作区自动创建专属的 Git Worktree 任务沙箱，所有代码修改与测试验证均在独立分支中进行，彻底隔离开发人员本地未提交代码。
            </p>
            <div class="feat-tags font-mono">
              <span>#Worktree隔离</span>
              <span>#零代码污染</span>
              <span>#现场感知</span>
            </div>
          </div>

          <div class="feature-card">
            <div class="feat-icon-box grad-purple">🧩</div>
            <h3 class="feat-card-title">本地插件与外部引擎扩展体系</h3>
            <p class="feat-card-desc">
              通过本地数据源插件（~/.airhelm/plugins）与外部引擎插件（~/.airhelm/engines）自由接入 GitHub Issues/PRs 或自研工具，凭据全程不离开本机，插件 UI 运行在严格 CSP 隔离沙箱中。
            </p>
            <div class="feat-tags font-mono">
              <span>#本地数据源插件</span>
              <span>#CSP沙箱隔离</span>
              <span>#多引擎编排</span>
            </div>
          </div>

          <div class="feature-card">
            <div class="feat-icon-box grad-emerald">📱</div>
            <h3 class="feat-card-title">多端随身遥控与高危审批门控</h3>
            <p class="feat-card-desc">
              推理过程、执行日志与代码 Diff 通过中继实时推送至手机与 Web 端。支持 auto / ask / read-only 审批策略，在手机上随时审批写操作、追加指令或审查变更。
            </p>
            <div class="feat-tags font-mono">
              <span>#移动端PWA</span>
              <span>#实时SSE推流</span>
              <span>#高危审批门控</span>
            </div>
          </div>
        </div>
      </section>

      <!-- 5. 常用 CLI 指令速查表 -->
      <section class="agent-commands-section">
        <div class="section-header-bar">
          <div class="section-title-wrap">
            <h2 class="section-main-title">airhelm CLI 常用命令速查</h2>
            <p class="section-sub-title">可在开发机终端随时执行的 Agent 节点与环境管理命令</p>
          </div>
        </div>

        <div class="commands-table-card">
          <table class="commands-table font-mono">
            <thead>
              <tr>
                <th style="width: 280px;">命令</th>
                <th>功能说明</th>
                <th style="width: 110px; text-align: right;">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="cmd in quickCommands" :key="cmd.command">
                <td class="cmd-cell">
                  <code>{{ cmd.command }}</code>
                </td>
                <td class="desc-cell">{{ cmd.desc }}</td>
                <td class="action-cell">
                  <button
                    type="button"
                    class="btn-table-copy"
                    @click="copyText(cmd.command, cmd.command)"
                  >
                    {{ copiedKey === cmd.command ? '已复制 ✓' : '复制' }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- 6. 底部 CTA -->
      <section class="agent-cta-section">
        <div class="cta-inner">
          <div class="cta-content">
            <h2 class="cta-title">准备好随时随地遥控本地编码 Agent 了吗？</h2>
            <p class="cta-desc">
              本地守护节点启动后，点击下方按钮即可进入控制台，随时发起编码会话、审批执行与审查代码变更。
            </p>
          </div>
          <div class="cta-actions">
            <button
              type="button"
              class="btn-cta-launch"
              @click="openConsole"
            >
              <span class="btn-icon">🚀</span>
              <span>进入 Agent 排障控制台</span>
              <span class="btn-arrow font-mono">→</span>
            </button>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useAgentAuthStore } from '@agent/stores/agentAuth'
import { getAgentStatus, type AgentStatusResponse } from '@agent/api/agent'
import { buildBinaryOnlyInstallCommand, buildInstallCommand, buildPairCommand } from '@agent/utils/installCommand'
import { getPendingRoomJoin } from '@agent/utils/pendingRoomJoin'
import { toast } from '@agent/utils/toast'

const router = useRouter()
const agentAuth = useAgentAuthStore()

const hasCopiedInstall = ref(false)
const copiedKey = ref('')
const enrollToken = ref('')
const pendingRoomJoin = ref(getPendingRoomJoin())

const agentStatus = ref<AgentStatusResponse>({
  active: false,
  clientCount: 0,
  user: ''
})

const isInviteMode = computed(() => agentAuth.enrollMode === 'invite')
const installBinaryCommand = computed(() => buildBinaryOnlyInstallCommand())
const pairCommand = computed(() => buildPairCommand(undefined, enrollToken.value))
const startCommand = 'airhelm up -d'
const statusCommand = 'airhelm status'
const installCommand = computed(() =>
  buildInstallCommand({
    enrollToken: enrollToken.value,
    enrollMode: agentAuth.enrollMode,
    daemon: true
  })
)

const quickCommands = computed(() => [
  { command: pairCommand.value, desc: '生成配对二维码和 8 位短码' },
  { command: 'airhelm up -d', desc: '在后台启动常驻守护节点' },
  { command: statusCommand, desc: '查看节点运行状态和连接地址' },
  { command: 'airhelm doctor', desc: '全面体检本地引擎、Git 与凭据状态' },
  { command: 'airhelm update', desc: '从当前配对服务更新执行节点' },
  { command: 'airhelm down', desc: '停止后台守护节点' },
  { command: 'airhelm restart', desc: '重启守护节点' }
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
      toast.success('已复制到剪贴板')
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
    toast.success('已复制到剪贴板')
    setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 2000)
  } catch {
    toast.error('复制失败，请手动选取复制')
  } finally {
    document.body.removeChild(ta)
  }
}

function openConsole() {
  void router.push({ name: 'agent-tasks' })
}

async function fetchStatus() {
  try {
    const authed = await agentAuth.ensureSession()
    if (!authed) return
    const res = await getAgentStatus()
    if (res) {
      agentStatus.value = res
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
.agent-view-container {
  width: 100%;
  height: 100%;
  max-height: 100%;
  overflow-y: auto;
  overflow-x: hidden;
  box-sizing: border-box;
  background: var(--theme-canvas-bg, var(--agent-canvas, #f8fafc));
  scroll-behavior: smooth;
  -webkit-overflow-scrolling: touch;
}

.agent-view-page {
  max-width: 1200px;
  margin: 0 auto;
  padding: 32px 24px 80px 24px;
  display: flex;
  flex-direction: column;
  gap: 32px;
  box-sizing: border-box;
}

/* 1. Hero Banner */
.agent-hero-banner {
  background: linear-gradient(135deg, var(--agent-surface, #ffffff) 0%, var(--agent-canvas, #f8fafc) 100%);
  border: 1px solid var(--theme-header-border, var(--agent-border, #e2e8f0));
  border-radius: 18px;
  padding: 28px 32px;
  box-shadow: 0 4px 20px rgba(0, 0, 0, 0.03);
}

.hero-top-badge {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: var(--agent-soft, #f1f5f9);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 999px;
  padding: 4px 12px;
  font-size: 11.5px;
  color: var(--agent-text-secondary, #475569);
  margin-bottom: 16px;
}

.pulse-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #2563eb;
  box-shadow: 0 0 0 0 rgba(37, 99, 235, 0.6);
  animation: pulse-ring 2s infinite cubic-bezier(0.4, 0, 0.6, 1);
}

@keyframes pulse-ring {
  0% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(37, 99, 235, 0.5); }
  70% { transform: scale(1.05); box-shadow: 0 0 0 6px rgba(37, 99, 235, 0); }
  100% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(37, 99, 235, 0); }
}

.badge-split {
  opacity: 0.4;
}

.badge-accent {
  color: var(--agent-blue-text, #1e40af);
  font-weight: 600;
}

.hero-title-line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.hero-title {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 28px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: var(--agent-text, #0f172a);
  margin: 0;
}

.hero-title-icon {
  font-size: 30px;
}

.btn-hero-console {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: linear-gradient(135deg, #2563eb 0%, #1d4ed8 100%);
  color: #ffffff;
  border: none;
  border-radius: 10px;
  padding: 9px 18px;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.25);
  transition: all 0.2s cubic-bezier(0.16, 1, 0.3, 1);
}

.btn-hero-console:hover {
  background: linear-gradient(135deg, #1d4ed8 0%, #1e40af 100%);
  transform: translateY(-1px);
  box-shadow: 0 4px 12px rgba(37, 99, 235, 0.35);
}

.btn-hero-console:active {
  transform: translateY(0);
}

.hero-subtitle {
  font-size: 15px;
  line-height: 1.6;
  color: var(--agent-text-secondary, #475569);
  max-width: 920px;
  margin: 0 0 20px 0;
}

.hero-meta-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.meta-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 8px;
  font-size: 13px;
  color: var(--agent-text-secondary, #334155);
  box-shadow: 0 1px 2px rgba(0, 0, 0, 0.03);
}

.meta-pill.is-verified {
  border-color: var(--agent-green-border, #86efac);
  background: var(--agent-green-surface, #f0fdf4);
  color: var(--agent-green-text, #166534);
}

.meta-val {
  font-weight: 600;
  color: var(--agent-text, #0f172a);
}

.meta-pill.is-verified .meta-val {
  color: var(--agent-green-text, #15803d);
}

.btn-meta-auth {
  border: none;
  background: #2563eb;
  color: #ffffff;
  padding: 2px 8px;
  border-radius: 4px;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  transition: background 0.15s;
}

.btn-meta-auth:hover {
  background: #1d4ed8;
}

/* 2. 一键极速终端安装命令卡片 */
.agent-install-hero-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 14px;
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.04);
  overflow: hidden;
}

.terminal-window {
  background: #0f172a;
  color: #f8fafc;
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  background: #1e293b;
  border-bottom: 1px solid #334155;
}

.terminal-dots {
  display: flex;
  gap: 6px;
}

.dot {
  width: 11px;
  height: 11px;
  border-radius: 50%;
}

.dot-red { background: #ef4444; }
.dot-yellow { background: #f59e0b; }
.dot-green { background: #10b981; }

.terminal-title {
  font-size: 12px;
  color: var(--agent-text-quiet, #94a3b8);
}

.terminal-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}

.toggle-token-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #cbd5e1;
  cursor: pointer;
}

.toggle-token-checkbox {
  cursor: pointer;
  accent-color: #3b82f6;
}

.terminal-body {
  padding: 16px 20px;
}

.terminal-line {
  display: flex;
  align-items: center;
  gap: 12px;
  background: #1e293b;
  border: 1px solid #334155;
  border-radius: 8px;
  padding: 10px 14px;
}

.term-prompt {
  color: #10b981;
  font-weight: 700;
  user-select: none;
}

.term-command {
  flex: 1;
  color: #38bdf8;
  font-size: 13px;
  word-break: break-all;
}

.btn-copy-term {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: #334155;
  color: #f8fafc;
  border: 1px solid #475569;
  border-radius: 6px;
  padding: 5px 12px;
  font-size: 12px;
  cursor: pointer;
  transition: all 0.15s ease;
  white-space: nowrap;
}

.btn-copy-term:hover {
  background: #475569;
}

.btn-copy-term.copied {
  background: #059669;
  border-color: #10b981;
}

.terminal-quick-hint {
  margin-top: 10px;
  font-size: 12px;
  color: var(--agent-text-quiet, #94a3b8);
}

.terminal-quick-hint code {
  color: #38bdf8;
  background: rgba(255, 255, 255, 0.1);
  padding: 1px 5px;
  border-radius: 4px;
}

.install-features-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 16px;
  padding: 20px 24px;
  background: var(--agent-canvas, #fafafa);
}

.install-feat-item {
  display: flex;
  gap: 12px;
}

.feat-icon {
  font-size: 20px;
  line-height: 1;
}

.feat-name {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--agent-text, #1e293b);
  margin-bottom: 3px;
}

.feat-desc {
  font-size: 12.5px;
  color: var(--agent-text-muted, #64748b);
  line-height: 1.45;
}

/* 3. 四步极速上手指南 */
.section-header-bar {
  margin-bottom: 16px;
}

.section-main-title {
  font-size: 20px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
  margin: 0 0 4px 0;
}

.section-sub-title {
  font-size: 13.5px;
  color: var(--agent-text-muted, #64748b);
  margin: 0;
}

.steps-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 18px;
}

.step-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 12px;
  padding: 20px;
  display: flex;
  flex-direction: column;
  transition: all 0.2s ease;
}

.step-card:hover {
  border-color: var(--agent-border-strong, #cbd5e1);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.04);
  transform: translateY(-1px);
}

.step-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.step-num {
  font-size: 20px;
  font-weight: 800;
  color: var(--agent-blue-text, #2563eb);
  line-height: 1;
}

.step-badge {
  font-size: 11px;
  padding: 2px 7px;
  border-radius: 999px;
  background: var(--agent-blue-surface, #eff6ff);
  color: var(--agent-blue-text, #1d4ed8);
  font-weight: 600;
}

.step-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--agent-text, #0f172a);
  margin: 0 0 8px 0;
}

.step-desc {
  font-size: 12.5px;
  color: var(--agent-text-muted, #64748b);
  line-height: 1.5;
  margin: 0 0 14px 0;
  flex: 1;
}

.step-cmd-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  background: var(--agent-canvas, #f8fafc);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 7px;
  padding: 6px 10px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.step-cmd-box:hover {
  background: var(--agent-soft, #f1f5f9);
  border-color: var(--agent-border-strong, #cbd5e1);
}

.cmd-text {
  font-size: 11.5px;
  color: var(--agent-text, #1e293b);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.btn-step-copy {
  border: none;
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-text-secondary, #475569);
  border-radius: 4px;
  padding: 2px 6px;
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.15s;
}

.btn-step-copy:hover {
  background: var(--agent-border-strong, #cbd5e1);
  color: var(--agent-text, #0f172a);
}

/* 4. 核心工作流卡片 */
.features-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 20px;
}

.feature-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 14px;
  padding: 24px;
  display: flex;
  flex-direction: column;
  transition: all 0.2s ease;
}

.feature-card:hover {
  border-color: var(--agent-border-strong, #cbd5e1);
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.05);
  transform: translateY(-2px);
}

.feat-icon-box {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 22px;
  margin-bottom: 16px;
}

.grad-blue {
  background: linear-gradient(135deg, var(--agent-blue-surface, #dbeafe) 0%, var(--agent-blue-surface, #bfdbfe) 100%);
}

.grad-purple {
  background: linear-gradient(135deg, var(--agent-violet-surface, #f3e8ff) 0%, var(--agent-violet-surface, #e9d5ff) 100%);
}

.grad-emerald {
  background: linear-gradient(135deg, var(--agent-green-surface, #d1fae5) 0%, var(--agent-green-surface, #a7f3d0) 100%);
}

.feat-card-title {
  font-size: 17px;
  font-weight: 700;
  color: var(--agent-text, #0f172a);
  margin: 0 0 10px 0;
}

.feat-card-desc {
  font-size: 13.5px;
  color: var(--agent-text-secondary, #475569);
  line-height: 1.6;
  margin: 0 0 16px 0;
  flex: 1;
}

.feat-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.feat-tags span {
  font-size: 11px;
  color: var(--agent-text-muted, #64748b);
  background: var(--agent-soft, #f1f5f9);
  padding: 2px 7px;
  border-radius: 4px;
}

/* 5. 常用命令速查 */
.commands-table-card {
  background: var(--agent-surface, #ffffff);
  border: 1px solid var(--agent-border, #e2e8f0);
  border-radius: 12px;
  overflow: hidden;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.02);
}

.commands-table {
  width: 100%;
  border-collapse: collapse;
}

.commands-table th {
  background: var(--agent-canvas, #f8fafc);
  color: var(--agent-text-secondary, #475569);
  font-size: 12.5px;
  font-weight: 600;
  padding: 12px 18px;
  text-align: left;
  border-bottom: 1px solid var(--agent-border, #e2e8f0);
}

.commands-table td {
  padding: 12px 18px;
  border-bottom: 1px solid var(--agent-border, #f1f5f9);
  font-size: 13px;
}

.commands-table tr:last-child td {
  border-bottom: none;
}

.commands-table tr:hover td {
  background: var(--agent-canvas, #fafafa);
}

.cmd-cell code {
  color: var(--agent-blue-text, #1e40af);
  background: var(--agent-blue-surface, #eff6ff);
  padding: 3px 8px;
  border-radius: 5px;
  font-size: 12.5px;
}

.desc-cell {
  color: var(--agent-text-secondary, #334155);
  font-family: system-ui, -apple-system, sans-serif;
}

.btn-table-copy {
  border: none;
  background: var(--agent-soft, #f1f5f9);
  color: var(--agent-text-secondary, #475569);
  border-radius: 5px;
  padding: 4px 10px;
  font-size: 11.5px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.btn-table-copy:hover {
  background: var(--agent-hover, #e2e8f0);
  color: var(--agent-text, #0f172a);
}

/* 6. 底部 CTA */
.agent-cta-section {
  background: linear-gradient(135deg, #1e293b 0%, #0f172a 100%);
  border-radius: 18px;
  padding: 36px 40px;
  color: #ffffff;
}

.cta-inner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  flex-wrap: wrap;
}

.cta-title {
  font-size: 22px;
  font-weight: 700;
  margin: 0 0 8px 0;
}

.cta-desc {
  font-size: 14px;
  color: var(--agent-text-quiet, #94a3b8);
  max-width: 640px;
  line-height: 1.55;
  margin: 0;
}

.btn-cta-launch {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  background: #2563eb;
  color: #ffffff;
  border: none;
  border-radius: 10px;
  padding: 12px 24px;
  font-size: 15px;
  font-weight: 600;
  cursor: pointer;
  box-shadow: 0 4px 14px rgba(37, 99, 235, 0.35);
  transition: all 0.2s cubic-bezier(0.16, 1, 0.3, 1);
  white-space: nowrap;
}

.btn-cta-launch:hover {
  background: #1d4ed8;
  transform: translateY(-2px);
  box-shadow: 0 6px 18px rgba(37, 99, 235, 0.45);
}

.btn-cta-launch:active {
  transform: translateY(0);
}

/* 响应式调整 */
@media (max-width: 768px) {
  .agent-view-container {
    padding: 16px;
  }

  .agent-hero-banner {
    padding: 20px;
  }

  .hero-title {
    font-size: 22px;
  }

  .commands-table th:nth-child(3),
  .commands-table td:nth-child(3) {
    display: none;
  }

  .agent-cta-section {
    padding: 24px 20px;
  }
}

.pending-room-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 12px 16px;
  border-radius: 12px;
  background: var(--agent-blue-surface, #eff6ff);
  border: 1px solid var(--agent-blue-border, #bfdbfe);
  color: var(--agent-blue-text, #1e40af);
  font-size: 13px;
}

.pending-room-info {
  display: flex;
  align-items: center;
  gap: 8px;
  line-height: 1.5;
}

.btn-return-room {
  border: none;
  background: #2563eb;
  color: #ffffff;
  padding: 6px 12px;
  border-radius: 8px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.btn-return-room:hover {
  background: #1d4ed8;
}

.meta-pill.is-invite {
  border-color: var(--agent-amber-border, #fcd34d);
  background: var(--agent-amber-surface, #fffbeb);
  color: var(--agent-amber-text, #92400e);
}

.meta-pill.is-invite .meta-val {
  color: var(--agent-amber-text, #92400e);
}

.term-invite-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(245, 158, 11, 0.18);
  color: #fbbf24;
  border: 1px solid rgba(245, 158, 11, 0.35);
}

.invite-token-bar {
  margin-bottom: 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.3);
}

.invite-token-notice {
  font-family: system-ui, -apple-system, sans-serif;
  font-size: 12.5px;
  color: #fde68a;
  margin-bottom: 8px;
  line-height: 1.5;
}

.invite-token-input-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.invite-token-input {
  flex: 1;
  min-width: 0;
  padding: 7px 10px;
  border-radius: 6px;
  border: 1px solid #475569;
  background: #0f172a;
  color: #f8fafc;
  font-size: 12.5px;
  outline: none;
}

.invite-token-input:focus {
  border-color: #fbbf24;
}

.btn-clear-token {
  border: 1px solid #475569;
  background: #334155;
  color: #e2e8f0;
  border-radius: 6px;
  padding: 6px 10px;
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
}

.btn-clear-token:hover {
  background: #475569;
}
</style>
