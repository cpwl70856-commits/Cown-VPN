package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/user/mywgclient/internal/config"
)

func TestRedactHidesPrivateKey(t *testing.T) {
	const key = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	msg := Redact("连接失败 PrivateKey = " + key + " 请重试")
	if strings.Contains(msg, key) {
		t.Fatalf("leaked key: %s", msg)
	}
	if !strings.Contains(msg, "已隐藏") {
		t.Fatal(msg)
	}
	full := Redact("[Interface]\nPrivateKey = " + key + "\nAddress = 10.8.0.2/24\n")
	if strings.Contains(full, key) || strings.Contains(full, "[Interface]") {
		t.Fatalf("full conf leaked: %s", full)
	}
}

func TestCategoryAndRedactSetupErrors(t *testing.T) {
	msg := "未找到 sing-box 1.14.6\n请运行 ./scripts/fetch-sing-box.sh\n或设置 COWN_SINGBOX"
	if Category("connect", msg) != "missing-binary" {
		t.Fatal(Category("connect", msg))
	}
	parsed := "已尝试解析 Clash YAML：节点「甲」缺少字段：uuid（协议 vmess）"
	if Category("import", parsed) != "parse" {
		t.Fatal(Category("import", parsed))
	}
	if Category("subscription", "订阅地址为空") != "subscription" {
		t.Fatal(Category("subscription", "订阅地址为空"))
	}
	if Category("connect", "连接失败：超时") != "connect" {
		t.Fatal(Category("connect", "连接失败：超时"))
	}
	const key = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	hidden := Redact("wireguard://" + key + "@vpn.example.com:51820?password=secret")
	if strings.Contains(hidden, key) || strings.Contains(hidden, "password=secret") {
		t.Fatal(hidden)
	}
	field := Redact("节点缺少字段：private_key")
	if !strings.Contains(field, "private_key") || strings.Contains(field, "已隐藏") {
		t.Fatal(field)
	}
	full := Redact(`{"outbounds":[{"type":"shadowsocks","password":"secret"}]}`)
	if strings.Contains(full, "secret") || strings.Contains(full, "outbounds") {
		t.Fatal(full)
	}
}

func TestRecordWritesRedactedLog(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	const key = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	var got Report
	prev := DefaultReporter
	DefaultReporter = captureReporter{fn: func(r Report) { got = r }}
	t.Cleanup(func() { DefaultReporter = prev })

	Record("import", "解析失败 PrivateKey = "+key)
	if strings.Contains(got.Message, key) {
		t.Fatal(got.Message)
	}
	if got.Category != "import" {
		t.Fatal(got.Category)
	}
	path := filepath.Join(dir, config.AppName, "feedback.log")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), key) {
		t.Fatalf("log leaked key: %s", data)
	}
	if !strings.Contains(string(data), "import") {
		t.Fatal(string(data))
	}
	if !strings.Contains(string(data), "\timport\t") {
		t.Fatal(string(data))
	}
	recent, err := ReadRecent(10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(recent, key) || !strings.Contains(recent, "不会上传") || !strings.Contains(recent, "import") {
		t.Fatal(recent)
	}
}

func TestEventAndShareRedaction(t *testing.T) {
	const id = "11111111-2222-3333-4444-555555555555"
	hidden := Redact("vless://" + id + "@1.2.3.4:443?token=abc")
	if strings.Contains(hidden, id) || strings.Contains(hidden, "token=abc") {
		t.Fatal(hidden)
	}
	vmess := Redact("vmess://eyJ2IjoiMiIsInBzIjoiaGsiLCJpZCI6InV1aWQifQ==")
	if strings.Contains(vmess, "eyJ2") {
		t.Fatal(vmess)
	}
	if EventFor("connect", "未找到 sing-box") != "missing_binary" {
		t.Fatal(EventFor("connect", "未找到 sing-box"))
	}
	if EventFor("import", "已尝试解析 Clash YAML：缺少字段：uuid") != "parse_failed" {
		t.Fatal(EventFor("import", "已尝试解析 Clash YAML：缺少字段：uuid"))
	}
	if EventFor("feedback", "已复制问题报告") != "issue_report" {
		t.Fatal(EventFor("feedback", "已复制问题报告"))
	}
	if EventFor("subscription", "订阅下载失败：网络") != "download_failed" {
		t.Fatal(EventFor("subscription", "订阅下载失败：网络"))
	}
	field := Redact("节点缺少字段：private_key")
	if !strings.Contains(field, "private_key") || strings.Contains(field, "已隐藏") {
		t.Fatal(field)
	}
}

