# Changelog

All notable changes to **Airhelm** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.4.3] - 2026-12-22

### Added
- **Worktree Inspection & Cleanup + Weekly Usage Stats**: Added local worktree inspection/pruning RPC (`local/worktree/inspect.go`, `local/brokerclient/worktrees_rpc.go`) and 7d/30d Token & duration analytics (`server/observability.go`), surfaced as dedicated **Worktrees** and **Stats** tabs in `DeviceDoctorDrawer.vue`.
- **Configurable Room Agent Permissions**: Room agents now default to safe `read-only` mode while allowing device owners to explicitly configure `ask` or `auto` execution policies per bound agent (`proto/rooms.go`, `server/rooms.go`, `local/brokerclient/rooms.go`, `web/src/views/RoomChatView.vue`).
- **Unified DeepSeek Harness SDK & Codex MCP Runtime Approvals**: Standardized DeepSeek execution on `local/deepseekclient` + `local/executor/deepseek_sdk.go` with runtime approval gating, and wired Codex MCP user-input/elicitation approval handling (`local/executor/codex_mcp.go`, `local/codexclient/`).

### Changed
- **Heartbeat, Streaming & Cache Performance Hardening**: Deferred `compactTaskForStorage` until flush windows in `local/store/store.go`, added `ListTasksForHeartbeat` lite-cloning for idle tasks, bounded `sessionTasksCache` (256 entries / 10m TTL) in `server/handlers.go`, capped `worktree.GetDiff` at 256KB with UTF-8 safe truncation, and extracted `LiveElapsedTime.vue` to eliminate 1Hz full-message Markdown re-renders during streaming.
- **Console UX, Bundle & Docs Polish**: Unified `SettingsMenuButton` across Tasks/Rooms, added grouped notifications in `NotificationCenterDrawer.vue`, split `useAgentDetail` scroll/diff composables, added smart stick-to-bottom (`↓ 有新消息`) and `100dvh` viewport support in `RoomChatView.vue`, added 4000-char text attachment truncation warnings, conditionally fetched orchestration children only when applicable, and refreshed `README.md` / `README.zh-CN.md`.

### Fixed
- **Heartbeat Deadlock & Pending Approval Race**: Fixed lock-order inversion deadlock between concurrent `HandleHeartbeat` WebPush dispatch and `PairingStore` session queries (`server/handlers.go`, `server/pairing.go`, `server/heartbeat_deadlock_test.go`), and prevented stale pre-ACK heartbeats from reverting pending `approve_gate` / `approve_readonly` / `reject_gate` actions back to `WAITING_APPROVAL`.
- **Concurrency, Embed/CSP & UI Stability**: Converted `hasRunningNativeTask` / `hasRunningManagedTask` to `atomic.Bool`, fixed `//go:embed all:dist` underscore chunk inclusion and strict CSP `theme-init.js` loading (`web/serve.go`, `web/index.html`), added router chunk-load recovery (`web/src/router.ts`), removed global `window` image/code-copy handler collisions and fabricated tool durations in `ChatMessageItem.vue`, cleaned up stray `actionReceipt` mutations and unmount timers/blob URLs, and fixed `release.yml` step ordering so `web/dist` builds before Go tests.

## [1.4.2] - 2026-12-21

### Added
- **Incremental SSE Conversation Streaming (`?skipInit=1&delta=1`)**: Added `event: ready` and `event: task_delta` incremental frames in `server/handlers.go` (`buildTaskDelta`) with automatic full-frame fallback on prefix/part/diff/log/attachment divergence, paired with frontend `applyTaskDelta`, history prefix reference reuse across all 5 built-in engines, LRU-cached `parseDiffStats`/`renderMarkdown` (skipping `highlightAuto` during active streaming), `requestIdleCallback` detail cache writes, rAF-throttled scroll handling, and `IntersectionObserver` earlier-history auto-loading (`web/src/composables/useAgentDetail.ts`, `web/src/utils/agentChat.ts`, `web/src/components/detail/ChatMessageItem.vue`).
- **Full Bilingual i18n (`zh` / `en`) & Mobile Diff Ergonomics**: Expanded complete `zh`/`en` dictionaries (`web/src/i18n/locales/`), added a navbar `AgentLocaleToggle`, `NotificationCenterDrawer`, voice recognition language switching, and enhanced `TaskDiffModal.vue` with a soft line-wrap toggle (unified gutter/code rows that prevent line-number desync on mobile), sticky file headers, and one-tap file path copy.
- **Unified Plugin Diagnostics & `airhelm plugin check`**: Added `DiscoverWithDiagnostics()` (`ManifestIssue`) to both `local/plugins` and `local/engines` (unifying relative command argument path-escape checks), surfaced broken source/engine plugin diagnostics in `airhelm doctor`, and added the `airhelm plugin check` CLI subcommand.

