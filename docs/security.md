# Airhelm Security Architecture & Hardening Guide

Airhelm bridges your phone/browser to coding CLIs running on your workstation. Because remote steering touches source repositories and local tools, Airhelm enforces clear trust boundaries across pairing, execution, plugins, and transport.

---

## 1. Trust Boundaries & Pairing

| Component | Identity & Credential | Scope |
| --- | --- | --- |
| **Local Daemon (`airhelm`)** | `~/.airhelm/creds/agent-device.json` (`0600`) | Trust-On-First-Use (TOFU) device ID + secret (`X-Agent-Device-ID` / Bearer token). Set `enroll_mode: "invite"` or `bootstrap_secret` (YAML or `AGENT_BOOTSTRAP_SECRET` env) on `airhelm-server` to restrict first-time device registration on shared relays. |
| **Browser / Mobile PWA** | Short-lived QR / 8-char pair code -> `airhelm_session` (`HttpOnly` cookie) + isolated `airhelm_session_token` | Scoped strictly to paired `deviceId`s. Audit or revoke anytime via `airhelm pair list` and `airhelm pair revoke [id]`. |
| **Provider & Config Files** | `~/.airhelm/creds/` (`0700` / `0600`) and `~/.airhelm/config.yaml` (`0600`) | Stored with owner-only permissions; never uploaded to the relay server (protects tokens and webhook HMAC secrets). |

---

## 2. Execution Isolation & Write-Approval Gate

- **Git Worktree Isolation (`local/worktree`)**: Every managed task runs in a dedicated worktree branch rather than modifying your primary checkout.
- **Approval Gate (`ask` / `read-only` / `auto`)**:
  - `airhelm up` and `airhelm init` default to `ask`: prompts classified as file-modifying, git-mutating, or shell-writing pause in `WAITING_APPROVAL` until you explicitly choose **Approve & Run**, **Read-only**, or **Reject** from the console.
  - `read-only` passes read-only / plan flags (`--permission-mode plan`, `--sandbox read-only`, `--approval-mode plan`) straight to the underlying engine.
  - Note: Leaving `approval_mode` unset in `config.yaml` falls back to `auto` in `ResolveApprovalMode`, so keeping `approval_mode: ask` explicit is strongly recommended.
- **Scoped Child Environment (`local/sandbox`)**: Managed task subprocesses receive a scoped credentials copy according to the task policy instead of unrestricted host credential directories.

---

## 3. Local Source Plugin Sandboxing

Local Source Plugins under `~/.airhelm/plugins/<id>/` execute locally as **trusted code** under your OS user permissions (with stdin capped at 1 MiB, stdout at 4 MiB, and stderr at 64 KiB). Keep tokens off the relay server, and note that custom plugin UIs (`ui: ui.html`) run inside `PluginUiSandbox.vue` with strict browser isolation:

1. **Path & Size Confinement (`local/plugins`)**:
   - `ui` must be a relative `.html` / `.htm` path inside the plugin directory; `filepath.EvalSymlinks` rejects `..` escapes or symlinks pointing outside `~/.airhelm/plugins/<id>/`.
   - Single UI file size is capped at 1 MiB.
2. **Opaque Origin `<iframe>`**:
   - Rendered with `sandbox="allow-scripts"` **without** `allow-same-origin`, `allow-popups`, or `allow-forms`.
   - The iframe runs in an opaque `null` origin and cannot access `localStorage`, session cookies, parent DOM, or `/api/agent/*` endpoints directly.
3. **Strict Content Security Policy (CSP)**:
   - Host prepends:
     `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src blob: data:; font-src data:; connect-src 'none'; form-action 'none'; base-uri 'none';`
   - Blocks arbitrary outbound `fetch` / `XMLHttpRequest` / `WebSocket` / tracking-pixel exfiltration from third-party plugin HTML.
4. **Safe `window.airhelm` Host Bridge**:
   - All messages are authenticated against a per-mount random `channelToken` and verified `event.source === frameRef.contentWindow`.
   - **Authenticated Images without Token Leakage**: `airhelm.loadAsset(att)` strictly allows same-origin `/api/agent/assets/view?key=...` URLs, fetches bytes on the host using the user's session credentials, and transfers the `ArrayBuffer` to the iframe to create a local `blob:null/...` URL — session tokens never enter the sandbox and arbitrary `/api/agent/*` endpoints cannot be queried.
   - **Safe External Links**: `airhelm.openUrl(url)` strictly allows `http:` and `https:` URLs and opens with `noopener,noreferrer`.
   - **Non-Silent Dispatch**: `airhelm.dispatch()` populates the Airhelm composer instead of executing an agent turn silently.

---

## 4. Transport & Tunnel Hardening

- **Loopback vs. Remote HTTPS / Opt-in Pure-IP HTTP**: Remote `--server` URLs require `https://` by default. For LAN or self-hosted pure-IP ECS setups without a domain, you can explicitly opt in with `--allow-insecure-http` (or `remote_control.allow_insecure_http: true`), noting that plaintext HTTP transmits traffic unencrypted and disables browser Secure Context features (camera QR scanning, PWA install, and Web Push).
- **TLS Verification (Always Enabled)**: Relay connections always verify TLS certificates against the system trust store. If your private relay uses an internal CA, configure `remote_control.tls_ca_file` in `~/.airhelm/config.yaml`.
- **Tailscale vs. Cloudflare Tunnel**:
  - `airhelm up -d --tunnel=tailscale` keeps access private inside your tailnet over HTTPS.
  - `airhelm up -d --tunnel=cloudflared` exposes a public HTTPS URL (supports Quick Tunnel or a named tunnel via `remote_control.cloudflared_token` / `cloudflared_tunnel`); treat pairing codes carefully and audit active sessions via `airhelm pair list`.

---

## 5. Built-in Security Self-Check (`airhelm doctor`)

Run `airhelm doctor` (or open the **Doctor** drawer in the Web/mobile UI) at any time to verify:

- `approval_mode` is set to `ask` or `read-only` (warns on `auto` or unset).
- Relay URL uses loopback or `https://` with TLS verification enabled (warns on non-loopback plaintext HTTP).
- `~/.airhelm/creds/` and `~/.airhelm/config.yaml` use strict `0700` / `0600` permissions on Unix.
- Installed plugins and active `ui.html` CSP sandbox count.
- Active tunnel exposure and reminders to audit paired devices (`airhelm pair list`).
