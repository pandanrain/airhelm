# Changelog

All notable changes to **Airhelm** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [2.0.0] - 2026-12-10

### Added
- **Claude Code Engine Adapter**: Full headless execution (`-p`, `--output-format stream-json`, `--resume`, `--permission-mode`), `~/.claude/projects/*.jsonl` session discovery, doctor check, and UI platform icon/selector support.
- **Mobile Approval Gate (`auto` / `ask` / `read-only`)**: Pauses write-intent turns in `WAITING_APPROVAL` and renders a mobile confirmation card (**Approve & Run** / **Read-only** / **Reject**) in the Web/PWA console.
- **Durable SQLite Persistence (`CGO_ENABLED=0`)**: Pure-Go `modernc.org/sqlite` WAL storage for both the relay (`airhelm-server.db`) and local daemon (`tasks.db` with automatic JSON migration), preserving offline device snapshots and pending actions across restarts.
- **Onboarding Wizard (`airhelm init`)**: Interactive setup (and `--yes` scripted mode) that scans Git repos, detects installed AI coding CLIs, configures relay URL, and sets default approval policy.
- **Linux `systemd --user` Service**: Cross-platform `airhelm service install|uninstall` supporting both macOS `launchd` and Linux `systemd --user`.
- **Docker & Multi-Arch Release Pipelines**: Multi-stage `Dockerfile`, `docker-compose.yml`, `make build-all` (`darwin`/`linux` on `amd64`/`arm64`), and GitHub Actions CI/Release workflows.
