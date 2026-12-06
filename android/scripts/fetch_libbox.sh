#!/bin/sh
# Prefer a prebuilt libbox.aar, then fall back to compiling sing-box locally.
# The AAR is gitignored. This script does not commit it.
#
# Prebuilt source: https://github.com/singbox-android/libbox/releases
# Asset name: libbox.aar. Default tag matches SING_BOX_VERSION (1.14.6).
# SagerNet/sing-box releases do not publish libbox.aar.
#
#   SING_BOX_VERSION=1.14.6 ./android/scripts/fetch_libbox.sh
#   COWN_FORCE_BUILD_LIBBOX=1 ./android/scripts/fetch_libbox.sh
#
# COWN_LIBBOX_LIB_ONLY=1 sources the helpers without downloading or compiling.
set -eu

VERSION="${SING_BOX_VERSION:-1.14.6}"
ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
PREBUILT_REPO="singbox-android/libbox"
MIN_AAR_BYTES=1048576
NDK_PREFERRED="28.0.13004108"
GOMOBILE_VERSION="v0.1.12"
problems=0
WORK="${WORK:-}"

say() {
  printf '%s\n' "$*"
}

note_problem() {
  problems=$((problems + 1))
  printf '%s\n' "$*" >&2
  printf '\n' >&2
}

ensure_work() {
  if [ -n "${WORK:-}" ] && [ -d "$WORK" ]; then
    return 0
  fi
  WORK="$(mktemp -d)"
  if [ "${COWN_LIBBOX_LIB_ONLY:-}" != "1" ]; then
    trap 'rm -rf "$WORK"' EXIT
  fi
}

select_prebuilt() {
  json=$1
  req=$2
  if ! command -v python3 >/dev/null 2>&1; then
    printf '%s\n' "no-python"
    return 0
  fi
  python3 - "$json" "$req" <<'PY'
import json
import sys

path, requested = sys.argv[1], sys.argv[2]

def parse(value):
    text = value[1:] if value.startswith("v") else value
    parts = text.split(".")
    if len(parts) != 3:
        return None
    try:
        return tuple(int(part) for part in parts)
    except ValueError:
        return None

req = parse(requested)
if req is None:
    print("bad-version")
    raise SystemExit(0)

with open(path, encoding="utf-8") as handle:
    releases = json.load(handle)

candidates = []
for release in releases:
    tag = release.get("tag_name") or ""
    version = parse(tag)
    if version is None:
        continue
    url = ""
    for asset in release.get("assets") or []:
        if asset.get("name") == "libbox.aar" and asset.get("browser_download_url"):
            url = asset["browser_download_url"]
            break
    if url:
        candidates.append((version, tag, url))

if not candidates:
    print("none")
    raise SystemExit(0)

exact = [item for item in candidates if item[0] == req]
if exact:
    version, tag, url = exact[0]
    print("exact\t%s\t%s" % (tag, url))
    raise SystemExit(0)

def distance(version):
    return (abs(version[0] - req[0]), abs(version[1] - req[1]), abs(version[2] - req[2]))

candidates.sort(key=lambda item: (distance(item[0]), -item[0][0], -item[0][1], -item[0][2]))
version, tag, url = candidates[0]
if version[0] == req[0] and version[1] == req[1]:
    print("closest\t%s\t%s" % (tag, url))
else:
    print("mismatch\t%s\t%s" % (tag, url))
PY
}

