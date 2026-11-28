#!/bin/sh
# Build libbox.aar from sing-box 1.14.6 and copy it to android/app/libs/libbox.aar.
# The AAR is gitignored. This script does not commit it.
#
# Requires Go 1.25 or newer, the Android SDK, the NDK, and gomobile:
#   go install github.com/sagernet/gomobile/cmd/gomobile@v0.1.13
#   go install github.com/sagernet/gomobile/cmd/gobind@v0.1.13
#   gomobile init
#
# Official sing-box releases do not publish libbox.aar. The Android app
# compiles without it and shows a Chinese error on connect until this script
# has been run. There is no second WireGuard VPN fallback.
set -eu

VERSION="${SING_BOX_VERSION:-1.14.6}"
ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "下载 sing-box v${VERSION} 源码"
curl -fsSL "https://github.com/SagerNet/sing-box/archive/refs/tags/v${VERSION}.tar.gz" -o "$WORK/src.tar.gz"
tar -xzf "$WORK/src.tar.gz" -C "$WORK"
SRC="$(find "$WORK" -maxdepth 1 -type d -name 'sing-box-*' | head -n 1)"
cd "$SRC"

# Upstream builds the Android archive with this command. It needs ANDROID_HOME
# and a working NDK. See the sing-box Makefile target lib_android.
go run ./cmd/internal/build_libbox -target android

AAR="$(find "$SRC" -name 'libbox.aar' | head -n 1)"
if [ -z "$AAR" ]; then
  echo "没有生成 libbox.aar。请确认 Go、Android SDK 和 NDK 可用。" >&2
  exit 1
fi
mkdir -p "$ROOT/android/app/libs"
cp "$AAR" "$ROOT/android/app/libs/libbox.aar"
echo "已写入 android/app/libs/libbox.aar（不要提交这个文件）"
echo "重新编译 Android 工程后，连接会走 libbox $VERSION。"