### Changed
- **CI & Auto-Release Pipeline Hardening**: Added `concurrency` cancel-in-progress and least-privilege `permissions` to `.github/workflows/ci.yml`; added `gofmt` / `go vet` / `go test -race` release gates, `needs: release` ordering on Docker builds, and normalized Docker `VERSION` metadata in `.github/workflows/release.yml`; aligned `Makefile` `build`/`test` targets with CI ldflags and race testing.

### Fixed
- **Delta Clearing Semantics & Stability**: Prevented stale `approvalRules` and `nativeHistoryCursor` state when cleared during `task_delta` frames; hardened Web Push retry/lifecycle handling, native session discovery, and executor tool approval checks.

## [1.4.1] - 2026-12-21

### Added
- **Lightweight Bilingual i18n (`zh` / `en`)**: Added reactive `@agent/i18n` (`web/src/i18n/index.ts` + Vitest suite) that auto-follows browser language (`navigator.language`), persists user choice in `localStorage`, and exposes a Language toggle inside the `TasksView` settings popover, covering `TasksView`, `DeviceConfigModal`, and `CreateProjectModal`.
- **External Engine & Source Plugin Examples**: Added ready-to-use external engine plugins under `examples/engines/` (`opencode`, `aider`, `gemini-cli`) matching the `engine.yaml` + NDJSON `run.py` protocol, plus a zero-dependency Linear Issues source plugin under `examples/plugins/linear-issues/`.

### Changed
- **Browser Local Timezone in Room Chat**: Generalized `RoomChatView.vue` timestamps from hardcoded `Asia/Shanghai` to the user's browser local timezone while keeping 24-hour `HH:mm` / `MM-DD HH:mm` formatting.
- **README Onboarding & Capability Matrix**: Updated `README.md` and `README.zh-CN.md` to spotlight the 2-minute zero-server path (`airhelm up -d --tunnel=tailscale`), added an Engine Capability Matrix, linked the new engine/source examples, and highlighted `airhelm doctor` as the first troubleshooting step.
- **Codebase Hygiene**: Removed unused legacy `SingleProjectSettingModal.vue` and added architectural doc comments on `worktree.EnsureWorktree` and `ExecutorManager.EnsureTaskWorktreeWithQuota` clarifying direct main-directory execution as the default mode.

## [1.4.0] - 2026-12-21

### Added
- **Device Settings Popover & Tier-1 Hot-Reload Config**: Replaced the standalone navbar theme button in `TasksView` with a compact gear popover (`外观主题` + owner-only `设备配置`), backed by `GET/POST /api/agent/config` (`HandleDeviceConfig`), daemon `get_config`/`update_config` RPC (`local/brokerclient/config_rpc.go`), and `DeviceConfigModal.vue` for hot-reloading `workspace_root` (with inline remote folder browser), `default_engine`, `approval_mode`, `headless_timeout_sec`, `max_concurrent_slots`, `max_worktrees`, `worktree_idle_ttl_hours`, and webhook notifications.
- **Remote Folder Picker in Create Project**: Added `GET /api/agent/projects/browse` (`HandleBrowseDirs`) and `local/brokerclient/dirs.go` so users can browse directories on the paired remote host directly inside `CreateProjectModal.vue` across desktop and mobile browsers, with automatic fallback to manual path input.
- **Voice Input & Diff Rollback Actions**: Added browser speech-to-text voice input (`useVoiceInput.ts`, right-aligned next to the send button in `ChatInputBar.vue`), plus single-file revert and round rollback controls in `TaskDiffModal.vue` (`useDetailDiffActions.ts`, `worktree.RevertFile`, `worktree.RollbackToBaseline`).
- **Streamlined Onboarding & Approval Memory Rules**: Enhanced `LandingView.vue` onboarding and invite-mode enrollment (`cmd/airhelm/pair.go`, `server/enroll_mode_test.go`, `pendingRoomJoin.ts`), and added per-session remembered approval rules (`local/executor/tool_approval.go`, `useDetailApproval.ts`).