validate_aar() {
  file=$1
  size="$(wc -c < "$file" | tr -d ' ')"
  if [ "$size" -lt "$MIN_AAR_BYTES" ]; then
    say "原因：文件只有 ${size} 字节，小于 ${MIN_AAR_BYTES} 字节，不像可用的 libbox.aar。" >&2
    return 1
  fi
  if command -v python3 >/dev/null 2>&1; then
    if ! python3 - "$file" <<'PY'
import io
import sys
import zipfile

path = sys.argv[1]


def fail(message):
    sys.stderr.write(message + "\n")
    raise SystemExit(1)


if not zipfile.is_zipfile(path):
    fail("原因：文件不是有效的 zip/AAR（可能是错误页或下载中断）。")
try:
    archive = zipfile.ZipFile(path)
except zipfile.BadZipFile:
    fail("原因：AAR 的 zip 结构损坏。")
names = archive.namelist()
if "AndroidManifest.xml" not in names:
    fail("原因：AAR 里没有 AndroidManifest.xml。")
if "classes.jar" not in names:
    fail("原因：AAR 里没有 classes.jar。")
try:
    classes = zipfile.ZipFile(io.BytesIO(archive.read("classes.jar")))
except zipfile.BadZipFile:
    fail("原因：classes.jar 无法作为 zip 打开。")
if not any(name.startswith("io/nekohasekai/libbox/") and name.endswith(".class") for name in classes.namelist()):
    fail("原因：classes.jar 里没有 io.nekohasekai.libbox，不像 sing-box 的 libbox。")
if not any(name.startswith("jni/") and name.endswith("/libbox.so") for name in names):
    fail("原因：AAR 里没有 jni/*/libbox.so。")
PY
    then
      return 1
    fi
    return 0
  fi
  if ! command -v unzip >/dev/null 2>&1; then
    say "原因：无法校验 AAR（没有 python3，也没有 unzip）。" >&2
    return 1
  fi
  listing="$(unzip -l "$file" 2>/dev/null || true)"
  if ! printf '%s\n' "$listing" | grep -q 'AndroidManifest.xml'; then
    say "原因：AAR 里没有 AndroidManifest.xml。" >&2
    return 1
  fi
  if ! printf '%s\n' "$listing" | grep -q 'classes.jar'; then
    say "原因：AAR 里没有 classes.jar。" >&2
    return 1
  fi
  if ! printf '%s\n' "$listing" | grep -q 'libbox.so'; then
    say "原因：AAR 里没有 jni/*/libbox.so。" >&2
    return 1
  fi
  extracted="$WORK/classes.jar"
  if ! unzip -p "$file" classes.jar > "$extracted" 2>/dev/null; then
    say "原因：无法从 AAR 中读出 classes.jar。" >&2
    return 1
  fi
  if ! unzip -l "$extracted" 2>/dev/null | grep -q 'io/nekohasekai/libbox/'; then
    say "原因：classes.jar 里没有 io.nekohasekai.libbox，不像 sing-box 的 libbox。" >&2
    return 1
  fi
  return 0
}

install_prebuilt() {
  src=$1
  tag=$2
  url=$3
  relation=$4
  size="$(wc -c < "$src" | tr -d ' ')"
  mkdir -p "$ROOT/android/app/libs" || return 1
  cp "$src" "$ROOT/android/app/libs/libbox.aar" || return 1
  if [ "$relation" = "closest" ]; then
    say "请求的是 sing-box v${VERSION}。使用同一主次版本里最接近的预编译 Release：${tag}。"
  else
    say "预编译版本与 sing-box v${VERSION} 一致（Release ${tag}）。"
  fi
  say "已写入 android/app/libs/libbox.aar（${size} 字节）。"
  say "来源：https://github.com/${PREBUILT_REPO} Release ${tag}"
  say "地址：${url}"
  say "这是 singbox-android/libbox 发布的预编译包。SagerNet/sing-box 官方 Release 不附带 libbox.aar。"
  say "不要提交这个文件。android/app/libs/*.aar 已在 .gitignore 里。"
  say ""
  say "下一步："
  say "1. 用 Android Studio 打开 android/ 目录，点 Sync，然后重新编译并安装。"
  say "   或在 android/ 目录执行：./gradlew assembleDebug"
  say "2. 重新安装之后再连接。只下载 AAR、不重新编译的话，应用仍走没有 libbox 的路径。"
}

