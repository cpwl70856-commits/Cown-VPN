package errs

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFriendlyTUN(t *testing.T) {
	msg := Friendly(errors.New("create TUN: operation not permitted"))
	if !strings.Contains(msg, "TUN") {
		t.Fatalf("msg=%s", msg)
	}
	lower := strings.ToLower(msg)
	if !strings.Contains(lower, "sudo") || !strings.Contains(lower, "wintun") {
		t.Fatalf("missing remediation: %s", msg)
	}
}

func TestFriendlyKey(t *testing.T) {
	msg := Friendly(errors.New("private_key: base64 key: illegal"))
	if !strings.Contains(msg, "密钥") {
		t.Fatalf("msg=%s", msg)
	}
}

func TestFriendlyHandshake(t *testing.T) {
	msg := Friendly(errors.New("握手超时（15s）：服务器静默或密钥/Endpoint 不匹配"))
	if !strings.Contains(msg, "握手") && !strings.Contains(msg, "静默") {
		t.Fatalf("msg=%s", msg)
	}
}

func TestConnectAdvice(t *testing.T) {
	missing := ConnectAdvice(errors.New("未找到 sing-box 1.14.6\n请运行 ./scripts/fetch-sing-box.sh"))
	if !strings.Contains(missing, "建议：") || !strings.Contains(missing, "fetch-sing-box.sh") {
		t.Fatal(missing)
	}
	configErr := ConnectAdvice(errors.New("节点「甲」缺少字段：uuid（协议 vmess）"))
	if !strings.Contains(configErr, "配置问题") || !strings.Contains(configErr, "刷新订阅") {
		t.Fatal(configErr)
	}
	if ConnectAdvice(nil) != "" {
		t.Fatal("nil advice")
	}
}

func TestFailureStepsAndStatusText(t *testing.T) {
	missing := "未找到 sing-box 1.14.6\n请运行 ./scripts/fetch-sing-box.sh"
	if FailureKind(missing) != "missing-program" {
		t.Fatal(FailureKind(missing))
	}
	steps := FailureSteps(missing)
	if len(steps) == 0 || steps[0].ID != "copy_command" || RecoveryCommand(missing) != "./scripts/fetch-sing-box.sh" {
		t.Fatalf("%+v", steps)
	}
	aar := "未找到 libbox。请运行 ./android/scripts/fetch_libbox.sh"
	if RecoveryCommand(aar) != "./android/scripts/fetch_libbox.sh\n./gradlew fetchLibbox" {
		t.Fatal(RecoveryCommand(aar))
	}
	if FailureKind("未授予 VPN 权限") != "permission" {
		t.Fatal(FailureKind("未授予 VPN 权限"))
	}
	if FailureKind("节点缺少字段：uuid") != "config" {
		t.Fatal(FailureKind("节点缺少字段：uuid"))
	}
	if FailureKind("无法解析 Endpoint vpn.example.com") != "endpoint" {
		t.Fatal(FailureKind("无法解析 Endpoint vpn.example.com"))
	}
	if FailureKind("连接超时") != "network" {
		t.Fatal(FailureKind("连接超时"))
	}
	if !strings.Contains(FailedStatus("连接超时"), "网络") || !strings.Contains(ConnectingStatus("甲（vmess，分流）", 0), "正在准备连接") {
		t.Fatal(ConnectingStatus("甲（vmess，分流）", 0))
	}
	if ConnectingStep(3) != "正在启动隧道" || ConnectingStep(8) != "正在等待节点响应" {
		t.Fatal(ConnectingStep(8))
	}
	if !strings.Contains(ConnectedStatus(65*time.Second), "1分5秒") || !strings.Contains(ConnectedStatus(65*time.Second), "可以正常使用") || DisconnectedStatus() != "○ 未连接" {
		t.Fatal(ConnectedStatus(65 * time.Second))
	}
	if LatencyMark(12, true) != "优先 · 12 ms" || LatencyMark(0, false) != "未测 · 点此刷新" || LatencyMark(-1, false) != "无响应 · 点此重测" {
		t.Fatal(LatencyMark(12, true))
	}
	if !strings.Contains(SubscriptionPhase("download"), "正在下载订阅") || !strings.Contains(SubscriptionPhase("parse"), "正在解析") {
		t.Fatal(SubscriptionPhase("parse"))
	}
	hint := SubscriptionFailure("订阅下载失败：网络")
	if !strings.Contains(hint, "重试刷新") || strings.Contains(SubscriptionFailure(hint), "重试刷新\n可以点") {
		t.Fatal(hint)
	}
	parse := ParseSteps(true)
	if parse[0].Label != "复制错误详情" || parse[1].ID != "refresh_sub" {
		t.Fatalf("%+v", parse)
	}
}

func TestFriendlyDoubleConnect(t *testing.T) {
	msg := Friendly(errors.New("已处于 connecting 状态，请先断开"))
	if !strings.Contains(msg, "状态冲突") {
		t.Fatalf("msg=%s", msg)
	}
}
