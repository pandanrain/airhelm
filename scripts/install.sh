#!/usr/bin/env sh
set -eu

REPO="${AIRHELM_REPO:-pandanrain/airhelm}"
INSTALL_DIR="${AIRHELM_INSTALL_DIR:-}"
DEFAULT_SERVER="${AIRHELM_SERVER:-}"
DEFAULT_ENROLL_MODE="${AIRHELM_ENROLL_MODE:-}"
SERVER_URL=""
ENROLL_TOKEN="${AIRHELM_ENROLL_TOKEN:-}"
WORKSPACE_DIR=""
ISOLATED_DIR="${AIRHELM_DIR:-}"
DAEMON_MODE=0
AUTO_START=0

if [ -n "$ENROLL_TOKEN" ]; then
  AUTO_START=1
fi

usage() {
  cat <<'EOF'
Install airhelm from GitHub Releases and optionally connect to a relay server.

Options:
  --server <url>          Relay server URL (e.g. https://relay.example.com)
  --enroll-token <token>  One-time device enrollment token for invite-only servers
  --workspace <dir>       Root workspace directory containing git repos
  --dir <path>            Isolated AIRHELM_DIR (e.g. ~/.airhelm-public)
  -d, --daemon            Run airhelm in background as a user service
  --up                    Start airhelm up immediately after install
  -h, --help              Show this help message
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --server)
      [ "$#" -ge 2 ] || { echo "Missing value for --server" >&2; exit 1; }
      SERVER_URL="$2"; AUTO_START=1; shift 2 ;;
    --server=*)
      SERVER_URL="${1#--server=}"; AUTO_START=1; shift ;;
    --enroll-token)
      [ "$#" -ge 2 ] || { echo "Missing value for --enroll-token" >&2; exit 1; }
      ENROLL_TOKEN="$2"; AUTO_START=1; shift 2 ;;
    --enroll-token=*)
      ENROLL_TOKEN="${1#--enroll-token=}"; AUTO_START=1; shift ;;
    --workspace)
      [ "$#" -ge 2 ] || { echo "Missing value for --workspace" >&2; exit 1; }
      WORKSPACE_DIR="$2"; shift 2 ;;
    --workspace=*)
      WORKSPACE_DIR="${1#--workspace=}"; shift ;;
    --dir)
      [ "$#" -ge 2 ] || { echo "Missing value for --dir" >&2; exit 1; }
      ISOLATED_DIR="$2"; shift 2 ;;
    --dir=*)
      ISOLATED_DIR="${1#--dir=}"; shift ;;
    -d|--daemon)
      DAEMON_MODE=1; shift ;;
    --up)
      AUTO_START=1; shift ;;
    -h|--help)
      usage; exit 0 ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1 ;;
  esac
done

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
checksums_url="https://github.com/${REPO}/releases/latest/download/checksums.txt"
tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

echo "Downloading ${archive} from https://github.com/${REPO}..."
if ! curl -fsSL "$url" -o "$tmpdir/$archive"; then
  echo "Failed to download ${url}." >&2
  echo "If no GitHub release tag has been published yet, build from source instead:" >&2
  echo "  git clone https://github.com/${REPO}.git && cd airhelm && make build && ./bin/airhelm up" >&2
  exit 1
fi

echo "Verifying SHA-256 checksum..."
if ! curl -fsSL "$checksums_url" -o "$tmpdir/checksums.txt"; then
  echo "Failed to download ${checksums_url}; aborting install for safety." >&2
  exit 1
fi
expected_sha="$(awk -v f="$archive" '$2 == f || $2 == "*"f { print $1; exit }' "$tmpdir/checksums.txt")"
if [ -z "$expected_sha" ]; then
  echo "Checksum entry for ${archive} not found in checksums.txt; aborting." >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  actual_sha="$(sha256sum "$tmpdir/$archive" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  actual_sha="$(shasum -a 256 "$tmpdir/$archive" | awk '{print $1}')"
else
  echo "Neither sha256sum nor shasum found; cannot verify archive integrity." >&2
  exit 1
fi
if [ "$actual_sha" != "$expected_sha" ]; then
  echo "Checksum verification failed for ${archive}!" >&2
  echo "  expected: ${expected_sha}" >&2
  echo "  actual:   ${actual_sha}" >&2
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

if [ "$AUTO_START" = "1" ]; then
  TARGET_SERVER="${SERVER_URL:-$DEFAULT_SERVER}"
  if [ -z "$TARGET_SERVER" ]; then
    echo "Error: --server is required when starting remotely" >&2
    exit 1
  fi
  if [ -n "$ISOLATED_DIR" ]; then
    export AIRHELM_DIR="$ISOLATED_DIR"
  fi
  if [ "$DEFAULT_ENROLL_MODE" = "invite" ] && [ -z "$ENROLL_TOKEN" ] && [ -r /dev/tty ] && [ -w /dev/tty ]; then
    echo "" >/dev/tty
    echo "🔐 当前服务已开启邀请准入 (invite 模式)，新设备首次接入需提供管理员发放的 Enroll Token（已注册设备可直接回车跳过）" >/dev/tty
    printf "请输入 Enroll Token: " >/dev/tty
    IFS= read -r ENROLL_TOKEN </dev/tty || true
  fi
  set -- up --server "$TARGET_SERVER"
  if [ -n "$ENROLL_TOKEN" ]; then
    set -- "$@" --enroll-token "$ENROLL_TOKEN"
  fi
  if [ -n "$WORKSPACE_DIR" ]; then
    set -- "$@" --workspace "$WORKSPACE_DIR"
  fi
  if [ "$DAEMON_MODE" = "1" ]; then
    set -- "$@" -d
  fi
  echo ""
  echo "🚀 Starting airhelm and connecting to ${TARGET_SERVER}..."
  if [ ! -t 0 ] && [ -r /dev/tty ]; then
    exec "$INSTALL_DIR/airhelm" "$@" </dev/tty
  fi
  exec "$INSTALL_DIR/airhelm" "$@"
fi

echo ""
if [ -n "$DEFAULT_SERVER" ]; then
  echo "Next: connect to ${DEFAULT_SERVER} with:"
  echo "  $INSTALL_DIR/airhelm up --server ${DEFAULT_SERVER} --enroll-token <token>"
else
  echo "Next: start everything in one command:"
  echo "  airhelm up"
fi
