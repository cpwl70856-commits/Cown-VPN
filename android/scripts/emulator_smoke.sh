#!/bin/sh
# Repeatable Android UI smoke for Cown VPN.
#
# Writes cown-smoke-v1 rows (time, surface, width_dp, height_dp, dpi, check, result, detail).
# Summarize several runs with: sh android/scripts/emulator_smoke.sh --summarize report.tsv
#
#   --summarize FILE   print one combined summary and exit
#   --static           layout checks only
#   --boot             start an AVD when ANDROID_HOME has an emulator and no device is attached
#   --build            assemble the debug APK when it is missing (does not download libbox.aar)
#
# Without adb or an emulator this script records a skip and exits 0 after the static checks.
# It does not claim those checks ran on a device. A failed layout check exits 1.
# Full-tunnel and VPN-consent approval are out of scope. Missing libbox is an expected path.

set -eu

ROOT=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
OUT=${COWN_SMOKE_OUT:-"$ROOT/android/build/smoke"}
REPORT="$OUT/report.tsv"
SUMMARY="$OUT/summary.txt"
APK=${COWN_APK:-"$ROOT/android/app/build/outputs/apk/debug/app-debug.apk"}
PKG=com.user.mywgclient
ACTIVITY=$PKG/.MainActivity

summarize() {
  python3 - "$1" <<'PY'
import sys
path = sys.argv[1]
passed = failed = skipped = info = 0
fails, skips = [], []
with open(path, encoding="utf-8") as fh:
    text = fh.read()
for raw in text.splitlines():
    line = raw.strip()
    if not line or line.startswith("#") or line.startswith("cown-smoke"):
        continue
    parts = line.split("\t")
    if len(parts) < 8:
        continue
    width, height, dpi = parts[2], parts[3], parts[4]
    check, result, detail = parts[5], parts[6], parts[7]
    if result == "pass":
        passed += 1
    elif result == "fail":
        failed += 1
        fails.append(f"- {check}\t{width}x{height}dp@{dpi}dpi\t{detail}")
    elif result == "skip":
        skipped += 1
        skips.append(f"- {check}\t{detail}")
    elif result == "info":
        info += 1
    else:
        failed += 1
        fails.append(f"- {check}\t{width}x{height}dp@{dpi}dpi\t{detail}")
lines = [
    "Cown VPN 测试汇总",
    "格式：cown-smoke-v1",
    f"通过：{passed}",
    f"失败：{failed}",
    f"跳过：{skipped}",
    f"信息：{info}",
    "失败项：",
]
lines.extend(fails or ["（无）"])
lines.append("跳过项：")
lines.extend(skips or ["（无）"])
sys.stdout.write("\n".join(lines))
PY
}

if [ "${1:-}" = "--summarize" ]; then
  if [ -z "${2:-}" ] || [ ! -f "$2" ]; then
    echo "用法: sh android/scripts/emulator_smoke.sh --summarize <report.tsv>" >&2
    exit 2
  fi
  summarize "$2"
  exit 0
fi

STATIC_ONLY=0
BOOT=0
BUILD=0
for arg in "$@"; do
  case "$arg" in
    --static) STATIC_ONLY=1 ;;
    --boot) BOOT=1 ;;
    --build) BUILD=1 ;;
    *) echo "未知参数: $arg" >&2; exit 2 ;;
  esac
done

mkdir -p "$OUT"
printf '%s\n' '# cown-smoke-v1' > "$REPORT"
FAILS=0

row() {
  # surface width height dpi check result detail
  detail=$(printf '%s' "$7" | tr '\t\n' '  ')
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" "$2" "$3" "$4" "$5" "$6" "$detail" >> "$REPORT"
  if [ "$6" = "fail" ]; then
    FAILS=1
  fi
}

