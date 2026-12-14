# Airhelm External Engine Plugins

External Engine Plugins let you add custom or platform-specific AI coding agents (for example, macOS desktop GUI wrappers such as `Gemini.app` via GeminiDock) under `~/.airhelm/engines/<engine-id>/` without modifying Airhelm's core Go binaries.

Unlike **Source Plugins** (`~/.airhelm/plugins/`, short `list`/`detail` data fetchers capped at 60s), **Engine Plugins** integrate directly with:
- `airhelm orch spawn --engine <id>` and `airhelm orch send`
- `ExecutorManager` (long-running streaming execution, cancellation, worktree/repo context, and per-engine `max_concurrency` queuing)
- `DiscoverEngines` / Web UI engine selector & platform switcher
- `airhelm doctor` and `airhelm engine list | init | probe`

---

## Directory Layout

```text
~/.airhelm/engines/
├── gemini-app/
│   └── engine.yaml   # Built-in Go adapter preset (`airhelm _engine gemini-app`)
└── my-custom-engine/
    ├── engine.yaml   # Engine manifest (required)
    └── run.py        # Custom adapter executable (Go, Python, Node, Bash, etc.)
```

Engine IDs must match `^[a-z0-9][a-z0-9_-]{0,47}$` and must not collide with built-in engine IDs or aliases (`antigravity`, `agy`, `gemini`, `codex`, `cdx`, `deepseek`, `ds`, `codebuddy`, `cb`, `cbc`, `claude`, `claude-code`, `claudecode`, `cc`).

---

## Manifest Reference (`engine.yaml`)

```yaml
id: gemini-app
name: Gemini App
description: macOS Gemini.app Task mode subagent via GeminiDock
command:
  - airhelm
  - _engine
  - gemini-app
default_model: gemini-app-task
max_concurrency: 1
probe_timeout_sec: 10
supports_resume: true
supports_read_only: true
models:
  - label: Gemini App (Task)
    value: gemini-app-task
    desc: Native macOS /Applications/Gemini.app Task mode
    effortMode: none
```

| Field | Required | Description |
| --- | --- | --- |
| `id` | Yes | Unique engine identifier (defaults to directory name if omitted). |
| `name` | Yes | Display name shown in CLI and Web UI. |
| `icon` | No | Optional emoji or short badge displayed in the Web UI platform switcher. |
| `command` | Yes | Executable + base arguments; `./` and `../` paths are resolved strictly inside the plugin directory. |
| `description` | No | Subtitle shown in engine listings. |
| `default_model` | No | Fallback model slug when none is explicitly selected. |
| `models` | No | Static model catalog (`label`, `value`, `desc`, `efforts`, `defaultEffort`, `effortMode`). |
| `max_concurrency` | No | Per-engine concurrency cap (`1` serializes single-instance GUI adapters without blocking other engines). |
| `probe_timeout_sec` | No | Timeout for `probe` in seconds (default `8`, max `30`). |
| `supports_resume` | No | Allows resuming sessions when `session_id` is captured. |
| `supports_read_only` | No | Indicates whether read-only tasks are supported. |
| `env` | No | Extra static environment variables passed to `probe` and `run`. |

---

## Execution Contract

Airhelm invokes `<command...> <action>` (`probe` or `run`) with JSON on `stdin` and `AIRHELM_ENGINE_*` environment variables.

### 1. `probe` Action

Input on `stdin`:
```json
{"action": "probe", "engine_id": "gemini-app", "workspace_root": "/path/to/workspace"}
```

Expected JSON on `stdout`:
```json
{
  "available": true,
  "account": "optional-account",
  "balance": "Gemini.app Task 模式就绪",
  "balanceType": "ok",
  "quotaDetails": "Optional extra details",
  "model": "gemini-app-task",
  "models": [],
  "reason": ""
}
```

### 2. `run` Action

Input on `stdin`:
```json
{
  "action": "run",
  "task_id": "TASK-...",
  "session_id": "optional-existing-session-id",
  "prompt": "...",
  "repo_path": "/abs/path/to/repo",
  "model": "gemini-app-task",
  "effort": "",
  "read_only": false,
  "interactive": false
}
```

Output on `stdout`: newline-delimited JSON (NDJSON) events:
- Session init (captured as `NativeSessionID` for multi-turn `orch send`):
  `{"type":"system","subtype":"init","session_id":"<id>"}`
- Streaming / assistant text:
  `{"type":"text","text":"..."}`
- Tool progress / logs:
  `{"type":"thinking","text":"..."}` or `{"type":"tool_use","id":"1","name":"...","input":{}}` / `{"type":"tool_result","tool_use_id":"1","output":"..."}`
- Final completion text:
  `{"type":"result","result":"..."}`
- Error:
  `{"type":"error","message":"..."}` (plus non-zero exit code)

---

## CLI Quickstart

```bash
# Install Gemini.app engine + GeminiDock + auto-prepare workspace slots + restart daemon
airhelm engine install gemini-app

# Skip optional steps if desired:
# airhelm engine install gemini-app --no-deps --no-prepare --no-restart

# Install a custom external engine plugin from a local directory
airhelm engine install /path/to/my-engine

# Scaffold a brand-new external engine plugin
airhelm engine init my-engine --name "My Engine"

# List installed external engines and available presets
airhelm engine list

# Run probe diagnostics
airhelm engine probe

# Remove an installed external engine plugin
airhelm engine remove gemini-app
```
