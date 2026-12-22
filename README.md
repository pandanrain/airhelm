<div align="center">

# Airhelm

**Stop babysitting Claude Code & Codex at your desk.**

Steer, approve, review diffs, and ship from your phone — self-hosted, mobile-first PWA control plane where **your code never leaves your machine**.

[![CI](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/ci.yml)
[![Release](https://github.com/pandanrain/airhelm/actions/workflows/release.yml/badge.svg)](https://github.com/pandanrain/airhelm/actions/workflows/release.yml)
[![License: AGPL v3](https://img.shields.io/badge/License-AGPLv3-blue.svg)](LICENSE)

**English** | [简体中文](README.zh-CN.md)

[Quick Start](#quick-start-2-minutes-zero-server) · [Why Airhelm](#why-airhelm-vs-mobile-ssh--tmux) · [Core Features](#core-features) · [Security](#security--trust-model) · [Engines](#supported-engines) · [Docs](#advanced-deployment--reference)

</div>

---

## Mobile Workflow Preview

https://github.com/user-attachments/assets/c6cd5a76-5ef3-4184-b602-6e39d590deae

---

## Quick Start (2 Minutes, Zero Server)

No VPS, no Docker, and no port forwarding required. Install the static binary (macOS & Linux) and launch in one command:

```bash
curl -fsSL https://raw.githubusercontent.com/pandanrain/airhelm/main/scripts/install.sh | sh

# Local / LAN quick start:
airhelm up

# Always-on background service (launchd / systemd --user) + Tailscale HTTPS for 4G/5G access:
airhelm up -d --tunnel=tailscale
```

**What `airhelm up` does automatically:**
1. Discovers your local Git repos and installed CLIs (`claude`, `codex`, `agy`, `deepseek`, `codebuddy`, plus `~/.airhelm/engines/*`) with `ask` approval safety enabled by default.
2. Starts the embedded Web/PWA console & relay (`0.0.0.0:6790`) together with the local daemon in a single process.
3. Prints your URL, QR code, and 8-character pairing code — scan with your phone and start steering immediately. Run `airhelm down` anytime to stop.

> Prefer Docker, Homebrew, or building from source? See [Deployment Options](#advanced-deployment--reference) below.

---

## Why Airhelm? (vs. Mobile SSH / tmux)

Coding agents routinely run for 5–20 minutes per turn. Trying to babysit them over mobile SSH/tmux means tiny terminal text, accidental keystrokes, and blind approvals.

| Workflow | Mobile SSH / tmux | Airhelm |
| --- | --- | --- |
| **Approving risky actions** | Scroll raw ANSI logs, type `y/n` | Structured **Approval Gate** card (**Approve & Run**, **Read-only**, **Reject**, remembered rules) |
| **Reviewing code changes** | Unreadable wrapped `git diff` | Mobile-native **Diff Viewer** with per-file & per-round rollback |
| **Switching agents & sessions** | Separate tmux panes per CLI | Unified PWA across **Claude Code, Codex, Antigravity, DeepSeek, CodeBuddy** + native session sync |
| **Async alerts & offline queue** | Silent disconnect on sleep/4G | **Web Push** + Feishu/Slack/Discord webhooks + durable **SQLite WAL** offline queue |
| **Local disk & token visibility** | Manual `git worktree` / log grep | Built-in **Doctor Drawer** with **Worktree visual cleanup** & **7d/30d Token/Duration stats** |

---

## Core Features

- **Mobile Approval Gate (`auto` / `ask` / `read-only`)**: Default `ask` mode pauses before write/push/shell mutations in `WAITING_APPROVAL` and lets you tap **Approve & Run**, switch to **Read-only**, or **Reject** from your phone — with optional remembered rules for read-only tests or specific directories.
- **Native Session Mirroring & Per-Repo Write Serialization**: Runs directly in your real repository root (aligned with desktop CLIs) while serializing concurrent writes to the same repo so parallel tasks never clobber each other.
- **Visual Worktree Cleanup & Weekly Usage Report**: Inspect local `.worktrees` disk usage, `max_worktrees` quota, and `worktree_idle_ttl_hours` right inside the **Doctor** drawer with one-click idle pruning, plus a **7d / 30d Token & Duration** breakdown by engine or project.
- **Scoped Team Sharing & Multi-Agent Rooms**: Share revocable, repo/engine-scoped read-only or `ask`-capped access via `airhelm pair --share`, or collaborate in shared **Rooms** where teammates `@mention` each other's local agents.
- **Local Source Plugins & Outbound Webhooks**: Pull GitHub Issues/PRs, Linear, Jira, or internal trackers via `~/.airhelm/plugins/` (credentials stay local; optional sandboxed `ui.html`), and push completion/approval alerts to Feishu, Slack, Discord, or custom webhooks.
- **Zero-CGO SQLite WAL Persistence (`CGO_ENABLED=0`)**: Both relay (`airhelm-server.db`) and daemon (`tasks.db`) survive restarts, laptop sleep, and mobile network drops cleanly.

---

## Security & Trust Model

- **Code & secrets stay on your workstation**: The relay only stores encrypted/scoped session snapshots and action queues; source files, git credentials, and plugin tokens never leave your machine.
- **Strict transport & origin isolation**: Remote `--server` URLs require `https://` (`http://` is restricted to loopback); devices refuse to send existing credentials to a different relay origin.
- **Invite-only & TOFU enrollment**: Supports open TOFU for personal nodes and `enroll_mode: "invite"` with one-time admin tokens for shared relays.
- **Sandboxed plugin UI & strict CSP**: Embedded console enforces `script-src 'self'`; plugin `ui.html` renders inside `sandbox="allow-scripts"` iframes with `connect-src 'none'`.

Read the full threat model and `airhelm doctor` security checks in [docs/security.md](docs/security.md).

---

## Supported Engines

| Engine | CLI / Runtime | Native Session Sync | Stream / Resume | Read-Only Enforcement |
| --- | --- | --- | --- | --- |
| **Claude Code** | `claude` | `~/.claude/projects/*.jsonl` | Yes / Yes | `--permission-mode plan` |
| **OpenAI Codex** | `codex` + app-server | Native Codex threads | Yes / Yes | `--sandbox read-only` |
| **Antigravity** | `agy` / Gemini | Native session sync | Yes / Yes | `--approval-mode plan` |
| **DeepSeek** | `deepseek` | Local transcript store | Yes / Yes | Read-only system guard |
| **CodeBuddy** | `codebuddy` | Native session sync | Yes / Yes | `--permission-mode plan` |
| **External Plugins** | `~/.airhelm/engines/*` | Airhelm managed | NDJSON stream / Optional | Plugin `read_only` flag |

Ready-to-use external engine plugins are included under [`examples/engines/`](examples/engines/) (`opencode`, `aider`, `gemini-cli`):

```bash
mkdir -p ~/.airhelm/engines
cp -r examples/engines/opencode ~/.airhelm/engines/opencode
cp -r examples/engines/aider ~/.airhelm/engines/aider
cp -r examples/engines/gemini-cli ~/.airhelm/engines/gemini-cli
```

---

## Advanced Deployment & Reference

<details>
<summary><strong>Architecture Overview</strong></summary>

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
|  - Worktree Inspector & Pruner (`local/worktree`)                          |
|  - Engine Adapters: Claude Code, Codex, Antigravity, DeepSeek, CodeBuddy   |
|  - Multi-Agent Helper Orchestration (`airhelm orch`)                       |
+----------------------------------------------------------------------------+
```

</details>

<details>
<summary><strong>Docker, Dedicated Relay & Reverse Proxy (Tailscale / Cloudflare / Nginx SSE)</strong></summary>

### Docker / Dedicated Relay

```bash
# GHCR multi-arch container (linux/amd64, linux/arm64):
docker run -d --name airhelm-server -p 6790:6790 -v airhelm-data:/data/airhelm-server \
  ghcr.io/pandanrain/airhelm-server:latest

# Or Docker Compose on your VPS:
docker compose up -d --build

# Connect your workstation as an always-on background service:
airhelm up -d --server https://your-relay.example.com --engine claude --mode ask
```

Homebrew formula (`airhelm.rb`) is attached to every [GitHub Release](https://github.com/pandanrain/airhelm/releases), or build from source (Go 1.26+ & Node.js 22+) via `make build && ./bin/airhelm up`.

### Remote Mobile HTTPS

- **Tailscale Serve (zero-config private HTTPS)**:
  ```bash
  tailscale serve --bg http://127.0.0.1:6790
  ```
- **Cloudflare Tunnel**:
  ```bash
  cloudflared tunnel --url http://127.0.0.1:6790
  ```
- **Nginx Reverse Proxy** (disable proxy buffering for `/api/agent/` SSE streams):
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
<summary><strong>Local Source Plugins & Outbound Notifications (Webhooks)</strong></summary>

### Local Source Plugins (`~/.airhelm/plugins/`)

```bash
# Try included GitHub Issues / PRs / Linear Issues examples:
mkdir -p ~/.airhelm/plugins
cp -r examples/plugins/github-issues ~/.airhelm/plugins/github-issues
cp -r examples/plugins/github-prs ~/.airhelm/plugins/github-prs
cp -r examples/plugins/linear-issues ~/.airhelm/plugins/linear-issues

# Or scaffold your own plugin (plugin.yaml + run.mjs + ui.html):
airhelm plugin init my-tracker --name "My Tracker"
```

See [docs/plugins.md](docs/plugins.md) for the full plugin contract and `window.airhelm` host SDK.

### Outbound Webhooks (`~/.airhelm/config.yaml`)

Verify with `airhelm notify test`:

```yaml
notifications:
  webhooks:
    - name: team-alert
      url: https://open.feishu.cn/open-apis/bot/v2/hook/xxx # or Slack / Discord / custom JSON URL
      events: [waiting_approval, failed, completed]          # omit for all events
      secret: ""                                           # optional HMAC-SHA256 for generic webhooks
```

</details>

<details>
<summary><strong>CLI Command Reference & Multi-Agent Orchestration (<code>airhelm orch</code>)</strong></summary>

| Command | Description |
| --- | --- |
| `airhelm up [-d]` | **One-command start**: auto-configures workspace/engines, starts built-in relay + daemon, prints pairing QR/code (`-d` registers OS auto-start; supports `--tunnel`, `--addr`, `--server`, `--engine`, `--mode`, `--local-only`). |
| `airhelm down` | Gracefully stop Airhelm and remove background auto-start service. |
| `airhelm [status]` | Show daemon status, Local/Remote URLs, PID, and active tasks. |
| `airhelm pair` | Show QR/short code (`--server <url>`), `--share` scoped/revocable sharing (`--repos`, `--engines`, `--ceiling`), `pair list`, `pair revoke [id]`. |
| `airhelm logs` | Tail live daemon logs (`tail -f`). |
| `airhelm restart` | Restart background service smoothly. |
| `airhelm update` | Self-update `airhelm` binary and restart cleanly. |
| `airhelm init` | Interactive onboarding wizard (`--yes`, `--server`, `--workspace`, `--engine`, `--mode`). |
| `airhelm plugin` | List installed local source plugins (`plugin list`) or scaffold one (`plugin init <id>`). |
| `airhelm engine` | Manage external engine plugins (`list`, `install`, `remove`, `init`, `probe`); see [docs/engines.md](docs/engines.md). |
| `airhelm doctor` | Run environment, engine, and security checks (supports `--json`). |
| `airhelm notify` | Send a test payload to configured webhooks (`notify test`). |
| `airhelm version` | Print `airhelm` version and `OS/Arch`. |

### Multi-Agent Orchestration (`airhelm orch`)

```bash
airhelm orch spawn --engine claude --label review --prompt "Review uncommitted changes for regressions"
airhelm orch list
airhelm orch send --to <childTaskId> --prompt "Focus on concurrency safety"
airhelm orch read --id <childTaskId> --limit 6
airhelm orch stop --id <childTaskId>
```

</details>

<details>
<summary><strong>Configuration Reference (Daemon & Relay Server)</strong></summary>

### Local Daemon (`~/.airhelm/config.yaml`)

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

### Relay Server (`airhelm-server -config config.yaml`)

```yaml
addr: "127.0.0.1:6790"           # HTTP listen address (0.0.0.0:6790 in Docker)
data_dir: "data/agent-server"    # Pairing records, airhelm-server.db, and local assets
bin_dir: "bin"                   # Optional directory serving downloadable airhelm binaries
web_dir: ""                      # Optional built frontend dir overriding the embedded bundle
vapid_subject: ""                # Optional mailto:/https:// subject for PWA Web Push VAPID
bootstrap_secret: ""             # Optional X-Agent-Bootstrap-Token (or AGENT_BOOTSTRAP_SECRET env)
enroll_mode: "open"              # "open" (TOFU) | "invite" (requires one-time enroll tokens)
admin_devices: []                # Device IDs granted server admin capabilities
admin_sessions: []               # Session IDs granted server admin capabilities
```

</details>

<details>
<summary><strong>Troubleshooting & FAQ</strong></summary>

- **First step: run `airhelm doctor`** — inspects installed CLIs, relay reachability, pairing credentials, and `workspace_root` permissions (also accessible in the Web/mobile console by tapping the status dot next to any device).
- **Background service cannot find `claude` or `codex` CLI** — `launchd` and `systemd --user` do not load `~/.zshrc` / `~/.bashrc`. Re-run `airhelm up -d` after installing new CLIs so Airhelm captures their binary paths.
- **What happens when my laptop sleeps or goes offline?** — `airhelm-server` persists snapshots and pending actions in SQLite WAL for up to 7 days; queued prompts deliver automatically once your machine resumes heartbeats.
- **Switching a paired machine to a new relay URL fails** — for cross-origin protection, run `airhelm pair revoke` (or remove `~/.airhelm/creds/agent-device.json`) before re-pairing against the new relay.

</details>

---

## Development & Community

```bash
make build      # Build web/dist + bin/airhelm + bin/airhelm-server
make build-all  # Build cross-platform static binaries in bin/dist/
make test       # Build web/dist + run frontend Vitest + full Go test suite
```

- [Contributing Guide](CONTRIBUTING.md) · [Security Policy](SECURITY.md) · [Changelog](CHANGELOG.md) · [Code of Conduct](CODE_OF_CONDUCT.md) · [GNU AGPLv3 License](LICENSE)
