#!/bin/sh
# Build libbox.aar from sing-box 1.14.6 into android/app/libs/libbox.aar.
# The AAR is gitignored. This script does not commit it.
#
# Official releases do not publish libbox.aar. Without the AAR the Android
# app still compiles and can manage nodes; connect shows how to run this script.
set -eu

VERSION="${SING_BOX_VERSION:-1.14.6}"
ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
NDK_PREFERRED="28.0.13004108"
GOMOBILE_VERSION="v0.1.12"
problems=0

say() {
  printf '%s\n' "$*"
}

note_problem() {
  problems=$((problems + 1))
  printf '%s\n' "$*" >&2
  printf '\n' >&2
}

say "准备从 sing-box v${VERSION} 编译 libbox.aar"
say "产物：android/app/libs/libbox.aar（已被 gitignore，不要提交）"
say "先检查 Go、Java、Android SDK、NDK、gomobile/gobind。缺什么都会列出来，通过后再下载源码。"

if ! command -v go >/dev/null 2>&1; then
  note_problem "缺少 Go。
sing-box v${VERSION} 的 go.mod 是 go 1.26.0。请安装 Go 1.26 或更新（至少也要 1.25，但 1.25 编这个版本会失败）：
  https://go.dev/dl/
装好后重新打开终端，确认：go version"
else
  GOV="$(go env GOVERSION 2>/dev/null || true)"
  case "$GOV" in
    go*) RAW="${GOV#go}" ;;
    *) RAW="$(go version 2>/dev/null | awk '{print $3}' | sed 's/^go//')" ;;
  esac
  MAJOR="$(printf '%s' "$RAW" | cut -d. -f1)"
  MINOR="$(printf '%s' "$RAW" | cut -d. -f2)"
  case "$MAJOR" in ''|*[!0-9]*) MAJOR=0 ;; esac
  case "$MINOR" in ''|*[!0-9]*) MINOR=0 ;; esac
  if [ "$MAJOR" -lt 1 ] || { [ "$MAJOR" -eq 1 ] && [ "$MINOR" -lt 25 ]; }; then
    note_problem "Go 版本太低：当前 ${GOV:-未知}。
需要 Go 1.25 或更高。sing-box v${VERSION} 实际要求 Go 1.26.0，请安装 1.26 或更新：
  https://go.dev/dl/"
  elif [ "$MAJOR" -eq 1 ] && [ "$MINOR" -lt 26 ]; then
    note_problem "Go 版本不够编译 sing-box v${VERSION}：当前 ${GOV}。
1.25 可以满足更低的要求，但这个版本的 go.mod 写的是 go 1.26.0，go run 会直接失败。
请安装 Go 1.26 或更新：https://go.dev/dl/"
  else
    say "Go：${GOV}（可以编译 v${VERSION}）"
  fi
fi

JAVA_BIN="java"
if [ -n "${JAVA_HOME:-}" ] && [ -x "${JAVA_HOME}/bin/java" ]; then
  JAVA_BIN="${JAVA_HOME}/bin/java"
fi
if ! command -v "$JAVA_BIN" >/dev/null 2>&1 && [ ! -x "$JAVA_BIN" ]; then
  note_problem "缺少 Java。sing-box 的 build_libbox 要求 OpenJDK 17（java --version 里要有 openjdk 17）。
安装后执行：
  export JAVA_HOME=/usr/lib/jvm/java-17-openjdk-amd64
  export PATH=\"\$JAVA_HOME/bin:\$PATH\"
macOS 可以用：export JAVA_HOME=\$(/usr/libexec/java_home -v 17)"
else
  JAVA_OUT="$("$JAVA_BIN" -version 2>&1 || true)"
  if ! printf '%s' "$JAVA_OUT" | grep -q 'openjdk 17'; then
    JAVA_LINE="$(printf '%s\n' "$JAVA_OUT" | head -n 1)"
    note_problem "Java 版本不符合 build_libbox 的要求。
当前：${JAVA_LINE:-无法读取}
需要：输出中包含 openjdk 17。其他版本（包括 21）会被拒绝。
  export JAVA_HOME=/usr/lib/jvm/java-17-openjdk-amd64
  export PATH=\"\$JAVA_HOME/bin:\$PATH\"
macOS：export JAVA_HOME=\$(/usr/libexec/java_home -v 17)"
  else
    say "Java：OpenJDK 17"
  fi