### Changed
- **Clearer Environment Scope Selector (`Env` / `Non-Prod` / `Prod Read`)**: Replaced the ambiguous `Environment` / `test` / `prod` composer badge with a compact `Env` pill and upward-opening popover (`Default`, `Non-Prod`, `Prod Read`) explaining sandbox read-only scope without changing underlying `test`/`prod` values.
- **Room Chat Timezone & Frontend Modularization**: Standardized `RoomChatView.vue` timestamps to 24-hour `Asia/Shanghai` (`HH:mm` / `MM-DD HH:mm`), unified shared Markdown styles (`web/src/styles/`), and decomposed large detail/tasks composables (`useDetailCache.ts`, `useTasksStorage.ts`).

### Fixed
- **Execution Queue, Same-Repo Write Exclusion & SQLite Stability**: Hardened same-workspace write serialization, headless idle timeouts, action queue concurrency (`queue_race_test.go`), and SQLite persistence across local daemon and relay server (`local/store/sqlite.go`, `server/sqlite_store.go`).

## [1.3.2] - 2026-12-18

### Changed
- **License Updated to GNU AGPL-3.0**: Switched the repository license from MIT to GNU Affero General Public License v3.0 (`LICENSE`), and updated license badges/links in `README.md`, `README.zh-CN.md`, and `scripts/generate-homebrew-formula.sh` (`AGPL-3.0-or-later`).

## [1.3.1] - 2026-12-18

### Added
- **Share Mode `auto` Ceiling & UI Polish**: Added optional `--mode auto` support for `airhelm pair --share` and `Scope` editing in `DeviceManagerSheet` / `AgentPairCard` (keeping `read-only` as default), updated `TasksView` icons, and increased `gemini-app` preset `max_concurrency` to `10`.
- **Server Graceful Shutdown & Security Regression Tests**: Added `SIGINT`/`SIGTERM` graceful shutdown with `srv.Close()` in `cmd/airhelm-server/main.go`, plus security regression test suites (`server/security_audit_test.go`, `web/src/utils/__tests__/agentChatSecurity.spec.ts`, and expanded `ToolApproval` / `Worktree` / `Ingress` / `PluginUiSandbox` / `Install` checks).

### Changed
- **CI, Supply-Chain & Docs Hardening**: Added `npm --prefix web test`, `gofmt`, `go vet`, and `go test -race` checks to `.github/workflows/ci.yml`; enforced SHA-256 `checksums.txt` verification in `scripts/install.sh` and `local/binutil/install.go`; unified lowercase `pandanrain/airhelm` repo references; tightened directory/file permissions (`0700`/`0600`) and non-root `Dockerfile` execution; and synchronized `README.md`, `README.zh-CN.md`, `SECURITY.md`, `CONTRIBUTING.md`, `docs/security.md`, and `docs/plugins.md`.

