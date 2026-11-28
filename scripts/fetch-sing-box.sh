#!/bin/sh
# Download the official sing-box 1.14.6 CLI into the per-user app directory.
# The binary is not committed. Override the version only if you know the
# release exists: SING_BOX_VERSION=1.14.6 ./scripts/fetch-sing-box.sh
set -eu

VERSION="${SING_BOX_VERSION:-1.14.6}"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$OS" in
  linux) GOOS=linux ;;
  darwin) GOOS=darwin ;;
  *) echo "请在 Linux 或 macOS 上运行，或从 GitHub Releases 手动下载 Windows zip。" >&2; exit 1 ;;
esac
case "$ARCH" in
  x86_64|amd64) GOARCH=amd64 ;;
  aarch64|arm64) GOARCH=arm64 ;;
  *) echo "不支持的架构：$ARCH" >&2; exit 1 ;;
esac

DEST="${XDG_CONFIG_HOME:-$HOME/.config}/mywgclient/bin"
mkdir -p "$DEST"
URL="https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/sing-box-${VERSION}-${GOOS}-${GOARCH}.tar.gz"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
echo "下载 $URL"
curl -fsSL "$URL" -o "$TMP/sing-box.tar.gz"
tar -xzf "$TMP/sing-box.tar.gz" -C "$TMP"
BIN="$(find "$TMP" -type f -name sing-box | head -n 1)"
if [ -z "$BIN" ]; then
  echo "压缩包里没有 sing-box 可执行文件" >&2
  exit 1
fi
install -m 0755 "$BIN" "$DEST/sing-box"
echo "已安装 $DEST/sing-box"
"$DEST/sing-box" version
