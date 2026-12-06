// Package engine starts sing-box as an external process.
// The binary is not part of this repository. scripts/fetch-sing-box.sh installs
// the official 1.14.6 release, or the user can put sing-box on PATH.
package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/node"
)

// MissingBinaryError is shown when connect cannot find sing-box.
// There is no silent fallback to wireguard-go: that would be a second VPN path.
func MissingBinaryError() error {
	return errors.New(missingBinaryMessage(""))
}

func missingBinaryMessage(prefix string) string {
	msg := fmt.Sprintf("未找到 sing-box %s，暂时无法连接。节点仍可以导入和管理。\n\n"+
		"请在仓库根目录运行：\n"+
		"  ./scripts/fetch-sing-box.sh\n"+
		"也可以点「复制获取命令」，把同样的步骤复制出去。\n\n"+
		"也可以把官方程序放到下面任一位置，然后重新打开客户端：\n"+
		"• ~/.config/mywgclient/bin/sing-box（Windows 文件名是 sing-box.exe）\n"+
		"• PATH 里的 sing-box\n"+
		"• 环境变量 COWN_SINGBOX（完整路径。Windows 请指向 sing-box.exe）\n\n"+
		"Windows 不能用上面的脚本自动安装。请下载官方 zip：\n"+
		"  https://github.com/SagerNet/sing-box/releases/download/v%s/sing-box-%s-windows-amd64.zip\n"+
		"解压后设置 COWN_SINGBOX。不会改用 wireguard-go。",
		node.SingBoxVersion, node.SingBoxVersion, node.SingBoxVersion)
	if prefix == "" {
		return msg
	}
	return prefix + "\n\n" + msg
}

// Session is one sing-box run process.
type Session struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	done    chan struct{}
	started time.Time
	log     bytes.Buffer
}

// FindBinary looks for sing-box in COWN_SINGBOX, the app bin directory, then PATH.
func FindBinary() (string, error) {
	if p := strings.TrimSpace(os.Getenv("COWN_SINGBOX")); p != "" {
		if fileExists(p) {
			return p, nil
		}
		return "", errors.New(missingBinaryMessage("环境变量 COWN_SINGBOX 指向的文件不存在：" + p))
	}
	if dir, err := config.ConfigDir(); err == nil {
		for _, name := range binaryNames() {
			candidate := filepath.Join(dir, "bin", name)
			if fileExists(candidate) {
				return candidate, nil
			}
		}
	}
	if p, err := exec.LookPath("sing-box"); err == nil {
		return p, nil
	}
	return "", MissingBinaryError()
}

func binaryNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"sing-box.exe", "sing-box"}
	}
	return []string{"sing-box"}
}

// Start runs `sing-box run` with configJSON. It does not install routes itself;
// the generated config asks sing-box to do that. The call returns once the
// process is still alive after a short grace period, or the process exits.
func Start(configJSON string) (*Session, error) {
	bin, err := FindBinary()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(configJSON) == "" {
		return nil, errors.New("sing-box 配置无效")
	}
	dir, err := config.ConfigDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "singbox-run.json")
	if err := os.WriteFile(path, []byte(configJSON), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, "run", "-c", path, "--disable-color")
	s := &Session{cmd: cmd, cancel: cancel, done: make(chan struct{}), started: time.Now()}
	cmd.Stdout = &s.log
	cmd.Stderr = &s.log
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("连接失败：无法启动 sing-box（%s）", bin)
	}
	go func() {
		_ = cmd.Wait()
		close(s.done)
	}()
	select {
	case <-s.done:
		msg := strings.TrimSpace(s.Logs())
		if msg == "" {
			msg = "sing-box 进程已退出"
		}
		return nil, fmt.Errorf("连接失败：%s", redactLog(msg))
	case <-time.After(400 * time.Millisecond):
		return s, nil
	}
}

// Check runs `sing-box check` and does not open a tunnel.
func Check(configJSON string) error {
	bin, err := FindBinary()
	if err != nil {
		return err
	}
	dir, err := config.ConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "singbox-check.json")
	if err := os.WriteFile(path, []byte(configJSON), 0o600); err != nil {
		return err
	}
	defer os.Remove(path)
	cmd := exec.Command(bin, "check", "-c", path)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("sing-box 配置无效：%s", redactLog(msg))
	}
	return nil
}

// Stop asks the process to exit.
func (s *Session) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancel := s.cancel
	done := s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// Done closes when the process has exited.
func (s *Session) Done() <-chan struct{} {
	if s == nil || s.done == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return s.done
}

// StartedAt is when the process was launched.
func (s *Session) StartedAt() time.Time {
	if s == nil {
		return time.Time{}
	}
	return s.started
}

// Logs returns the captured sing-box output with secrets removed.
func (s *Session) Logs() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return redactLog(s.log.String())
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func redactLog(msg string) string {
	if strings.Contains(msg, "private_key") || strings.Contains(msg, "PrivateKey") {
		return "sing-box 输出已隐藏（其中可能包含密钥）"
	}
	if len(msg) > 800 {
		msg = msg[:800]
	}
	return msg
}