### Security & Fixed
- **Relay Server Security**: Prevented unauthenticated path traversal in `HandleAirhelmBinary`, cross-device `HandlePairGrant` IDOR, Web Push SSRF (blocking private/loopback/link-local/CGNAT IPs, disabling redirects, hiding upstream bodies, and filtering by `OwnsDevice`/`RepoAllowed`), cross-tenant `HandleDeleteTaskAssets` (preserving deletion-tombstone cleanup), `HandleHeartbeat` pre-auth gzip decompression, `HandlePostDoctorRefresh` GET requests, `HandleRoomJoin` missing rate limit, `HandleRoomCallback` missing `target_agent_id` scope, `HandleAdminEnrollTokens` data race, and inline SVG XSS (`CSP: sandbox` + `Content-Disposition: attachment` + `Cache-Control: private`).
- **Local Daemon & Frontend Isolation**: Blocked out-of-worktree `att.Path` reads and attachment SSRF in `local/worktree`, closed shell/flag approval bypasses (`&`, `\r`, `git --output`, `go test -exec`) and missing-task fail-open in `local/executor/tool_approval.go`, inherited parent `ApprovalMode` in `local/orch`, enforced `workspace_root` / `RepoPath` and `sessionID` traversal guards, isolated per-plugin `AIRHELM_CREDS_DIR`, filtered dangerous `env` keys in `local/engines`, restricted `PluginUiSandbox` `loadAsset` bridge to `/api/agent/assets/view`, stripped `style` and `data:image/svg+xml` in `renderMarkdown`, and hardened `scripts/web-sw.js` against `/install.sh` cache poisoning and cross-origin push navigation.

## [1.3.0] - 2026-12-18

### Added
- **Restricted Share Pairing (`airhelm pair --share` / `-share` & Web `Share`)**: Added scoped, revocable device sharing across CLI, server, and Web UI (`proto/protocol.go`, `server/pairing.go`, `server/handlers.go`, `cmd/airhelm/pair.go`, `web/src/components/tasks/DeviceManagerSheet.vue`, `web/src/components/common/AgentPairCard.vue`). Owners can restrict shared sessions by allowed repos (`AllowedRepos`), allowed engines (`AllowedEngines`), maximum approval ceiling (`read-only` default or `ask`, blocking `auto`), and optional custom expiration TTL (`--ttl` or custom duration input in UI).
- **Dynamic Share Scope Management**: Added `POST|PATCH /api/agent/pair/grant` (`HandlePairGrant`) and the `Scope` editor in `DeviceManagerSheet` (`Authorized Browsers`) so device owners can inspect, update repo/engine/ceiling bounds and expiration live, or revoke shared sessions while invalidating caches and SSE streams.
- **Empty Workspace Project Initialization**: Added `POST /api/agent/projects/init` (`HandleInitProject`) with synchronous `actionWaiters` ACK handling (`server/broker.go`, `server/handlers.go`), safe local `InitWorkspaceProject` creating an initialized Git repository with `main` branch commit inside `workspace_root` (`local/config/config.go`, `local/brokerclient/client.go`), and the `+` modal entry on the `Projects` header (`web/src/views/TasksView.vue`, `web/src/composables/useAgentTasksPage.ts`).

### Changed
- **Navigation, Rooms & Access UI Cleanup**: Compacted `TasksView` and `RoomsView` top-left navigation triggers into minimal borderless icons aligned with right-side controls, converted `RoomsView` create/join forms into modal dialogs, clarified `Devices & Access` header actions (`Server Invite`, `Sync`, `+ Bind Code`), and constrained `TasksView` / `DetailView` / `RoomChatView` controls when operating on a shared device (`web/src/stores/agentAuth.ts`, `web/src/views/TasksView.vue`, `web/src/views/RoomsView.vue`, `web/src/views/DetailView.vue`, `web/src/views/RoomChatView.vue`).

### Fixed
- **Hardcoded Share Security Boundaries**: Prevented shared sessions from inheriting admin rights (`IsAdminSession` checks `IsDeviceOwner`), deleting tasks or task assets (`HandleDeleteTask`, `HandleDeleteTaskAssets`), remote updating/renaming devices, inspecting/refreshing host doctor reports (`HandleGetDoctor`, `HandlePostDoctorRefresh`), accessing external source plugins (`server/sources.go`), joining rooms with shared devices (`server/rooms.go`), syncing sessions (`HandlePairSyncStart`), switching to unauthorized repos via `mount_repo`, revoking peer sessions (`HandlePairRevoke`), or continuing to receive expired/unauthorized SSE events (`HandleTaskSSE`, `HandleHomeSSE`).
- **Existing Browser Share Binding Preservation**: Fixed `ConfirmPair` when an already-authenticated owner browser scans a new device's `--share` code (`wasOwner` snapshot check before appending device IDs), ensuring newly joined shared devices retain `role: "share"` while existing owned devices never downgrade (`server/pairing.go`, `server/pair_share_test.go`).