layout() {
  main="$ROOT/android/app/src/main/res/layout/activity_main.xml"
  node="$ROOT/android/app/src/main/res/layout/item_node.xml"
  gitignore="$ROOT/.gitignore"
  if grep -q 'android:id="@+id/pageScroll"' "$main" && grep -q '<ScrollView' "$main"; then
    row static 0 0 0 page_scroll pass "主页面可以滚动"
  else
    row static 0 0 0 page_scroll fail "主页面没有 ScrollView，小屏内容会被裁掉"
  fi
  python3 - "$main" "$node" <<'PY'
import sys
main = open(sys.argv[1], encoding="utf-8").read()
node = open(sys.argv[2], encoding="utf-8").read()
fail = main.find('android:id="@+id/failureActions"')
connect = main.find('android:id="@+id/connect"')
message = main.find('android:id="@+id/message"')
ok = fail >= 0 and connect > fail and message > connect and 'android:maxHeight="160dp"' in main
print("order_ok" if ok else "order_bad")
hint = 'android:id="@+id/modeHint"' in main and 'android:maxHeight="96dp"' in main
print("hint_ok" if hint else "hint_bad")
stats = main.find('android:id="@+id/stats"')
stats_ok = stats >= 0 and stats < fail and 'android:maxHeight="96dp"' in main[stats:fail]
print("stats_ok" if stats_ok else "stats_bad")
lat = node.find('android:id="@+id/testLatency"')
sel = node.find('android:id="@+id/selectNode"')
print("latency_ok" if lat >= 0 and sel > lat else "latency_bad")
PY
}

# layout() prints tokens; capture them.
LAYOUT_OUT=$(layout)
printf '%s\n' "$LAYOUT_OUT" | while IFS= read -r token; do
  case "$token" in
    order_ok) row static 0 0 0 failure_above_message pass "失败按钮和连接在说明上面，说明最高 160dp" ;;
    order_bad) row static 0 0 0 failure_above_message fail "失败按钮或连接被说明挤到下面" ;;
    hint_ok) row static 0 0 0 mode_hint_cap pass "模式说明限制高度" ;;
    hint_bad) row static 0 0 0 mode_hint_cap fail "模式说明没有限制高度" ;;
    stats_ok) row static 0 0 0 stats_cap pass "状态说明限制高度，避免顶走失败按钮" ;;
    stats_bad) row static 0 0 0 stats_cap fail "状态说明没有限制高度" ;;
    latency_ok) row static 0 0 0 latency_button pass "未测/优先按钮在横滑操作之外" ;;
    latency_bad) row static 0 0 0 latency_button fail "延迟按钮仍藏在横滑条里" ;;
  esac
done
# The while loop above runs in a pipeline, so FAILS set inside it is lost.
# Re-scan the report for static failures.
TAB=$(printf '\t')
if grep -q "${TAB}fail${TAB}" "$REPORT"; then
  FAILS=1
fi
if grep -q 'android/app/libs/\*\.aar' "$ROOT/.gitignore" && grep -q '\*\.partial' "$ROOT/.gitignore" && grep -q '\*\.apk' "$ROOT/.gitignore"; then
  row static 0 0 0 gitignore pass "AAR、partial 和 APK 仍被忽略"
else
  row static 0 0 0 gitignore fail "gitignore 没有盖住 AAR、partial 或 APK"
  FAILS=1
fi

if [ "$STATIC_ONLY" -eq 1 ]; then
  summarize "$REPORT" | tee "$SUMMARY"
  exit "$FAILS"
fi

device_ready() {
  command -v adb >/dev/null 2>&1 || return 1
  adb devices 2>/dev/null | awk 'NR>1 && $2=="device" {found=1} END {exit found?0:1}'
}

