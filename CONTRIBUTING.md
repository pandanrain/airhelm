# Contributing to Airhelm

Thanks for your interest in contributing to **Airhelm**!

## Architecture & Module Boundaries

Airhelm is organized into three strictly layered areas (enforced by [`boundary_test.go`](boundary_test.go)):

- `proto/` — Shared wire contracts, task state machine, and engine catalog.
- `server/` & `cmd/airhelm-server/` — Relay server, device pairing, SQLite snapshot persistence, SSE streaming, and embedded Web/PWA serving (`web/`). **Must never import `local/*` packages** (except `local/safego`).
- `local/` & `cmd/airhelm/` — Local daemon (`airhelm`), engine adapters (`claudeclient`, `codexclient`, `hubclient`/Antigravity, `deepseekclient`, `codebuddyclient`, and external YAML engine plugins under `local/engines/`), session discovery, Git worktree manager, and approval gate.
- `web/` — Vue 3 + TypeScript + Vite PWA console.

## Development Setup

### Prerequisites

- Go (version specified in `go.mod`)
- Node.js 22+ & npm
- Git

### Build & Run Tests

```bash
# Build frontend bundle + local/server binaries
make build

# Run frontend typecheck + build + full Go test suite
make test

# Cross-compile static CGO_ENABLED=0 binaries (darwin/linux, amd64/arm64)
make build-all
```

> **Note:** Because `web/serve.go` embeds `web/dist`, run `npm --prefix web run build` (or `make test`) after editing files under `web/` so Go tests pick up the updated frontend bundle.

## Adding a New Coding Engine Adapter

> **Tip:** Before adding a compiled built-in adapter, consider implementing an **External Engine Plugin** (`~/.airhelm/engines/<id>/engine.yaml`) via `airhelm engine init` — see [docs/engines.md](docs/engines.md).

To add a first-party compiled engine adapter:

1. Register the engine ID and model list in `proto/engines.go` (`DefaultEngineCatalog`) and `proto/task.go` (`NormalizeEngine`).
2. Add a client package under `local/<engine>client/` for binary lookup, headless CLI invocation, and session transcript parsing.
3. Wire execution and read-only permission flags in `local/executor/executor.go` and discovery in `local/discovery/sessions.go` + `local/config/config.go`.
4. Add UI platform badge and selector support under `web/src/components/common/AgentPlatformLogo.vue` and `web/src/composables/useAgentEngines.ts`.
5. Include unit tests for CLI argument generation and stream/session parsing.

## Submitting Pull Requests

1. Fork the repository and create a feature branch from `main`.
2. Keep changes focused and well-tested; ensure `make test` passes with zero boundary violations.
3. Update documentation (`README.md` or `CHANGELOG.md`) when adding user-facing flags or behaviors.
4. Fill out the Pull Request template cleanly.
