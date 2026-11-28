package diag

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/user/mywgclient/internal/config"
)

// Report is a redacted local diagnostic event.
// Message must not contain a private key or a full configuration.
type Report struct {
	Category string
	Message  string
	At       time.Time
}

// Reporter receives reports that have already been redacted.
// Assign DefaultReporter from main at startup to forward them later.
// There is no network backend in this phase: the default reporter only
// discards the in-memory copy after it has been appended to feedback.log.
type Reporter interface {
	Submit(Report)
}

type nopReporter struct{}

func (nopReporter) Submit(Report) {}

// DefaultReporter is the hook for a future debug uploader.
// Replace it with an implementation of Reporter. Do not log PrivateKey,
// PresharedKey, or the full wg-quick document; Record redacts those before Submit.
var DefaultReporter Reporter = nopReporter{}

var (
	secretLine  = regexp.MustCompile(`(?i)(PrivateKey|PresharedKey)\s*=\s*\S+|"(private_key|pre_shared_key|password)"\s*:\s*"[^"]*"`)
	uriSecret   = regexp.MustCompile(`(?i)((?:wireguard|wg)://)[^@\s]+@`)
	querySecret = regexp.MustCompile(`(?i)(password|private_key|pre_shared_key)=[^&\s]+`)
)

// Redact removes private key material from a message that might be logged.
func Redact(message string) string {
	if strings.TrimSpace(message) == "" {
		return ""
	}
	out := secretLine.ReplaceAllString(message, "$1 = [已隐藏]")
	out = uriSecret.ReplaceAllString(out, "${1}[已隐藏]@")
	out = querySecret.ReplaceAllString(out, "$1=[已隐藏]")
	if strings.Contains(out, "[Interface]") || strings.Contains(out, "[interface]") || strings.Contains(out, "\"outbounds\"") {
		return "配置内容已隐藏（报告里不包含完整配置或私钥）"
	}
	return out
}

// Category groups feedback.log lines. Missing sing-box and parse failures
// keep their own names so a later reporter can tell them apart.
// Record itself does not rewrite the category the caller passed.
func Category(kind, message string) string {
	msg := message
	if strings.Contains(msg, "未找到 sing-box") || strings.Contains(msg, "fetch-sing-box.sh") || strings.Contains(msg, "COWN_SINGBOX 指向") {
		return "missing-binary"
	}
	switch strings.TrimSpace(kind) {
	case "import", "subscription", "parse":
		if looksLikeParse(msg) {
			return "parse"
		}
	}
	if strings.TrimSpace(kind) == "" {
		return "app"
	}
	return kind
}

func looksLikeParse(msg string) bool {
	for _, part := range []string{"无法解析", "缺少字段", "不支持", "YAML", "JSON", "订阅内容", "没有可用节点", "网页而不是配置"} {
		if strings.Contains(msg, part) {
			return true
		}
	}
	return false
}

// Record appends a redacted line to ~/.config/mywgclient/feedback.log and
// then calls DefaultReporter. Safe to call with a config error string.
func Record(category, message string) {
	report := Report{
		Category: strings.TrimSpace(category),
		Message:  Redact(message),
		At:       time.Now(),
	}
	if report.Category == "" {
		report.Category = "app"
	}
	appendFeedback(report)
	if DefaultReporter != nil {
		DefaultReporter.Submit(report)
	}
}

func appendFeedback(report Report) {
	dir, err := config.ConfigDir()
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "feedback.log")
	trimFeedback(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	line := report.At.Format(time.RFC3339) + "\t" + report.Category + "\t" + strings.ReplaceAll(report.Message, "\n", " ") + "\n"
	_, _ = f.WriteString(line)
}

func trimFeedback(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() < 256*1024 {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 128*1024 {
		return
	}
	tail := data[len(data)-128*1024:]
	_ = os.WriteFile(path, tail, 0o600)
}