fi

SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [ -z "$SDK" ]; then
  note_problem "缺少 Android SDK（没有 ANDROID_HOME 或 ANDROID_SDK_ROOT）。
安装 Android Studio 或命令行 SDK 后：
  export ANDROID_HOME=\"\$HOME/Android/Sdk\"             # Linux 常见路径
  export ANDROID_HOME=\"\$HOME/Library/Android/sdk\"     # macOS
目录里还要有 licenses/android-sdk-license。没有的话，在 Android Studio 里接受协议，或运行：
  yes | \"\$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager\" --licenses
同时还需要 NDK ${NDK_PREFERRED}：
  sdkmanager \"ndk;${NDK_PREFERRED}\"
  export ANDROID_NDK_HOME=\"\$ANDROID_HOME/ndk/${NDK_PREFERRED}\""
elif [ ! -d "$SDK" ]; then
  note_problem "ANDROID_HOME 指向的目录不存在：$SDK
请改成实际的 SDK 根目录，例如：
  export ANDROID_HOME=\"\$HOME/Android/Sdk\""
else
  say "Android SDK：$SDK"
  if [ ! -f "$SDK/licenses/android-sdk-license" ]; then
    note_problem "Android SDK 还没接受许可协议，缺少：$SDK/licenses/android-sdk-license
sing-box 的 build_libbox 会因此认为 SDK 不存在。
请在 Android Studio 里打开 SDK Manager 并接受协议，或运行：
  yes | \"$SDK/cmdline-tools/latest/bin/sdkmanager\" --licenses"
  fi
fi

if [ -n "$SDK" ] && [ -d "$SDK" ]; then
  if [ -n "${ANDROID_NDK_HOME:-}" ]; then
    if [ ! -f "${ANDROID_NDK_HOME}/source.properties" ]; then
      note_problem "ANDROID_NDK_HOME 不是可用的 NDK：$ANDROID_NDK_HOME
里面应该有 source.properties。建议安装 sing-box v${VERSION} 固定使用的 NDK ${NDK_PREFERRED}：
  sdkmanager \"ndk;${NDK_PREFERRED}\"
  export ANDROID_NDK_HOME=\"\$ANDROID_HOME/ndk/${NDK_PREFERRED}\""
    else
      say "NDK：$ANDROID_NDK_HOME"
      case "$ANDROID_NDK_HOME" in
        *"/${NDK_PREFERRED}") ;;
        *)
          say "提示：sing-box v${VERSION} 优先使用 NDK ${NDK_PREFERRED}。当前是别的版本，仍会尝试编译。"
          ;;
      esac
    fi
  elif [ -f "$SDK/ndk/${NDK_PREFERRED}/source.properties" ]; then
    say "NDK：$SDK/ndk/${NDK_PREFERRED}（未设置 ANDROID_NDK_HOME，build_libbox 会用这个版本）"
  elif [ -d "$SDK/ndk" ] && find "$SDK/ndk" -mindepth 2 -maxdepth 2 -name source.properties | grep -q .; then
    FOUND="$(find "$SDK/ndk" -mindepth 2 -maxdepth 2 -name source.properties | head -n 1)"
    say "NDK：$(dirname "$FOUND")"
    say "提示：没有 NDK ${NDK_PREFERRED}。可以安装固定版本：sdkmanager \"ndk;${NDK_PREFERRED}\""
  else
    note_problem "缺少 Android NDK。
sing-box v${VERSION} 优先找 \$ANDROID_HOME/ndk/${NDK_PREFERRED}。
安装：
  sdkmanager \"ndk;${NDK_PREFERRED}\"
或在 Android Studio：Settings → Languages & Frameworks → Android SDK → SDK Tools → NDK (Side by side)。
然后：
  export ANDROID_NDK_HOME=\"\$ANDROID_HOME/ndk/${NDK_PREFERRED}\""
  fi
fi

if command -v go >/dev/null 2>&1; then
  GOBIN="$(go env GOPATH)/bin"
  if [ ! -x "$GOBIN/gomobile" ] || [ ! -x "$GOBIN/gobind" ]; then
    note_problem "缺少 gomobile 或 gobind。build_libbox 只查找 \$(go env GOPATH)/bin，不认 PATH 里其他位置。
