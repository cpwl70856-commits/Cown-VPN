package diag

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSmokeSummaryMatchesTheScript(t *testing.T) {
	at := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC)
	rows := strings.Join([]string{
		"# cown-smoke-v1",
		SmokeRow(at, "emulator", 320, 533, 240, "failure_buttons", "pass", "复制获取命令可见"),
		SmokeRow(at.Add(time.Second), "emulator", 320, 533, 240, "logs_search", "fail", "搜索框被遮挡 PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="),
		SmokeRow(at.Add(2*time.Second), "static", 0, 0, 0, "emulator_runtime", "skip", "未安装模拟器"),
		SmokeRow(at.Add(3*time.Second), "emulator", 360, 640, 320, "connect_state", "info", "无 AAR，不强制建立隧道"),
	}, "\n")
	if strings.Contains(rows, "yAnz5TF") {
		t.Fatal(rows)
	}
	got := SummarizeSmoke(rows)
	for _, want := range []string{
		"Cown VPN 测试汇总",
		"格式：cown-smoke-v1",
		"通过：1",
		"失败：1",
		"跳过：1",
		"信息：1",
		"logs_search\t320x533dp@240dpi\t搜索框被遮挡",
		"已隐藏",
		"- emulator_runtime\t未安装模拟器",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	script := filepath.Join("..", "..", "android", "scripts", "emulator_smoke.sh")
	dir := t.TempDir()
	path := filepath.Join(dir, "rows.tsv")
	if err := os.WriteFile(path, []byte(rows+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", script, "--summarize", path).CombinedOutput()
	if err != nil {
		t.Fatalf("summarize: %v\n%s", err, out)
	}
	if strings.TrimSpace(string(out)) != strings.TrimSpace(got) {
		t.Fatalf("script summary differs\nscript:\n%s\ngo:\n%s", out, got)
	}
}

func TestAndroidLayoutKeepsFailureActionsReachable(t *testing.T) {
	mainRaw, err := os.ReadFile(filepath.Join("..", "..", "android", "app", "src", "main", "res", "layout", "activity_main.xml"))
	if err != nil {
		t.Fatal(err)
	}
	main := string(mainRaw)
	if !strings.Contains(main, `android:id="@+id/pageScroll"`) || !strings.Contains(main, "<ScrollView") {
		t.Fatal("main page does not scroll")
	}
	failAt := strings.Index(main, `android:id="@+id/failureActions"`)
	connectAt := strings.Index(main, `android:id="@+id/connect"`)
	messageAt := strings.Index(main, `android:id="@+id/message"`)
	if failAt < 0 || connectAt < 0 || messageAt < 0 || !(failAt < connectAt && connectAt < messageAt) {
		t.Fatalf("failure actions and connect must stay above the long message: fail=%d connect=%d message=%d", failAt, connectAt, messageAt)
	}
	if !strings.Contains(main, `android:maxHeight="160dp"`) {
		t.Fatal("message maxHeight 160dp missing")
	}
	if !strings.Contains(main, `android:id="@+id/modeHint"`) || !strings.Contains(main, `android:maxHeight="96dp"`) {
		t.Fatal("mode hint is not height limited")
	}
	statsAt := strings.Index(main, `android:id="@+id/stats"`)
	if statsAt < 0 || statsAt > failAt || !strings.Contains(main[statsAt:failAt], `android:maxHeight="96dp"`) {
		t.Fatal("stats above the failure row must be height limited")
	}
	nodeRaw, err := os.ReadFile(filepath.Join("..", "..", "android", "app", "src", "main", "res", "layout", "item_node.xml"))
	if err != nil {
		t.Fatal(err)
	}
	node := string(nodeRaw)
	latencyAt := strings.Index(node, `android:id="@+id/testLatency"`)
	selectAt := strings.Index(node, `android:id="@+id/selectNode"`)
	if latencyAt < 0 || selectAt < 0 || latencyAt > selectAt {
		t.Fatal("latency button must sit outside the horizontal action row")
	}
}
