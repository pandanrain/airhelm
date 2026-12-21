<div align="center">

# Airhelm

**自托管的本地编码 Agent 移动与 Web PWA 控制台。**

随时随地通过手机或浏览器远程驱动 **Claude Code**、**OpenAI Codex**、**Antigravity**、**DeepSeek** 与 **CodeBuddy** —— 提供同仓库写入互斥调度、手机端高危操作确认卡、桌面原生会话同步以及 SQLite 持久化中继。

[![CI](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml)
[![Release](https://github.com/pandanrain/airhelm/actions/workflows/release.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/release.yml)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPLv3-blue.svg)](LICENSE)

[English](README.md) | **简体中文**

</div>

---

## 移动端流程演示

https://github.com/user-attachments/assets/c6cd5a76-5ef3-4184-b602-6e39d590deae

---

## 目录

- [核心特性](#核心特性)
- [系统架构](#系统架构)
- [支持引擎](#支持引擎)
- [安全审批门控（auto / ask / read-only）](#安全审批门控auto--ask--read-only)
- [快速开始（一条命令启动）](#快速开始一条命令启动)
- [公网 HTTPS 与手机安全访问](#公网-https-与手机安全访问)
- [CLI 命令速查](#cli-命令速查)
- [配置文件与环境变量](#配置文件与环境变量)
- [多 Agent 编排（airhelm orch）](#多-agent-编排airhelm-orch)
- [常见问题排查](#常见问题排查)
- [开发与社区](#开发与社区)

---

## 核心特性

- **多引擎统一控制台**：在一个移动端友好的 Web/PWA 应用中统一调度 `Claude Code`、`Codex`、`Antigravity`、`DeepSeek` 与 `CodeBuddy`，支持本地原生桌面会话镜像与断点续接。
- **手机端高危确认门控（Approval Gate）**：开启 `ask` 模式后，检测到修改代码、写文件或提交等写入意图会自动暂停进入 `WAITING_APPROVAL`，手机端弹出确认卡片，支持一键 **Approve & Run**（放行执行）、**Read-only**（切为只读分析）或 **Reject**（拒绝并暂停）。
- **原生主目录直连 + 同仓库写入互斥**：默认直接在项目真实根目录执行（零额外目录开销，与桌面端原生会话体验一致），并在执行槽调度层对同一仓库的写入任务自动串行排队，避免并发修改互相踩踏（同时保留 `local/worktree` 基线 Diff 与安全回收能力）。
- **纯 Go SQLite WAL 双端持久化（`CGO_ENABLED=0`）**：中继端（`airhelm-server.db`）与本地端（`tasks.db`）均采用 SQLite WAL 存储，设备离线或中继重启后仍保留离线设备快照与待派发指令队列。
- **跨平台工程化体验**：内置 `airhelm init` 引导向导、macOS `launchd` 与 Linux `systemd --user` 后台服务托管、`Dockerfile` + `docker-compose.yml` 以及四平台静态编译。

---

## 系统架构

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
|  - 同仓库写入互斥调度与 Git Diff/基线追踪 (`local/executor` / `worktree`) |
|  - Approval Gate 安全门控 (`auto` / `ask` / `read-only`)                   |
|  - 引擎适配器：Claude Code / Codex / Antigravity / DeepSeek / CodeBuddy    |
|  - 本地多 Agent 协同编排 (`airhelm orch`)                                  |
+----------------------------------------------------------------------------+
```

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

仓库内置了开箱即用的外部引擎插件示例 [`examples/engines/`](examples/engines/)（`opencode`、`aider`、`gemini-cli`），复制到 `~/.airhelm/engines/<id>` 即可自动识别：

```bash
mkdir -p ~/.airhelm/engines
cp -r examples/engines/opencode ~/.airhelm/engines/opencode
cp -r examples/engines/aider ~/.airhelm/engines/aider
cp -r examples/engines/gemini-cli ~/.airhelm/engines/gemini-cli
```

---

## 安全审批门控（`auto` / `ask` / `read-only`）

| 模式 | 行为说明 |
| --- | --- |
| `ask` | `airhelm up` / `airhelm init` 默认值。每次新轮次执行前挂起至 `WAITING_APPROVAL`，识别写入/推送/高危命令意图，等待手机/Web 点击 **Approve & Run**、**Read-only** 或 **Reject**。 |
| `read-only` | 全程以只读/规划参数运行底层编码引擎，禁止修改工作区文件。 |
| `auto` | 在项目工作区内直接放行执行（同仓库写入任务自动串行排队），适合受控全自动批处理。 |

可在 `~/.airhelm/config.yaml` 中设置全局 `approval_mode`，也可在每次发单或会话详情页顶部随时点击切换。

---

## 本地数据源插件（`~/.airhelm/plugins/`）

Airhelm 核心保持完全中立，不硬编码任何特定公司的缺陷库或 IM 工具。通过本地插件目录，你可以在**不部署中心中继、凭据全程不离开本机**的前提下，接入 GitHub Issues/PRs、Linear、Jira、Sentry 或公司内部工具：

```bash
# 直接体验内置的 GitHub Issues / PRs / Linear Issues 示例：
mkdir -p ~/.airhelm/plugins
cp -r examples/plugins/github-issues ~/.airhelm/plugins/github-issues
cp -r examples/plugins/github-prs ~/.airhelm/plugins/github-prs
cp -r examples/plugins/linear-issues ~/.airhelm/plugins/linear-issues

# 或一条命令创建自定义插件脚手架（plugin.yaml + run.mjs + ui.html）：
airhelm plugin init my-tracker --name "My Tracker"
```

本地守护进程会自动发现 `~/.airhelm/plugins/*/plugin.yaml` 并在 Web/手机端呈现底部 **Sources 抽屉**。插件可选自带单文件 `ui.html`，通过严格 CSP（`sandbox="allow-scripts"` + `connect-src 'none'`）与 `window.airhelm` 宿主桥在隔离沙箱中安全运行。完整开发协议见 [docs/plugins.md](docs/plugins.md)。

---

## 任务状态通知钩子（飞书 / Slack / Discord / Webhook）

当任务**完成**、**失败**或**停在 `WAITING_APPROVAL` 等待写操作确认**时，自动推送带直达链接的消息提醒，配好后可执行 `airhelm notify test` 验证连通性：

```yaml
notifications:
  webhooks:
    - name: team-alert
      url: https://open.feishu.cn/open-apis/bot/v2/hook/xxx # 自动识别飞书 / Slack / Discord / 通用 JSON
      events: [waiting_approval, failed, completed]          # 留空默认接收全部事件
      secret: ""                                           # 可选：通用 Webhook 的 HMAC-SHA256 签名密钥
```

---

## 快速开始（2 分钟零服务器上手）

### 推荐：单机一体化启动（`airhelm up`）

无需云服务器、无需 Docker、无需配置公网端口转发，macOS / Linux 一条命令安装并启动：

```bash
curl -fsSL https://raw.githubusercontent.com/pandanrain/airhelm/main/scripts/install.sh | sh

# 本机 / 局域网快速体验：
airhelm up

# 或后台常驻（自动注册 launchd / systemd --user）+ Tailscale HTTPS 4G/5G 远程访问：
airhelm up -d --tunnel=tailscale
```

**`airhelm up` 会全自动完成全部准备：**
1. 自动扫描本地 Git 工作区与已安装的编码 CLI（`claude`、`codex`、`agy`、`deepseek`、`codebuddy` 及 `~/.airhelm/engines/*`），默认启用 `ask` 安全审批门控。
2. 在单进程内同时拉起 Web/PWA 控制台（`0.0.0.0:6790`）与本地执行守护节点，无需额外部署 `airhelm-server`。
3. 终端直接打印本机/HTTPS 访问链接、二维码和 8 位配对码，手机扫码即可使用。
4. 随时执行 `airhelm down` 即可停止并卸载后台常驻服务。

其他安装方式 — GHCR 多架构镜像（`linux/amd64`、`linux/arm64`）、[GitHub Releases](https://github.com/pandanrain/airhelm/releases) 的 `airhelm.rb` Homebrew Formula 或源码编译（需 Go 1.26+ 与 Node.js 22+）：

```bash
# 独立部署中继容器：
docker run -d --name airhelm-server -p 6790:6790 -v airhelm-data:/data/airhelm-server \
  ghcr.io/pandanrain/airhelm-server:latest

# 从源码编译运行：
make build && ./bin/airhelm up
```

---

### 进阶：连接独立云端中继

如果你将 `airhelm-server` 部署在云服务器或 Docker 中，开发机同样用一条命令接入并开启开机常驻：

```bash
# 在服务端 / VPS 上：
docker compose up -d --build

# 在开发机上（接入远程中继 + 自动注册开机自启）：
airhelm up -d --server https://your-relay.example.com --engine claude --mode ask
```

> **安全约束**：非本机回环地址的 `--server` 参数必须使用 `https://`（仅 `127.0.0.1` / `localhost` 允许使用 `http://`）。完整安全模型、沙箱隔离边界与 `airhelm doctor` 自检项见 [docs/security.md](docs/security.md)。
> - **macOS 托管**：`launchd` LaunchAgent（`~/Library/LaunchAgents/io.airhelm.agent.plist`）。
> - **Linux 托管**：`systemd --user` 单元（`~/.config/systemd/user/airhelm.service`）。

---

## 公网 HTTPS 与手机安全访问

### 方式 A：Tailscale Serve（推荐，零配置内网穿透）

```bash
tailscale serve --bg http://127.0.0.1:6790
```

### 方式 B：Cloudflare Tunnel（快速临时/固定域名）

```bash
cloudflared tunnel --url http://127.0.0.1:6790
```

### 方式 C：Nginx 反向代理（务必关闭 SSE 缓冲）

Airhelm 的状态流与实时输出依赖 SSE 接口（`/api/agent/events`、`/api/agent/tasks/stream`、`/api/agent/tasks/detail/stream`、`/api/agent/actions/stream`）：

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

---

## CLI 命令速查

| 命令 | 说明 |
| --- | --- |
| `airhelm up [-d]` | **一键启动**：自动初始化配置 + 内置中继控制台 + 输出二维码配对（`-d` 自动注册开机自启；支持 `--tunnel`、`--addr`、`--server`、`--engine`、`--mode`、`--local-only`）。 |
| `airhelm down` | 安全停止后台服务并移除开机自启托管。 |
| `airhelm [status]` | 查看运行状态、Local/Remote 地址、PID 与活跃任务（默认）。 |
| `airhelm pair` | 生成绑定二维码/短码（`--server <url>`）、`pair list`、`pair revoke [id]`。 |
| `airhelm logs` | 实时查看守护节点日志。 |
| `airhelm restart` | 平滑重启后台服务。 |
| `airhelm update` | 更新 `airhelm` 二进制并平滑重启。 |
| `airhelm init` | 交互式配置向导（支持 `--yes`、`--server`、`--workspace`、`--engine`、`--mode`）。 |
| `airhelm plugin` | 管理本地数据源插件（`plugin list` 查看、`plugin init <id>` 生成脚手架）。 |
| `airhelm engine` | 管理本地外部引擎插件（`list` / `install` / `remove` / `init` / `probe`，详见 [docs/engines.md](docs/engines.md)）。 |
| `airhelm doctor` | 运行环境、引擎、代码签名与安全基线自检（支持 `--json`）。 |
| `airhelm notify` | 测试已配置的通知 Webhook（`notify test`）。 |
| `airhelm version` | 打印版本与平台架构信息。 |

---

## 配置文件与环境变量

### 本地守护节点配置（`~/.airhelm/config.yaml`）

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
  # cloudflared_tunnel: airhelm                 # 可选：Cloudflare 固定命名隧道名称或 UUID（需搭配 public_url）
  # public_url: https://airhelm.example.com     # 可选：节点对外暴露的固定 HTTPS 域名
  # tls_ca_file: /path/to/ca.pem  # 可选：内网自签中继的自定义 CA 证书路径
```

### 中继服务端配置（`airhelm-server -config config.yaml`）

`airhelm-server` 通过 `-config` 加载 YAML 配置文件（默认当前目录 `config.yaml`，未指定且文件不存在时使用安全默认值）：

```yaml
addr: "127.0.0.1:6790"           # HTTP 监听地址（Docker 中默认为 0.0.0.0:6790）
data_dir: "data/agent-server"    # 配对记录、airhelm-server.db 与附件存储目录
bin_dir: "bin"                   # 可选：多平台 airhelm 二进制下载目录
web_dir: ""                      # 可选：外部前端构建目录（覆盖内置嵌入资源）
vapid_subject: ""                # 可选：PWA Web Push VAPID 联系地址（mailto: 或 https://）
bootstrap_secret: ""             # 可选：首次 TOFU 注册密钥（为空时自动回退读取 AGENT_BOOTSTRAP_SECRET）
enroll_mode: "open"              # "open"（开放 TOFU）| "invite"（邀请制，需一次性准入码）
admin_devices: []                # 具备服务端管理员权限的设备 ID 列表
admin_sessions: []               # 具备服务端管理员权限的会话 ID 列表
```

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `addr` | `127.0.0.1:6790` | HTTP 监听地址（Docker 中默认为 `0.0.0.0:6790`）。 |
| `data_dir` | `data/agent-server` | 配对记录、`airhelm-server.db` 与附件存储目录。 |
| `bin_dir` | `bin` | 提供多平台 `airhelm` 二进制下载的目录。 |
| `web_dir` | `""` | 可选外部前端构建目录（覆盖内置嵌入资源）。 |
| `vapid_subject` | `mailto:push@airhelm.dev` | Web Push VAPID 联系主体（`mailto:` 或 `https://`）。 |
| `bootstrap_secret` | `""` | 可选设备首次 TOFU 注册校验头 `X-Agent-Bootstrap-Token` 密钥（支持 `AGENT_BOOTSTRAP_SECRET` 环境变量兜底）。 |
| `enroll_mode` | `"open"` | 公网/共享中继建议设为 `"invite"`，新设备必须凭管理员一次性准入码注册。 |
| `admin_devices` / `admin_sessions` | `[]` | 允许签发/吊销准入码及管理群聊的管理员设备或会话 ID。 |

---

## 多 Agent 编排（`airhelm orch`）

```bash
# 在独立 worktree 拉起子 Agent 执行审查
airhelm orch spawn --engine claude --label review --prompt "检查当前未提交改动是否存在并发或边界问题"

# 查看子任务列表、追加指令、读取进度、停止子任务
airhelm orch list
airhelm orch send --to <childTaskId> --prompt "补充单测覆盖说明"
airhelm orch read --id <childTaskId> --limit 6
airhelm orch stop --id <childTaskId>
```

---

## 常见问题排查

- **遇到问题先跑一次 `airhelm doctor`**
  - `airhelm doctor` 会一次性体检本机所有引擎 CLI（`claude`、`codex`、`agy`、`deepseek`、`codebuddy` 及外部插件）、中继连通性、配对凭据和 `workspace_root` 目录权限；也可以在 Web/手机端点击设备名称旁的状态圆点直接触发远程体检。
- **后台服务提示找不到 `claude` 或 `codex` CLI**
  - `launchd` 和 `systemd --user` 启动时不会加载 `~/.zshrc` 或 `~/.bashrc`。在安装好新的编码 CLI 后，重新执行一次 `airhelm up -d`，会自动把其所在目录写入服务环境变量 `PATH`。
- **笔记本合盖休眠或断网时队列会丢吗？**
  - `airhelm-server` 通过纯 Go SQLite WAL（`airhelm-server.db`）持久化设备快照与待派发指令队列，离线快照默认保留 7 天，设备恢复心跳后会自动下发待办任务。
- **更换新的中继域名时提示拒绝跨源发送凭据**
  - 为防止设备密钥泄露给未受信任中继，更换目标服务端前请先执行 `./bin/airhelm pair revoke` 或清理 `~/.airhelm/creds/agent-device.json` 后重新配对。
- **交叉编译多架构发布产物**
  - 执行 `make build-all` 会在 `bin/dist/` 生成无 CGO 依赖的 `darwin/amd64`、`darwin/arm64`、`linux/amd64`、`linux/arm64` 静态二进制。

---

## 开发与社区

```bash
make build      # 构建 web/dist + bin/airhelm + bin/airhelm-server
make build-all  # 构建四平台静态产物至 bin/dist/
make test       # 构建前端并运行前端 Vitest 与全量 Go 测试 (go test -count=1 ./...)
```

- [贡献指南 (Contributing)](CONTRIBUTING.md)
- [安全策略 (Security Policy)](SECURITY.md)
- [更新日志 (Changelog)](CHANGELOG.md)
- [行为准则 (Code of Conduct)](CODE_OF_CONDUCT.md)
- [GNU AGPLv3 许可证](LICENSE)
