#!/bin/sh
# Builds every release file into dist/. Usage: ./build.sh v0.1.0
set -eu
cd "$(dirname "$0")"
v=${1:-dev}
rm -rf dist && mkdir dist
for t in linux/amd64 linux/arm64 linux/arm darwin/amd64 darwin/arm64 windows/amd64 windows/arm64 freebsd/amd64; do
  os=${t%/*} arch=${t#*/} ext=
  [ "$os" = windows ] && ext=.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$v" -o "dist/fopanel-$os-$arch$ext" .
done
cd dist && sha256sum fopanel-* > SHA256SUMS
