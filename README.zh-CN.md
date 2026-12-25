<div align="center">

# Airhelm

**本地优先的 AI 编码 Agent 工作台，离开工位用手机无缝接管。**

支持 Claude Code、Codex、Antigravity、DeepSeek 与 CodeBuddy：电脑端提供**桌面客户端**与 **CLI 守护节点**两种入口，随时用**手机扫码配对**审批、看 Diff 与回滚 —— **代码与凭据全程不出本机**。

[![CI](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml)
[![Release](https://github.com/pandanrain/airhelm/actions/workflows/release.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/release.yml)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPLv3-blue.svg)](LICENSE)

[English](README.md) | **简体中文**

**[下载桌面客户端（macOS / Windows）](https://github.com/pandanrain/airhelm/releases)** · [2 分钟快速上手](#快速开始2-分钟上手) · [为什么选 Airhelm](#为什么选-airhelm对比手机-ssh--tmux) · [核心能力](#核心能力) · [安全边界](#安全边界与信任模型) · [支持引擎](#支持引擎与能力矩阵) · [进阶文档](#进阶部署与参考文档)

</div>

---

## 手机伴侣演示

https://github.com/user-attachments/assets/c6cd5a76-5ef3-4184-b602-6e39d590deae

---

## 快速开始（2 分钟上手）

Airhelm 分为两层：**在电脑或服务器启动主机端**（桌面客户端 / CLI 二选一），然后按需**用手机扫码配对**作为随身遥控伴侣。

### 第一步：启动本机端（二选一）

#### 方式 A：桌面客户端 *（推荐 · macOS / Windows，免终端配置）*
开箱即用，内置本地中继服务、菜单栏 / 系统托盘常驻与桌面原生通知。前往 [GitHub Releases](https://github.com/pandanrain/airhelm/releases) 下载对应安装包：
- **macOS（Apple 芯片 M1–M4）**：`Airhelm-darwin-arm64.dmg`
- **macOS（Intel 芯片）**：`Airhelm-darwin-amd64.dmg`
- **Windows（x64）**：`airhelm-desktop-windows-amd64.zip`

下载双击即可打开：首次启动默认进入本地模式并一键自动配对（也支持随时切换远程中继），自动发现本地 Git 仓库与已安装的编码 CLI（`claude`、`codex`、`agy`、`deepseek`、`codebuddy` 及 `~/.airhelm/engines/*`）。

> **macOS 首次打开提示（开源自签名，未购买苹果公证）：**
> - **推荐用 Homebrew 安装（免隔离弹窗）：** `brew install --cask --no-quarantine pandanrain/tap/airhelm`
> - **直接下载 `.dmg`：** 若 Apple 芯片 / macOS 15+ 提示「已损坏，无法打开」或「无法验证开发者」，**千万不要点「移到废纸篓」**——先把 `Airhelm.app` 拖进「应用程序」，在终端执行一次解锁命令即可双击正常打开：
>   ```bash
>   xattr -cr /Applications/Airhelm.app
>   ```

#### 方式 B：CLI / 后台守护 *（macOS / Linux / SSH 远程主机）*
无需云服务器、Docker 或端口转发，一行命令安装并启动：

```bash
curl -fsSL https://raw.githubusercontent.com/pandanrain/airhelm/main/scripts/install.sh | sh

# 本机 / 局域网快速体验：
airhelm up

# 后台常驻（自动注册 launchd / systemd --user）+ Tailscale HTTPS 4G/5G 远程访问：
airhelm up -d --tunnel=tailscale
```

`airhelm up` 会在单进程内同时拉起嵌入式 Web/PWA 控制台（`0.0.0.0:6790`）与本地守护节点，默认开启 `ask` 写前审批保护；随时执行 `airhelm down` 停止并清理自启。

### 第二步：手机扫码配对 *（随身伴侣 · 可选）*

无论电脑跑的是**桌面客户端**还是 **CLI**，手机端都无需安装 App Store 应用：
1. 在桌面端打开 **设置 → 手机配对** 生成二维码（或在终端查看 `airhelm up` / `airhelm pair` 输出的二维码与 8 位短码）。
2. 手机扫码打开并**添加到主屏幕（PWA）**，即可随时随地审批写操作、查看 Diff、回滚并接收 Web Push 提醒。

> 需要 Docker 部署、团队共享中继（`airhelm-server`）、Homebrew 或源码编译？见下方 [进阶部署与参考文档](#进阶部署与参考文档)。

---

## 为什么选 Airhelm？（对比手机 SSH / tmux）

终端型编码 Agent 单轮经常跑 5–20 分钟。用手机连 SSH/tmux 盯着看不仅屏幕小、极易误触，而且很难安全审查代码改动。

| 使用场景 | 手机 SSH / tmux | Airhelm |
| --- | --- | --- |
| **高危写入审批** | 翻原始终端日志、盲敲 `y/n` | 原生 **Approval Gate 确认卡**（**放行执行 / 切只读 / 拒绝** + 规则记忆） |
| **代码变更审查** | 满屏折行的 `git diff` | 移动端原生 **Diff 视图**，支持单文件 / 单轮一键回滚 |
| **多引擎与会话管理** | 每个 CLI 切不同 tmux 窗口 | 一个 PWA 统一调度 **Claude Code / Codex / Antigravity / DeepSeek / CodeBuddy** + 桌面原生会话同步 |
| **离位提醒与断网队列** | 切后台断连、错过进度 | **PWA Web Push** + 飞书/Slack/Discord Webhook + **SQLite WAL** 离线排队 |
| **本地资源与用量观测** | 手动查 `git worktree` / 翻日志 | 设备体检抽屉内置 **Worktree 可视化清理** 与 **7 天 / 30 天 Token 耗时周报** |

---

## 核心能力

- **手机端安全审批门控（`auto` / `ask` / `read-only`）**：默认 `ask` 模式在写入/推送/执行高危命令前自动挂起至 `WAITING_APPROVAL`，手机端一键选择 **放行执行**、**切为只读分析** 或 **拒绝**，并支持按“只读测试命令”或指定目录记住审批规则。
- **原生主目录直连 + 同仓库写入互斥**：直接在项目真实根目录执行（与桌面端原生会话完全对齐），同时在调度层对同一仓库的写入任务自动串行排队，杜绝并发改写互相踩踏。
- **Worktree 可视化清理 & Token / 耗时周报**：在设备体检抽屉中直观查看本地 `.worktrees` 磁盘占用、`max_worktrees` 配额与 `worktree_idle_ttl_hours` 策略，支持一键安全清理空闲 worktree；并按**引擎**或**项目**维度汇总近 7 天 / 30 天 Token、预估成本与耗时。
- **可控团队协作与多 Agent 群聊（`Rooms`）**：通过 `airhelm pair --share` 签发限定仓库、限定引擎、限定只读/审批上限的可吊销分享码；或在共享 **Rooms** 中让团队成员 `@` 各自开发机上的 Agent 协同排查。
- **本地数据源插件 & 通知钩子**：通过 `~/.airhelm/plugins/` 接入 GitHub Issues/PRs、Linear、Jira 或内部工单系统（凭据不出本机，可选严格沙箱 `ui.html`）；任务完成、失败或等待审批时自动推送飞书 / Slack / Discord / 自定义 Webhook。
- **零 CGO SQLite WAL 双端持久化（`CGO_ENABLED=0`）**：中继（`airhelm-server.db`）与守护节点（`tasks.db`）均支持断点持久保存，电脑休眠或切网重连后待办队列自动续发。

---

## 安全边界与信任模型

- **代码与凭据全程留在本地**：中继仅缓存状态快照与待执行指令队列，源码文件、Git 凭据和插件 Token 绝不上传云端。
- **强制 HTTPS 与跨源保护**：非回环地址的 `--server` 强制要求 `https://`；设备凭据绑定来源中继，拒绝向陌生中继发送密钥。
- **支持邀请制准入（Invite-only）**：个人节点开箱即用 TOFU，团队/公网中继可配置 `enroll_mode: "invite"` 启用管理员一次性准入码。
- **严格 CSP 与插件沙箱**：控制台强制 `script-src 'self'`；插件自定义界面运行在 `sandbox="allow-scripts"` 且 `connect-src 'none'` 的隔离 iframe 中。

完整安全模型与 `airhelm doctor` 自检基线见 [docs/security.md](docs/security.md)。

---

## 支持引擎与能力矩阵

| 引擎 | 本地 CLI / 运行时 | 原生会话同步 | 流式输出 / 续聊 | 只读模式原生参数 |
| --- | --- | --- | --- | --- |
| **Claude Code** | `claude` | `~/.claude/projects/*.jsonl` | 支持 / 支持 | `--permission-mode plan` |
| **OpenAI Codex** | `codex` + app-server | Codex 原生线程历史 | 支持 / 支持 | `--sandbox read-only` |
| **Antigravity** | `agy` / Gemini | 原生对话镜像同步 | 支持 / 支持 | `--approval-mode plan` |
| **DeepSeek** | `deepseek` | 本地记录存储 | 支持 / 支持 | 只读系统约束 |
| **CodeBuddy** | `codebuddy` | 原生对话镜像同步 | 支持 / 支持 | `--permission-mode plan` |
| **外部引擎插件** | `~/.airhelm/engines/*` | Airhelm 托管 | NDJSON 流 / 可选 | 插件 `read_only` 透传 |

仓库内置开箱即用的外部引擎插件示例 [`examples/engines/`](examples/engines/)（`opencode`、`aider`、`gemini-cli`）：

```bash
mkdir -p ~/.airhelm/engines
cp -r examples/engines/opencode ~/.airhelm/engines/opencode
cp -r examples/engines/aider ~/.airhelm/engines/aider
cp -r examples/engines/gemini-cli ~/.airhelm/engines/gemini-cli
```

---

## 进阶部署与参考文档

<details>
<summary><strong>系统架构图</strong></summary>

```text
+-----------------------+        HTTPS / SSE         +-----------------------+
|   手机浏览器 / PWA    | <------------------------> |    airhelm-server     |
|   (Vue 3 控制台)      |    扫码配对 / Cookie 会话  | 中继路由 + 嵌入式前端 |
+-----------------------+                            |  SQLite WAL 状态快照  |
                                                     +-----------+-----------+
                                                                 ^
                                            TOFU 设备签名心跳    |
                                            与长连接指令拉取     v
+----------------------------------------------------------------------------+
|  你的开发机（airhelm 守护节点）                                             |
|  - 同仓库写入互斥调度与 Git Diff 追踪 (`local/executor`)                    |
|  - Approval Gate 安全门控 (`auto` / `ask` / `read-only`)                   |
|  - Worktree 磁盘巡检与安全清理 (`local/worktree`)                           |
|  - 引擎适配器：Claude Code / Codex / Antigravity / DeepSeek / CodeBuddy    |
|  - 本地多 Agent 协同编排 (`airhelm orch`)                                  |
+----------------------------------------------------------------------------+
```

</details>

<details>
<summary><strong>Docker、独立云端中继与 HTTPS 反向代理（Tailscale / Cloudflare / Nginx SSE）</strong></summary>

### Docker / 独立中继

```bash
# GHCR 多架构镜像（linux/amd64, linux/arm64）：
docker run -d --name airhelm-server -p 6790:6790 -v airhelm-data:/data/airhelm-server \
  ghcr.io/pandanrain/airhelm-server:latest

# 或在 VPS 上通过 Docker Compose 启动：
docker compose up -d --build

# 开发机接入远程中继并注册开机自启：
airhelm up -d --server https://your-relay.example.com --engine claude --mode ask
```

每个 [GitHub Release](https://github.com/pandanrain/airhelm/releases) 均附带 `airhelm.rb` Homebrew Formula；也可使用 Go 1.26+ 与 Node.js 22+ 源码编译：`make build && ./bin/airhelm up`。

### 公网 HTTPS 访问

- **Tailscale Serve（推荐，零配置内网穿透）**：
  ```bash
  tailscale serve --bg http://127.0.0.1:6790
  ```
- **Cloudflare Tunnel**：
  ```bash
  cloudflared tunnel --url http://127.0.0.1:6790
  ```
- **Nginx 反向代理**（务必为 `/api/agent/` 关闭 SSE 缓冲）：
  ```nginx
  server {
      listen 443 ssl http2;
      server_name airhelm.example.com;

      location /api/agent/ {
          proxy_pass http://127.0.0.1:6790;
          proxy_http_version 1.1;
          proxy_set_header Host $host;
          proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
          proxy_set_header X-Forwarded-Proto $scheme;
          proxy_set_header Connection "";
          proxy_buffering off;
          proxy_cache off;
          proxy_read_timeout 3600s;
      }

      location / {
          proxy_pass http://127.0.0.1:6790;
          proxy_set_header Host $host;
          proxy_set_header X-Forwarded-Proto $scheme;
      }
  }
  ```

</details>

<details>
<summary><strong>本地数据源插件与任务状态通知 Webhook</strong></summary>

### 本地数据源插件（`~/.airhelm/plugins/`）

```bash
# 直接体验内置的 GitHub Issues / PRs / Linear Issues 示例：
mkdir -p ~/.airhelm/plugins
cp -r examples/plugins/github-issues ~/.airhelm/plugins/github-issues
cp -r examples/plugins/github-prs ~/.airhelm/plugins/github-prs
cp -r examples/plugins/linear-issues ~/.airhelm/plugins/linear-issues

# 或一条命令创建自定义插件脚手架（plugin.yaml + run.mjs + ui.html）：
airhelm plugin init my-tracker --name "My Tracker"
```

完整开发协议与 `window.airhelm` 宿主桥说明见 [docs/plugins.md](docs/plugins.md)。

### 任务状态通知 Webhook（`~/.airhelm/config.yaml`）

配置后可执行 `airhelm notify test` 验证连通性：

```yaml
notifications:
  webhooks:
    - name: team-alert
      url: https://open.feishu.cn/open-apis/bot/v2/hook/xxx # 自动识别飞书 / Slack / Discord / 通用 JSON
      events: [waiting_approval, failed, completed]          # 留空默认接收全部事件
      secret: ""                                           # 可选：通用 Webhook HMAC-SHA256 签名密钥
```

</details>

<details>
<summary><strong>CLI 命令速查与多 Agent 编排（<code>airhelm orch</code>）</strong></summary>

| 命令 | 说明 |
| --- | --- |
| `airhelm up [-d]` | **一键启动**：自动初始化配置 + 内置中继控制台 + 输出二维码配对（`-d` 自动注册开机自启；支持 `--tunnel`、`--addr`、`--server`、`--engine`、`--mode`、`--local-only`）。 |
| `airhelm down` | 安全停止后台服务并移除开机自启托管。 |
| `airhelm [status]` | 查看运行状态、Local/Remote 地址、PID 与活跃任务。 |
| `airhelm pair` | 生成绑定二维码/短码（`--server <url>`）、`--share` 受限分享（`--repos`、`--engines`、`--mode read-only\|ask\|auto`、`--ttl`）、`pair list`、`pair revoke [id]`。 |
| `airhelm logs` | 实时查看守护节点日志。 |
| `airhelm restart` | 平滑重启后台服务。 |
| `airhelm update` | 更新 `airhelm` 二进制并平滑重启。 |
| `airhelm init` | 交互式配置向导（`--yes`、`--server`、`--workspace`、`--engine`、`--mode`）。 |
| `airhelm plugin` | 管理本地数据源插件（`plugin list`、`plugin init <id>`）。 |
| `airhelm engine` | 管理外部引擎插件（`list` / `install` / `remove` / `init` / `probe`，详见 [docs/engines.md](docs/engines.md)）。 |
| `airhelm doctor` | 运行环境、引擎、代码签名与安全基线自检（支持 `--json`）。 |
| `airhelm notify` | 测试已配置的通知 Webhook（`notify test`）。 |
| `airhelm version` | 打印版本与平台架构信息。 |

### 多 Agent 编排（`airhelm orch`）

```bash
airhelm orch spawn --engine claude --label review --prompt "检查当前未提交改动是否存在并发或边界问题"
airhelm orch list
airhelm orch send --to <childTaskId> --prompt "补充单测覆盖说明"
airhelm orch read --id <childTaskId> --limit 6
airhelm orch stop --id <childTaskId>
```

</details>

<details>
<summary><strong>配置文件参考（本地守护节点 & 中继服务端）</strong></summary>

### 本地守护节点（`~/.airhelm/config.yaml`）

```yaml
workspace_root: ~/workspace
default_engine: claude
approval_mode: ask # auto | ask | read-only
headless_timeout_sec: 600
max_concurrent_slots: 3
max_worktrees: 9
worktree_idle_ttl_hours: 72

engine_models:
  claude: claude-sonnet-4-6
  codex: gpt-6.2-astra
  antigravity: gemini-4-hydrogen
  deepseek: deepseek-v4.1-flash
  codebuddy: hy4std

remote_control:
  server_url: https://airhelm.example.com
  sync_interval_sec: 12
  # cloudflared_tunnel: airhelm
  # public_url: https://airhelm.example.com
  # tls_ca_file: /path/to/ca.pem
```

### 中继服务端（`airhelm-server -config config.yaml`）

```yaml
addr: "127.0.0.1:6790"           # HTTP 监听地址（Docker 中默认为 0.0.0.0:6790）
data_dir: "data/agent-server"    # 配对记录、airhelm-server.db 与附件存储目录
bin_dir: "bin"                   # 可选：多平台 airhelm 二进制下载目录
web_dir: ""                      # 可选：外部前端构建目录（覆盖内置嵌入资源）
vapid_subject: ""                # 可选：PWA Web Push VAPID 联系地址（mailto: 或 https://）
bootstrap_secret: ""             # 可选：首次 TOFU 注册密钥（支持 AGENT_BOOTSTRAP_SECRET 环境变量）
enroll_mode: "open"              # "open"（开放 TOFU）| "invite"（邀请制，需一次性准入码）
```

开启 `enroll_mode: "invite"` 后，可直接在服务端宿主机签发和管理一次性准入码（热生效，无需重启）：

```bash
airhelm-server invite "alice" -ttl 30m   # 签发一次性准入码
airhelm-server invite ls                  # 查看当前有效准入码
airhelm-server invite rm <id>             # 删除指定准入码
```

</details>

<details>
<summary><strong>常见问题排查</strong></summary>

- **遇到问题先跑一次 `airhelm doctor`** — 一次性体检本机所有引擎 CLI、中继连通性、配对凭据与 `workspace_root` 权限（也可在 Web/手机端点击设备旁状态圆点直接远程体检）。
- **后台服务找不到 `claude` 或 `codex` CLI** — `launchd` 和 `systemd --user` 不加载 `~/.zshrc` / `~/.bashrc`，安装新 CLI 后重新执行一次 `airhelm up -d` 即可自动注入 `PATH`。
- **笔记本合盖休眠或断网会丢任务吗？** — `airhelm-server` 使用 SQLite WAL 持久化快照与待办指令队列（默认保留 7 天），设备恢复心跳后自动下发。
- **更换新中继域名时报跨源拒绝** — 为防止密钥泄露，更换目标中继前请先执行 `airhelm pair revoke`（或清理 `~/.airhelm/creds/agent-device.json`）后重新配对。

</details>

---

## 开发与社区

```bash
make build      # 构建 web/dist + bin/airhelm + bin/airhelm-server
make build-all  # 构建四平台静态产物至 bin/dist/
make test       # 构建前端并运行前端 Vitest 与全量 Go 测试
```

- [贡献指南](CONTRIBUTING.md) · [安全策略](SECURITY.md) · [更新日志](CHANGELOG.md) · [行为准则](CODE_OF_CONDUCT.md) · [GNU AGPLv3 许可证](LICENSE)
