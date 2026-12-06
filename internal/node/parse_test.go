package node

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/user/mywgclient/internal/config"
)

const (
	priv = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	pub  = "HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw="
	uuid = "12345678-1234-1234-1234-123456789abc"
)

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "  \n", "订阅内容为空"},
		{"huge", strings.Repeat("a", maxBytes+1), "过大"},
		{"html", "<!DOCTYPE html><html><body>login</body></html>", "网页"},
		{"garbage", "this is not a config", "无法解析"},
		{"bad yaml", "proxies: [\n  -", "YAML 无效"},
		{"bad json", `{"outbounds":`, "JSON 无效"},
		{"ssr", "ssr://example", "不支持的协议：ssr"},
		{"snell", "snell://example", "不支持的协议：snell"},
		{"missing uuid", "proxies:\n  - name: 甲\n    type: vmess\n    server: 1.2.3.4\n    port: 443\n", "缺少字段：uuid"},
		{"bad cipher", "ss://cmM0LW1kNTpwYXNz@1.2.3.4:8388#hk", "加密方式"},
		{"grpc", "vless://" + uuid + "@ex.com:443?encryption=none&type=grpc#g", "传输方式 grpc"},
		{"bad wg key", `{"outbounds":[{"type":"wireguard","private_key":"abc"}]}`, "sing-box"},
		{"clash wg missing", "proxies:\n  - name: a\n    type: wireguard\n", "缺少字段"},
		{"empty proxies", "proxies: []\n", "没有可用节点"},
		{"no secret in error", "ss://YWVzLTI1Ni1nY206c2VjcmV0@1.2.3.4#x", "缺少字段"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), priv) || strings.Contains(err.Error(), "secret") {
				t.Fatal("error leaked a secret")
			}
		})
	}
}

func TestParseNamesFormatAndField(t *testing.T) {
	cases := []struct {
		in    string
		parts []string
	}{
		{"proxies:\n  - name: 甲\n    type: vmess\n    server: 1.2.3.4\n    port: 443\n", []string{"已尝试解析 Clash YAML", "缺少字段：uuid", "协议 vmess", "请补上标出的字段", "刷新订阅"}},
		{"ssr://example", []string{"已尝试解析 ssr://", "不支持的协议：ssr"}},
		{`{"outbounds":[{"type":"wireguard","tag":"wg"}]}`, []string{"已尝试解析 sing-box JSON", "缺少字段：peers"}},
		{"ss://not-base64", []string{"已尝试解析 ss://", "ss://"}},
	}
	for _, tc := range cases {
		_, err := Parse(tc.in)
		if err == nil {
			t.Fatalf("expected error for %s", tc.in)
		}
		for _, part := range tc.parts {
			if !strings.Contains(err.Error(), part) {
				t.Fatalf("err=%v missing %q", err, part)
			}
		}
		if strings.Contains(err.Error(), priv) {
			t.Fatal("leaked key")
		}
	}
}

