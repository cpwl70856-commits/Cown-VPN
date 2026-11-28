package config

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ErrNoPingReply means the endpoint host did not answer an ICMP echo.
// WireGuard itself is not contacted. Many servers drop ping, so this is not
// proof that a handshake would fail.
var ErrNoPingReply = errors.New("无响应")

var endpointHostRe = regexp.MustCompile(`^[A-Za-z0-9.:_-]+$`)
var pingTimeRe = regexp.MustCompile(`(?i)time[=<]([0-9]+(?:\.[0-9]+)?)\s*ms`)

// EndpointHost returns the host portion of a WireGuard Endpoint (host:port or [ipv6]:port).
func EndpointHost(endpoint string) (string, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return "", errors.New("Endpoint 为空，无法测试延迟")
	}
	host := endpoint
	if strings.HasPrefix(endpoint, "[") {
		end := strings.IndexByte(endpoint, ']')
		if end <= 1 {
			return "", errors.New("Endpoint 无效，无法测试延迟")
		}
		host = endpoint[1:end]
	} else if i := strings.LastIndexByte(endpoint, ':'); i > 0 {
		host = endpoint[:i]
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " \t/\\") || !endpointHostRe.MatchString(host) {
		return "", errors.New("Endpoint 无效，无法测试延迟")
	}
	return host, nil
}

// ParsePingMillis reads a system ping transcript and returns the round trip in milliseconds.
func ParsePingMillis(output string) (int, bool) {
	m := pingTimeRe.FindStringSubmatch(output)
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil || f < 0 {
		return 0, false
	}
	ms := int(f + 0.5)
	if ms < 1 && f > 0 {
		ms = 1
	}
	return ms, true
}

// ProbeEndpointLatency sends one ICMP echo to the endpoint host via the system ping command.
// It does not open a WireGuard session and does not use the private key.
// Linux and Android-style busybox: ping -c 1 -W 2. macOS: ping -c 1 -t 2. Windows: ping -n 1 -w 2000.
func ProbeEndpointLatency(endpoint string) (int, error) {
	host, err := EndpointHost(endpoint)
	if err != nil {
		return 0, err
	}
	bin, args := pingCommand(host)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	runErr := cmd.Run()
	out := buf.String()
	if ms, ok := ParsePingMillis(out); ok {
		return ms, nil
	}
	if ctx.Err() != nil || runErr != nil {
		return 0, ErrNoPingReply
	}
	return 0, ErrNoPingReply
}

func pingCommand(host string) (string, []string) {
	switch runtime.GOOS {
	case "windows":
		return "ping", []string{"-n", "1", "-w", "2000", host}
	case "darwin":
		return "ping", []string{"-c", "1", "-t", "2", host}
	default:
		return "ping", []string{"-c", "1", "-W", "2", host}
	}
}
