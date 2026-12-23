#!/bin/sh
# Installs fopanel on Linux or macOS. Options go to "fopanel install", e.g. -listen 127.0.0.1:9443
set -eu
REPO=${FOPANEL_REPO:-maitrithanh/fopanel}
[ "$(id -u)" = 0 ] || { echo "Run this with sudo" >&2; exit 1; }
os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  armv7l|armv6l) arch=arm ;;
  *) echo "Unsupported CPU: $(uname -m)" >&2; exit 1 ;;
esac
file=fopanel-$os-$arch
url=https://github.com/$REPO/releases/latest/download
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cd "$dir"
curl -fsSL --proto '=https' -o "$file" "$url/$file"
curl -fsSL --proto '=https' -o SHA256SUMS "$url/SHA256SUMS"
want=$(awk -v f="$file" '$2 == f {print $1}' SHA256SUMS)
got=$( (sha256sum "$file" 2>/dev/null || shasum -a 256 "$file") | awk '{print $1}')
[ -n "$want" ] && [ "$want" = "$got" ] || { echo "Checksum mismatch, nothing installed" >&2; exit 1; }
chmod +x "$file"
"./$file" install "$@"
