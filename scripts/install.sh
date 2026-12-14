#!/usr/bin/env sh
set -eu

REPO="${AIRHELM_REPO:-pandanrain/Airhelm}"
INSTALL_DIR="${AIRHELM_INSTALL_DIR:-}"

uname_s="$(uname -s)"
case "$uname_s" in
  Darwin) os="darwin" ;;
  Linux) os="linux" ;;
  *)
    echo "Unsupported OS: $uname_s (Airhelm supports macOS and Linux)" >&2
    exit 1
    ;;
esac

uname_m="$(uname -m)"
case "$uname_m" in
  x86_64|amd64) arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *)
    echo "Unsupported architecture: $uname_m (Airhelm supports amd64 and arm64)" >&2
    exit 1
    ;;
esac

if [ -z "$INSTALL_DIR" ]; then
  if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="$HOME/.local/bin"
  fi
fi
mkdir -p "$INSTALL_DIR"

archive="airhelm-${os}-${arch}.tar.gz"
url="https://github.com/${REPO}/releases/latest/download/${archive}"
tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

echo "Downloading ${archive} from https://github.com/${REPO}..."
if ! curl -fsSL "$url" -o "$tmpdir/$archive"; then
  echo "Failed to download ${url}." >&2
  echo "If no GitHub release tag has been published yet, build from source instead:" >&2
  echo "  git clone https://github.com/${REPO}.git && cd Airhelm && make build && ./bin/airhelm up" >&2
  exit 1
fi

tar -xzf "$tmpdir/$archive" -C "$tmpdir"
bin_src="$(find "$tmpdir" -type f -name airhelm | head -n 1)"
srv_src="$(find "$tmpdir" -type f -name airhelm-server | head -n 1 || true)"

if [ -z "$bin_src" ]; then
  echo "Archive did not contain airhelm binary" >&2
  exit 1
fi

install -m 0755 "$bin_src" "$INSTALL_DIR/airhelm"
if [ -n "$srv_src" ]; then
  install -m 0755 "$srv_src" "$INSTALL_DIR/airhelm-server"
fi

if [ "$os" = "darwin" ]; then
  if "$INSTALL_DIR/airhelm" _codesign --help >/dev/null 2>&1; then
    echo "🔐 Configuring local macOS code signing (Touch ID / password may be requested once)..."
    "$INSTALL_DIR/airhelm" _codesign --target "$INSTALL_DIR/airhelm" || true
  elif command -v codesign >/dev/null 2>&1; then
    codesign -s - -f -i io.airhelm.agent "$INSTALL_DIR/airhelm" >/dev/null 2>&1 || true
  fi
fi

echo "✓ Installed airhelm to $INSTALL_DIR/airhelm"
"$INSTALL_DIR/airhelm" version || true
echo ""
echo "Next: start everything in one command:"
echo "  airhelm up"
