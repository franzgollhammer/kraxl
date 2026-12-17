#!/bin/sh
# Usage: build.sh <version>
# Build the release in dist/: one archive per system, checksums.txt, and the
# formula kraxl.rb for the Homebrew tap.

set -eu

version=${1:?Usage: build.sh <version>}
cd "$(dirname "$0")"
mkdir -p dist

for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64; do
  os=${target%/*}
  arch=${target#*/}
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o dist/kraxl .
  tar -czf "dist/kraxl_${os}_${arch}.tar.gz" LICENSE -C dist kraxl
done
rm dist/kraxl

cd dist
if command -v sha256sum >/dev/null; then
  sha256sum kraxl_*.tar.gz >checksums.txt
else
  shasum -a 256 kraxl_*.tar.gz >checksums.txt
fi
cat checksums.txt

# Print the download of one system for the formula.
download() {
  archive=kraxl_$1.tar.gz
  sum=$(awk -v name="$archive" '$2 == name { print $1 }' checksums.txt)
  cat <<EOF
      url "https://github.com/franzgollhammer/kraxl/releases/download/$version/$archive"
      sha256 "$sum"
EOF
}

cat >kraxl.rb <<EOF
class Kraxl < Formula
  desc "Keyboard-driven tree file explorer for the terminal"
  homepage "https://github.com/franzgollhammer/kraxl"
  version "${version#v}"
  license "MIT"

  on_macos do
    on_arm do
$(download darwin_arm64)
    end
    on_intel do
$(download darwin_amd64)
    end
  end

  on_linux do
    on_arm do
$(download linux_arm64)
    end
    on_intel do
$(download linux_amd64)
    end
  end

  def install
    bin.install "kraxl"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/kraxl --version")
  end
end
EOF