## [1.2.2] - 2026-12-17

### Added
- **Owner & Admin Room Dissolution**: Added `POST|DELETE /api/agent/rooms/dissolve` (`server/rooms.go`, `server/rooms_store.go`, `server/sources.go`) restricted to room owners and server admins, cascading cleanup of room messages, agents, members, SSE subscribers, and `room_assets` files on disk, plus an inline two-step `解散群聊` confirmation action in the room management drawer (`web/src/api/rooms.ts`, `web/src/views/RoomChatView.vue`).

## [1.2.1] - 2026-12-17

### Changed
- **Unified `AIRHELM_DIR` Root & Multi-Instance Service Support**: Simplified `local/paths`, `local/creds`, `local/plugins`, `local/engines`, `local/sandbox`, `local/doctor`, and `cmd/airhelm` to resolve directly from `AIRHELM_DIR` (defaulting to `~/.airhelm`) without threading `home` parameters everywhere (`*ForDir` helpers kept for explicit test directories), and updated `agentService` to derive per-instance `launchd`/`systemd` labels and inject `AIRHELM_DIR` so `up -d`, `down`, `restart`, `status`, and `make up-remote` natively manage isolated instances (`cmd/airhelm/agent_service.go`, `Makefile`).
- **Single Source of Truth for Relay URL**: Made `remote_control.server_url` in `config.yaml` the sole authoritative server URL (`local/config/config.go`, `local/worktree/worktree.go`, `local/doctor/doctor.go`, `cmd/airhelm/`), keeping `serverUrl` in `agent-device.json` strictly for cross-origin guard checks (`local/creds/creds.go`).

### Fixed
- **External Relay Status Display**: Updated `airhelm status` and `airhelm up` output to distinguish embedded loopback relays (`Local` / `Remote`) from direct remote relay connections (`Remote`), with config fallback when runtime state is absent (`cmd/airhelm/main.go`, `cmd/airhelm/up.go`).

## [1.2.0] - 2026-12-17

### Added
- **Multi-User & Multi-Agent Group Rooms (`Rooms`)**: Added cross-device group chat rooms where teammates can join by invite code, bind local agents from their own machines (`@name`, engine, optional model, optional repo, or pure Q&A), mention `@agent` or `@all` to dispatch turns in parallel, and broadcast final replies cleanly without noisy intermediate logs (`proto/rooms.go`, `server/rooms.go`, `server/rooms_store.go`, `local/brokerclient/rooms.go`, `web/src/views/RoomChatView.vue`).
- **Room Image Attachments & Reply Quotas**: Added image upload/rendering in group rooms (with room-scoped asset cleanup on dissolve) and per-agent `maxReplies` / `replyCount` quotas with owner reset controls to prevent unintended token drain.
- **Invite-Only Enrollment & One-Click Onboarding**: Added `enroll_mode: "invite"` TOFU (Trust On First Use) onboarding with one-time `enroll-token` generation/revocation for admins (`admin_devices` / `admin_sessions`), `/install.sh` embedded serving on `airhelm-server` (`scripts/embed.go`), and shareable one-line install commands in `DeviceManagerSheet` (`server/pairing.go`, `server/enroll_test.go`, `scripts/install.sh`).
- **Remote Server Deployment & Isolated Client Targets**: Added `scripts/deploy-server.sh` (`make deploy DEPLOY_HOST=...`) to cross-compile and deploy `airhelm-server` with `systemd`, plus `make up-remote` (background `nohup`) and `airhelm-pub` wrapper installed via `make install` for running an isolated `AIRHELM_DIR` client against a shared relay.

