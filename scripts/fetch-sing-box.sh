#!/bin/sh
# Download the official sing-box CLI into the per-user app directory.
# The binary is not committed. Override the version only when that release exists:
#   SING_BOX_VERSION=1.14.6 ./scripts/fetch-sing-box.sh
set -eu

VERSION="${SING_BOX_VERSION:-1.14.6}"

say() {
  printf '%s\n' "$*"
}

die() {
  printf '%s\n' "$*" >&2
  exit 1
}

windows_help() {
  cat <<EOF
这个脚本不能在 Windows 上自动安装 sing-box。请手动下载官方压缩包：

1. 用浏览器打开（64 位 Intel/AMD）：
   https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/sing-box-${VERSION}-windows-amd64.zip
   ARM 电脑用：
   https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/sing-box-${VERSION}-windows-arm64.zip

2. 解压，找到 sing-box.exe。

3. 任选一种方式，让 Cown VPN 能找到它：
   • 设置环境变量 COWN_SINGBOX 为 sing-box.exe 的完整路径。命令提示符示例：
       setx COWN_SINGBOX "C:\\Tools\\sing-box\\sing-box.exe"
   • 或把文件放到：
       %USERPROFILE%\\.config\\mywgclient\\bin\\sing-box.exe
   • 或把 sing-box.exe 所在目录加入 PATH。

4. 重新打开 Cown VPN，再点连接。不要把 sing-box.exe 提交进 git。
EOF
}

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$OS" in
  linux) GOOS=linux ;;
  darwin) GOOS=darwin ;;
  mingw*|msys*|cygwin*)
    windows_help >&2
    exit 1
    ;;
  *)
    say "不支持的系统：uname -s 得到「$OS」。本脚本只在 Linux 和 macOS 上自动安装。" >&2
    windows_help >&2
    exit 1
    ;;
esac
case "$ARCH" in
  x86_64|amd64) GOARCH=amd64 ;;
  aarch64|arm64) GOARCH=arm64 ;;
  *)
    die "不支持的架构：uname -m 得到「$ARCH」。本脚本只安装 amd64 和 arm64。
请打开 https://github.com/SagerNet/sing-box/releases/tag/v${VERSION} 下载对应压缩包，解压后把 sing-box 的完整路径写入环境变量 COWN_SINGBOX。"
    ;;
esac

ASSET="sing-box-${VERSION}-${GOOS}-${GOARCH}.tar.gz"
URL="https://github.com/SagerNet/sing-box/releases/download/v${VERSION}/${ASSET}"
API="https://api.github.com/repos/SagerNet/sing-box/releases/tags/v${VERSION}"
DEST="${XDG_CONFIG_HOME:-$HOME/.config}/mywgclient/bin"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

say "准备安装官方 sing-box ${VERSION}（${GOOS}/${GOARCH}）"
say "安装位置：${DEST}/sing-box"
say "不会把二进制写进 git。"

download() {
  url="$1"
  out="$2"
  err="$3"
  if curl -fL --retry 2 --retry-delay 1 --connect-timeout 20 --max-time 180 -o "$out" "$url" 2>"$err"; then
    return 0
  fi
  return 1
}

explain_curl() {
  errfile="$1"
  url="$2"
  if grep -E -q '404|Not Found' "$errfile"; then
    say "原因：官方发布里没有这个文件（HTTP 404）。" >&2
    say "地址：$url" >&2
    say "请确认 SING_BOX_VERSION=${VERSION} 是否存在：https://github.com/SagerNet/sing-box/releases/tag/v${VERSION}" >&2
    return
  fi
  say "原因：网络错误（连不上 GitHub，或下载中断）。" >&2
  say "地址：$url" >&2
  say "请检查网络、代理，或稍后再运行本脚本。curl 输出：" >&2
  sed 's/^/  /' "$errfile" >&2 || true
}

say "正在确认官方发布 v${VERSION} …"
DIGEST=""
if download "$API" "$TMP/release.json" "$TMP/api.err"; then
  if command -v python3 >/dev/null 2>&1; then
    DIGEST="$(python3 - "$TMP/release.json" "$ASSET" <<'PY'
import json, sys
path, name = sys.argv[1], sys.argv[2]
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as exc:
    sys.stderr.write("无法解析发布信息：%s\n" % exc)
    raise SystemExit(0)
for asset in data.get("assets") or []:
    if asset.get("name") == name:
        digest = str(asset.get("digest") or "")
        if digest.startswith("sha256:"):
            print(digest.split(":", 1)[1])
        raise SystemExit(0)
