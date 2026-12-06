#!/bin/sh
# Offline checks for prebuilt selection and AAR validation, plus live checks
# against singbox-android/libbox when the network is up. Does not commit the AAR.
set -eu

ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
SCRIPT="$ROOT/android/scripts/fetch_libbox.sh"
AAR="$ROOT/android/app/libs/libbox.aar"
TMP="$(mktemp -d)"

cleanup() {
  rm -f "$AAR"
  rm -rf "$TMP"
  if [ -n "${WORK:-}" ] && [ -d "${WORK:-}" ]; then
    rm -rf "$WORK"
  fi
}
trap cleanup EXIT

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  if [ -d "$TMP" ]; then
    rm -rf /tmp/fetch_libbox_test-last
    cp -a "$TMP" /tmp/fetch_libbox_test-last || true
    printf 'logs: /tmp/fetch_libbox_test-last\n' >&2
  fi
  exit 1
}

need() {
  text=$1
  needle=$2
  printf '%s\n' "$text" | grep -q -- "$needle" || fail "缺少「$needle」"
}

forbid() {
  text=$1
  needle=$2
  if printf '%s\n' "$text" | grep -q -- "$needle"; then
    fail "不该出现「$needle」"
  fi
}

COWN_LIBBOX_LIB_ONLY=1
# shellcheck disable=SC1090
. "$SCRIPT"

cat > "$TMP/releases.json" <<'JSON'
[
  {"tag_name":"1.14.9","assets":[{"name":"other.aar","browser_download_url":"https://example.test/1.14.9/other.aar"}]},
  {"tag_name":"1.14.7","assets":[{"name":"libbox.aar","browser_download_url":"https://example.test/1.14.7/libbox.aar"}]},
  {"tag_name":"1.14.6","assets":[{"name":"libbox.aar","browser_download_url":"https://example.test/1.14.6/libbox.aar"}]},
  {"tag_name":"1.14.4","assets":[{"name":"libbox.aar","browser_download_url":"https://example.test/1.14.4/libbox.aar"}]},
  {"tag_name":"v1.14.2","assets":[{"name":"libbox.aar","browser_download_url":"https://example.test/1.14.2/libbox.aar"}]},
  {"tag_name":"1.13.0","assets":[]},
  {"tag_name":"1.15.0-alpha.1","assets":[{"name":"libbox.aar","browser_download_url":"https://example.test/alpha/libbox.aar"}]}
]
JSON

expect_select() {
  req=$1
  want=$2
  got="$(select_prebuilt "$TMP/releases.json" "$req")"
  if [ "$got" != "$want" ]; then
    fail "选择 ${req}：得到 [${got}]，期望 [${want}]"
  fi
}

expect_select "1.14.6" "exact	1.14.6	https://example.test/1.14.6/libbox.aar"
expect_select "v1.14.6" "exact	1.14.6	https://example.test/1.14.6/libbox.aar"
expect_select "1.14.5" "closest	1.14.6	https://example.test/1.14.6/libbox.aar"
expect_select "1.14.3" "closest	1.14.4	https://example.test/1.14.4/libbox.aar"
expect_select "1.14.8" "closest	1.14.7	https://example.test/1.14.7/libbox.aar"
expect_select "1.14.9" "closest	1.14.7	https://example.test/1.14.7/libbox.aar"
expect_select "1.13.0" "mismatch	v1.14.2	https://example.test/1.14.2/libbox.aar"
got="$(select_prebuilt "$TMP/releases.json" "not-a-version")"
if [ "$got" != "bad-version" ]; then
  fail "非法版本应返回 bad-version，得到 [${got}]"
fi
printf '%s\n' '[{"tag_name":"1.13.0","assets":[]}]' > "$TMP/empty.json"
got="$(select_prebuilt "$TMP/empty.json" "1.13.0")"
if [ "$got" != "none" ]; then
  fail "没有 libbox.aar 时应返回 none，得到 [${got}]"
fi
printf '%s\n' 'selector ok'

python3 - "$TMP" <<'PY'
import io
import os
import sys
import zipfile

tmp = sys.argv[1]
so = b"\0" * (1024 * 1024)

def jar_with(names):
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as jar:
        for name in names:
            jar.writestr(name, b"x")
    return buf.getvalue()

def write_aar(path, entries):
    with zipfile.ZipFile(path, "w") as aar:
        for name, data in entries:
            aar.writestr(name, data)

good_jar = jar_with(["io/nekohasekai/libbox/Libbox.class"])
write_aar(os.path.join(tmp, "good.aar"), [
    ("AndroidManifest.xml", b"<manifest/>"),
    ("classes.jar", good_jar),
    ("jni/arm64-v8a/libbox.so", so),
])
write_aar(os.path.join(tmp, "no-manifest.aar"), [
    ("classes.jar", good_jar),
    ("jni/arm64-v8a/libbox.so", so),
])
write_aar(os.path.join(tmp, "no-libbox.aar"), [
    ("AndroidManifest.xml", b"<manifest/>"),
    ("classes.jar", jar_with(["com/example/Other.class"])),
    ("jni/arm64-v8a/libbox.so", so),
])
write_aar(os.path.join(tmp, "no-so.aar"), [
    ("AndroidManifest.xml", b"<manifest/>"),
    ("classes.jar", good_jar),
    ("jni/arm64-v8a/readme.txt", so),
])
with open(os.path.join(tmp, "tiny.aar"), "wb") as handle:
    handle.write(b"not an aar")
with open(os.path.join(tmp, "html.aar"), "wb") as handle:
    handle.write(b"<html>error</html>" + so)
PY

if ! validate_aar "$TMP/good.aar"; then
  fail "有效 AAR 应通过校验"