### Changed
- **Unified YAML Server Configuration**: Consolidated `airhelm-server` flags and environment variables into `-config config.yaml` (`addr`, `data_dir`, `bin_dir`, `web_dir`, `vapid_subject`, `bootstrap_secret`, `enroll_mode`, `admin_devices`, `admin_sessions`) with matching `server:` block support in `~/.airhelm/config.yaml` and updated `Dockerfile` / `docker-compose.yml` (`cmd/airhelm-server/main.go`, `local/config/config.go`).
- **Unified Read-Only Room Safety Policy**: Standardized bound room agents on safe `read-only` execution (allowing read-only inspection and read-only git/file queries while blocking writes), and streamlined the room member/agent management drawer layout.
- **Cascading Cleanup on Delete/Logout/Revoke**: Deleting a session, revoking a device, deleting a task, or dissolving a room now cascades cleanup across room memberships, `room_assets` / `agent_assets` files on disk, SSE `roomSubscribers`, `sessionPrefs`, `sessionProjects`, Web Push subscriptions, `device_snapshots`, `agent_updates.json`, and `agent_deletions.json` (`server/handlers.go`, `server/broker.go`, `server/types.go`, `server/rooms.go`).

### Fixed
- **Antigravity Headless & Read-Only Compatibility**: Disabled `--settings hooks` injection for `antigravity` (`agy` CLI) which rejected unknown `"hooks"` settings (`local/executor/tool_approval.go`), surfaced `denied_actions` errors cleanly in headless stream parsing (`local/executor/stream.go`), and expanded read-only allowance for safe git/inspection commands (`local/executor/executor.go`).

## [1.1.8] - 2026-12-17

### Fixed
- **Remote GitHub Self-Update (`HTTP 302`)**: Used a redirect-following HTTP client when downloading GitHub Release assets (`github:latest`) instead of sharing the relay client's `ErrUseLastResponse` redirect blocker (`cmd/airhelm/agent_update.go`).
- **Up-to-Date Version Detection & UI**: Added semantic version comparison and lightweight GitHub `/releases/latest` tag lookup on the server (`proto/release.go`, `server/agent_update.go`), cleared stale update errors once a device is already running the latest release, and updated `DeviceManagerSheet` to show `Already on the latest version` without offering an unnecessary restart.

## [1.1.7] - 2026-12-17

### Fixed
- **Web Push Compatibility & Auto-Subscription**: Replaced `@localhost` default VAPID subject with a valid domain (`mailto:push@airhelm.dev`) with automatic migration for existing SQLite metadata (fixing Apple APNs `403 BadJwtToken` rejections), waited for an active Service Worker before calling `pushManager.subscribe()`, added a navbar alert toggle/status bell and iOS Add-to-Home-Screen guidance, and ensured Web Push sync runs on home/detail entry points.
- **Native Session Discovery & Continuation Sync**: Preserved `NativeSessionID` mapping and metadata when resuming native Antigravity/Claude/Codex sessions, stabilized Hub `ProjectID` resolution, and avoided redundant per-turn reverse-sync writes.
- **Detail Hydration, Diff & Status UX**: Reduced detail-load latency and heartbeat SQLite contention via action wakeup streams and disk/memory snapshots, fixed status flicker during continuous follow-up sends (`applyOutgoingStatusGuard` + `DetailHeader` busy state), and wired `Files` menu tab selection in `TaskDiffModal`.
- **Doctor, Remote Update & Idle Process Hygiene**: Parallelized `airhelm doctor` probes with cached/prefetched drawer rendering, fixed remote device update verification and status polling (`airhelm update`), and avoided spawning ephemeral `codex app-server` processes every 15 minutes when `~/.codex/models_cache.json` is available.

## [1.1.6] - 2026-12-16

### Added
- **End-to-End PWA Web Push (VAPID)**: Implemented pure Go stdlib RFC 8292 VAPID JWT signing and RFC 8291 `aes128gcm` payload encryption (`server/webpush.go`), SQLite push subscription persistence, `/api/agent/push/*` endpoints, and Service Worker push/notificationclick routing so iOS/Android PWAs receive background completion, failure, and approval alerts.
- **Runtime Tool-Level Approval Callbacks (Codex, Claude Code, Antigravity)**: Replaced coarse pre-turn prompt gating with live runtime interception for mutating tool calls while auto-allowing safe read-only tools/commands. Wired Codex via bidirectional JSON-RPC `requestApproval` handling (`approvalPolicy: "on-request"`), and Claude Code / Antigravity via temporary `PreToolUse` hook settings calling `airhelm _tool-approve` over the daemon Unix socket; updated the mobile Approval Gate card to display `toolName` and `command`.

