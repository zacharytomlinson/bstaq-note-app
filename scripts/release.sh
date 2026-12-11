#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
for target in linux/amd64 windows/amd64 darwin/amd64 darwin/arm64; do
  os=${target%/*}
  arch=${target#*/}
  name="bstaq-note-app-$os-$arch"
  if [ "$os" = windows ]; then name="$name.exe"; fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -mod=readonly -trimpath -ldflags='-s -w' -o "dist/$name" .
done
cd dist
sha256sum bstaq-note-app-linux-amd64 bstaq-note-app-windows-amd64.exe \
  bstaq-note-app-darwin-amd64 bstaq-note-app-darwin-arm64 > SHA256SUMS
