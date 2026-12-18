#!/usr/bin/env bash
set -euo pipefail

DEPLOY_HOST="${DEPLOY_HOST:-}"
if [ -z "${DEPLOY_HOST}" ]; then
  echo "Usage: DEPLOY_HOST=<ssh-host> bash scripts/deploy-server.sh" >&2
  exit 1
fi
DEPLOY_ADDR="${DEPLOY_ADDR:-0.0.0.0:6790}"
DEPLOY_DIR="${DEPLOY_DIR:-/opt/airhelm-server}"
DEPLOY_SERVICE="${DEPLOY_SERVICE:-airhelm-server}"
DEPLOY_ENROLL_MODE="${DEPLOY_ENROLL_MODE:-invite}"

echo "▶ Inspecting remote host ${DEPLOY_HOST}..."
REMOTE_INFO="$(ssh -o ConnectTimeout=8 "${DEPLOY_HOST}" 'printf "%s\t%s\t%s\t%s\n" "$(id -un)" "$(id -gn)" "$(uname -s | tr "[:upper:]" "[:lower:]")" "$(uname -m)"')"
IFS=$'\t' read -r REMOTE_USER REMOTE_GROUP REMOTE_OS REMOTE_ARCH <<< "${REMOTE_INFO}"

case "${REMOTE_ARCH}" in
  x86_64|amd64) GOARCH="amd64" ;;
  aarch64|arm64) GOARCH="arm64" ;;
  *)
    echo "✗ Unsupported remote architecture: ${REMOTE_ARCH}" >&2
    exit 1
    ;;
esac

GOOS="${REMOTE_OS}"
OUT_BIN="bin/dist/airhelm-server-${GOOS}-${GOARCH}"
mkdir -p bin/dist

VERSION="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || true)"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

echo "▶ Cross-compiling ${OUT_BIN} (version=${VERSION}, commit=${COMMIT})..."
CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" go build -trimpath \
  -ldflags="-s -w -X main.buildVersion=${VERSION} -X main.buildCommit=${COMMIT} -X main.buildTime=${BUILD_TIME}" \
  -o "${OUT_BIN}" ./cmd/airhelm-server

PORT="${DEPLOY_ADDR##*:}"

echo "▶ Preparing remote directories on ${DEPLOY_HOST}:${DEPLOY_DIR}..."
ssh "${DEPLOY_HOST}" "sudo mkdir -p '${DEPLOY_DIR}/data' '${DEPLOY_DIR}/bin' && sudo chown -R '${REMOTE_USER}:${REMOTE_GROUP}' '${DEPLOY_DIR}'"

echo "▶ Uploading binary to ${DEPLOY_HOST}..."
scp -q "${OUT_BIN}" "${DEPLOY_HOST}:${DEPLOY_DIR}/.airhelm-server.tmp"

echo "▶ Installing systemd unit (${DEPLOY_SERVICE}) and restarting..."
ssh "${DEPLOY_HOST}" "bash -s" <<EOF
set -euo pipefail
chmod 755 '${DEPLOY_DIR}/.airhelm-server.tmp'
mv -f '${DEPLOY_DIR}/.airhelm-server.tmp' '${DEPLOY_DIR}/airhelm-server'

if [ ! -f '${DEPLOY_DIR}/config.yaml' ]; then
  cat <<'CFG' > '${DEPLOY_DIR}/config.yaml'
addr: ${DEPLOY_ADDR}
data_dir: ${DEPLOY_DIR}/data
bin_dir: ${DEPLOY_DIR}/bin
web_dir: ""
vapid_subject: ""
bootstrap_secret: ""
enroll_mode: ${DEPLOY_ENROLL_MODE}
admin_devices: []
admin_sessions: []
CFG
  chmod 600 '${DEPLOY_DIR}/config.yaml'
fi

sudo tee '/etc/systemd/system/${DEPLOY_SERVICE}.service' >/dev/null <<'UNIT'
[Unit]
Description=Airhelm Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${REMOTE_USER}
Group=${REMOTE_GROUP}
WorkingDirectory=${DEPLOY_DIR}
ExecStart=${DEPLOY_DIR}/airhelm-server -config ${DEPLOY_DIR}/config.yaml
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT

sudo systemctl daemon-reload
sudo systemctl enable '${DEPLOY_SERVICE}' >/dev/null
sudo systemctl restart '${DEPLOY_SERVICE}'

for i in \$(seq 1 20); do
  if curl -fsS "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done

STATUS="\$(systemctl is-active '${DEPLOY_SERVICE}')"
HEALTH="\$(curl -fsS "http://127.0.0.1:${PORT}/healthz")"
VER="\$(curl -fsS "http://127.0.0.1:${PORT}/api/version")"
echo "✓ Service ${DEPLOY_SERVICE}: \${STATUS}"
echo "✓ Health: \${HEALTH}"
echo "✓ Version: \${VER}"
EOF