### Removed
- **Legacy Internal & GitLab MR Residues**: Removed hardcoded internal MCP tool names, legacy governance metadata (`gov.environment`, `gov.requested_model`, `gov.requested_effort`), GitLab MR auto-extraction, and background merged-MR polling/auto-archiving; generalized `auth_gitlab` doctor check to `auth_git`.

## [1.1.5] - 2026-12-14

### Added
- **External Engine Plugin System (`~/.airhelm/engines/`)**: Install, scaffold, probe, and manage custom external coding engines via `airhelm engine` (`list` / `install` / `remove` / `init` / `probe`), including a built-in `gemini-app` preset for macOS Gemini.app Task mode, per-engine concurrency limits, orchestrator integration (`airhelm orch`), scoped quota refresh, and custom UI badges/icons (`docs/engines.md`).
- **Stable macOS Local Code Signing**: Added automatic/managed local code-signing identity (`Airhelm Local Sign`) in `make install`, `scripts/install.sh`, `airhelm update`, and `airhelm doctor` checks so macOS TCC permissions (e.g., Accessibility) persist across upgrades.
- **Named Cloudflare Tunnel Support**: Added optional `remote_control.cloudflared_tunnel` and `remote_control.public_url` configuration so `airhelm up -d --tunnel=cloudflared` runs a persistent custom domain instead of rotating `trycloudflare.com` URLs on restart.

## [1.1.4] - 2026-12-11

### Added
- **Task Notifications**: Send completion, failure, and approval-required events to Feishu/Lark, Slack, Discord, or generic webhooks; verify delivery with `airhelm notify test`.
- **Multi-Agent Orchestration**: Manage child-agent sessions from the CLI and follow their status, rounds, and results in the detail view.
- **Plugin UI Examples**: Add a GitHub pull-request source plugin and sandboxed custom interfaces for local source plugins.
- **Security Posture Checks**: Extend `airhelm doctor` with checks for approval defaults, relay TLS, credential permissions, and plugin exposure.

### Changed
- **Release Artifacts**: Publish multi-architecture Docker images and Homebrew formulae alongside GitHub release archives.
- **Frontend Tests**: Run Vitest and timeline checks from `make test` and the release workflow.

## [1.1.3] - 2026-12-11

### Added
- **Local Plugin Custom UI (`ui: ui.html`)**: Source plugins can ship a self-contained HTML UI inside `~/.airhelm/plugins/<id>/`, relayed via `/api/agent/sources/ui` and rendered in an isolated `PluginUiSandbox` (`sandbox="allow-scripts"`, strict `connect-src 'none'` CSP) with `window.airhelm` SDK (`list`, `detail`, `loadAsset`, `previewImage`, `dispatch`, `getState`/`setState`, `toast`, `openUrl`, `onThemeChange`, `onRefresh`).
- **List Metadata Passthrough**: Plugins returning `{"items": [...], ...}` preserve extra top-level fields as `meta` in `/api/agent/sources/items`.

### Changed
- **Bottom-Sheet Sources Drawer**: Converted `SourceInboxDrawer` to a unified bottom-up slide sheet across mobile and desktop, and split the iframe bridge out into `PluginUiSandbox.vue`.

### Fixed
- **Fallback Input Sizing**: Fixed `.source-query-input` vertical flex squishing and native capsule styling in multi-field plugin forms.

## [1.1.2] - 2026-12-11

### Added
- **Declarative Plugin Fields & JSON Params**: Source plugin manifests can declare `fields`, rendered as labeled inputs in the Sources drawer and passed to plugins as raw JSON via `AIRHELM_PLUGIN_PARAMS`.
- **Source Attachments**: Thumbnail previews for source item image attachments.

