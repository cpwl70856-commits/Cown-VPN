package engine

import (
	"strings"
	"testing"
)

func TestMissingBinary(t *testing.T) {
	t.Setenv("COWN_SINGBOX", "")
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	_, err := FindBinary()
	if err == nil {
		t.Fatal("expected missing binary")
	}
	for _, want := range []string{"未找到 sing-box", "./scripts/fetch-sing-box.sh", "COWN_SINGBOX", "PATH", "1.14.6"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing %q in %s", want, err.Error())
		}
	}
	if _, err := Start(`{"log":{"level":"info"}}`); err == nil || !strings.Contains(err.Error(), "./scripts/fetch-sing-box.sh") {
		t.Fatal(err)
	}
	missing := t.TempDir() + "/no-such-sing-box"
	t.Setenv("COWN_SINGBOX", missing)
	_, err = FindBinary()
	if err == nil || !strings.Contains(err.Error(), "不存在") || !strings.Contains(err.Error(), "COWN_SINGBOX") || !strings.Contains(err.Error(), "./scripts/fetch-sing-box.sh") {
		t.Fatal(err)
	}
	if strings.Contains(err.Error(), "private_key") {
		t.Fatal("unexpected secret")
	}
}
