#!/bin/sh
# Install gctx from GitHub releases on Linux or macOS.
# Options: GCTX_VERSION=v1.0.0  GCTX_INSTALL_DIR=~/.local/bin
set -eu

repo=https://github.com/danielfyo/GitContext/releases
if [ -n "${GCTX_VERSION:-}" ]; then
  base="$repo/download/$GCTX_VERSION"
else
  base="$repo/latest/download"
fi
base=${GCTX_BASE_URL:-$base}
dir=${GCTX_INSTALL_DIR:-$HOME/.local/bin}

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "unsupported system: $(uname -s)" >&2; exit 1 ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  i386 | i686) arch=386 ;;
  armv6l | armv7l) arch=armv6 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

file="gctx_${os}_${arch}.tar.gz"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL "$base/$file" -o "$tmp/$file"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
expected=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$file" | cut -d' ' -f1)
else
  actual=$(shasum -a 256 "$tmp/$file" | cut -d' ' -f1)
fi
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  echo "checksum mismatch for $file" >&2
  exit 1
fi

tar -xzf "$tmp/$file" -C "$tmp" gctx
mkdir -p "$dir"
install -m 755 "$tmp/gctx" "$dir/gctx"
echo "gctx installed in $dir"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "add it to your PATH: export PATH=\"$dir:\$PATH\"" ;;
esac
