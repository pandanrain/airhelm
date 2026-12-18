# Airhelm Local Source Plugins

Airhelm keeps its core 100% vendor-neutral. Instead of hardcoding issue trackers or chat platforms into the relay server, **Source Plugins** run locally on your workstation under `~/.airhelm/plugins/<plugin-id>/`.

Because plugins execute inside your local Airhelm daemon:
- Your private API tokens and company intranet endpoints **never leave your workstation**.
- Airhelm automatically discovers plugins every 30 seconds and exposes them as clean tabs inside the Web/mobile **Sources** drawer.
- Any team tracker (GitHub Issues, Linear, Jira, Sentry, Slack, or internal tools) takes ~50 lines of Node, Python, Go, or Bash.

> **Security & Resource Limits:** Local plugin scripts run as **trusted local code** under your OS user permissions (treat `~/.airhelm/plugins/` like `~/.bashrc` or local CLI tools). To protect daemon stability, request stdin is capped at 1 MiB, stdout at 4 MiB (runaway processes are terminated), and stderr at 64 KiB.

---

## Directory Layout

```text
~/.airhelm/plugins/
└── github-issues/
    ├── plugin.yaml   # Plugin manifest (required)
    └── run.mjs       # Any executable / script invoked by `command`
```

Plugin IDs must match `^[a-z0-9][a-z0-9_-]{0,47}$`.

---

## Manifest Reference (`plugin.yaml`)

```yaml
id: github-issues
name: GitHub Issues
description: Pull open issues via local gh CLI
icon: "🐙"
command:
  - node
  - run.mjs
has_detail: true
supports_query: true
query_label: Repository (owner/repo)
query_placeholder: "owner/repo"
timeout_sec: 20
prompt_template: |
  Investigate and fix #{{id}}: {{title}}
  URL: {{url}}

  {{body}}
```

| Field | Required | Description |
| --- | --- | --- |
| `id` | Yes | Unique plugin identifier (lowercase alphanumeric, `-`, `_`). |
| `name` | Yes | Display label in the Web/mobile drawer. |
| `command` | Yes | Executable + args; runs with `cwd` set to the plugin directory. |
| `description` | No | Subtitle shown in the drawer header. |
| `icon` | No | Emoji or short badge shown on the navbar button & tab. |
| `supports_query` | No | Shows a single query input bar (with local recent-query chips) in the UI. |
| `query_label` / `query_placeholder` | No | Hints for the single query input bar. |
| `fields` | No | Optional list of declarative input fields (`key`, `label`, `placeholder`, `default`, `required`). Rendered as multi-field inputs and sent as a single JSON `params` object. |
| `has_detail` | No | Enables lazy on-demand `detail` fetches when expanding an item. |
| `ui` | No | Relative path to a self-contained `.html` file inside the plugin directory, rendered inside a strict `sandbox="allow-scripts"` iframe instead of the default card list. |
| `prompt_template` | No | Template rendered when clicking **Send to Agent**. Supports `{{id}}`, `{{title}}`, `{{summary}}`, `{{body}}`, `{{author}}`, `{{status}}`, `{{severity}}`, `{{url}}`, `{{plugin}}`. |
| `timeout_sec` | No | Subprocess timeout in seconds (default `20`, max `60`). |

---

## Execution Contract

Airhelm invokes your `command` with:
- **List action**: `<command...> list`
- **Detail action**: `<command...> detail <item-id>`

### Environment Variables

| Variable | Value |
| --- | --- |
| `AIRHELM_PLUGIN_ID` | Plugin `id` |
| `AIRHELM_PLUGIN_ACTION` | `list` or `detail` |
| `AIRHELM_PLUGIN_DIR` | Absolute path to `~/.airhelm/plugins/<id>` |
| `AIRHELM_DIR` | `~/.airhelm` |
| `AIRHELM_CREDS_DIR` | `~/.airhelm/creds/plugins/<id>` (isolated per-plugin directory; never exposes `agent-device.json`) |
| `AIRHELM_WORKSPACE_ROOT` | Configured `workspace_root` |
| `AIRHELM_PLUGIN_QUERY` | Query string entered by the user (if any) |
| `AIRHELM_PLUGIN_PARAMS` | JSON-encoded object of `fields` values (e.g. `{"chatId":"oc_xxx","user":"alice"}`) |
| `AIRHELM_PLUGIN_LIMIT` | Requested item limit (default `20`) |
| `AIRHELM_PLUGIN_ITEM_ID` | Target item ID (for `detail` action) |

The same request payload is also passed on `stdin` as JSON (`{"action":"list","query":"...","params":{...},"limit":20}`).

### Stdout JSON Schema

For `list`, print either a JSON array `[...]` or `{"items": [...]}` of `SourceItem` objects:

```json
[
  {
    "id": "42",
    "title": "Fix nil pointer on reconnect",
    "summary": "Short preview shown in the card list",
    "body": "Full description or markdown content",
    "author": "alice",
    "status": "open",
    "severity": "P1",
    "url": "https://github.com/org/repo/issues/42",
    "tags": ["bug", "relay"],
    "updatedAt": "2026-01-15T10:20:00Z"
  }
]
```

For `detail`, print a single `SourceItem` JSON object. Non-zero exit codes return `stderr` as the user-visible error message in the drawer.

---

## Custom Local UI (`ui: ui.html`)

Plugins can optionally ship a single-file `.html` UI inside `~/.airhelm/plugins/<id>/` (max 1 MiB). Airhelm relays the file on demand, locks it down with `sandbox="allow-scripts"` (no `allow-same-origin`) and a strict `connect-src 'none'` CSP, and injects `window.airhelm`:

- `airhelm.plugin` — manifest metadata (`id`, `name`, `fields`, `promptTemplate`, ...)
- `airhelm.theme` / `airhelm.onThemeChange(fn)` — current `'light' | 'dark'` theme & CSS variables
- `airhelm.onRefresh(fn)` — called when the user clicks the drawer's refresh button
- `airhelm.list({ query, params, limit, refresh })` → `{ items, meta, cached }` (`meta` carries any extra top-level JSON keys returned alongside `items`)
- `airhelm.detail(id)` → `{ item }`
- `airhelm.loadAsset(attachment)` → `blob:` URL fetched via host credentials without exposing session tokens
- `airhelm.previewImage(attachment, title)` — opens the native Airhelm lightbox
- `airhelm.dispatch(items, prompt)` — populates the Airhelm composer and closes the drawer
- `airhelm.getState(key, fallback)` / `airhelm.setState(key, value)` — plugin-scoped persistence
- `airhelm.toast(level, message)` / `airhelm.openUrl(url)` / `airhelm.close()`

---

## Try the Included Examples

```bash
mkdir -p ~/.airhelm/plugins
cp -r examples/plugins/github-issues ~/.airhelm/plugins/github-issues
cp -r examples/plugins/github-prs ~/.airhelm/plugins/github-prs
```

Or generate a fresh custom plugin scaffold in one command:

```bash
airhelm plugin init my-tracker --name "My Tracker"
```

Within ~30 seconds (or immediately after restarting `airhelm up`), the plugin icon will appear in the top-right bar of the Airhelm console.