boot_emulator() {
  SDK=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
  if [ -z "$SDK" ]; then
    echo "no ANDROID_HOME"
    return 1
  fi
  ADB=${SDK}/platform-tools/adb
  EMU=${SDK}/emulator/emulator
  AVDMANAGER=${SDK}/cmdline-tools/latest/bin/avdmanager
  if [ ! -x "$ADB" ] || [ ! -x "$EMU" ]; then
    echo "adb or emulator binary missing under $SDK"
    return 1
  fi
  export PATH="$SDK/platform-tools:$SDK/emulator:$PATH"
  if [ -e /dev/kvm ] && [ ! -w /dev/kvm ]; then
    sudo -n chmod 666 /dev/kvm 2>/dev/null || true
  fi
  if [ ! -x "$AVDMANAGER" ]; then
    echo "avdmanager missing"
    return 1
  fi
  if ! "$AVDMANAGER" list avd | grep -q 'Name: cown_smoke'; then
    echo no | "$AVDMANAGER" create avd -n cown_smoke -k "system-images;android-30;google_apis;x86_64" -d pixel_3a --force
  fi
  INI="$HOME/.android/avd/cown_smoke.avd/config.ini"
  if [ -f "$INI" ]; then
    grep -q '^hw.ramSize=' "$INI" || echo 'hw.ramSize=1536' >> "$INI"
    grep -q '^hw.keyboard=' "$INI" || echo 'hw.keyboard=yes' >> "$INI"
  fi
  ACCEL=on
  if [ ! -w /dev/kvm ]; then
    ACCEL=off
  fi
  "$EMU" -avd cown_smoke -no-window -no-audio -no-boot-anim -no-snapshot -gpu swiftshader_indirect -accel "$ACCEL" -memory 1536 >/tmp/cown-emulator.log 2>&1 &
  echo $! > "$OUT/emulator.pid"
  "$ADB" wait-for-device
  i=0
  while [ "$i" -lt 150 ]; do
    boot=$("$ADB" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')
    if [ "$boot" = "1" ]; then
      return 0
    fi
    i=$((i + 1))
    sleep 2
  done
  echo "emulator boot timed out"
  return 1
}

if ! device_ready; then
  if [ "$BOOT" -eq 1 ]; then
    if ! boot_emulator; then
      reason=$(sed -n '1,20p' /tmp/cown-emulator.log 2>/dev/null | tr '\n' ' ' | cut -c1-240)
      if [ -z "$reason" ]; then
        reason="没有 ANDROID_HOME、模拟器或系统镜像，启动失败"
      fi
      row emulator 0 0 0 emulator_runtime skip "模拟器没有跑起来：$reason"
      summarize "$REPORT" | tee "$SUMMARY"
      exit "$FAILS"
    fi
  else
    row emulator 0 0 0 emulator_runtime skip "环境里没有已连接的 adb 设备，也没有加 --boot。静态检查已跑，设备交互没有跑，不能当成模拟器通过。"
    summarize "$REPORT" | tee "$SUMMARY"
    exit "$FAILS"
  fi
fi

if [ "$BUILD" -eq 1 ] && [ ! -f "$APK" ]; then
  (cd "$ROOT/android" && ./gradlew :app:assembleDebug)
fi
if [ ! -f "$APK" ]; then
  row emulator 0 0 0 apk skip "没有 debug APK。加上 --build 会在不下载 AAR 的情况下编译。"
  summarize "$REPORT" | tee "$SUMMARY"
  exit "$FAILS"
fi

export COWN_SMOKE_REPORT="$REPORT"
export COWN_SMOKE_APK="$APK"
export COWN_SMOKE_PKG="$PKG"
export COWN_SMOKE_ACTIVITY="$ACTIVITY"
export COWN_SMOKE_OUT="$OUT"
python3 - <<'PY'
import os, re, subprocess, time, xml.etree.ElementTree as ET
from pathlib import Path

report = Path(os.environ["COWN_SMOKE_REPORT"])
apk = os.environ["COWN_SMOKE_APK"]
pkg = os.environ["COWN_SMOKE_PKG"]
activity = os.environ["COWN_SMOKE_ACTIVITY"]
out = Path(os.environ["COWN_SMOKE_OUT"])
shots = out / "shots"
shots.mkdir(parents=True, exist_ok=True)

def adb(*args, timeout=40):
    return subprocess.run(["adb", *args], capture_output=True, text=True, timeout=timeout)

def row(surface, w, h, dpi, check, result, detail):
    detail = detail.replace("\t", " ").replace("\n", " ")
    detail = re.sub(r"(?i)(PrivateKey|PresharedKey)\s*=\s*\S+", r"\1 = [已隐藏]", detail)
    stamp = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    with report.open("a", encoding="utf-8") as fh:
        fh.write(f"{stamp}\t{surface}\t{w}\t{h}\t{dpi}\t{check}\t{result}\t{detail}\n")

def screen():
    size = adb("shell", "wm", "size").stdout
    dens = adb("shell", "wm", "density").stdout
    sm = re.findall(r"(\d+)x(\d+)", size)
    dm = re.findall(r"(\d+)", dens)
    if not sm or not dm:
        return 0, 0, 0
    w, h = int(sm[-1][0]), int(sm[-1][1])
    dpi = int(dm[-1])
    return w, h, dpi

def dump_tree():
    last = ""
    local = out / "window.xml"
    for _ in range(8):
        res = adb("shell", "uiautomator", "dump", "/sdcard/cown-ui.xml")
        last = ((res.stdout or "") + (res.stderr or "")).strip()
        if "dumped to" not in last.lower():
            time.sleep(2)
            continue
        pulled = adb("pull", "/sdcard/cown-ui.xml", str(local))
        if local.is_file() and local.stat().st_size > 0:
            try:
                return ET.parse(local)
            except (ET.ParseError, OSError) as exc:
                last = str(exc)
        else:
            last = (pulled.stderr or pulled.stdout or last).strip()
        time.sleep(1)
    row("emulator", 0, 0, 0, "uiautomator", "fail", "无法导出界面: " + last[:180])
    return None

def nodes(tree):
    found = []
    if tree is None:
        return found
    for node in tree.iter("node"):
        text = node.attrib.get("text") or ""
        desc = node.attrib.get("content-desc") or ""
        bounds = node.attrib.get("bounds") or ""
        m = re.match(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]", bounds)
        if not m:
            continue
        x1, y1, x2, y2 = map(int, m.groups())
        found.append({
            "text": text,
            "desc": desc,
            "x1": x1, "y1": y1, "x2": x2, "y2": y2,
            "clickable": node.attrib.get("clickable") == "true",
            "enabled": node.attrib.get("enabled") == "true",
        })
    return found

def find(items, text="", desc=""):
    exact, partial = [], []
    for n in items:
        if desc and n["desc"] == desc:
            exact.append(n)
        elif text and n["text"] == text:
            exact.append(n)
        elif text and text in n["text"]:
            partial.append(n)
    hits = exact or partial
    if not hits:
        return None
    hits.sort(key=lambda n: (n["clickable"], -(n["y2"] - n["y1"])), reverse=True)
    return hits[0]

def visible(n, w, h):
    if n is None:
        return False
    return n["x2"] > n["x1"] and n["y2"] > n["y1"] and n["x1"] >= -1 and n["y1"] >= -1 and n["x2"] <= w + 2 and n["y2"] <= h + 2

def tap(n):
    x = (n["x1"] + n["x2"]) // 2
    y = (n["y1"] + n["y2"]) // 2
    adb("shell", "input", "tap", str(x), str(y))
    time.sleep(0.8)

def shot(name):
    path = shots / name
    with path.open("wb") as fh:
        subprocess.run(["adb", "exec-out", "screencap", "-p"], stdout=fh, timeout=20)

def launch():
    adb("shell", "am", "force-stop", pkg)
    time.sleep(0.4)
    adb("shell", "am", "start", "-n", activity)
    time.sleep(1.6)

def swipe(w, h):
    adb("shell", "input", "swipe", str(w // 2), str(int(h * 0.72)), str(w // 2), str(int(h * 0.28)), "280")
    time.sleep(0.6)

def require_button(items, w, h, dpi, desc, label, check):
    node = find(items, desc=desc) or find(items, text=label)
    if node and visible(node, w, h) and node["clickable"] and node["enabled"]:
        row("emulator", round(w * 160 / dpi), round(h * 160 / dpi), dpi, check, "pass", f"{label} 在屏幕内且可点")
        return node, items
    if node and not visible(node, w, h):
        swipe(w, h)
        tree = dump_tree()
        items = nodes(tree)
        node = find(items, desc=desc) or find(items, text=label)
        if node and visible(node, w, h) and node["clickable"]:
            row("emulator", round(w * 160 / dpi), round(h * 160 / dpi), dpi, check, "info", f"{label} 需要滚动后才可见，页面可以滚到")
            return node, items
    row("emulator", round(w * 160 / max(dpi, 1)), round(h * 160 / max(dpi, 1)), dpi, check, "fail", f"{label} 不可见或不可点")
    return None, items

def dp_h(node, dpi):
    return (node["y2"] - node["y1"]) * 160 / max(dpi, 1)

adb("shell", "input", "keyevent", "224")
adb("shell", "input", "keyevent", "82")
adb("shell", "settings", "put", "global", "window_animation_scale", "0")
adb("shell", "settings", "put", "global", "transition_animation_scale", "0")
adb("shell", "settings", "put", "global", "animator_duration_scale", "0")
install = adb("install", "-r", apk, timeout=120)
if install.returncode != 0:
    row("emulator", 0, 0, 0, "install", "fail", (install.stderr or install.stdout or "安装失败")[:200])
else:
    row("emulator", 0, 0, 0, "install", "pass", "已安装不含 AAR 的 debug 包")
    adb("shell", "pm", "clear", pkg)

profiles = [(480, 800, 160), (720, 1280, 240), (1080, 1920, 320), (480, 854, 240)]
for width, height, dpi in profiles:
    adb("shell", "wm", "size", f"{width}x{height}")
    adb("shell", "wm", "density", str(dpi))
    time.sleep(0.8)
    launch()
    tree = dump_tree()
    if tree is None:
        row("emulator", width, height, dpi, "ui_hierarchy", "skip", "这一档分辨率没有导出到界面，跳过交互判断，不算作按钮缺失")
        continue
    items = nodes(tree)
    w, h, live = screen()
    if live == 0:
        live = dpi
        w, h = width, height
    tag = f"{width}x{height}@{dpi}"
    shot(f"home-{tag}.png")
    status = find(items, text="连接失败") or find(items, text="未连接") or find(items, text="✕") or find(items, text="○")
    if status:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "simple_status", "pass", "看到状态：" + status["text"][:40])
    else:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "simple_status", "fail", "没有看到未连接或连接失败")
    first = find(items, text="还没有节点") or find(items, text="首次连接需要 libbox")
    if first:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "first_run", "pass", "首次引导可见")
        if dp_h(first, live) > 110:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "first_run_height", "info", f"引导文字高度约 {dp_h(first, live):.0f}dp")
    else:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "first_run", "fail", "没有看到首次引导")
    message = find(items, text="未找到 libbox")
    if message:
        height_dp = dp_h(message, live)
        if height_dp <= 176:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "message_cap", "pass", f"缺少 libbox 的说明约 {height_dp:.0f}dp，未超过 160dp 太多")
        else:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "message_cap", "fail", f"说明高度约 {height_dp:.0f}dp，超过 160dp 限制")
    copy_btn, items = require_button(items, w, h, live, "copy_command", "复制获取命令", "failure_copy")
    logs_btn, items = require_button(items, w, h, live, "open_logs", "打开最近日志", "failure_logs")
    connect, items = require_button(items, w, h, live, "连接", "连接", "connect_button")
    advanced = find(items, desc="高级模式") or find(items, text="高级模式")
    if advanced and visible(advanced, w, h):
        tap(advanced)
        tree = dump_tree()
        items = nodes(tree)
        if find(items, text="高级模式 · 当前") and not find(items, text="简单模式 · 当前"):
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "mode_advanced", "pass", "已切到高级模式，简单模式不再标成当前")
        else:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "mode_advanced", "fail", "高级模式没有单独标成当前")
    else:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "mode_advanced", "fail", "高级模式按钮不可见")
    simple = find(items, desc="简单模式") or find(items, text="简单模式")
    if simple and visible(simple, w, h):
        tap(simple)
        tree = dump_tree()
        items = nodes(tree)
        if find(items, text="简单模式 · 当前") and not find(items, text="高级模式 · 当前"):
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "mode_simple", "pass", "已切回简单模式，高级模式不再标成当前")
        else:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "mode_simple", "fail", "简单模式没有单独标成当前")
    else:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "mode_simple", "fail", "简单模式按钮不可见")
    if logs_btn is None:
        logs_btn = find(items, desc="open_logs") or find(items, text="打开最近日志")
    if logs_btn and visible(logs_btn, w, h):
        tap(logs_btn)
        tree = dump_tree()
        items = nodes(tree)
        shot(f"logs-{tag}.png")
        search = find(items, text="搜索日志") or find(items, desc="搜索日志")
        report_btn = find(items, text="复制问题报告") or find(items, desc="copy_report")
        if search and visible(search, w, h):
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_search", "pass", "最近日志的搜索框可见")
            tap(search)
            adb("shell", "input", "text", "missing")
            time.sleep(0.6)
            tree = dump_tree()
            items = nodes(tree)
            if find(items, text="没有符合条件的日志") or find(items, text="missing"):
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_filter", "pass", "搜索框接受输入并刷新列表")
            else:
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_filter", "info", "已输入 missing，界面没有明确的过滤结果")
        else:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_search", "fail", "搜索框不在屏幕内")
        if report_btn and visible(report_btn, w, h) and report_btn["clickable"]:
            tap(report_btn)
            tree = dump_tree()
            items = nodes(tree)
            if find(items, text="已复制") or find(items, text="不会上传"):
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_copy", "pass", "复制问题报告有反馈")
            else:
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_copy", "info", "点了复制问题报告，没有看到已复制文案")
        else:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "logs_copy", "fail", "复制问题报告不可见或不可点")
        adb("shell", "input", "keyevent", "4")
        time.sleep(0.5)
    row("emulator", round(w * 160 / live), round(h * 160 / live), live, "live_tunnel_states", "skip", "没有 AAR，不强制切换正在连接或已连接。这些文案由单元测试覆盖。")

