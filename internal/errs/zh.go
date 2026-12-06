// Package errs maps common tunnel/config failures to Chinese remediation tips.
package errs

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Friendly wraps an error with a Chinese headline and remediation tip.
func Friendly(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	lower := strings.ToLower(msg)

	switch {
	case strings.Contains(msg, "订阅"), strings.Contains(msg, "不支持该订阅"),
		strings.Contains(msg, "不支持的协议"), strings.Contains(msg, "缺少字段"),
		strings.Contains(msg, "无法导出"), strings.Contains(msg, "未找到 sing-box"),
		strings.Contains(lower, "sing-box"):
		return msg
	case strings.Contains(lower, "create tun"), strings.Contains(lower, "operation not permitted"),
		strings.Contains(lower, "access is denied"), strings.Contains(lower, "permission denied"),
		strings.Contains(lower, "wintun"):
		return fmt.Sprintf("无法创建 TUN 设备：%v\n\n排查建议：\n"+
			"• Linux/macOS：使用 sudo 或以 root 运行（可在界面复制提权命令，含完整路径）\n"+
			"• Windows：以管理员运行，并确保 wintun.dll 在程序目录（https://www.wintun.net）\n"+
			"• 可先点击「测试 TUN」确认权限", err)

	case strings.Contains(lower, "private_key"), strings.Contains(lower, "public_key"),
		strings.Contains(lower, "preshared_key"), strings.Contains(lower, "base64 key"),
		strings.Contains(lower, "hex key"), strings.Contains(lower, "key must be"),
		strings.Contains(msg, "密钥"):
		return fmt.Sprintf("密钥无效：%v\n\n请使用 go run ./cmd/keygen 生成标准 WireGuard base64 密钥（约 44 字符），"+
			"并确认客户端 PrivateKey 与服务端 Peer PublicKey 配对正确。密钥错误时服务器通常保持静默。", err)

	case strings.Contains(lower, "握手超时"), strings.Contains(lower, "服务器静默"),
		strings.Contains(lower, "尚无握手"):
		return fmt.Sprintf("服务器无握手响应：%v\n\n排查建议：\n"+
			"• Endpoint 主机/端口是否正确，防火墙是否放行 UDP\n"+
			"• 客户端公钥是否已加入服务器 [Peer]\n"+
			"• 密钥是否配对；可用「测试配置」验证（不改系统路由）\n"+
			"• 使用「连接诊断」检查 DNS / UDP", err)

	case strings.Contains(lower, "timed out"), strings.Contains(lower, "timeout"),
		strings.Contains(msg, "连接超时"):
		return fmt.Sprintf("连接超时：%v\n\n排查建议：\n"+
			"• 检查 Endpoint 主机名/端口是否正确\n"+
			"• 确认服务器已启动且防火墙放行 UDP\n"+
			"• 服务器静默（密钥错误）时也会表现为超时\n"+
			"• 使用「连接诊断」或「测试配置」", err)

	case strings.Contains(lower, "address already in use"), strings.Contains(lower, "bind:"),
		strings.Contains(lower, "listen_port"),
		(strings.Contains(lower, "port") && strings.Contains(lower, "in use")):
		return fmt.Sprintf("端口可能被占用：%v\n\n请将 Listen Port 留空（由系统分配），或关闭占用该 UDP 端口的进程后重试。", err)

	case strings.Contains(lower, "route"), strings.Contains(lower, "netsh"),
		strings.Contains(lower, "ip route"), strings.Contains(lower, "ifconfig"):
		return fmt.Sprintf("路由/地址配置失败：%v\n\n通常需要管理员权限。Linux 使用 `ip`，macOS 使用 `route`/`ifconfig`，Windows 使用 `netsh`。"+
			"断开连接时会清理本会话添加的路由；若主机网络异常，请点「全局路由命令」查看清理命令。", err)

	case strings.Contains(lower, "network is unreachable"), strings.Contains(lower, "no such host"),
		strings.Contains(lower, "i/o timeout"), strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "network changed"), strings.Contains(msg, "网络"):
		return fmt.Sprintf("网络不可达或已变化：%v\n\n请检查本机网络、DNS，以及服务器是否在线。"+
			"切换 Wi‑Fi/有线后可断开再连接；开启「断线自动重连」可在隧道异常退出后重试。", err)

	case strings.Contains(lower, "endpoint"), strings.Contains(lower, "address is required"),
		strings.Contains(lower, "allowedips"), strings.Contains(lower, "validate"),
		strings.Contains(lower, "配置不完整"), strings.Contains(lower, "为必填项"):
		return fmt.Sprintf("配置不完整：%v\n\n请通过「快速向导」填写 Endpoint、服务端公钥与本地私钥，"+
			"或使用「剪贴板导入 / 粘贴配置 / 拖放 .conf / 导入二维码图片」。", err)

	case strings.Contains(lower, "二维码"), strings.Contains(lower, "qr"), strings.Contains(lower, "无法解析"),
		strings.Contains(lower, "粘贴内容"):
		return fmt.Sprintf("配置导入失败：%v\n\n支持 WireGuard、Clash YAML、sing-box JSON，以及 vmess/vless/trojan/ss/hysteria2/socks 链接。"+
			"桌面端请导入二维码图片；手机端可以扫码。", err)

	case strings.Contains(lower, "保存"), strings.Contains(lower, "write"), strings.Contains(lower, "permission"),
		strings.Contains(lower, "mkdir"):
		return fmt.Sprintf("写入失败：%v\n\n请检查 ~/.config/mywgclient/ 目录是否可写。", err)

	case strings.Contains(lower, "已取消"), strings.Contains(lower, "canceled"), strings.Contains(lower, "cancelled"):
		return fmt.Sprintf("操作已取消：%v", err)

	case strings.Contains(lower, "already"), strings.Contains(lower, "已处于"):
		return fmt.Sprintf("状态冲突：%v\n\n请先断开当前连接再试，避免重复连接导致状态不同步。", err)

	default:
		return fmt.Sprintf("出错：%v\n\n若问题与权限相关，请提权后重试；也可查看「详细日志」或「连接诊断」。", err)
	}
}

