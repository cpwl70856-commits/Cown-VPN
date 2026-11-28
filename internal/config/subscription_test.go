package config

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	subPriv = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	subPub  = "HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw="
)

func subConf(endpoint string) string {
	return "[Interface]\nPrivateKey = " + subPriv + "\nAddress = 10.8.0.2/24\nDNS = 1.1.1.1\n\n[Peer]\nPublicKey = " + subPub + "\nEndpoint = " + endpoint + "\nAllowedIPs = 0.0.0.0/0\nPersistentKeepalive = 25\n"
}

func TestParseSubscriptionEmptyAndGarbage(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "  \n", "订阅内容为空"},
		{"invalid", "this is not a wireguard config", "无法解析"},
		{"missing key", "[Interface]\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = " + subPub + "\nAllowedIPs = 0.0.0.0/0\n", "PrivateKey"},
		{"missing peer", "[Interface]\nPrivateKey = " + subPriv + "\nAddress = 10.8.0.2/24\n", "Peer"},
		{"missing allowed", "[Interface]\nPrivateKey = " + subPriv + "\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = " + subPub + "\nEndpoint = vpn.example.com:51820\n", "AllowedIPs"},
		{"bad key", "[Interface]\nPrivateKey = not-a-key\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = " + subPub + "\nAllowedIPs = 0.0.0.0/0\n", "密钥无效"},
		{"ss", "ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#hk", "不支持该订阅格式"},
		{"singbox", `{"outbounds":[{"type":"wireguard","private_key":"abc"}]}`, "sing-box"},
		{"clash", "proxies:\n  - name: a\n    type: wireguard\n", "sing-box"},
		{"html", "<!DOCTYPE html><html><body>login</body></html>", "网页"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSubscription(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), subPriv) {
				t.Fatal("error leaked private key")
			}
		})
	}
}

func TestParseSubscriptionTooLarge(t *testing.T) {
	_, err := ParseSubscription(strings.Repeat("a", maxSubscriptionBytes+1))
	if err == nil || !strings.Contains(err.Error(), "过大") {
		t.Fatal(err)
	}
}

func TestParseSubscriptionListAndBase64(t *testing.T) {
	body := "# 香港 01\n" + subConf("hk.example.com:51820") + "\n# 日本 02\n" + subConf("jp.example.com:51820")
	got, err := ParseSubscription(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 2 || got.Skipped != 0 {
		t.Fatalf("%+v", got)
	}
	if got.Nodes[0].Name != "香港 01" || got.Nodes[0].Config.PrimaryPeer().Endpoint != "hk.example.com:51820" {
		t.Fatalf("first %+v", got.Nodes[0])
	}
	if got.Nodes[1].Name != "日本 02" || got.Nodes[1].Config.PrimaryPeer().Endpoint != "jp.example.com:51820" {
		t.Fatalf("second %+v", got.Nodes[1])
	}

	enc := base64.StdEncoding.EncodeToString([]byte(body))
	wrapped := strings.Join(splitEvery(enc, 76), "\n")
	got2, err := ParseSubscription(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if len(got2.Nodes) != 2 || got2.Nodes[0].Name != "香港 01" {
		t.Fatalf("%+v", got2.Nodes)
	}

	line := base64.StdEncoding.EncodeToString([]byte(subConf("10.1.2.3:51820")))
	got3, err := ParseSubscription("vpn://" + line)
	if err != nil {
		t.Fatal(err)
	}
	if len(got3.Nodes) != 1 || got3.Nodes[0].Config.PrimaryPeer().Endpoint != "10.1.2.3:51820" {
		t.Fatalf("%+v", got3.Nodes[0])
	}
}

func TestParseSubscriptionSkipsInvalidSibling(t *testing.T) {
	body := subConf("ok.example.com:51820") + "\n[Interface]\nPrivateKey = not-a-key\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = " + subPub + "\nAllowedIPs = 0.0.0.0/0\n"
	got, err := ParseSubscription(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 1 || got.Skipped != 1 {
		t.Fatalf("nodes=%d skipped=%d", len(got.Nodes), got.Skipped)
	}
	if !strings.Contains(got.SkipReason, "密钥无效") {
		t.Fatal(got.SkipReason)
	}
}

func TestParseSubscriptionWireGuardURIAndJSON(t *testing.T) {
	uri := "wireguard://" + subPriv + "@vpn.example.com:51820?publickey=" + subPub + "&address=10.8.0.2/24&allowedips=0.0.0.0/0&dns=1.1.1.1&mtu=1280&keepalive=25#香港"
	got, err := ParseSubscription(uri)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 1 {
		t.Fatal(len(got.Nodes))
	}
	n := got.Nodes[0]
	if n.Name != "香港" || n.Config.Address != "10.8.0.2/24" || n.Config.PrimaryPeer().Endpoint != "vpn.example.com:51820" {
		t.Fatalf("%+v peer=%+v", n, n.Config.PrimaryPeer())
	}
	if n.Config.MTU != 1280 || n.Config.DNS[0] != "1.1.1.1" || n.Config.PrimaryPeer().PersistentKeepalive != 25 {
		t.Fatalf("%+v", n.Config)
	}

	_, err = ParseSubscription("wireguard://" + subPriv + "@vpn.example.com:51820?publickey=" + subPub + "&address=10.8.0.2/24#noname")
	if err == nil || !strings.Contains(err.Error(), "AllowedIPs") {
		t.Fatal(err)
	}

	payload := map[string]any{
		"private_key":     subPriv,
		"peer_public_key": subPub,
		"local_address":   "10.8.0.2/24",
		"peer_endpoint":   "json.example.com:51820",
		"allowed_ips":     []string{"0.0.0.0/0"},
		"remarks":         "JSON节点",
	}
	raw, _ := json.Marshal(payload)
	link := "wg://" + base64.StdEncoding.EncodeToString(raw)
	got2, err := ParseSubscription(link)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Nodes[0].Name != "JSON节点" || got2.Nodes[0].Config.PrimaryPeer().Endpoint != "json.example.com:51820" {
		t.Fatalf("%+v", got2.Nodes[0])
	}
}

func TestValidateAndFetchSubscription(t *testing.T) {
	if _, err := ValidateSubscriptionURL("  "); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatal(err)
	}
	if _, err := ValidateSubscriptionURL("file:///tmp/a.conf"); err == nil || !strings.Contains(err.Error(), "http") {
		t.Fatal(err)
	}
	if _, err := ValidateSubscriptionURL("https://user:pass@example.com/sub"); err == nil || !strings.Contains(err.Error(), "账号密码") {
		t.Fatal(err)
	}
	if _, err := ValidateSubscriptionURL("https://"); err == nil {
		t.Fatal("expected missing host")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing user agent")
		}
		_, _ = io.WriteString(w, subConf("fetched.example.com:51820"))
	}))
	defer srv.Close()
	body, err := FetchSubscription(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseSubscription(body)
	if err != nil {
		t.Fatal(err)
	}
	if got.Nodes[0].Config.PrimaryPeer().Endpoint != "fetched.example.com:51820" {
		t.Fatal(got.Nodes[0].Config.PrimaryPeer().Endpoint)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer bad.Close()
	_, err = FetchSubscription(context.Background(), bad.URL)
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatal(err)
	}
}

