#!/usr/bin/env bash
set -euo pipefail

server_url=${1:-}
server_url=${server_url%/}
case "$server_url" in
  http://?*|https://?*) ;;
  *) echo "Usage: bash install.sh https://agent-server.example" >&2; exit 1 ;;
esac

case "$(uname -s)" in
  Darwin) platform=darwin ;;
  Linux) platform=linux ;;
  *) echo "airhelm supports macOS and Linux." >&2; exit 1 ;;
esac

case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "airhelm supports x86-64 and ARM64." >&2; exit 1 ;;
esac

bin_dir=${AIRHELM_INSTALL_DIR:-}
if [[ -z "$bin_dir" && -d /usr/local/bin && -w /usr/local/bin ]]; then
  bin_dir=/usr/local/bin
fi
bin_dir=${bin_dir:-"$HOME/.local/bin"}
mkdir -p "$bin_dir"
bin_dir="$(cd "$bin_dir" && pwd)"
target="$bin_dir/airhelm"
if [[ -d "$target" ]]; then
  echo "Cannot install airhelm because $target is a directory." >&2
  exit 1
fi
staged="$(mktemp "$bin_dir/.airhelm.XXXXXX")"
trap 'rm -f "$staged"' EXIT

curl --fail --silent --show-error --location \
  "$server_url/downloads/airhelm?os=$platform&arch=$arch" -o "$staged"
chmod 755 "$staged"
if [[ "$platform" == darwin ]] && command -v codesign >/dev/null 2>&1; then
  codesign -s - -f -i io.airhelm.agent "$staged" 2>/dev/null || true
fi
version="$("$staged" version)" || version=
if [[ "$version" != "airhelm version "*" ($platform/$arch)" ]]; then
  echo "The server did not provide a valid airhelm for $platform/$arch." >&2
  exit 1
fi
mv -f "$staged" "$target"
printf '%s\n' "$target"