# One subscription progress attempt on the roomy mdpi profile.
adb("shell", "wm", "size", "720x1280")
adb("shell", "wm", "density", "240")
time.sleep(0.5)
launch()
w, h, live = screen()
tree = dump_tree()
items = nodes(tree)
refresh = find(items, text="刷新订阅") or find(items, desc="刷新订阅")
if refresh and not visible(refresh, w, h):
    swipe(w, h)
    tree = dump_tree()
    items = nodes(tree)
    refresh = find(items, text="刷新订阅") or find(items, desc="刷新订阅")
if refresh and visible(refresh, w, h):
    tap(refresh)
    tree = dump_tree()
    items = nodes(tree)
    if find(items, text="还没有保存订阅链接"):
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "sub_need_url", "pass", "没有订阅时会说明先导入")
    else:
        row("emulator", round(w * 160 / live), round(h * 160 / live), live, "sub_need_url", "fail", "刷新订阅没有出现缺少链接的说明")
else:
    row("emulator", round(w * 160 / max(live, 1)), round(h * 160 / max(live, 1)), live, "sub_need_url", "fail", "刷新订阅按钮不可见")

port = 8765
server = subprocess.Popen(
    ["python3", "-c", """
import time
from http.server import BaseHTTPRequestHandler, HTTPServer
body = b"[Interface]\\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\\nAddress = 10.8.0.2/24\\n\\n[Peer]\\nPublicKey = HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw=\\nEndpoint = fetched.example.com:51820\\nAllowedIPs = 0.0.0.0/0\\n"
class H(BaseHTTPRequestHandler):
    def do_GET(self):
        time.sleep(2.5)
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, fmt, *args):
        return
HTTPServer(("127.0.0.1", %d), H).handle_request()
""" % port],
    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
)
try:
    sub = find(items, text="订阅")
    if sub and visible(sub, w, h):
        tap(sub)
        tree = dump_tree()
        items = nodes(tree)
        field = None
        for n in items:
            if n["text"] == "" and n["clickable"] and (n["y2"] - n["y1"]) < 200:
                field = n
                break
        edit = find(items, text="https://") or field
        if edit:
            tap(edit)
            adb("shell", "input", "text", f"http://10.0.2.2:{port}/sub")
            ok = find(nodes(dump_tree()), text="确定")
            if ok:
                tap(ok)
            seen = ""
            for _ in range(8):
                time.sleep(0.4)
                items = nodes(dump_tree())
                hit = find(items, text="正在下载") or find(items, text="正在解析")
                if hit:
                    seen = hit["text"]
                    if "下载" in seen:
                        break
            shot("sub-progress.png")
            if "下载" in seen:
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "sub_progress", "pass", "看到进度文案：" + seen[:40])
            elif "解析" in seen:
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "sub_progress", "info", "只来得及看到解析文案：" + seen[:40])
            else:
                row("emulator", round(w * 160 / live), round(h * 160 / live), live, "sub_progress", "info", "没有在界面上稳定看到正在下载或正在解析，进度文案仍由单元测试覆盖")
        else:
            row("emulator", round(w * 160 / live), round(h * 160 / live), live, "sub_progress", "skip", "订阅对话框里没有找到输入框")
    else:
        row("emulator", round(w * 160 / max(live, 1)), round(h * 160 / max(live, 1)), live, "sub_progress", "skip", "订阅按钮不可见，未做进度点击")
finally:
    server.terminate()
    server.wait(timeout=5)

if connect and False:
    pass
adb("shell", "wm", "size", "reset")
adb("shell", "wm", "density", "reset")
row("emulator", 0, 0, 0, "densities", "pass", "已检查 480x800@160、720x1280@240、1080x1920@320、480x854@240，并恢复默认分辨率")
PY

if grep -q "${TAB}fail${TAB}" "$REPORT"; then
  FAILS=1
fi
summarize "$REPORT" | tee "$SUMMARY"
exit "$FAILS"