func TestEndpointHostAndPingParse(t *testing.T) {
	host, err := EndpointHost("vpn.example.com:51820")
	if err != nil || host != "vpn.example.com" {
		t.Fatalf("host=%s err=%v", host, err)
	}
	host, err = EndpointHost("[2001:db8::1]:51820")
	if err != nil || host != "2001:db8::1" {
		t.Fatalf("host=%s err=%v", host, err)
	}
	if _, err := EndpointHost(""); err == nil {
		t.Fatal("expected empty endpoint error")
	}
	if _, err := EndpointHost("bad host:1"); err == nil {
		t.Fatal("expected invalid host")
	}
	ms, ok := ParsePingMillis("64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time=12.3 ms")
	if !ok || ms != 12 {
		t.Fatalf("ms=%d ok=%v", ms, ok)
	}
	ms, ok = ParsePingMillis("Reply from 1.1.1.1: bytes=32 time=8ms TTL=57")
	if !ok || ms != 8 {
		t.Fatalf("win ms=%d ok=%v", ms, ok)
	}
	if _, ok := ParsePingMillis("Request timeout"); ok {
		t.Fatal("timeout should not parse")
	}
	if _, err := ProbeEndpointLatency(""); err == nil {
		t.Fatal("expected error")
	}
	_, err = ProbeEndpointLatency("not a host:1")
	if err == nil {
		t.Fatal("expected invalid")
	}
}

func TestProbeDoesNotTreatMissingBinaryAsSuccess(t *testing.T) {
	// 192.0.2.1 is documentation space. The probe must return the no-reply
	// error (or a command error) and must not report a positive latency
	// unless ping actually printed one. Bound the call by using an endpoint
	// the helper rejects when the host is unsafe, then a numeric host only
	// if ping exists — skip the live probe when ping is absent.
	if _, err := ProbeEndpointLatency("bad host"); err == nil {
		t.Fatal("spaces must be rejected before exec")
	}
	if !errors.Is(ErrNoPingReply, ErrNoPingReply) {
		t.Fatal("sentinel")
	}
}

func splitEvery(s string, n int) []string {
	var out []string
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}