func TestFilterAndProblemReport(t *testing.T) {
	const key = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	raw := strings.Join([]string{
		"2026-12-06T00:00:00Z\tconnect\tconnect_failed\t连接超时",
		"2026-12-06T00:00:01Z\tparse\tparse_failed\t缺少字段：uuid",
		"2026-12-06T00:00:02Z\tsubscription\tdownload_failed\t订阅下载失败：网络",
		"2026-12-06T00:00:03Z\tmissing-binary\tmissing_binary\t未找到 sing-box PrivateKey = " + key,
		"noise without tabs",
	}, "\n")
	all := FilterFeedback(raw, "全部", "")
	if !strings.Contains(all, "connect_failed") || !strings.Contains(all, "parse_failed") || strings.Contains(all, "noise") {
		t.Fatal(all)
	}
	if strings.Contains(all, key) || !strings.Contains(all, "已隐藏") {
		t.Fatal(all)
	}
	if got := FilterFeedback(raw, "解析", "uuid"); !strings.Contains(got, "uuid") || strings.Contains(got, "connect_failed") {
		t.Fatal(got)
	}
	if got := FilterFeedback(raw, "下载", ""); !strings.Contains(got, "download_failed") || strings.Contains(got, "parse_failed") {
		t.Fatal(got)
	}
	if got := FilterFeedback(raw, "连接", "不存在的词"); got != "没有符合条件的日志。" {
		t.Fatal(got)
	}
	if got := FilterFeedback(raw, "缺少程序", ""); !strings.Contains(got, "missing_binary") || strings.Contains(got, key) {
		t.Fatal(got)
	}
	at := time.Date(2026, 12, 6, 16, 42, 0, 0, time.UTC)
	summary := ConfigSummary(true, "split", 1, false, true, "wireguard", "vpn.example.com:51820")
	if strings.Contains(summary, "http") || strings.Contains(summary, key) || !strings.Contains(summary, "已保存订阅") || !strings.Contains(summary, "连接程序未就绪") {
		t.Fatal(summary)
	}
	if SafeEndpoint("wireguard://"+key+"@vpn.example.com:51820") != "—" {
		t.Fatal(SafeEndpoint("wireguard://" + key + "@vpn.example.com:51820"))
	}
	poisoned := summary + " PrivateKey = " + key + " https://user:token@example.com/sub"
	report := ProblemReport(at, "桌面", "连接", "网络", "连接超时 PrivateKey = "+key, FilterFeedback(raw, "连接", ""), IssueContext{
		Status:     "✕ 连接失败",
		LastAction: "连接",
		Summary:    poisoned,
	})
	if !strings.Contains(report, "Cown VPN 问题报告") || !strings.Contains(report, "2026-12-06 16:42:00") || !strings.Contains(report, "平台：桌面") {
		t.Fatal(report)
	}
	if !strings.Contains(report, "当前状态：✕ 连接失败") || !strings.Contains(report, "最后操作：连接") || !strings.Contains(report, "配置摘要：") {
		t.Fatal(report)
	}
	if strings.Contains(report, key) || strings.Contains(report, "token@") || !strings.Contains(report, "不会自动上传") || !strings.Contains(report, "反馈步骤") {
		t.Fatal(report)
	}
}

type captureReporter struct {
	fn func(Report)
}

func (c captureReporter) Submit(r Report) { c.fn(r) }
