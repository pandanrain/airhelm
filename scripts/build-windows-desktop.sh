#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-$(git -C "$ROOT_DIR" describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo 0.0.0)}"
COMMIT="${COMMIT:-$(git -C "$ROOT_DIR" rev-parse --short HEAD 2>/dev/null || echo unknown)}"
GOARCH="${GOARCH:-amd64}"
OUT_DIR="${OUT_DIR:-$ROOT_DIR/bin/desktop}"
STAGE_DIR="$OUT_DIR/airhelm-desktop-windows-${GOARCH}"
ZIP_PATH="$OUT_DIR/airhelm-desktop-windows-${GOARCH}.zip"

rm -rf "$STAGE_DIR" "$ZIP_PATH"
mkdir -p "$STAGE_DIR"

echo "▸ Building Windows tray launcher (windows/${GOARCH})..."
(cd "$ROOT_DIR" && CGO_ENABLED=0 GOOS=windows GOARCH="$GOARCH" go build -trimpath \
  -ldflags="-s -w -H=windowsgui" \
  -o "$STAGE_DIR/AirhelmDesktop.exe" ./cmd/airhelm-desktop)

if (cd "$ROOT_DIR" && CGO_ENABLED=0 GOOS=windows GOARCH="$GOARCH" go build -trimpath \
  -ldflags="-s -w -X main.buildVersion=${VERSION} -X main.buildCommit=${COMMIT}" \
  -o "$STAGE_DIR/airhelm.exe" ./cmd/airhelm 2>/dev/null); then
  echo "✓ Bundled native Windows airhelm.exe"
else
  echo "ℹ️  Native Windows airhelm.exe skipped (Unix/WSL2 daemon mode)"
fi

cp "$ROOT_DIR/desktop/windows/AppxManifest.xml" "$STAGE_DIR/AppxManifest.xml"

cat > "$STAGE_DIR/README.txt" <<'TXT'
Airhelm Desktop for Windows
===========================
1. Double-click AirhelmDesktop.exe to launch Airhelm in the system tray.
2. If Windows SmartScreen displays "Windows protected your PC", click "More info" -> "Run anyway".
3. Right-click the Airhelm tray icon to open the Web Console, run Doctor, or stop the daemon.
4. For Microsoft Store MSIX packaging (free Microsoft re-signing), use AppxManifest.xml with MakeAppx.exe.
TXT

(cd "$OUT_DIR" && zip -rq "$(basename "$ZIP_PATH")" "$(basename "$STAGE_DIR")")
echo "✓ Built Windows desktop package: $ZIP_PATH"
