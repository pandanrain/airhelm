#!/usr/bin/env bash
set -euo pipefail

TAG="${1:?usage: generate-homebrew-formula.sh <tag> <dist-dir> <repo>}"
DIST_DIR="${2:?usage: generate-homebrew-formula.sh <tag> <dist-dir> <repo>}"
REPO="${3:-pandanrain/airhelm}"
VERSION="${TAG#v}"

sha_of() {
  local file="${DIST_DIR}/airhelm-${TAG}-${1}.tar.gz"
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

SHA_DARWIN_ARM64="$(sha_of darwin-arm64)"
SHA_DARWIN_AMD64="$(sha_of darwin-amd64)"
SHA_LINUX_ARM64="$(sha_of linux-arm64)"
SHA_LINUX_AMD64="$(sha_of linux-amd64)"

cat > "${DIST_DIR}/airhelm.rb" <<EOF
class Airhelm < Formula
  desc "Self-hosted mobile & Web PWA control plane for local coding agents"
  homepage "https://github.com/${REPO}"
  version "${VERSION}"
  license "AGPL-3.0-or-later"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/${REPO}/releases/download/${TAG}/airhelm-${TAG}-darwin-arm64.tar.gz"
      sha256 "${SHA_DARWIN_ARM64}"
    else
      url "https://github.com/${REPO}/releases/download/${TAG}/airhelm-${TAG}-darwin-amd64.tar.gz"
      sha256 "${SHA_DARWIN_AMD64}"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/${REPO}/releases/download/${TAG}/airhelm-${TAG}-linux-arm64.tar.gz"
      sha256 "${SHA_LINUX_ARM64}"
    else
      url "https://github.com/${REPO}/releases/download/${TAG}/airhelm-${TAG}-linux-amd64.tar.gz"
      sha256 "${SHA_LINUX_AMD64}"
    end
  end

  def install
    bin.install "airhelm"
    bin.install "airhelm-server"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/airhelm version")
  end
end
EOF