// ConnectAdvice is a short next step shown under 「连接失败」.
// It does not repeat a full configuration or a private key.
func ConnectAdvice(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(msg, "未找到 sing-box"), strings.Contains(msg, "fetch-sing-box"), strings.Contains(msg, "COWN_SINGBOX"):
		return "建议：这是缺少程序，不是节点坏了。节点仍可以导入。在仓库根目录运行 ./scripts/fetch-sing-box.sh，或点「复制获取命令」。设置 COWN_SINGBOX 后重新打开客户端。"
	case strings.Contains(msg, "未找到 libbox"), strings.Contains(msg, "fetch_libbox"), strings.Contains(msg, "fetchLibbox"):
		return "建议：在仓库根目录运行 ./android/scripts/fetch_libbox.sh。脚本会显示下载进度，失败会重试。只有下载失败才需要完整编译环境，生成后要重新编译安装。"
	case strings.Contains(msg, "缺少字段"), strings.Contains(msg, "配置无效"), strings.Contains(msg, "sing-box 配置"):
		return "建议：这是配置问题。请检查节点是否缺少服务器、端口或密钥，可在高级模式里编辑，或重新导入、刷新订阅。"
	case strings.Contains(lower, "operation not permitted"), strings.Contains(lower, "permission denied"),
		strings.Contains(msg, "权限"), strings.Contains(lower, "tun"):
		return "建议：请用管理员或 sudo 重新启动客户端，然后再点连接。"
	case strings.Contains(msg, "Endpoint"), strings.Contains(lower, "no such host"), strings.Contains(msg, "无法解析"):
		return "建议：这像是节点地址问题。请核对服务器和端口，或换一个节点后再连接。"
	default:
		return "建议：检查节点和本机网络。可打开「最近日志」查看本机记录（已去掉私钥，不会上传）。"
	}
}

// Step is one button shown after a failure. ID is stable for tests and UI.
// Label is the Chinese text the user sees.
type Step struct {
	ID    string
	Label string
}

// FailureKind groups a connect error so the UI can show a short reason
// and a matching set of next steps. It does not include secrets.
func FailureKind(message string) string {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(message, "未找到 libbox"), strings.Contains(message, "fetch_libbox"),
		strings.Contains(message, "fetchLibbox"), strings.Contains(message, "未找到 sing-box"),
		strings.Contains(message, "fetch-sing-box"), strings.Contains(message, "COWN_SINGBOX"):
		return "missing-program"
	case strings.Contains(message, "未授予"), strings.Contains(message, "VPN 权限"),
		strings.Contains(message, "权限"), strings.Contains(lower, "permission"):
		return "permission"
	case strings.Contains(message, "缺少字段"), strings.Contains(message, "配置无效"),
		strings.Contains(message, "密钥"), strings.Contains(message, "sing-box 配置"):
		return "config"
	case strings.Contains(message, "Endpoint"), strings.Contains(message, "无法解析"),
		strings.Contains(lower, "no such host"):
		return "endpoint"
	case strings.Contains(message, "超时"), strings.Contains(lower, "timeout"),
		strings.Contains(message, "网络"), strings.Contains(message, "不可达"):
		return "network"
	default:
		return "other"
	}
}

