#!/bin/sh
# Usage: build.sh <version>
# Build the release archives and checksums.txt in dist/.

set -eu

version=${1:?Usage: build.sh <version>}
cd "$(dirname "$0")"
mkdir -p dist

for target in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64; do
  os=${target%/*}
  arch=${target#*/}
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o dist/kraxl .
  tar -C dist -czf "dist/kraxl_${os}_${arch}.tar.gz" kraxl
done
rm dist/kraxl

cd dist
if command -v sha256sum >/dev/null; then
  sha256sum kraxl_*.tar.gz >checksums.txt
else
  shasum -a 256 kraxl_*.tar.gz >checksums.txt
fi
cat checksums.txt
