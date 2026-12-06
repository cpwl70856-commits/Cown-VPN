package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
}

type captureReporter struct {
	fn func(Report)
}

func (c captureReporter) Submit(r Report) { c.fn(r) }
