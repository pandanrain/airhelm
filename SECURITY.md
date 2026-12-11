# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| 1.0.x   | :white_check_mark: |
| < 1.0   | :x:                |

## Security Architecture Overview

Airhelm operates as a self-hosted control plane for local coding agents:

- **Device Pairing & Authentication**: Daemon instances authenticate to the relay using a Trust-On-First-Use (TOFU) device credential (or optional `AGENT_BOOTSTRAP_SECRET`), while browser/mobile clients pair via short-lived QR codes or 8-character pairing codes stored with HTTP-only session cookies.
- **Approval Gate (`ask` / `read-only` / `auto`)**: When `approval_mode: ask` is active (recommended for mobile steering), prompts detected as file-writing or git-mutating pause in `WAITING_APPROVAL` until explicitly approved or downgraded to `read-only` from the console.
- **Git Worktree Isolation**: Each task executes inside an isolated Git worktree rather than mutating your primary checkout.
- **TLS Verification**: Relay connections verify TLS certificates against system roots by default. Use `remote_control.tls_ca_file` (or explicit `insecure_skip_verify: true`) only for self-signed private relays.

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report suspected vulnerabilities privately using **GitHub Security Advisories** ("Report a vulnerability" under the Security tab of `pandanrain/airhelm`). Include:

1. A clear description of the vulnerability and affected component (`airhelm`, `airhelm-server`, or `web/`).
2. Reproduction steps or a minimal proof of concept.
3. Potential impact and suggested remediation, if known.

We aim to acknowledge reports within 72 hours and provide status updates as fixes are prepared.
