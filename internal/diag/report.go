package diag

import (
	"fmt"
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
	case "feedback":
		return "issue_report"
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
//
// 如何把日志反馈回来：在客户端打开「最近日志」，按类别过滤或搜索，再点「复制问题报告」
// 或「复制错误详情」，粘贴到本仓库的 GitHub Issue。云端测试的结论写在 PR 说明里；
// 真机测试用同一份问题报告。多次云端结果用 cown-smoke-v1 汇总。日志只在本机，
// 本阶段不会上传。不要附上原始配置或私钥。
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

// ReadRaw returns the on-disk feedback.log text. A missing file is empty, not an error.
// Callers that show the text must pass it through FilterFeedback or presentLine.
func ReadRaw() (string, error) {
	dir, err := config.ConfigDir()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(dir, "feedback.log"))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(data), nil
}

// FilterFeedback keeps lines whose category matches, then applies a case-insensitive search.
// category is 「全部」, 「连接」, 「解析」, 「订阅」, 「缺少程序」, or 「下载」.
// The returned text is redacted again. An empty match is a Chinese placeholder.
func FilterFeedback(raw, category, query string) string {
	query = strings.ToLower(strings.TrimSpace(query))
	var b strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "\t") {
			continue
		}
		if !feedbackCategoryMatch(line, category) {
			continue
		}
		shown := presentLine(line)
		if query != "" && !strings.Contains(strings.ToLower(shown), query) {
			continue
		}
		b.WriteString(shown)
		b.WriteByte('\n')
	}
	if b.Len() == 0 {
		return "没有符合条件的日志。"
	}
	return strings.TrimRight(b.String(), "\n")
}

func feedbackCategoryMatch(line, category string) bool {
	parts := strings.Split(line, "\t")
	cat, event := "", ""
	if len(parts) >= 2 {
		cat = parts[1]
	}
	if len(parts) >= 3 {
		event = parts[2]
	}
	switch strings.TrimSpace(category) {
	case "", "all", "全部":
		return true
	case "connect", "连接":
		return cat == "connect" || cat == "reconnect" || event == "connect_failed"
	case "parse", "解析":
		return cat == "parse" || event == "parse_failed"
	case "subscription", "订阅":
		return cat == "subscription"
	case "missing", "缺少程序":
		return cat == "missing-aar" || cat == "missing-binary" || event == "missing_aar" || event == "missing_binary"
	case "download", "下载":
		return event == "download_failed" || strings.Contains(line, "下载")
	default:
		return cat == category || event == category
	}
}

// FeedbackHowTo is the short instruction shown in the log window and pasted reports.
func FeedbackHowTo() string {
	return "反馈步骤：打开「最近日志」，按类别过滤或搜索，点「复制问题报告」，粘贴到 GitHub Issue（https://github.com/cpwl70856-commits/Cown-VPN/issues）。云端测试把同一份字段写进 PR 说明；真机测试用这份报告。不要附上私钥或完整配置。"
}

// IssueContext is extra local state for a pasted report.
// Summary must already avoid private keys, passwords, and full configs.
type IssueContext struct {
	Status     string
	LastAction string
	Summary    string
}

// SafeEndpoint keeps a host:port. Share links and key material become a dash.
func SafeEndpoint(endpoint string) string {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return "—"
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(trimmed, "://") || strings.Contains(lower, "[interface]") ||
		strings.Contains(lower, "privatekey") || strings.Contains(lower, "presharedkey") ||
		strings.Contains(lower, "password=") || strings.Contains(lower, "private_key") ||
		strings.Contains(trimmed, "\"outbounds\"") {
		return "—"
	}
	trimmed = strings.SplitN(trimmed, "?", 2)[0]
	trimmed = strings.SplitN(trimmed, "#", 2)[0]
	if i := strings.LastIndex(trimmed, "@"); i >= 0 {
		trimmed = trimmed[i+1:]
	}
	if len(trimmed) > 80 {
		trimmed = trimmed[:80]
	}
	return trimmed
}

// ConfigSummary is a redacted one-line picture of the current setup.
// It never includes a subscription URL, a private key, or a full config.
func ConfigSummary(simple bool, route string, nodes int, engineReady, hasSub bool, protocol, endpoint string) string {
	mode := "高级模式"
	if simple {
		mode = "简单模式"
	}
	routeLabel := "分流"
	if route == "global" {
		routeLabel = "全局"
	}
	engine := "连接程序未就绪"
	if engineReady {
		engine = "连接程序已就绪"
	}
	sub := "无订阅"
	if hasSub {
		sub = "已保存订阅"
	}
	if strings.TrimSpace(protocol) == "" {
		protocol = "—"
	}
	if nodes < 0 {
		nodes = 0
	}
	return fmt.Sprintf("%s · %s · 节点 %d 个 · %s · %s · %s · %s",
		mode, routeLabel, nodes, engine, sub, protocol, SafeEndpoint(endpoint))
}

// ProblemReport is the text a person pastes into a GitHub Issue.
// Error text, the summary, and the log snippet are redacted. This function does not upload anything.
// Cloud-test notes belong in the PR description. A device test uses this same template.
func ProblemReport(at time.Time, platform, action, kind, errText, snippet string, ctx IssueContext) string {
	if at.IsZero() {
		at = time.Now()
	}
	errText = strings.TrimSpace(Redact(errText))
	snippet = strings.TrimSpace(Redact(snippet))
	summary := strings.TrimSpace(Redact(ctx.Summary))
	if snippet == "" {
		snippet = "（无）"
	}
	if errText == "" {
		errText = "（无）"
	}
	if summary == "" {
		summary = "（无）"
	}
	if strings.TrimSpace(platform) == "" {
		platform = "未知"
	}
	if strings.TrimSpace(action) == "" {
		action = "未填写"
	}
	if strings.TrimSpace(kind) == "" {
		kind = "其他"
	}
	status := strings.TrimSpace(ctx.Status)
	if status == "" {
		status = "（无）"
	}
	last := strings.TrimSpace(ctx.LastAction)
	if last == "" {
		last = action
	}
	return fmt.Sprintf("Cown VPN 问题报告\n时间：%s\n平台：%s\n当前状态：%s\n最后操作：%s\n操作：%s\n错误分类：%s\n错误：%s\n配置摘要：%s\n日志片段：\n%s\n说明：以上内容已去掉私钥和密码，只保存在本机。请粘贴到 GitHub Issue 反馈。本阶段不会自动上传。云端测试结论写在 PR 说明；真机测试使用同一模板。\n%s",
		at.Format("2006-01-02 15:04:05"), platform, status, last, action, kind, errText, summary, snippet, FeedbackHowTo())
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
