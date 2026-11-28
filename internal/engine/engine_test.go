package engine

import (
	"strings"
	"testing"
)

func TestMissingBinary(t *testing.T) {
	t.Setenv("COWN_SINGBOX", "")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := FindBinary(); err == nil || !strings.Contains(err.Error(), "sing-box") {
		t.Fatal(err)
	}
	if _, err := Start(`{"log":{"level":"info"}}`); err == nil || !strings.Contains(err.Error(), "未找到 sing-box") {
		t.Fatal(err)
	}
	if strings.Contains(t.TempDir(), "private_key") {
		t.Fatal("unexpected")
	}
}