download_validated_and_install() {
  url=$1
  tag=$2
  relation=$3
  ensure_work
  dest="$WORK/libbox.aar"
  err="$WORK/curl-aar.err"
  rm -f "$dest"
  say "正在下载预编译 libbox.aar（Release ${tag}）"
  say "地址：$url"
  curl_status=0
  code="$(curl -sS -L --retry 2 --retry-delay 2 --connect-timeout 20 --max-time 600 \
    -H "User-Agent: cown-vpn-fetch-libbox" \
    -o "$dest" -w '%{http_code}' \
    "$url" 2>"$err")" || curl_status=$?
  if [ "$curl_status" -ne 0 ] || [ ! -s "$dest" ] || { [ "$code" != "200" ] && [ "$code" != "000" ]; }; then
    if [ "$code" = "404" ]; then
      say "原因：预编译地址返回 HTTP 404，没有这个版本的 libbox.aar。" >&2
    elif [ "$curl_status" -ne 0 ] || [ "$code" = "000" ]; then
      say "原因：下载预编译 AAR 时网络失败（HTTP ${code:-未知}）。" >&2
    else
      say "原因：下载预编译 AAR 失败，HTTP ${code}。" >&2
    fi
    say "地址：$url" >&2
    if [ -s "$err" ]; then
      sed 's/^/  /' "$err" >&2 || true
    fi
    rm -f "$dest"
    return 1
  fi
  if ! validate_aar "$dest"; then
    say "地址：$url" >&2
    rm -f "$dest"
    return 1
  fi
  install_prebuilt "$dest" "$tag" "$url" "$relation"
}

download_exact_url() {
  tag=$1
  url="https://github.com/${PREBUILT_REPO}/releases/download/${tag}/libbox.aar"
  download_validated_and_install "$url" "$tag" "exact"
}

fetch_release_index() {
  out=$1
  if ! command -v python3 >/dev/null 2>&1; then
    say "原因：没有 python3，不能解析 Release 列表。" >&2
    return 1
  fi
  ensure_work
  page=1
  while [ "$page" -le 5 ]; do
    dest="$WORK/releases-page-$page.json"
    err="$WORK/curl-api-$page.err"
    code="$(curl -sS -L --retry 2 --retry-delay 1 --connect-timeout 20 --max-time 60 \
      -H "Accept: application/vnd.github+json" \
      -H "User-Agent: cown-vpn-fetch-libbox" \
      -o "$dest" -w '%{http_code}' \
      "https://api.github.com/repos/${PREBUILT_REPO}/releases?per_page=100&page=$page" 2>"$err")" || true
    if [ "$page" -eq 1 ] && [ "$code" != "200" ]; then
      say "原因：获取 Release 列表失败，HTTP ${code:-未知}。" >&2
      say "地址：https://api.github.com/repos/${PREBUILT_REPO}/releases?per_page=100" >&2
      if [ -s "$err" ]; then
        sed 's/^/  /' "$err" >&2 || true
      fi
      return 1
    fi
    if [ "$code" != "200" ] || [ ! -s "$dest" ]; then
      rm -f "$dest"
      break
    fi
    count="$(python3 -c 'import json,sys
try:
    data=json.load(open(sys.argv[1], encoding="utf-8"))
except Exception:
    print(-1)
    raise SystemExit
print(len(data) if isinstance(data, list) else -1)' "$dest")" || count=-1
    if [ "$count" -lt 0 ]; then
      if [ "$page" -eq 1 ]; then
        say "原因：GitHub 返回的不是 Release 列表。" >&2
        return 1
      fi
      rm -f "$dest"
      break
    fi
    if [ "$count" -lt 100 ]; then
      break
    fi
    page=$((page + 1))
  done
  if ! python3 - "$WORK" "$out" <<'PY'
import json
import os
import sys

work, out = sys.argv[1], sys.argv[2]
items = []
for name in sorted(os.listdir(work)):
    if not name.startswith("releases-page-") or not name.endswith(".json"):
        continue
    with open(os.path.join(work, name), encoding="utf-8") as handle:
        data = json.load(handle)
    if isinstance(data, list):
        items.extend(data)
with open(out, "w", encoding="utf-8") as handle:
    json.dump(items, handle)
PY
  then
    say "原因：合并 Release 列表失败。" >&2
    return 1
  fi
}

