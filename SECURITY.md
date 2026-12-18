# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| 1.3.x   | :white_check_mark: |
| 1.2.x   | :white_check_mark: |
| < 1.2   | :x:                |

## Security Architecture Overview

Airhelm operates as a self-hosted control plane for local coding agents:

- **Device Pairing, Invite Enrollment & Scoped Sharing**: Daemon instances authenticate to the relay using a Trust-On-First-Use (TOFU) device credential (optionally gated by `enroll_mode: "invite"` one-time tokens or `bootstrap_secret` / `AGENT_BOOTSTRAP_SECRET`). Browser/mobile clients pair via short-lived QR or 8-character pairing codes (`HttpOnly` session cookies), and owners can issue scoped, revocable share grants (`airhelm pair --share`) restricted by repo, engine, and approval ceiling.
- **Approval Gate (`ask` / `read-only` / `auto`)**: When `approval_mode: ask` is active (recommended for mobile steering), mutating tool calls and write prompts pause in `WAITING_APPROVAL` until explicitly approved or downgraded to `read-only` from the console; runtime tool approval fails closed on missing task context.
- **Release Integrity & Sandboxing**: Release installers (`scripts/install.sh` and `airhelm update`) verify SHA-256 archive checksums against `checksums.txt`, and plugin UIs run inside an opaque-origin `sandbox="allow-scripts"` iframe with strict CSP and `/api/agent/assets/view`-scoped asset bridging.
- **Git Worktree Isolation**: Each task executes inside an isolated Git worktree rather than mutating your primary checkout.
- **TLS Verification**: Relay connections verify TLS certificates against system roots by default. Use `remote_control.tls_ca_file` (or explicit `insecure_skip_verify: true`) only for self-signed private relays.

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report suspected vulnerabilities privately using **GitHub Security Advisories** ("Report a vulnerability" under the Security tab of `pandanrain/airhelm`). Include:

1. A clear description of the vulnerability and affected component (`airhelm`, `airhelm-server`, or `web/`).
2. Reproduction steps or a minimal proof of concept.
3. Potential impact and suggested remediation, if known.

We aim to acknowledge reports within 72 hours and provide status updates as fixes are prepared.
