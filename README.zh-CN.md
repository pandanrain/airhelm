<div align="center">

<img src="docs/assets/airhelm-hero-banner.png" alt="Airhelm Hero Banner" width="100%" />

# Airhelm

**自托管的本地编码 Agent 移动与 Web PWA 控制台。**

随时随地通过手机或浏览器远程驱动 **Claude Code**、**OpenAI Codex**、**Antigravity**、**DeepSeek** 与 **CodeBuddy** —— 提供 Git Worktree 物理隔离、手机端高危操作确认卡、桌面原生会话同步以及 SQLite 持久化中继。

[![CI](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml)
[![Release](https://github.com/pandanrain/airhelm/actions/workflows/release.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[English](README.md) | **简体中文** | [观看 1080p 演示视频 (`airhelm-demo.mp4`)](docs/assets/airhelm-demo.mp4)

<!-- 提示：在 GitHub 网页编辑 README 时可直接拖入 docs/assets/airhelm-demo.mp4 生成内嵌播放器 -->

</div>

---

## 移动端核心交互预览

| 1. 扫码 / 短码快速配对 | 2. Claude Code 与 Ask 模式 | 3. 手机高危审批确认卡 | 4. 移动端代码 Diff 审阅 |
| :---: | :---: | :---: | :---: |
| <img src="docs/assets/screen-01-pairing.png" width="190" alt="配对" /> | <img src="docs/assets/screen-02-claude-home.png" width="190" alt="Claude Code 列表" /> | <img src="docs/assets/screen-03-approval-gate.png" width="190" alt="审批确认卡" /> | <img src="docs/assets/screen-05-diff-review.png" width="190" alt="Diff 审阅" /> |

---

## 目录

- [核心特性](#核心特性)
- [系统架构](#系统架构)
- [支持引擎](#支持引擎)
- [安全审批门控（auto / ask / read-only）](#安全审批门控auto--ask--read-only)
- [快速开始](#快速开始)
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
- **零污染 Git Worktree 隔离**：每次任务都在独立 worktree 分支中执行，完全不破坏本地当前工作区状态。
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
|  - Git Worktree 隔离工作区 (`local/worktree`)                              |
|  - Approval Gate 安全门控 (`auto` / `ask` / `read-only`)                   |
|  - 引擎适配器：Claude Code / Codex / Antigravity / DeepSeek / CodeBuddy    |
|  - 本地多 Agent 协同编排 (`airhelm orch`)                                  |
+----------------------------------------------------------------------------+
```

---

## 支持引擎

| 引擎 | 本地 CLI / 运行时 | 原生会话发现与同步 | 只读模式原生参数 |
| --- | --- | --- | --- |
| **Claude Code** | `claude` | `~/.claude/projects/*.jsonl` | `--permission-mode plan` |
| **OpenAI Codex** | `codex` + app-server | Codex 原生线程历史 | `--sandbox read-only` |
| **Antigravity** | `agy` / Gemini CLI | 原生对话镜像同步 | `--approval-mode plan` |
| **DeepSeek** | `deepseek` | 本地记录存储 | 只读系统约束 |
| **CodeBuddy** | `codebuddy` | 原生对话镜像同步 | `--permission-mode plan` |

---

## 安全审批门控（`auto` / `ask` / `read-only`）

| 模式 | 行为说明 |
| --- | --- |
| `ask` | `airhelm init` 交互向导默认值。检测到编辑、写入、重命名、提交等变更意图时，自动挂起至 `WAITING_APPROVAL`，等待手机/Web 点击 **Approve & Run**、**Read-only** 或 **Reject**；纯只读排查问答直接执行。 |
| `read-only` | 全程以只读/规划参数运行底层编码引擎，禁止修改工作区文件。 |
| `auto` | 在隔离 worktree 内直接放行执行，适合受控全自动批处理。 |

可在 `~/.airhelm/config.yaml` 中设置全局 `approval_mode`，也可在每次发单或会话详情页顶部随时点击切换。

---

## 快速开始

### 1. 启动中继服务

**使用 Docker Compose（推荐）：**

```bash
docker compose up -d --build
```

**源码编译运行（Go 1.26+ & Node.js 22+）：**

```bash
make build
./bin/airhelm-server -addr 127.0.0.1:6790
```

> 健康检查路由：`/healthz`、`/readyz`；版本路由：`/api/version`。

### 2. 初始化开发机配置

运行向导自动扫描 Git 仓库、探测已安装的编码 CLI，并设置中继地址与安全模式：

```bash
./bin/airhelm init
```

或使用参数一键初始化：

```bash
./bin/airhelm init --yes \
  --server https://your-relay.example.com \
  --workspace ~/workspace \
  --engine claude \
  --mode ask
```

### 3. 启动守护节点并扫码绑定手机

```bash
./bin/airhelm start
./bin/airhelm pair --server https://your-relay.example.com
```

用电脑或手机浏览器访问中继地址，扫描终端二维码（或输入 8 位短配对码）即可完成绑定。

> **安全约束**：非本机回环地址的 `--server` 参数必须使用 `https://`（仅 `127.0.0.1` / `localhost` 允许使用 `http://`）。

### 4. 注册系统开机自启（macOS & Linux）

```bash
./bin/airhelm service install
```

- **macOS**：注册 `launchd` LaunchAgent（`~/Library/LaunchAgents/io.airhelm.agent.plist`）。
- **Linux**：注册 `systemd --user` 单元（`~/.config/systemd/user/airhelm.service`）。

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
| `airhelm [status]` | 查看本地守护节点运行状态、PID、Unix Socket 与当前任务数（默认）。 |
| `airhelm init` | 初始化配置向导（支持 `--yes`、`--server`、`--workspace`、`--engine`、`--mode`）。 |
| `airhelm pair` | 生成绑定二维码/短码（`--server <url>`）、`pair list`、`pair revoke [id]`。 |
| `airhelm start` | 后台常驻启动守护节点。 |
| `airhelm stop` | 安全停止后台守护节点（或系统托管服务）。 |
| `airhelm restart` | 平滑重启后台守护节点。 |
| `airhelm logs` | 实时查看守护节点日志。 |
| `airhelm run` | 前台阻塞运行（调试或 systemd/launchd 启动入口）。 |
| `airhelm service <install\|uninstall>` | 安装或卸载开机自启托管（macOS `launchd` / Linux `systemd --user`）。 |
| `airhelm orch <spawn\|send\|list\|read\|stop>` | 本地多 Agent 跨 worktree 协同编排。 |
| `airhelm update` | 从中继端独立更新 `airhelm` 二进制并平滑重启。 |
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
  gov_server_url: https://airhelm.example.com
  sync_interval_sec: 5
  strict_tls: true # 连接公网 HTTPS 中继建议开启
```

### 中继服务端参数与环境变量（`airhelm-server`）

| 启动参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-addr` | `AGENT_SERVER_ADDR` | `127.0.0.1:6790` | HTTP 监听地址（Docker 中默认为 `0.0.0.0:6790`）。 |
| `-data-dir` | `AGENT_SERVER_DATA_DIR` | `data/agent-server` | 配对记录、`airhelm-server.db` 与附件存储目录。 |
| `-bin-dir` | `AGENT_SERVER_BIN_DIR` | `bin` | 提供多平台 `airhelm` 二进制下载的目录。 |
| `-web-dir` | `AGENT_SERVER_WEB_DIR` | `""` | 可选外部前端构建目录（覆盖内置嵌入资源）。 |
| — | `AGENT_BOOTSTRAP_SECRET` | `""` | 可选设备首次 TOFU 注册校验头 `X-Agent-Bootstrap-Token` 密钥。 |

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

- **后台服务提示找不到 `claude` 或 `codex` CLI**
  - `launchd` 和 `systemd --user` 启动时不会加载 `~/.zshrc` 或 `~/.bashrc`。在安装好新的编码 CLI 后，重新执行一次 `./bin/airhelm service install`，会自动把其所在目录写入服务环境变量 `PATH`。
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
make test       # 构建前端并运行全量 Go 测试 (go test -count=1 ./...)
```

- [贡献指南 (Contributing)](CONTRIBUTING.md)
- [安全策略 (Security Policy)](SECURITY.md)
- [更新日志 (Changelog)](CHANGELOG.md)
- [行为准则 (Code of Conduct)](CODE_OF_CONDUCT.md)
- [MIT 许可证](LICENSE)