func TestParseShareAndClashAndSingBox(t *testing.T) {
	ss := "ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#hk"
	got, err := Parse(ss)
	if err != nil {
		t.Fatal(err)
	}
	n := got.Nodes[0]
	if n.Protocol != ProtocolShadowsocks || n.Name != "hk" || n.Server != "1.2.3.4" || n.Port != 8388 || n.Method != "aes-256-gcm" || n.Password != "pass" {
		t.Fatalf("%+v", n)
	}

	vmessDoc := map[string]any{"v": "2", "ps": "香港", "add": "vm.example.com", "port": "443", "id": uuid, "aid": "0", "scy": "auto", "net": "ws", "path": "/ws", "host": "vm.example.com", "tls": "tls", "sni": "vm.example.com"}
	raw, _ := json.Marshal(vmessDoc)
	vmess := "vmess://" + base64.StdEncoding.EncodeToString(raw)
	got, err = Parse(vmess + "\n" + "vless://" + uuid + "@vl.example.com:443?encryption=none&security=reality&sni=vl.example.com&fp=chrome&pbk=pub&sid=ab&type=tcp&flow=xtls-rprx-vision#东京")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 2 || got.Nodes[0].Protocol != ProtocolVMess || got.Nodes[0].Network != "ws" || !got.Nodes[0].TLS {
		t.Fatalf("vmess %+v", got.Nodes[0])
	}
	if got.Nodes[1].Name != "东京" || got.Nodes[1].RealityPublicKey != "pub" || got.Nodes[1].Flow != "xtls-rprx-vision" {
		t.Fatalf("vless %+v", got.Nodes[1])
	}

	got, err = Parse("trojan://secret@tr.example.com:443?sni=tr.example.com#tr")
	if err != nil || got.Nodes[0].Protocol != ProtocolTrojan || got.Nodes[0].Password != "secret" || got.Nodes[0].SNI != "tr.example.com" {
		t.Fatalf("%v %+v", err, got)
	}

	got, err = Parse("hy2://pw@hy.example.com:443?sni=hy.example.com#h")
	if err != nil || got.Nodes[0].Protocol != ProtocolHysteria2 || !got.Nodes[0].TLS {
		t.Fatalf("%v %+v", err, got)
	}

	clash := "proxies:\n  - name: ss1\n    type: ss\n    server: 9.9.9.9\n    port: 8388\n    cipher: aes-256-gcm\n    password: pass\n  - name: bad\n    type: ssr\n    server: 1.1.1.1\n    port: 1\n"
	got, err = Parse(clash)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 1 || got.Skipped != 1 || got.Nodes[0].Name != "ss1" {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got.SkipReason, "不支持的协议") {
		t.Fatal(got.SkipReason)
	}

	wgClash := "proxies:\n  - name: wg1\n    type: wireguard\n    server: wg.example.com\n    port: 51820\n    ip: 10.8.0.2\n    private-key: " + priv + "\n    public-key: " + pub + "\n    allowed-ips: ['0.0.0.0/0']\n    persistent-keepalive: 25\n"
	got, err = Parse(wgClash)
	if err != nil {
		t.Fatal(err)
	}
	if got.Nodes[0].Protocol != ProtocolWireGuard || got.Nodes[0].WG.Peers[0].Address != "wg.example.com" || got.Nodes[0].WG.Address[0] != "10.8.0.2/32" {
		t.Fatalf("%+v", got.Nodes[0].WG)
	}

	sb := map[string]any{
		"outbounds": []any{
			map[string]any{"type": "direct", "tag": "direct"},
			map[string]any{"type": "vmess", "tag": "hk", "server": "vm.example.com", "server_port": 443, "uuid": uuid, "security": "auto"},
		},
	}
	body, _ := json.Marshal(sb)
	got, err = Parse(string(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Nodes) != 1 || got.Nodes[0].Name != "hk" || got.Nodes[0].Protocol != ProtocolVMess {
		t.Fatalf("%+v", got.Nodes)
	}

	enc := base64.StdEncoding.EncodeToString([]byte(ss + "\n" + "trojan://pw@tr.example.com:8443#b"))
	got, err = Parse(enc)
	if err != nil || len(got.Nodes) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestParseKeepsWireGuardPhase1(t *testing.T) {
	conf := "[Interface]\nPrivateKey = " + priv + "\nAddress = 10.8.0.2/24\nDNS = 1.1.1.1\n\n[Peer]\nPublicKey = " + pub + "\nEndpoint = hk.example.com:51820\nAllowedIPs = 0.0.0.0/0\nPersistentKeepalive = 25\n"
	body := "# 香港 01\n" + conf
	got, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if got.Nodes[0].Name != "香港 01" || got.Nodes[0].Endpoint() != "hk.example.com:51820" {
		t.Fatalf("%+v", got.Nodes[0])
	}
	cfg, err := got.Nodes[0].WireGuardConfig()
	if err != nil || cfg.PrimaryPeer().Endpoint != "hk.example.com:51820" {
		t.Fatal(err)
	}
}

func TestGenerateSingBox(t *testing.T) {
	conf := "[Interface]\nPrivateKey = " + priv + "\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = " + pub + "\nEndpoint = 10.1.2.3:51820\nAllowedIPs = 10.8.0.0/24\n"
	parsed, err := Parse(conf)
	if err != nil {
		t.Fatal(err)
	}
	text, err := Generate(parsed.Nodes[0], "split")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	endpoints := doc["endpoints"].([]any)
	ep := endpoints[0].(map[string]any)
	if ep["type"] != "wireguard" {
		t.Fatalf("endpoint %#v", ep["type"])
	}
	for _, item := range doc["outbounds"].([]any) {
		if item.(map[string]any)["type"] == "wireguard" {
			t.Fatal("wireguard must be an endpoint, not an outbound")
		}
	}
	route := doc["route"].(map[string]any)
	if route["final"] != "direct" {
		t.Fatalf("split final %v", route["final"])
	}

	global, err := Generate(parsed.Nodes[0], "global")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(global, "0.0.0.0/0") || strings.Contains(global, `"type": "wireguard"`) == false {
		t.Fatal(global)
	}
	if err := json.Unmarshal([]byte(global), &doc); err != nil {
		t.Fatal(err)
	}
	peer := doc["endpoints"].([]any)[0].(map[string]any)["peers"].([]any)[0].(map[string]any)
	allowed := peer["allowed_ips"].([]any)
	if allowed[0] != "0.0.0.0/0" {
		t.Fatal(allowed)
	}

	ss, err := Parse("ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#hk")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := Generate(ss.Nodes[0], "split")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(proxy, `"type": "shadowsocks"`) || !strings.Contains(proxy, "10.0.0.0/8") {
		t.Fatal(proxy)
	}
	if _, err := Generate(&Node{Name: "x", Protocol: "ssr"}, "split"); err == nil || !strings.Contains(err.Error(), "不支持的协议") {
		t.Fatal(err)
	}
	if _, err := Generate(&Node{}, "split"); err == nil {
		t.Fatal("empty node")
	}
}

func TestGenerateErrorPaths(t *testing.T) {
	if _, err := GenerateGroup(nil, "", "split"); err == nil || !strings.Contains(err.Error(), "没有可连接的节点") {
		t.Fatal(err)
	}
	if _, err := GenerateGroup([]*Node{nil}, "甲", "global"); err == nil || !strings.Contains(err.Error(), "没有可连接的节点") {
		t.Fatal(err)
	}
	secret := "secret-value-should-not-leak"
	_, err := Generate(&Node{Name: "坏", Protocol: "ssr", Password: secret}, "split")
	if err == nil || !strings.Contains(err.Error(), "不支持的协议") || strings.Contains(err.Error(), secret) {
		t.Fatal(err)
	}
	_, err = Generate(&Node{Name: "空协议", Password: secret}, "split")
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal(err)
	}
	wg := &Node{Name: "wg", Protocol: ProtocolWireGuard, WG: &WGNode{PrivateKey: "not-a-key"}}
	_, err = Generate(wg, "global")
	if err == nil || strings.Contains(err.Error(), "not-a-key") {
		t.Fatal(err)
	}
}

func TestPickAndGroup(t *testing.T) {
	list := []config.ProfileMeta{
		{ID: "a", LatencyMs: 40},
		{ID: "b", LatencyMs: 12},
		{ID: "c"},
	}
	if got := Pick(list, "c", "a"); got != "b" {
		t.Fatalf("latency pick %s", got)
	}
	if got := Pick([]config.ProfileMeta{{ID: "a"}, {ID: "b"}}, "b", "a"); got != "b" {
		t.Fatalf("default pick %s", got)
	}
	if got := Pick([]config.ProfileMeta{{ID: "a"}, {ID: "b"}}, "", "a"); got != "a" {
		t.Fatalf("selected pick %s", got)
	}
	if got := Pick(nil, "", ""); got != "" {
		t.Fatal(got)
	}

	a, _ := Parse("ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#甲")
	b, _ := Parse("trojan://pw@tr.example.com:443#乙")
	text, err := GenerateGroup([]*Node{a.Nodes[0], b.Nodes[0]}, "乙", "global")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"type": "selector"`) || !strings.Contains(text, `"default":`) {
		t.Fatal(text)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	selector := doc["outbounds"].([]any)[0].(map[string]any)
	if selector["default"] == "" {
		t.Fatal(selector)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	parsed, err := Parse("trojan://pw@tr.example.com:443?sni=tr.example.com#节点甲")
	if err != nil {
		t.Fatal(err)
	}
	id, err := Save("", parsed.Nodes[0])
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Protocol != ProtocolTrojan || loaded.Server != "tr.example.com" || loaded.Password != "pw" {
		t.Fatalf("%+v", loaded)
	}
	wgText := "[Interface]\nPrivateKey = " + priv + "\nAddress = 10.8.0.2/32\n\n[Peer]\nPublicKey = " + pub + "\nEndpoint = 10.9.9.9:51820\nAllowedIPs = 0.0.0.0/0\n"
	wg, err := Parse(wgText)
	if err != nil {
		t.Fatal(err)
	}
	id, err = Save("", wg.Nodes[0])
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.LoadNamedProfile(id)
	if err != nil || cfg.PrimaryPeer().Endpoint != "10.9.9.9:51820" {
		t.Fatal(err)
	}
}
