#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

if [ ! -f "${SCRIPT_DIR}/airhelm" ] || [ ! -f "${SCRIPT_DIR}/airhelm-server" ]; then
  echo "✗ Missing airhelm or airhelm-server in ${SCRIPT_DIR}" >&2
  exit 1
fi

chmod +x "${SCRIPT_DIR}/airhelm" "${SCRIPT_DIR}/airhelm-server"

if [ "$(uname -s)" = "Darwin" ]; then
  xattr -dr com.apple.quarantine "${SCRIPT_DIR}/airhelm" "${SCRIPT_DIR}/airhelm-server" 2>/dev/null || true
fi

if [ -d "${INSTALL_DIR}" ] && [ -w "${INSTALL_DIR}" ]; then
  cp -f "${SCRIPT_DIR}/airhelm" "${INSTALL_DIR}/airhelm"
  cp -f "${SCRIPT_DIR}/airhelm-server" "${INSTALL_DIR}/airhelm-server"
else
  sudo mkdir -p "${INSTALL_DIR}"
  sudo cp -f "${SCRIPT_DIR}/airhelm" "${INSTALL_DIR}/airhelm"
  sudo cp -f "${SCRIPT_DIR}/airhelm-server" "${INSTALL_DIR}/airhelm-server"
fi

echo "✓ Installed airhelm and airhelm-server to ${INSTALL_DIR}"
echo ""
echo "Next steps:"
echo "  airhelm up -d     # Start local background service"
echo "  airhelm pair      # Generate QR code / pairing code for mobile"
echo "  airhelm doctor    # Check local CLI engines and environment"