try_download() {
  say "优先尝试下载预编译 libbox.aar。"
  say "来源：https://github.com/${PREBUILT_REPO}/releases"
  say "资产名：libbox.aar。请求版本：sing-box v${VERSION}（SING_BOX_VERSION，默认 1.14.6）。"
  say "SagerNet/sing-box 官方 Release 不附带 libbox.aar。"
  ensure_work
  index="$WORK/releases.json"
  if ! fetch_release_index "$index"; then
    say "Release 列表不可用。改为直接请求精确版本的下载地址。" >&2
    download_exact_url "$VERSION" || return 1
    return 0
  fi
  choice="$(select_prebuilt "$index" "$VERSION")"
  kind="$(printf '%s\n' "$choice" | awk -F '\t' 'NR==1 {print $1}')"
  tag="$(printf '%s\n' "$choice" | awk -F '\t' 'NR==1 {print $2}')"
  url="$(printf '%s\n' "$choice" | awk -F '\t' 'NR==1 {print $3}')"
  case "$kind" in
    exact)
      say "找到与 v${VERSION} 一致的 Release：${tag}"
      download_validated_and_install "$url" "$tag" exact || return 1
      ;;
    closest)
      say "没有与 v${VERSION} 完全一致、且带 libbox.aar 的 Release。"
      say "改用同一主次版本里最接近的 Release：${tag}"
      download_validated_and_install "$url" "$tag" closest || return 1
      ;;
    mismatch)
      say "原因：版本不匹配。请求的是 sing-box v${VERSION}，带 libbox.aar 的最近 Release 是 ${tag}，主版本或次版本不同。" >&2
      say "不下载 ${tag}。将回退到本地编译 v${VERSION}。" >&2
      say "最近的预编译页：https://github.com/${PREBUILT_REPO}/releases/tag/${tag}" >&2
      return 1
      ;;
    none)
      say "原因：Release 列表里没有名为 libbox.aar 的资产。" >&2
      say "再尝试精确版本的下载地址。" >&2
      download_exact_url "$VERSION" || return 1
      ;;
    no-python)
      say "原因：没有 python3，无法在 Release 列表里选择最接近的版本。" >&2
      say "再尝试精确版本的下载地址。" >&2
      download_exact_url "$VERSION" || return 1
      ;;
    bad-version)
      say "原因：SING_BOX_VERSION=${VERSION} 不是 x.y.z（或 v 前缀）这种版本号，无法和 Release 标签比较。" >&2
      say "再尝试把该字符串当作标签直接下载。" >&2
      download_exact_url "$VERSION" || return 1
      ;;
    *)
      say "原因：无法解析 Release 列表（${kind:-空}）。" >&2
      return 1
      ;;
  esac
}

build_from_source() {
  say "准备从 sing-box v${VERSION} 源码编译 libbox.aar"
  say "产物：android/app/libs/libbox.aar（已被 gitignore，不要提交）"
  say "回退编译前检查 Go、Java、Android SDK、NDK、gomobile/gobind。缺什么都会列出来，通过后再下载源码。"

  problems=0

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
    say "环境还没准备好（上面有 ${problems} 项）。没有开始下载源码，也没有编译。" >&2
    exit 1
  fi

  say "环境检查通过。开始下载 sing-box v${VERSION} 源码…"
  ensure_work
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
}

main() {
  if [ "${COWN_FORCE_BUILD_LIBBOX:-}" = "1" ]; then
    say "已设置 COWN_FORCE_BUILD_LIBBOX=1，跳过预编译下载，改为本地编译 sing-box v${VERSION}。"
    build_from_source
    return
  fi
  if try_download; then
    return 0
  fi
  say "" >&2
  say "预编译下载没有成功。上面是原因。现在回退到本地编译 sing-box v${VERSION}。" >&2
  say "回退编译前会再检查环境。缺什么都会列出来，不会假装编译成功。" >&2
  build_from_source
}

if [ "${COWN_LIBBOX_LIB_ONLY:-}" != "1" ]; then
  main
fi