当前 GOPATH/bin：$GOBIN
请安装与 sing-box v${VERSION} 相同的 sagernet/gomobile ${GOMOBILE_VERSION}：
  go install github.com/sagernet/gomobile/cmd/gomobile@${GOMOBILE_VERSION}
  go install github.com/sagernet/gomobile/cmd/gobind@${GOMOBILE_VERSION}
  export PATH=\"\$(go env GOPATH)/bin:\$PATH\"
  gomobile init
装完后确认这两个文件存在：
  $GOBIN/gomobile
  $GOBIN/gobind"
  else
    say "gomobile/gobind：$GOBIN"
  fi
fi

if [ "$problems" -ne 0 ]; then
  say "环境还没准备好（上面有 ${problems} 项）。没有开始下载，也没有编译。" >&2
  exit 1
fi

say "环境检查通过。开始下载 sing-box v${VERSION} 源码…"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
SRC_URL="https://github.com/SagerNet/sing-box/archive/refs/tags/v${VERSION}.tar.gz"
if ! curl -fL --retry 2 --retry-delay 1 --connect-timeout 20 --max-time 180 -o "$WORK/src.tar.gz" "$SRC_URL" 2>"$WORK/curl.err"; then
  if grep -E -q '404|Not Found' "$WORK/curl.err"; then
    say "原因：官方没有 sing-box v${VERSION} 的源码包（HTTP 404）。" >&2
    say "地址：$SRC_URL" >&2
  else
    say "原因：下载源码时网络失败。" >&2
    say "地址：$SRC_URL" >&2
    sed 's/^/  /' "$WORK/curl.err" >&2 || true
  fi
  exit 1
fi
SRC_SIZE="$(wc -c < "$WORK/src.tar.gz" | tr -d ' ')"
if [ "$SRC_SIZE" -lt 102400 ]; then
  say "原因：源码包只有 ${SRC_SIZE} 字节，不像完整仓库归档。" >&2
  exit 1
fi
if ! tar -xzf "$WORK/src.tar.gz" -C "$WORK" 2>"$WORK/tar.err"; then
  say "原因：源码压缩包无法解压。" >&2
  sed 's/^/  /' "$WORK/tar.err" >&2 || true
  exit 1
fi
SRC="$(find "$WORK" -maxdepth 1 -type d -name 'sing-box-*' | head -n 1)"
if [ -z "$SRC" ] || [ ! -d "$SRC/cmd/internal/build_libbox" ]; then
  say "原因：解压后的目录里没有 cmd/internal/build_libbox，源码包内容不对。" >&2
  exit 1
fi

say "正在编译 libbox.aar（这一步会下载 Go 模块，并调用 gomobile，需要几分钟）…"
if ! (cd "$SRC" && go run ./cmd/internal/build_libbox -target android); then
  say "原因：build_libbox 失败。请看上面 Go / NDK / Java 的报错。" >&2
  say "常见情况：Go 低于 1.26、Java 不是 OpenJDK 17、NDK 未安装、或 GOPATH/bin 里没有 gomobile 和 gobind。" >&2
  exit 1
fi

AAR="$(find "$SRC" -name 'libbox.aar' -type f | head -n 1)"
if [ -z "$AAR" ] || [ ! -f "$AAR" ]; then
  say "原因：编译命令结束了，但没有生成 libbox.aar。" >&2
  exit 1
fi
AAR_SIZE="$(wc -c < "$AAR" | tr -d ' ')"
if [ "$AAR_SIZE" -lt 102400 ]; then
  say "原因：libbox.aar 只有 ${AAR_SIZE} 字节，不像可用的 Android 库。" >&2
  exit 1
fi

mkdir -p "$ROOT/android/app/libs"
cp "$AAR" "$ROOT/android/app/libs/libbox.aar"
say "已写入 android/app/libs/libbox.aar（${AAR_SIZE} 字节）。"
say "不要提交这个文件。android/app/libs/*.aar 已在 .gitignore 里。"
say ""
say "下一步："
say "1. 用 Android Studio 打开 android/ 目录，点 Sync，然后重新编译并安装。"
say "   或在 android/ 目录执行：./gradlew assembleDebug"
say "2. 重新安装之后再连接。只生成 AAR、不重新编译的话，应用仍走没有 libbox 的路径。"
say "连接会使用 sing-box ${VERSION} 的 libbox。没有第二条 WireGuard 隧道。"
