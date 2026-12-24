Airhelm CLI Release Archive
===========================

Quick Install (macOS / Linux):
  bash install.sh

What install.sh does:
  1. Removes macOS Gatekeeper quarantine attribute (if on macOS)
  2. Marks `airhelm` and `airhelm-server` as executable
  3. Installs both binaries into /usr/local/bin (override with INSTALL_DIR=...)

Manual Install (if macOS blocks double-clicking):
  xattr -dr com.apple.quarantine airhelm airhelm-server
  chmod +x airhelm airhelm-server
  sudo mv airhelm airhelm-server /usr/local/bin/

After installing:
  airhelm up -d     # Start local background service (http://127.0.0.1:6790)
  airhelm pair      # Pair your phone via QR code or 8-char short code
  airhelm doctor    # Check local CLI engines and environment
  airhelm down      # Stop background service

---
快速安装（macOS / Linux）：
  bash install.sh

脚本会自动去除 macOS 下载隔离标记（xattr）、添加可执行权限，并将
`airhelm` 与 `airhelm-server` 安装到 /usr/local/bin（可通过 INSTALL_DIR 自定义）。