fi
for bad in tiny.aar html.aar no-manifest.aar no-libbox.aar no-so.aar; do
  if validate_aar "$TMP/$bad" 2>"$TMP/err"; then
    fail "$bad 应被拒绝"
  fi
  if ! grep -q '原因：' "$TMP/err"; then
    fail "$bad 的失败说明里没有「原因：」"
  fi
done
printf '%s\n' 'validate ok'

rm -f "$AAR"
if download_validated_and_install "file://$TMP/tiny.aar" "tiny" exact; then
  fail "无效小文件不应安装"
fi
if [ -f "$AAR" ]; then
  fail "无效小文件被写进了 android/app/libs/libbox.aar"
fi
if ! download_validated_and_install "file://$TMP/good.aar" "fixture" exact >"$TMP/install.out"; then
  fail "file:// 有效 AAR 应安装成功"
fi
need "$(cat "$TMP/install.out")" "已写入 android/app/libs/libbox.aar"
need "$(cat "$TMP/install.out")" "不要提交"
need "$(cat "$TMP/install.out")" "Sync"
if [ ! -f "$AAR" ]; then
  fail "安装后找不到 AAR"
fi
git -C "$ROOT" check-ignore -q -- "android/app/libs/libbox.aar" || fail "libbox.aar 应被 gitignore"
rm -f "$AAR"
printf '%s\n' 'install ok'

need "$(cat "$ROOT/android/app/build.gradle.kts")" "优先尝试下载预编译"
need "$(cat "$ROOT/android/app/build.gradle.kts")" "这次构建不会失败"
need "$(cat "$ROOT/android/app/build.gradle.kts")" "COWN_FORCE_BUILD_LIBBOX=1"

compile_ready=0
if java -version 2>&1 | grep -q 'openjdk 17' \
  && [ -n "${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}" ] \
  && [ -x "$(go env GOPATH)/bin/gomobile" ] \
  && [ -x "$(go env GOPATH)/bin/gobind" ]; then
  compile_ready=1
fi

run_fallback() {
  label=$1
  shift
  set +e
  output="$(env "$@" sh "$SCRIPT" 2>&1)"
  status=$?
  set -e
  printf '%s\n' "$output" > "$TMP/${label}.log"
  if [ "$status" -eq 0 ]; then
    fail "${label} 不应成功退出（日志：$TMP/${label}.log）"
  fi
  if [ -f "$AAR" ]; then
    fail "${label} 不应写入 libbox.aar"
  fi
  need "$output" "环境还没准备好"
  forbid "$output" "环境检查通过"
  forbid "$output" "正在编译 libbox.aar"
  printf '%s\n' "$output"
}

if [ "$compile_ready" -eq 0 ]; then
  run_fallback force COWN_FORCE_BUILD_LIBBOX=1 >"$TMP/force.shown"
  need "$(cat "$TMP/force.shown")" "COWN_FORCE_BUILD_LIBBOX=1"
  need "$(cat "$TMP/force.shown")" "跳过预编译下载"
  forbid "$(cat "$TMP/force.shown")" "正在下载预编译"
  forbid "$(cat "$TMP/force.shown")" "api.github.com"
  printf '%s\n' 'force-build fallback ok'

  run_fallback mismatch SING_BOX_VERSION=1.13.0 >"$TMP/mismatch.shown"
  need "$(cat "$TMP/mismatch.shown")" "版本不匹配"
  need "$(cat "$TMP/mismatch.shown")" "1.14.0"
  need "$(cat "$TMP/mismatch.shown")" "不下载"
  need "$(cat "$TMP/mismatch.shown")" "回退到本地编译"
  forbid "$(cat "$TMP/mismatch.shown")" "正在下载预编译"
  printf '%s\n' 'version-mismatch fallback ok'
else
  printf '%s\n' 'skip live fallback: local compile toolchain is complete'
fi

set +e
output="$(sh "$SCRIPT" 2>&1)"
status=$?
set -e
printf '%s\n' "$output" > "$TMP/download.log"
if [ "$status" -ne 0 ]; then
  fail "默认版本下载失败，见 $TMP/download.log"
fi
need "$output" "优先尝试下载预编译"
need "$output" "1.14.6"
need "$output" "已写入 android/app/libs/libbox.aar"
need "$output" "不要提交"
need "$output" "Sync"
need "$output" "singbox-android/libbox"
if [ ! -f "$AAR" ]; then
  fail "下载成功后没有 libbox.aar"
fi
size="$(wc -c < "$AAR" | tr -d ' ')"
if [ "$size" -lt 1048576 ]; then
  fail "下载的 AAR 只有 ${size} 字节"
fi
unzip -l "$AAR" | grep -q 'AndroidManifest.xml' || fail "下载的 AAR 没有 AndroidManifest.xml"
unzip -l "$AAR" | grep -q 'libbox.so' || fail "下载的 AAR 没有 libbox.so"
python3 - "$AAR" <<'PY'
import io
import sys
import zipfile
archive = zipfile.ZipFile(sys.argv[1])
classes = zipfile.ZipFile(io.BytesIO(archive.read("classes.jar")))
if not any(name.startswith("io/nekohasekai/libbox/") for name in classes.namelist()):
    raise SystemExit("missing io.nekohasekai.libbox")
PY
git -C "$ROOT" check-ignore -q -- "android/app/libs/libbox.aar" || fail "下载的 AAR 应被 gitignore"
git -C "$ROOT" status --short -- "android/app/libs/libbox.aar" | grep -q . && fail "git status 不应列出 libbox.aar"
printf '%s\n' "download ok (${size} bytes)"
printf '%s\n' 'fetch_libbox_test ok'
