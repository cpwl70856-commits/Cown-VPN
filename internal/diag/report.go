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
	secretLine  = regexp.MustCompile(`(?i)(PrivateKey|PresharedKey)\s*=\s*\S+|"(private_key|pre_shared_key|password|uuid|id)"\s*:\s*"[^"]*"`)
	uriSecret   = regexp.MustCompile(`(?i)((?:wireguard|wg|vless|trojan|ss|hysteria2|hy2|socks5?)://)[^@\s]+@`)
	vmessSecret = regexp.MustCompile(`(?i)(vmess://)[A-Za-z0-9+/=_-]+`)
	ssBlob      = regexp.MustCompile(`(?i)(ss://)[A-Za-z0-9+/=]{8,}`)
	urlUser     = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s:@]+:[^/\s@]+@`)
	querySecret = regexp.MustCompile(`(?i)(password|private_key|pre_shared_key|token|uuid)=[^&\s]+`)
)

// Redact removes private key material from a message that might be logged.
func Redact(message string) string {
	if strings.TrimSpace(message) == "" {
		return ""
	}
	out := secretLine.ReplaceAllString(message, "$1 = [已隐藏]")
	out = uriSecret.ReplaceAllString(out, "${1}[已隐藏]@")
	out = vmessSecret.ReplaceAllString(out, "${1}[已隐藏]")
	out = ssBlob.ReplaceAllString(out, "${1}[已隐藏]")
	out = urlUser.ReplaceAllString(out, "${1}[已隐藏]@")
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

// EventFor names a feedback.log row so later tooling can filter it.
// Record stores this beside the category. It does not upload anything.
func EventFor(category, message string) string {
	switch Category(category, message) {
	case "missing-binary":
		return "missing_binary"
	case "missing-aar":
		return "missing_aar"
	case "parse":
		return "parse_failed"
	case "connect", "reconnect":
		return "connect_failed"
	}
	if strings.Contains(message, "下载") && (strings.Contains(message, "失败") || strings.Contains(message, "404") || strings.Contains(message, "网络")) {
		return "download_failed"
	}
	if strings.TrimSpace(category) == "" {
		return "app"
	}
	return strings.TrimSpace(category)
}

// Record appends a redacted line to ~/.config/mywgclient/feedback.log and
// then calls DefaultReporter. Safe to call with a config error string.
// The line is time, category, event, message. Nothing here is uploaded.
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

// ReadRecent returns the last limit feedback.log lines.
// Lines are redacted again. The text states that the log stays on this machine.
func ReadRecent(limit int) (string, error) {
	if limit <= 0 {
		limit = 40
	}
	dir, err := config.ConfigDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "feedback.log")
	data, err := os.ReadFile(path)
	header := "最近日志只保存在本机，已去掉私钥和密码，不会上传。\n以后若要接入上报，在启动时替换 diag.DefaultReporter。不要把原始配置附在报告里。\n\n"
	if err != nil {
		if os.IsNotExist(err) {
			return header + "还没有本地日志。", nil
		}
		return "", err
	}
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return header + "还没有本地日志。", nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	var b strings.Builder
	b.WriteString(header)
	for _, line := range lines {
		b.WriteString(presentLine(line))
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func presentLine(line string) string {
	parts := strings.Split(line, "\t")
	if len(parts) >= 3 {
		parts[len(parts)-1] = Redact(parts[len(parts)-1])
		return strings.Join(parts, "\t")
	}
	return Redact(line)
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
	event := EventFor(report.Category, report.Message)
	line := report.At.Format(time.RFC3339) + "\t" + report.Category + "\t" + event + "\t" + strings.ReplaceAll(report.Message, "\n", " ") + "\n"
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
