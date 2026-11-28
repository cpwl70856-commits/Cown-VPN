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