### Changed
- **Sources Drawer Paging**: Items load 10 per page with a bottom "Load more / Load earlier" button that auto-hides once exhausted; selections persist across pages.
- **Sources Drawer Styling**: Aligned 36px query inputs and Fetch button, and switched buttons, pills, chips and selection states to the theme primary palette (previously fell back to near-black).
- `airhelm update` pulls releases from GitHub; unified Airhelm title.

### Fixed
- Source API calls now send the `pluginId` query parameter.

## [1.1.1] - 2026-12-10

### Changed
- **Streamlined CLI Surface**: Consolidated CLI to 9 core commands (`up [-d]`, `down`, `status`, `pair`, `logs`, `restart`, `update`, `init`, `version`) and removed redundant `start` / `stop` / `run` / `service` subcommands.
- **Clearer `Local` / `Remote` Labels**: Renamed `Web UI` / `Mobile UI` output labels to `Local` / `Remote` across `airhelm up` and `airhelm status`.
- **Crisp Adaptive Terminal QR Code**: Upgraded `renderTerminalQR` to render compact 1-module quiet-zone black-on-white ANSI QR cards that look clean and scan reliably on both Light and Dark terminal themes.

### Fixed
- **macOS `launchd` Tailscale CLI Detection**: Injects `TERM=dumb` when running Tailscale under `launchd` and parses `https://*.ts.net` directly from `tailscale serve --bg` output so `airhelm up -d --tunnel=tailscale` resolves the Remote HTTPS URL cleanly without false warnings.

## [1.1.0] - 2026-12-10

### Added
- **Local Source Plugin System (`~/.airhelm/plugins/`)**: Vendor-neutral plugin runtime + relay routes (`/api/agent/sources/{plugins,items,detail}`) and unified Web/mobile **Sources** drawer (`SourceInboxDrawer.vue`). Includes an open-source `examples/plugins/github-issues` plugin and full authoring guide (`docs/plugins.md`).
- **Always-On Background Mode (`airhelm up -d` & `airhelm down`)**: Converged embedded Web console + daemon + tunnel (`--tunnel=tailscale` / `cloudflared`) into a single command that registers an OS user service (macOS `launchd` / Linux `systemd --user`) for automatic startup on login, prints the pairing QR immediately, and stops cleanly with `airhelm down`.

### Fixed
- **macOS Tailscale Serve Timeout Handling**: Directly invokes `/Applications/Tailscale.app/Contents/MacOS/Tailscale` and terminates the full process group on timeout so `airhelm up --tunnel=tailscale` never hangs when Tailscale Serve awaits first-time tailnet enablement, surfacing the exact enable URL instead.

### Changed
- Removed hardcoded business-specific trackers from core Go packages and Vue UI in favor of local Source Plugins.

## [1.0.0] - 2026-12-10

### Added
- **Claude Code Engine Adapter**: Full headless execution (`-p`, `--output-format stream-json`, `--resume`, `--permission-mode`), `~/.claude/projects/*.jsonl` session discovery, doctor check, and UI platform icon/selector support.
- **Mobile Approval Gate (`auto` / `ask` / `read-only`)**: Pauses write-intent turns in `WAITING_APPROVAL` and renders a mobile confirmation card (**Approve & Run** / **Read-only** / **Reject**) in the Web/PWA console.
- **Durable SQLite Persistence (`CGO_ENABLED=0`)**: Pure-Go `modernc.org/sqlite` WAL storage for both the relay (`airhelm-server.db`) and local daemon (`tasks.db` with automatic JSON migration), preserving offline device snapshots and pending actions across restarts.
- **Onboarding Wizard (`airhelm init`)**: Interactive setup (and `--yes` scripted mode) that scans Git repos, detects installed AI coding CLIs, configures relay URL, and sets default approval policy.
- **Linux `systemd --user` Service**: Cross-platform `airhelm service install|uninstall` supporting both macOS `launchd` and Linux `systemd --user`.
- **Docker & Multi-Arch Release Pipelines**: Multi-stage `Dockerfile`, `docker-compose.yml`, `make build-all` (`darwin`/`linux` on `amd64`/`arm64`), and GitHub Actions CI/Release workflows.