sys.stderr.write("发布说明里没有 %s。\n" % name)
PY
)" || true
  else
    say "本机没有 python3，读不到官方 SHA256。稍后改为检查大小、能否解压，以及 sing-box version。"
  fi
  if [ -z "$DIGEST" ]; then
    if grep -F -q "\"name\": \"$ASSET\"" "$TMP/release.json"; then
      say "已看到官方资源 ${ASSET}，但没有读到 SHA256。将检查大小、解压和版本。"
    else
      die "原因：官方发布 v${VERSION} 里没有 ${ASSET}（404 或架构/系统不在发布列表中）。
请打开 https://github.com/SagerNet/sing-box/releases/tag/v${VERSION} 查看实际文件名。"
    fi
  else
    say "官方发布提供了 SHA256，下载后会核对。"
  fi
else
  if grep -E -q '404|Not Found' "$TMP/api.err"; then
    explain_curl "$TMP/api.err" "$API" >&2
    exit 1
  fi
  say "没能读取 GitHub 发布信息，将在下载后检查大小、能否解压，以及 sing-box version。" >&2
  explain_curl "$TMP/api.err" "$API" >&2
fi

say "正在下载 ${URL}"
if ! download "$URL" "$TMP/archive.tar.gz" "$TMP/curl.err"; then
  explain_curl "$TMP/curl.err" "$URL" >&2
  exit 1
fi

SIZE="$(wc -c < "$TMP/archive.tar.gz" | tr -d ' ')"
if [ "$SIZE" -lt 1048576 ]; then
  die "原因：压缩包只有 ${SIZE} 字节，不像完整的 sing-box 发布包（通常有几十 MB）。可能是错误页面或不完整下载。请重新运行本脚本。"
fi
say "已下载 ${SIZE} 字节。"

if [ -n "$DIGEST" ]; then
  if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "$TMP/archive.tar.gz" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    ACTUAL="$(shasum -a 256 "$TMP/archive.tar.gz" | awk '{print $1}')"
  else
    ACTUAL=""
    say "本机没有 sha256sum 或 shasum，跳过校验和，改为检查解压和 sing-box version。"
  fi
  if [ -n "$ACTUAL" ]; then
    if [ "$ACTUAL" != "$DIGEST" ]; then
      die "原因：SHA256 与官方发布不一致，已丢弃这个文件。
期望：${DIGEST}
实际：${ACTUAL}
请重新运行 ./scripts/fetch-sing-box.sh。"
    fi
    say "SHA256 与官方发布一致。"
  fi
else
  say "官方发布没有提供可用的 SHA256，改为检查解压和 sing-box version。"
fi

say "正在解压…"
if ! tar -tzf "$TMP/archive.tar.gz" >"$TMP/list" 2>"$TMP/tar.err"; then
  say "原因：压缩包损坏，或不是 tar.gz，无法列出内容。" >&2
  sed 's/^/  /' "$TMP/tar.err" >&2 || true
  exit 1
fi
if ! grep -E -q '(^|/)sing-box$' "$TMP/list"; then
  die "原因：压缩包里没有名为 sing-box 的文件。这不是预期的官方 CLI 包。"
fi
if ! tar -xzf "$TMP/archive.tar.gz" -C "$TMP" 2>"$TMP/tar.err"; then
  say "原因：压缩包无法解压。" >&2
  sed 's/^/  /' "$TMP/tar.err" >&2 || true
  exit 1
fi
BIN="$(find "$TMP" -type f -name sing-box | head -n 1)"
if [ -z "$BIN" ]; then
  die "原因：解压后没有找到 sing-box 可执行文件。"
fi
chmod 0755 "$BIN"

say "正在核对 sing-box version …"
if ! VER_OUT="$("$BIN" version 2>&1)"; then
  die "原因：文件能解压，但无法执行 sing-box version。可能下到了别的系统或架构。
${VER_OUT}"
fi
case "$VER_OUT" in
  *"$VERSION"*) ;;
  *)
    die "原因：sing-box version 的输出里没有 ${VERSION}，已放弃安装。
${VER_OUT}"
    ;;
esac

mkdir -p "$DEST"
install -m 0755 "$BIN" "$DEST/sing-box"
say "已安装 ${DEST}/sing-box"
say "$VER_OUT"
say "如果 Cown VPN 已经打开，请重新打开一次再连接。"
say "也可以改用环境变量 COWN_SINGBOX，或把该目录加入 PATH。不要提交这个二进制。"