// FailureKindLabel is the short Chinese name of a FailureKind.
func FailureKindLabel(kind string) string {
	switch kind {
	case "missing-program":
		return "缺少程序"
	case "config":
		return "配置问题"
	case "permission":
		return "权限"
	case "endpoint":
		return "节点地址"
	case "network":
		return "网络"
	case "parse":
		return "解析失败"
	default:
		return "其他"
	}
}

// FailureSteps lists the buttons for a connect failure.
// Parse failures use ParseSteps instead.
func FailureSteps(message string) []Step {
	switch FailureKind(message) {
	case "missing-program":
		return []Step{{"copy_command", "复制获取命令"}, {"open_logs", "打开最近日志"}}
	case "config":
		return []Step{{"copy_error", "复制错误详情"}, {"refresh_sub", "刷新订阅"}, {"open_logs", "打开最近日志"}}
	case "permission":
		return []Step{{"retry", "重试连接"}, {"open_logs", "打开最近日志"}}
	case "endpoint":
		return []Step{{"test_latency", "刷新延迟"}, {"retry", "重试连接"}, {"open_logs", "打开最近日志"}}
	case "network":
		return []Step{{"retry", "重试连接"}, {"open_logs", "打开最近日志"}}
	default:
		return []Step{{"retry", "重试连接"}, {"copy_error", "复制错误详情"}, {"open_logs", "打开最近日志"}}
	}
}

// ParseSteps is the button row for a subscription or import parse failure.
func ParseSteps(allowRetry bool) []Step {
	if allowRetry {
		return []Step{{"copy_error", "复制错误详情"}, {"refresh_sub", "重试刷新"}, {"open_logs", "打开最近日志"}}
	}
	return []Step{{"copy_error", "复制错误详情"}, {"open_logs", "打开最近日志"}}
}

// RecoveryCommand is the copy-paste text for a missing sing-box or libbox.
func RecoveryCommand(message string) string {
	if strings.Contains(message, "libbox") || strings.Contains(message, "fetch_libbox") || strings.Contains(message, "fetchLibbox") {
		return "./android/scripts/fetch_libbox.sh\n./gradlew fetchLibbox"
	}
	return "./scripts/fetch-sing-box.sh"
}

// ConnectingStep is the short progress phrase while a connect is in flight.
// The steps are time-based so the UI can update them without a tunnel.
func ConnectingStep(elapsedSec int) string {
	switch {
	case elapsedSec < 2:
		return "正在准备连接"
	case elapsedSec < 6:
		return "正在启动隧道"
	default:
		return "正在等待节点响应"
	}
}

// ConnectingStatus is the simple-mode status line while connecting.
func ConnectingStatus(detail string, elapsedSec int) string {
	step := ConnectingStep(elapsedSec)
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return "◐ 正在连接 · " + step
	}
	return "◐ 正在连接 " + detail + " · " + step
}

// FormatConnected renders a duration the same way the status line does.
func FormatConnected(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Round(time.Second)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	if h > 0 {
		return fmt.Sprintf("%d小时%d分%d秒", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%d分%d秒", m, s)
	}
	return fmt.Sprintf("%d秒", s)
}

// ConnectedStatus is the simple-mode line after the tunnel is up.
func ConnectedStatus(d time.Duration) string {
	return "● 已连接 · 可以正常使用 · 已连接时长 " + FormatConnected(d)
}

// DisconnectedStatus and FailedStatus are the other simple-mode marks.
func DisconnectedStatus() string { return "○ 未连接" }

// FailedStatus includes the classified reason, for example 「缺少程序」.
func FailedStatus(message string) string {
	return "✕ 连接失败 · " + FailureKindLabel(FailureKind(message))
}

// LatencyMark is the node-list delay text. Untested and failed probes stay clickable.
func LatencyMark(ms int, fastest bool) string {
	switch {
	case fastest && ms > 0:
		return fmt.Sprintf("优先 · %d ms", ms)
	case ms > 0:
		return fmt.Sprintf("%d ms · 点此重测", ms)
	case ms < 0:
		return "无响应 · 点此重测"
	default:
		return "未测 · 点此刷新"
	}
}

// SubscriptionPhase is the line shown while a subscription refresh is running.
func SubscriptionPhase(phase string) string {
	switch phase {
	case "parse":
		return "正在解析订阅…"
	default:
		return "正在下载订阅…完成后会继续解析。"
	}
}

// SubscriptionFailure appends a retry hint. It does not add a second hint.
func SubscriptionFailure(message string) string {
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "订阅刷新失败"
	}
	if strings.Contains(msg, "重试刷新") {
		return msg
	}
	return msg + "\n可以点「重试刷新」。失败原因已写入本机日志（已去掉私钥，不会上传）。"
}

// Wrap annotates err; if err is nil returns nil.
func Wrap(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(Friendly(err))
}
