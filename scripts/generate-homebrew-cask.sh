#!/usr/bin/env bash
set -euo pipefail

TAG="${1:?usage: generate-homebrew-cask.sh <tag> <dist-dir> <repo>}"
DIST_DIR="${2:?usage: generate-homebrew-cask.sh <tag> <dist-dir> <repo>}"
REPO="${3:-pandanrain/airhelm}"
VERSION="${TAG#v}"
GH_HOST="github.com"

sha_of() {
  local file="${DIST_DIR}/Airhelm-darwin-${1}.dmg"
  if [[ ! -f "$file" ]]; then
    echo "missing artifact: $file" >&2
    exit 1
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  else
    shasum -a 256 "$file" | awk '{print $1}'
  fi
}

SHA_ARM64="$(sha_of arm64)"
SHA_AMD64="$(sha_of amd64)"

cat > "${DIST_DIR}/airhelm-cask.rb" <<EOF
cask "airhelm" do
  arch arm: "arm64", intel: "amd64"

  version "${VERSION}"
  sha256 arm:   "${SHA_ARM64}",
         intel: "${SHA_AMD64}"

  url "https://${GH_HOST}/${REPO}/releases/download/v#{version}/Airhelm-darwin-#{arch}.dmg"
  name "Airhelm"
  desc "Self-hosted mobile & Web PWA control plane for local coding agents"
  homepage "https://${GH_HOST}/${REPO}"

  depends_on macos: ">= :ventura"

  app "Airhelm.app"

  caveats <<~EOS
    Airhelm.app is ad-hoc signed (not Apple-notarized).
    Install with --no-quarantine to launch directly without a Gatekeeper warning:
      brew install --cask --no-quarantine pandanrain/tap/airhelm
    If macOS still blocks the app on first launch, run:
      xattr -cr /Applications/Airhelm.app
  EOS

  zap trash: [
    "~/Library/Caches/io.airhelm.desktop",
    "~/Library/Preferences/io.airhelm.desktop.plist",
  ]
end
EOF
