<div align="center">

# Airhelm

**Self-hosted mobile & Web PWA control plane for your local coding agents.**

Steer **Claude Code**, **OpenAI Codex**, **Antigravity**, **DeepSeek**, and **CodeBuddy** from your phone or browser — with per-repo write serialization, mobile write-approval gates, native session mirroring, and durable SQLite persistence.

[![CI](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml)
[![Release](https://github.com/pandanrain/airhelm/actions/workflows/release.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/release.yml)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPLv3-blue.svg)](LICENSE)

**English** | [简体中文](README.zh-CN.md)

</div>

---

## Mobile Workflow Preview

https://github.com/user-attachments/assets/c6cd5a76-5ef3-4184-b602-6e39d590deae

---

## Table of Contents

- [Why Airhelm?](#why-airhelm)
- [Architecture](#architecture)
- [Supported Engines](#supported-engines)
- [Approval Gate (`auto` / `ask` / `read-only`)](#approval-gate-auto--ask--read-only)
- [Local Source Plugins (`~/.airhelm/plugins/`)](#local-source-plugins-airhelmplugins)
- [Outbound Notifications](#outbound-notifications-feishu--slack--discord--webhook)
- [Quick Start (One Command)](#quick-start-one-command)
- [Remote Mobile Access (HTTPS / Reverse Proxy)](#remote-mobile-access-https--reverse-proxy)
- [CLI Command Reference](#cli-command-reference)
- [Configuration Reference](#configuration-reference)
- [Multi-Agent Orchestration (`airhelm orch`)](#multi-agent-orchestration-airhelm-orch)
- [Troubleshooting & FAQ](#troubleshooting--faq)
- [Development & Community](#development--community)

---

## Why Airhelm?

- **Multi-Engine Unified Console**: Switch between `Claude Code`, `Codex`, `Antigravity`, `DeepSeek`, `CodeBuddy`, and external YAML engine plugins (`airhelm engine`) from one mobile-first PWA (`web/`), including live mirroring and resumption of native desktop sessions.
- **Mobile Approval Gate & Restricted Share Pairing**: Run in `ask` mode for runtime tool-level approval (**Approve & Run**, **Read-only**, or **Reject**), or share read-only/scoped repo access to teammates via `airhelm pair --share` with instant revocation.
- **Multi-User & Multi-Agent Group Rooms (`Rooms`)**: Collaborate in shared rooms where teammates bind their local agents (`@name` or `@all`), upload image attachments, and enforce reply quotas.
- **Native Workspace Execution + Per-Repo Write Serialization**: Tasks run directly in your real repository root (zero extra directory overhead, aligned with native desktop apps) while the slot scheduler serializes concurrent write tasks on the same repository to prevent clobbering, alongside baseline Git diff tracking (`local/worktree`).
- **Durable Pure-Go SQLite Persistence (`CGO_ENABLED=0`)**: Both the relay (`airhelm-server.db`) and local daemon (`tasks.db`) use WAL-mode SQLite so offline machines, history, PWA Web Push subscriptions, and queued actions survive restarts.
- **Cross-Platform Ops**: Interactive onboarding (`airhelm init`), invite-only TOFU enrollment (`enroll_mode: "invite"`), macOS `launchd` & Linux `systemd --user` background services, non-root `Dockerfile` + `docker-compose.yml`, and static binaries for `darwin`/`linux` (`amd64`/`arm64`).

---

## Architecture

```text
+-----------------------+        HTTPS / SSE         +-----------------------+
|   Phone / Browser     | <------------------------> |    airhelm-server     |
|   (Vue 3 PWA Console) |   Pair Code / Cookies      |  Relay + Web Bundle   |
+-----------------------+                            |  SQLite WAL Snapshots |
                                                     +-----------+-----------+
                                                                 ^
                                            TOFU Auth Heartbeat  |
                                            & Action Long-Poll   v
+----------------------------------------------------------------------------+
|  Your Workstation (`airhelm` daemon)                                       |
|  - Per-Repo Write Serialization & Git Diff Tracking (`local/executor`)     |
|  - Approval Gate (`auto` / `ask` / `read-only`)                            |
|  - Engine Adapters: Claude Code, Codex, Antigravity, DeepSeek, CodeBuddy   |
|  - Multi-Agent Helper Orchestration (`airhelm orch`)                       |
+----------------------------------------------------------------------------+
```

---

## Supported Engines

| Engine | CLI / Runtime | Native Session Discovery | Read-Only Enforcement Flag |
| --- | --- | --- | --- |
| **Claude Code** | `claude` | `~/.claude/projects/*.jsonl` | `--permission-mode plan` |
| **OpenAI Codex** | `codex` + app-server | Native Codex threads | `--sandbox read-only` |
| **Antigravity** | `agy` / Gemini CLI | Native session sync | `--approval-mode plan` |
| **DeepSeek** | `deepseek` | Local transcript store | Read-only system guard |
| **CodeBuddy** | `codebuddy` | Native session sync | `--permission-mode plan` |

---

## Approval Gate (`auto` / `ask` / `read-only`)

Control how much autonomy an agent has before running a turn:

| Mode | Behavior |
| --- | --- |
| `ask` | Default in `airhelm up` / `airhelm init`. Pauses each new/unapproved turn in `WAITING_APPROVAL`, classifies write/push/shell intent, and waits for **Approve & Run**, **Read-only**, or **Reject** from your phone or browser. |
| `read-only` | Forces the engine into non-destructive read-only/plan flags without pausing. |
| `auto` | Executes directly in the repository workspace without confirmation pauses (concurrent writes to the same repo are serialized). |

You can set a global default in `~/.airhelm/config.yaml` (`approval_mode`) or toggle the mode per task in the Web/mobile console.

---

## Local Source Plugins (`~/.airhelm/plugins/`)

Connect any issue tracker, alert inbox, PR queue, or team chat (GitHub Issues/PRs, Linear, Jira, Sentry, or private internal tools) **without modifying the relay server or exposing private tokens to the cloud**.

Install an included example or scaffold a new plugin with a single command:

```bash
# Try the included GitHub Issues / PRs examples (with custom sandboxed ui.html):
mkdir -p ~/.airhelm/plugins
cp -r examples/plugins/github-issues ~/.airhelm/plugins/github-issues
cp -r examples/plugins/github-prs ~/.airhelm/plugins/github-prs

# Or scaffold your own custom plugin (plugin.yaml + run.mjs + ui.html):
airhelm plugin init my-tracker --name "My Tracker"
```

Your local daemon discovers plugins automatically and surfaces them in the Web/mobile **Sources** bottom-sheet drawer. Plugins can optionally ship a single-file `ui.html` rendered inside a `sandbox="allow-scripts"` iframe (`connect-src 'none'`), communicating exclusively through the `window.airhelm` host SDK. See [docs/plugins.md](docs/plugins.md) for the full contract.

---

## Outbound Notifications (Feishu / Slack / Discord / Webhook)

Receive instant alerts with a direct task link whenever a task **completes**, **fails**, or **pauses in `WAITING_APPROVAL`** — configure webhooks under `~/.airhelm/config.yaml` and verify with `airhelm notify test`:

```yaml
notifications:
  webhooks:
    - name: team-alert
      url: https://open.feishu.cn/open-apis/bot/v2/hook/xxx # or Slack / Discord / custom JSON URL
      events: [waiting_approval, failed, completed]          # omit to receive all events
      secret: ""                                           # optional HMAC-SHA256 for generic webhooks
```

---

## Quick Start (One Command)

### Install & Launch (`airhelm up`)

Install the release binary (macOS & Linux):

```bash
curl -fsSL https://raw.githubusercontent.com/pandanrain/airhelm/main/scripts/install.sh | sh
airhelm up
```

Or pull the multi-arch relay container image from GHCR (`linux/amd64`, `linux/arm64`), or grab the generated `airhelm.rb` Homebrew formula from [GitHub Releases](https://github.com/pandanrain/airhelm/releases):

```bash
docker run -d --name airhelm-server -p 6790:6790 -v airhelm-data:/data/airhelm-server \
  ghcr.io/pandanrain/airhelm-server:latest
```

Or build and run directly from source (requires Go 1.26+ & Node.js 22+):

```bash
make build
./bin/airhelm up
```

**`airhelm up` handles everything automatically:**
1. Auto-detects your Git workspace and installed CLIs (`claude`, `codex`, `agy`, `deepseek`, `codebuddy`) with `ask` safety mode enabled by default.
2. Starts the built-in Web/PWA console & relay (`0.0.0.0:6790`) + local daemon inside a single process.
3. Prints your Desktop/LAN URL, QR code, and 8-character pairing code — scan with your phone and start steering immediately.

> **Need public HTTPS for mobile over cellular, or want Airhelm running always-on in the background?**
> ```bash
> # Background always-on (auto-registers macOS launchd / Linux systemd --user) + Tailscale HTTPS:
> airhelm up -d --tunnel=tailscale
>
> # Stop and remove background auto-start anytime:
> airhelm down
> ```

---

### Advanced: Dedicated Relay Server

If you run a dedicated relay on a VPS/Docker host and want your workstation connected as an always-on background service:

```bash
# On your VPS / server host:
docker compose up -d --build

# On your workstation (connects to remote relay + registers auto-start service):
airhelm up -d --server https://your-relay.example.com --engine claude --mode ask
```

> **Security Note:** Remote `--server` URLs must use `https://` (`http://` is permitted only for loopback addresses). See [docs/security.md](docs/security.md) for the full threat model, plugin sandboxing, and `airhelm doctor` security checks.
> - **macOS service**: `launchd` LaunchAgent (`~/Library/LaunchAgents/io.airhelm.agent.plist`).
> - **Linux service**: `systemd --user` unit (`~/.config/systemd/user/airhelm.service`).

---

## Remote Mobile Access (HTTPS / Reverse Proxy)

### Option A: Tailscale Serve (Zero-Config Private HTTPS)

```bash
tailscale serve --bg http://127.0.0.1:6790
```

### Option B: Cloudflare Tunnel (Quick HTTPS URL)

```bash
cloudflared tunnel --url http://127.0.0.1:6790
```

### Option C: Nginx Reverse Proxy (with SSE Streaming)

Airhelm streams live task updates and device events over Server-Sent Events (`/api/agent/events`, `/api/agent/tasks/stream`, `/api/agent/tasks/detail/stream`, `/api/agent/actions/stream`). Disable proxy buffering for `/api/agent/`:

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

## CLI Command Reference

| Command | Description |
| --- | --- |
| `airhelm up [-d]` | **One-command start**: auto-configures workspace/engines, starts built-in relay + daemon, and prints pairing QR/code (`-d` registers OS auto-start service; supports `--tunnel`, `--addr`, `--server`, `--engine`, `--mode`, `--local-only`). |
| `airhelm down` | Gracefully stop Airhelm and remove background auto-start service. |
| `airhelm [status]` | Show daemon status, Local/Remote URLs, PID, and active tasks (default). |
| `airhelm pair` | Show QR/short pairing code (`--server <url>`), `--share` scoped/revocable sharing (`--repos`, `--engines`, `--ceiling`), `pair list`, or `pair revoke [id]`. |
| `airhelm logs` | Tail live daemon logs (`tail -f`). |
| `airhelm restart` | Restart background service smoothly. |
| `airhelm update` | Self-update `airhelm` binary and restart cleanly. |
| `airhelm init` | Interactive onboarding wizard (`--yes`, `--server`, `--workspace`, `--engine`, `--mode`). |
| `airhelm plugin` | List installed local source plugins (`plugin list`) or scaffold a new one (`plugin init <id>`). |
| `airhelm engine` | Manage external engine plugins (`list`, `install`, `remove`, `init`, `probe`); see [docs/engines.md](docs/engines.md). |
| `airhelm doctor` | Run environment, engine, and security checks (supports `--json`). |
| `airhelm notify` | Send a test payload to configured notification webhooks (`notify test`). |
| `airhelm version` | Print `airhelm` version and `OS/Arch`. |

---

## Configuration Reference

### Local Daemon Config (`~/.airhelm/config.yaml`)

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
  # cloudflared_tunnel: airhelm                 # optional named cloudflared tunnel (requires public_url)
  # public_url: https://airhelm.example.com     # optional fixed HTTPS URL for this node
  # tls_ca_file: /path/to/ca.pem  # optional custom CA for self-signed relays
```

### Relay Server Configuration (`airhelm-server -config config.yaml`)

`airhelm-server` loads its configuration from a YAML file passed via `-config` (default: `config.yaml` in the working directory; falls back to safe local defaults if omitted):

```yaml
addr: "127.0.0.1:6790"           # HTTP listen address (0.0.0.0:6790 in Docker)
data_dir: "data/agent-server"    # Pairing records, airhelm-server.db, and local assets
bin_dir: "bin"                   # Optional directory serving downloadable airhelm binaries
web_dir: ""                      # Optional built frontend dir overriding the embedded bundle
vapid_subject: ""                # Optional mailto:/https:// subject for PWA Web Push VAPID
bootstrap_secret: ""             # Optional shared X-Agent-Bootstrap-Token (or AGENT_BOOTSTRAP_SECRET env)
enroll_mode: "open"              # "open" (TOFU) | "invite" (requires one-time enroll tokens)
admin_devices: []                # Device IDs granted server admin capabilities
admin_sessions: []               # Session IDs granted server admin capabilities
```

| Field | Default | Description |
| --- | --- | --- |
| `addr` | `127.0.0.1:6790` | HTTP listen address (`0.0.0.0:6790` in Docker). |
| `data_dir` | `data/agent-server` | Directory for `agent_pairing.json`, `airhelm-server.db`, and local assets. |
| `bin_dir` | `bin` | Directory serving downloadable `airhelm` release binaries. |
| `web_dir` | `""` | Optional built frontend directory overriding the embedded bundle. |
| `vapid_subject` | `mailto:push@airhelm.dev` | VAPID contact subject (`mailto:` or `https://`) for Web Push notifications. |
| `bootstrap_secret` | `""` | Optional pre-shared `X-Agent-Bootstrap-Token` required on initial device registration (falls back to `AGENT_BOOTSTRAP_SECRET` env when empty). |
| `enroll_mode` | `"open"` | Set to `"invite"` on shared/public relays to require one-time admin-issued enrollment tokens. |
| `admin_devices` / `admin_sessions` | `[]` | Device IDs / session IDs permitted to manage enrollment tokens and dissolve any room. |

---

## Multi-Agent Orchestration (`airhelm orch`)

Spawn focused sub-agents directly from CLI or agent tool loops:

```bash
# Spawn a helper reviewer in an isolated worktree
airhelm orch spawn --engine claude --label review --prompt "Review uncommitted changes for regressions"

# List active child tasks
airhelm orch list

# Send follow-up instructions or read progress
airhelm orch send --to <childTaskId> --prompt "Focus on concurrency safety"
airhelm orch read --id <childTaskId> --limit 6
airhelm orch stop --id <childTaskId>
```

---

## Troubleshooting & FAQ

- **Background service cannot find `claude` or `codex` CLI**
  - Both `launchd` and `systemd --user` run without interactive shell profiles (`~/.zshrc` / `~/.bashrc`). Re-run `airhelm up -d` after installing new CLIs so Airhelm captures their binary directories in the generated unit `PATH`.
- **What happens when my laptop sleeps or goes offline?**
  - `airhelm-server` persists device snapshots, repo metadata, and pending actions in SQLite WAL (`airhelm-server.db`) for up to 7 days. Once your laptop wakes up and resumes heartbeats, queued prompts are delivered automatically.
- **Switching an already-paired machine to a different relay URL fails**
  - For cross-origin protection, Airhelm refuses to send existing device credentials to a new origin automatically. Run `./bin/airhelm pair revoke` (or remove `~/.airhelm/creds/agent-device.json`) before re-pairing against the new relay.
- **Building release binaries for multiple platforms**
  - Run `make build-all` to produce static `CGO_ENABLED=0` binaries in `bin/dist/` for `darwin/amd64`, `darwin/arm64`, `linux/amd64`, and `linux/arm64`.

---

## Development & Community

```bash
make build      # Build web/dist + bin/airhelm + bin/airhelm-server
make build-all  # Build cross-platform binaries in bin/dist/
make test       # Build web/dist + run frontend Vitest + full Go test suite (go test -count=1 ./...)
```

- [Contributing Guide](CONTRIBUTING.md)
- [Security Policy](SECURITY.md)
- [Changelog](CHANGELOG.md)
- [Code of Conduct](CODE_OF_CONDUCT.md)
- [GNU AGPLv3 License](LICENSE)
