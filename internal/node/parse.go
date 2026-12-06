package node

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/crypto"
	"gopkg.in/yaml.v3"
)

// Parse reads a subscription or pasted share locally.
//
// Supported:
//   - Phase 1 WireGuard: wg-quick, multi-document lists, Base64, vpn://, wireguard://, wg://
//   - Clash YAML proxies: ss, vmess, vless, trojan, hysteria2, wireguard, socks5
//   - sing-box JSON outbounds and wireguard endpoints
//   - URI lines: vmess, vless, trojan, ss, hysteria2, hy2, socks, socks5, wireguard
//
// Unsupported protocols and transports return a Chinese error. The body is not uploaded.
func Parse(raw string) (*Subscription, error) {
	text, err := normalize(raw)
	if err != nil {
		return nil, fmt.Errorf("%s", adviseParse(err.Error()))
	}
	switch {
	case isClash(text):
		sub, err := parseClash(text)
		return sub, withFormat("Clash YAML", err)
	case isJSON(text):
		sub, err := parseJSON(text)
		return sub, withFormat("sing-box JSON", err)
	case hasInterface(text):
		sub, err := fromWGSubscription(text)
		return sub, withFormat("WireGuard（wg-quick）", err)
	default:
		sub, err := parseLines(text)
		return sub, withFormat("分享链接", err)
	}
}

func withFormat(format string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if !strings.Contains(msg, "已尝试解析") {
		msg = fmt.Sprintf("已尝试解析 %s：%s", format, msg)
	}
	return fmt.Errorf("%s", adviseParse(msg))
}

// adviseParse adds a short next step. It keeps the format name and the missing field.
func adviseParse(msg string) string {
	switch {
	case strings.Contains(msg, "请补上标出的字段"), strings.Contains(msg, "请改用 vmess"):
		return msg
	case strings.Contains(msg, "缺少字段"):
		return msg + "。请补上标出的字段后重新导入；如果来自订阅，也可以刷新订阅后再试。"
	case strings.Contains(msg, "不支持"):
		return msg + "。请改用 vmess、vless、trojan、ss、hysteria2、socks 或 wireguard，或从订阅里去掉这一条。"
	case strings.Contains(msg, "订阅内容为空"):
		return msg + "。请确认链接返回的是配置正文，而不是空白页。"
	default:
		return msg
	}
}

func normalize(raw string) (string, error) {
	text := strings.TrimSpace(strings.TrimPrefix(raw, "\uFEFF"))
	if text == "" {
		return "", fmt.Errorf("订阅内容为空")
	}
	if len(text) > maxBytes {
		return "", fmt.Errorf("订阅内容过大（超过 1MB）")
	}
	if htmlLike(text) {
		return "", fmt.Errorf("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。")
	}
	if decoded, ok := unwrapOuterBase64(text); ok {
		if len(decoded) > maxBytes {
			return "", fmt.Errorf("订阅内容过大（超过 1MB）")
		}
		text = strings.TrimSpace(decoded)
		if text == "" {
			return "", fmt.Errorf("订阅内容为空")
		}
		if htmlLike(text) {
			return "", fmt.Errorf("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。")
		}
	}
	return text, nil
}

func fromWGSubscription(text string) (*Subscription, error) {
	sub, err := config.ParseSubscription(text)
	if err != nil {
		return nil, err
	}
	out := &Subscription{Skipped: sub.Skipped, SkipReason: sub.SkipReason}
	for _, item := range sub.Nodes {
		n, err := FromConfig(item.Config)
		if err != nil {
			out.Skipped++
			if out.SkipReason == "" {
				out.SkipReason = err.Error()
			}
			continue
		}
		if strings.TrimSpace(item.Name) != "" {
			n.Name = item.Name
		}
		out.Nodes = append(out.Nodes, n)
	}
	if len(out.Nodes) == 0 {
		reason := out.SkipReason
		if reason == "" {
			reason = "未找到有效的 WireGuard 配置"
		}
		return nil, fmt.Errorf("无法解析订阅：%s", reason)
	}
	return out, nil
}

func parseLines(text string) (*Subscription, error) {
	lines := contentLines(text)
	if len(lines) == 0 {
		return nil, fmt.Errorf("订阅内容为空")
	}
	if len(lines) > maxNodes {
		return nil, fmt.Errorf("订阅节点过多（超过 128 个）")
	}
	out := &Subscription{}
	for i, line := range lines {
		n, err := parseShare(line, i+1)
		if err != nil {
			out.Skipped++
			if out.SkipReason == "" {
				out.SkipReason = withFormat(shareFormat(line), err).Error()
			}
			continue
		}
		out.Nodes = append(out.Nodes, n)
	}
	if len(out.Nodes) == 0 {
		reason := out.SkipReason
		if reason == "" {
			reason = "未找到可用节点"
		}
		if strings.Contains(reason, "无法解析") || strings.Contains(reason, "不支持") || strings.Contains(reason, "缺少") {
			return nil, fmt.Errorf("%s", reason)
		}
		return nil, fmt.Errorf("无法解析订阅：%s", reason)
	}
	return out, nil
}

func shareFormat(line string) string {
	lower := strings.ToLower(strings.TrimSpace(line))
	switch {
	case strings.HasPrefix(lower, "vmess://"):
		return "vmess://"
	case strings.HasPrefix(lower, "vless://"):
		return "vless://"
	case strings.HasPrefix(lower, "trojan://"):
		return "trojan://"
	case strings.HasPrefix(lower, "ss://"):
		return "ss://"
	case strings.HasPrefix(lower, "hysteria2://"), strings.HasPrefix(lower, "hy2://"):
		return "hysteria2://"
	case strings.HasPrefix(lower, "socks5://"), strings.HasPrefix(lower, "socks://"):
		return "socks://"
	case strings.HasPrefix(lower, "ssr://"):
		return "ssr://"
	case strings.HasPrefix(lower, "snell://"):
		return "snell://"
	case strings.HasPrefix(lower, "tuic://"):
		return "tuic://"
	case strings.HasPrefix(lower, "hysteria://"):
		return "hysteria://"
	case strings.HasPrefix(lower, "wireguard://"), strings.HasPrefix(lower, "wg://"):
		return "wireguard://"
	default:
		return "分享链接"
	}
}

func parseShare(line string, index int) (*Node, error) {
	line = strings.TrimSpace(line)
	lower := strings.ToLower(line)
	switch {
	case strings.HasPrefix(lower, "vpn://"):
		return parseShare(strings.TrimSpace(line[len("vpn://"):]), index)
	case strings.HasPrefix(lower, "wireguard://"), strings.HasPrefix(lower, "wg://"):
		return parseWGShare(line)
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMess(line)
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESS(line)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojan(line)
	case strings.HasPrefix(lower, "ss://"):
		return parseSS(line)
	case strings.HasPrefix(lower, "hysteria2://"), strings.HasPrefix(lower, "hy2://"):
		return parseHysteria2(line)
	case strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks5://"):
		return parseSOCKS(line)
	case strings.HasPrefix(lower, "ssr://"), strings.HasPrefix(lower, "snell://"), strings.HasPrefix(lower, "tuic://"), strings.HasPrefix(lower, "hysteria://"):
		scheme := strings.SplitN(lower, "://", 2)[0]
		return nil, fmt.Errorf("不支持的协议：%s", scheme)
	}
	if hasInterface(line) {
		return parseWGShare(line)
	}
	decoded, err := decodeBase64(strings.Join(strings.Fields(line), ""))
	if err != nil {
		return nil, fmt.Errorf("无法解析：请提供 WireGuard、Clash、sing-box，或 vmess/vless/trojan/ss 链接")
	}
	decoded = strings.TrimSpace(decoded)
	if decoded == "" {
		return nil, fmt.Errorf("无法解析：请提供 WireGuard、Clash、sing-box，或 vmess/vless/trojan/ss 链接")
	}
	return parseShare(decoded, index)
}

func parseWGShare(line string) (*Node, error) {
	sub, err := config.ParseSubscription(line)
	if err != nil {
		return nil, err
	}
	if len(sub.Nodes) == 0 || sub.Nodes[0].Config == nil {
		return nil, fmt.Errorf("无法解析 WireGuard 分享链接")
	}
	n, err := FromConfig(sub.Nodes[0].Config)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sub.Nodes[0].Name) != "" {
		n.Name = sub.Nodes[0].Name
	}
	return n, nil
}

func parseClash(text string) (*Subscription, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("订阅 YAML 无效")
	}
	if len(doc.Proxies) == 0 {
		return nil, fmt.Errorf("订阅里没有可用节点")
	}
	if len(doc.Proxies) > maxNodes {
		return nil, fmt.Errorf("订阅节点过多（超过 128 个）")
	}
	out := &Subscription{}
	for i, item := range doc.Proxies {
		n, err := clashProxy(item, i+1)
		if err != nil {
			out.Skipped++
			if out.SkipReason == "" {
				out.SkipReason = withFormat("Clash YAML", err).Error()
			}
			continue
		}
		out.Nodes = append(out.Nodes, n)
	}
	if len(out.Nodes) == 0 {
		reason := out.SkipReason
		if reason == "" {
			reason = "订阅里没有可用节点"
		}
		return nil, fmt.Errorf("%s", reason)
	}
	return out, nil
}

func clashProxy(item map[string]any, index int) (*Node, error) {
	name := str(item, "name")
	if name == "" {
		name = fmt.Sprintf("节点 %d", index)
	}
	kind := strings.ToLower(str(item, "type"))
	switch kind {
	case "ss", "shadowsocks":
		n := &Node{Name: name, Protocol: ProtocolShadowsocks, Server: str(item, "server"), Port: integer(item, "port"), Method: str(item, "cipher", "method"), Password: str(item, "password")}
		if plugin := str(item, "plugin"); plugin != "" {
			return nil, fmt.Errorf("节点「%s」的字段 plugin 暂不支持", name)
		}
		return checked(n)
	case "vmess":
		n := baseClash(name, ProtocolVMess, item)
		n.UUID = str(item, "uuid")
		n.AlterID = integer(item, "alterId", "alter_id")
		n.Security = str(item, "cipher", "security")
		if n.Security == "" {
			n.Security = "auto"
		}
		return checked(n)
	case "vless":
		n := baseClash(name, ProtocolVLESS, item)
		n.UUID = str(item, "uuid")
		n.Flow = str(item, "flow")
		applyReality(n, item)
		return checked(n)
	case "trojan":
		n := baseClash(name, ProtocolTrojan, item)
		n.Password = str(item, "password")
		n.TLS = true
		if n.SNI == "" {
			n.SNI = str(item, "sni")
		}
		return checked(n)
	case "hysteria2", "hy2":
		n := &Node{Name: name, Protocol: ProtocolHysteria2, Server: str(item, "server"), Port: integer(item, "port"), Password: str(item, "password"), SNI: str(item, "sni"), TLS: true, Insecure: boolish(item, "skip-cert-verify")}
		if n.Password == "" {
			n.Password = str(item, "auth")
		}
		if obfs := str(item, "obfs"); obfs != "" {
			n.Obfs = obfs
			n.ObfsPassword = str(item, "obfs-password")
		}
		return checked(n)
	case "socks5", "socks":
		n := &Node{Name: name, Protocol: ProtocolSOCKS, Server: str(item, "server"), Port: integer(item, "port"), Username: str(item, "username"), Password: str(item, "password")}
		return checked(n)
	case "wireguard":
		return clashWireGuard(name, item)
	case "ssr", "snell", "tuic", "hysteria":
		return nil, fmt.Errorf("不支持的协议：%s", kind)
	case "":
		return nil, fmt.Errorf("节点「%s」缺少字段：type", name)
	default:
		return nil, fmt.Errorf("不支持的协议：%s", kind)
	}
}

func baseClash(name string, protocol Protocol, item map[string]any) *Node {
	n := &Node{
		Name:     name,
		Protocol: protocol,
		Server:   str(item, "server"),
		Port:     integer(item, "port"),
		Network:  str(item, "network"),
		SNI:      str(item, "servername", "sni"),
		TLS:      boolish(item, "tls"),
		Insecure: boolish(item, "skip-cert-verify"),
	}
	if n.Network == "" {
		n.Network = "tcp"
	}
	if ws, ok := item["ws-opts"].(map[string]any); ok {
		n.Path = str(ws, "path")
		if headers, ok := ws["headers"].(map[string]any); ok {
			n.Host = str(headers, "Host", "host")
		}
	}
	if n.Path == "" {
		n.Path = str(item, "ws-path", "path")
	}
	if n.Host == "" {
		n.Host = str(item, "host")
	}
	return n
}

func applyReality(n *Node, item map[string]any) {
	n.Fingerprint = str(item, "client-fingerprint")
	if reality, ok := item["reality-opts"].(map[string]any); ok {
		n.RealityPublicKey = str(reality, "public-key", "public_key")
		n.RealityShortID = str(reality, "short-id", "short_id")
		n.TLS = true
	}
}

func clashWireGuard(name string, item map[string]any) (*Node, error) {
	ip := str(item, "ip", "ipv4", "address", "local_address")
	if ip == "" {
		return nil, fmt.Errorf("节点「%s」缺少字段：address", name)
	}
	if ipv6 := str(item, "ipv6"); ipv6 != "" {
		ip = ip // v4 is enough for the local address; ipv6 is appended below
	}
	allowed := strList(item, "allowed-ips", "allowed_ips")
	if len(allowed) == 0 {
		allowed = []string{"0.0.0.0/0"}
	}
	n := &Node{
		Name:     name,
		Protocol: ProtocolWireGuard,
		WG: &WGNode{
			PrivateKey: str(item, "private-key", "private_key"),
			Address:    []string{ensurePrefix(ip)},
			MTU:        integer(item, "mtu"),
			Peers: []WGPeer{{
				PublicKey:  str(item, "public-key", "public_key", "peer-public-key"),
				Address:    str(item, "server"),
				Port:       integer(item, "port"),
				AllowedIPs: allowed,
				Keepalive:  integer(item, "persistent-keepalive", "keepalive"),
			}},
		},
	}
	if ipv6 := str(item, "ipv6"); ipv6 != "" {
		n.WG.Address = append(n.WG.Address, ensurePrefix(ipv6))
	}
	return checked(n)
}

func parseJSON(text string) (*Subscription, error) {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("订阅 JSON 无效")
	}
	switch doc := raw.(type) {
	case []any:
		return objectsToNodes(doc)
	case map[string]any:
		if _, ok := doc["outbounds"]; ok || hasKey(doc, "endpoints") {
			return singBoxDocument(doc)
		}
		if proto, _ := doc["protocol"].(string); proto != "" {
			n, err := nodeFromMap(doc)
			if err != nil {
				return nil, err
			}
			return &Subscription{Nodes: []*Node{n}}, nil
		}
		if looksLikeWGJSON(doc) {
			enc := base64.StdEncoding.EncodeToString([]byte(text))
			return fromWGSubscription("wg://" + enc)
		}
		return nil, fmt.Errorf("sing-box 配置无效：没有 outbounds 或 endpoints")
	default:
		return nil, fmt.Errorf("订阅 JSON 无效")
	}
}

func singBoxDocument(doc map[string]any) (*Subscription, error) {
	var items []any
	if eps, ok := doc["endpoints"].([]any); ok {
		items = append(items, eps...)
	}
	if outs, ok := doc["outbounds"].([]any); ok {
		items = append(items, outs...)
	}
	return objectsToNodes(items)
}

func objectsToNodes(items []any) (*Subscription, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("订阅里没有可用节点")
	}
	if len(items) > maxNodes {
		return nil, fmt.Errorf("订阅节点过多（超过 128 个）")
	}
	out := &Subscription{}
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			out.Skipped++
			if out.SkipReason == "" {
				out.SkipReason = "订阅 JSON 无效"
			}
			continue
		}
		n, err := singBoxObject(obj, i+1)
		if err != nil {
			out.Skipped++
			if out.SkipReason == "" {
				out.SkipReason = withFormat("sing-box JSON", err).Error()
			}
			continue
		}
		if n == nil {
			continue
		}
		out.Nodes = append(out.Nodes, n)
	}
	if len(out.Nodes) == 0 {
		reason := out.SkipReason
		if reason == "" {
			reason = "订阅里没有可用节点"
		}
		return nil, fmt.Errorf("%s", reason)
	}
	return out, nil
}

func singBoxObject(obj map[string]any, index int) (*Node, error) {
	kind := strings.ToLower(str(obj, "type"))
	switch kind {
	case "", "direct", "block", "dns", "selector", "urltest":
		return nil, nil
	case "wireguard":
		return singBoxWireGuard(obj, index)
	case "vmess", "vless", "trojan", "shadowsocks", "hysteria2", "socks":
		n, err := proxyFromSingBox(obj, index)
		if err != nil {
			return nil, err
		}
		return checked(n)
	default:
		return nil, fmt.Errorf("不支持的协议：%s", kind)
	}
}

func proxyFromSingBox(obj map[string]any, index int) (*Node, error) {
	kind := strings.ToLower(str(obj, "type"))
	name := str(obj, "tag")
	if name == "" {
		name = fmt.Sprintf("节点 %d", index)
	}
	protocol := Protocol(kind)
	if kind == "shadowsocks" {
		protocol = ProtocolShadowsocks
	}
	n := &Node{
		Name:     name,
		Protocol: protocol,
		Server:   str(obj, "server"),
		Port:     integer(obj, "server_port", "port"),
		Password: str(obj, "password"),
		Method:   str(obj, "method"),
		UUID:     str(obj, "uuid"),
		AlterID:  integer(obj, "alter_id"),
		Security: str(obj, "security"),
		Username: str(obj, "username"),
		Flow:     str(obj, "flow"),
	}
	if tls, ok := obj["tls"].(map[string]any); ok && boolish(tls, "enabled") {
		n.TLS = true
		n.SNI = str(tls, "server_name")
		n.Insecure = boolish(tls, "insecure")
		if utls, ok := tls["utls"].(map[string]any); ok {
			n.Fingerprint = str(utls, "fingerprint")
		}
		if reality, ok := tls["reality"].(map[string]any); ok && boolish(reality, "enabled") {
			n.RealityPublicKey = str(reality, "public_key")
			n.RealityShortID = str(reality, "short_id")
		}
	}
	if transport, ok := obj["transport"].(map[string]any); ok {
		n.Network = str(transport, "type")
		n.Path = str(transport, "path")
		if headers, ok := transport["headers"].(map[string]any); ok {
			n.Host = str(headers, "Host", "host")
		}
	}
	if n.Network == "" {
		n.Network = "tcp"
	}
	if obfs, ok := obj["obfs"].(map[string]any); ok {
		n.Obfs = str(obfs, "type")
		n.ObfsPassword = str(obfs, "password")
	}
	return n, nil
}

func singBoxWireGuard(obj map[string]any, index int) (*Node, error) {
	name := str(obj, "tag")
	if name == "" {
		name = fmt.Sprintf("节点 %d", index)
	}
	peersRaw, _ := obj["peers"].([]any)
	if len(peersRaw) == 0 {
		if key := str(obj, "private_key"); key != "" {
			if _, err := crypto.ParseKey(key); err != nil {
				return nil, fmt.Errorf("sing-box 配置无效：WireGuard 密钥无效（private_key）")
			}
		}
		return nil, fmt.Errorf("节点「%s」缺少字段：peers", name)
	}
	var peers []WGPeer
	for _, item := range peersRaw {
		p, ok := item.(map[string]any)
		if !ok {
			continue
		}
		peers = append(peers, WGPeer{
			PublicKey:    str(p, "public_key"),
			PresharedKey: str(p, "pre_shared_key"),
			Address:      str(p, "address", "server"),
			Port:         integer(p, "port", "server_port"),
			AllowedIPs:   strList(p, "allowed_ips"),
			Keepalive:    integer(p, "persistent_keepalive_interval"),
		})
	}
	n := &Node{
		Name:     name,
		Protocol: ProtocolWireGuard,
		WG: &WGNode{
			PrivateKey: str(obj, "private_key"),
			Address:    strList(obj, "address", "local_address"),
			ListenPort: integer(obj, "listen_port"),
			MTU:        integer(obj, "mtu"),
			Peers:      peers,
		},
	}
	if err := n.Validate(); err != nil {
		if strings.Contains(err.Error(), "密钥") {
			return nil, fmt.Errorf("sing-box 配置无效：%s", err.Error())
		}
		return nil, err
	}
	return n, nil
}

func nodeFromMap(doc map[string]any) (*Node, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("订阅 JSON 无效")
	}
	var n Node
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, fmt.Errorf("订阅 JSON 无效")
	}
	return checked(&n)
}

func checked(n *Node) (*Node, error) {
	if err := n.Validate(); err != nil {
		return nil, err
	}
	return n, nil
}

func parseVMess(line string) (*Node, error) {
	payload, name := splitFragment(line[len("vmess://"):])
	decoded, err := decodeBase64(strings.Join(strings.Fields(payload), ""))
	if err != nil {
		return nil, fmt.Errorf("vmess 链接的 JSON 无效（需要 Base64 JSON，字段 add、port、id）")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(decoded), &doc); err != nil {
		return nil, fmt.Errorf("vmess 链接的 JSON 无效（需要字段 add、port、id）")
	}
	if name == "" {
		name = str(doc, "ps", "remarks")
	}
	if name == "" {
		name = "vmess"
	}
	port := integer(doc, "port")
	n := &Node{
		Name:     name,
		Protocol: ProtocolVMess,
		Server:   str(doc, "add"),
		Port:     port,
		UUID:     str(doc, "id"),
		AlterID:  integer(doc, "aid"),
		Security: str(doc, "scy"),
		Network:  str(doc, "net"),
		Path:     str(doc, "path"),
		Host:     str(doc, "host"),
		SNI:      str(doc, "sni"),
		TLS:      strings.EqualFold(str(doc, "tls"), "tls"),
	}
	if n.Security == "" {
		n.Security = "auto"
	}
	if n.Network == "" {
		n.Network = "tcp"
	}
	if n.SNI == "" && n.TLS {
		n.SNI = n.Host
	}
	return checked(n)
}

func parseVLESS(line string) (*Node, error) {
	user, host, port, query, name, err := splitUserURI(strings.TrimPrefix(line, "vless://"), "vless://")
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "vless"
	}
	enc := query.Get("encryption")
	if enc != "" && !strings.EqualFold(enc, "none") {
		return nil, fmt.Errorf("节点「%s」的加密方式 %s 暂不支持", name, enc)
	}
	n := &Node{
		Name: name, Protocol: ProtocolVLESS, Server: host, Port: port, UUID: user,
		Network: query.Get("type"), Flow: query.Get("flow"), SNI: firstNonEmpty(query.Get("sni"), query.Get("servername")),
		Path: query.Get("path"), Host: query.Get("host"), Fingerprint: query.Get("fp"),
		TLS:              strings.EqualFold(query.Get("security"), "tls") || strings.EqualFold(query.Get("security"), "reality"),
		RealityPublicKey: query.Get("pbk"), RealityShortID: query.Get("sid"),
		Insecure: query.Get("allowInsecure") == "1" || strings.EqualFold(query.Get("insecure"), "1"),
	}
	if n.Network == "" {
		n.Network = "tcp"
	}
	return checked(n)
}

func parseTrojan(line string) (*Node, error) {
	user, host, port, query, name, err := splitUserURI(strings.TrimPrefix(line, "trojan://"), "trojan://")
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "trojan"
	}
	n := &Node{
		Name: name, Protocol: ProtocolTrojan, Server: host, Port: port, Password: user, TLS: true,
		Network: query.Get("type"), SNI: firstNonEmpty(query.Get("sni"), query.Get("peer")),
		Path: query.Get("path"), Host: query.Get("host"),
		Insecure: query.Get("allowInsecure") == "1",
	}
	if n.Network == "" {
		n.Network = "tcp"
	}
	return checked(n)
}

func parseSS(line string) (*Node, error) {
	rest, name := splitFragment(line[len("ss://"):])
	if name == "" {
		name = "shadowsocks"
	}
	method, password, host, port, err := decodeSS(rest)
	if err != nil {
		return nil, err
	}
	n := &Node{Name: name, Protocol: ProtocolShadowsocks, Server: host, Port: port, Method: method, Password: password}
	return checked(n)
}

func decodeSS(rest string) (method, password, host string, port int, err error) {
	if at := strings.LastIndex(rest, "@"); at > 0 {
		user := rest[:at]
		hostport := rest[at+1:]
		decoded, decErr := decodeBase64(user)
		if decErr != nil {
			decoded, decErr = url.PathUnescape(user)
			if decErr != nil {
				return "", "", "", 0, fmt.Errorf("Shadowsocks（ss://）链接无效：用户信息需要是 method:password")
			}
		}
		method, password, ok := strings.Cut(decoded, ":")
		if !ok || method == "" || password == "" {
			return "", "", "", 0, fmt.Errorf("Shadowsocks（ss://）链接缺少字段：method 或 password")
		}
		host, port, err = splitEndpoint(hostport)
		if err != nil {
			return "", "", "", 0, fmt.Errorf("节点「shadowsocks」缺少字段：server")
		}
		return method, password, host, port, nil
	}
	decoded, decErr := decodeBase64(rest)
	if decErr != nil {
		return "", "", "", 0, fmt.Errorf("Shadowsocks（ss://）链接无效：整段需要是 Base64 的 method:password@host:port")
	}
	method, rest2, ok := strings.Cut(decoded, ":")
	if !ok {
		return "", "", "", 0, fmt.Errorf("Shadowsocks（ss://）链接缺少字段：method")
	}
	password, hostport, ok := strings.Cut(rest2, "@")
	if !ok {
		return "", "", "", 0, fmt.Errorf("Shadowsocks（ss://）链接缺少字段：server（需要 method:password@host:port）")
	}
	host, port, err = splitEndpoint(hostport)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("节点「shadowsocks」缺少字段：server")
	}
	return method, password, host, port, nil
}

func parseHysteria2(line string) (*Node, error) {
	rest := line
	lower := strings.ToLower(line)
	switch {
	case strings.HasPrefix(lower, "hysteria2://"):
		rest = line[len("hysteria2://"):]
	case strings.HasPrefix(lower, "hy2://"):
		rest = line[len("hy2://"):]
	}
	user, host, port, query, name, err := splitUserURI(rest, "hysteria2://")
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "hysteria2"
	}
	n := &Node{
		Name: name, Protocol: ProtocolHysteria2, Server: host, Port: port, Password: user, TLS: true,
		SNI: query.Get("sni"), Insecure: query.Get("insecure") == "1",
	}
	if obfs := query.Get("obfs"); obfs != "" {
		n.Obfs = obfs
		n.ObfsPassword = query.Get("obfs-password")
	}
	return checked(n)
}

func parseSOCKS(line string) (*Node, error) {
	rest := line
	lower := strings.ToLower(line)
	switch {
	case strings.HasPrefix(lower, "socks5://"):
		rest = line[len("socks5://"):]
	case strings.HasPrefix(lower, "socks://"):
		rest = line[len("socks://"):]
	}
	user, host, port, _, name, err := splitUserURI(rest, "socks://")
	if err != nil {
		// allow host:port without userinfo
		bare, fragment := splitFragment(rest)
		host, port, err = splitEndpoint(bare)
		if err != nil {
			return nil, fmt.Errorf("节点「socks」缺少字段：server")
		}
		if fragment == "" {
			fragment = "socks"
		}
		return checked(&Node{Name: fragment, Protocol: ProtocolSOCKS, Server: host, Port: port})
	}
	if name == "" {
		name = "socks"
	}
	username, password, _ := strings.Cut(user, ":")
	return checked(&Node{Name: name, Protocol: ProtocolSOCKS, Server: host, Port: port, Username: username, Password: password})
}

func splitUserURI(rest, what string) (user, host string, port int, query url.Values, name string, err error) {
	rest, name = splitFragment(rest)
	q := ""
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		q = rest[i+1:]
		rest = rest[:i]
	}
	query, err = url.ParseQuery(q)
	if err != nil {
		err = fmt.Errorf("无法解析分享链接")
		return
	}
	at := strings.LastIndex(rest, "@")
	if at <= 0 || at == len(rest)-1 {
		err = fmt.Errorf("无法解析分享链接")
		return
	}
	user, err = url.PathUnescape(rest[:at])
	if err != nil || strings.TrimSpace(user) == "" {
		err = fmt.Errorf("无法解析分享链接")
		return
	}
	hostport, uerr := url.PathUnescape(rest[at+1:])
	if uerr != nil {
		err = fmt.Errorf("无法解析分享链接")
		return
	}
	host, port, err = splitEndpoint(hostport)
	if err != nil {
		err = fmt.Errorf("节点缺少字段：server")
		return
	}
	name, _ = url.PathUnescape(name)
	_ = what
	return
}

func splitFragment(s string) (string, string) {
	if i := strings.LastIndex(s, "#"); i >= 0 {
		name, _ := url.PathUnescape(s[i+1:])
		return s[:i], strings.TrimSpace(name)
	}
	return s, ""
}

func isClash(text string) bool {
	low := strings.ToLower(text)
	return strings.HasPrefix(low, "proxies:") || strings.Contains(low, "\nproxies:")
}

func isJSON(text string) bool {
	trim := strings.TrimSpace(text)
	if strings.HasPrefix(trim, "{") {
		return true
	}
	if !strings.HasPrefix(trim, "[") || hasInterface(trim) {
		return false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(trim, "["))
	return strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, "\"") || rest == "" || strings.HasPrefix(rest, "]")
}

func hasInterface(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "[Interface]") {
			return true
		}
	}
	return false
}

func htmlLike(text string) bool {
	low := strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html") || strings.HasPrefix(low, "<head")
}

func unwrapOuterBase64(text string) (string, bool) {
	if strings.Contains(text, "[") || strings.Contains(text, "://") || strings.Contains(strings.ToLower(text), "proxies:") {
		return "", false
	}
	compact := strings.Join(strings.Fields(text), "")
	if len(compact) < 16 || !base64Like(compact) {
		return "", false
	}
	decoded, err := decodeBase64(compact)
	if err != nil {
		return "", false
	}
	decoded = strings.TrimSpace(decoded)
	if decoded == "" || strings.ContainsRune(decoded, 0) {
		return "", false
	}
	low := strings.ToLower(decoded)
	if strings.Contains(low, "[interface]") || strings.Contains(decoded, "://") || strings.Contains(low, "proxies:") || strings.HasPrefix(decoded, "{") || strings.HasPrefix(decoded, "[") {
		return decoded, true
	}
	return "", false
}

func base64Like(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '+' || r == '/' || r == '=' || r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

func decodeBase64(s string) (string, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	switch len(s) % 4 {
	case 2:
		s += "=="
	case 3:
		s += "="
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func contentLines(text string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func looksLikeWGJSON(doc map[string]any) bool {
	_, a := doc["private_key"]
	_, b := doc["privateKey"]
	return a || b
}

func hasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

func str(m map[string]any, keys ...string) string {
	for _, key := range keys {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if strings.TrimSpace(t) != "" {
				return strings.TrimSpace(t)
			}
		case int:
			return strconv.Itoa(t)
		case int64:
			return strconv.FormatInt(t, 10)
		case float64:
			return strconv.Itoa(int(t))
		case json.Number:
			return t.String()
		}
	}
	return ""
}

func integer(m map[string]any, keys ...string) int {
	s := str(m, keys...)
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func boolish(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true") || t == "1"
	default:
		return false
	}
}

func strList(m map[string]any, keys ...string) []string {
	for _, key := range keys {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			parts := strings.Split(t, ",")
			out := make([]string, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					out = append(out, p)
				}
			}
			if len(out) > 0 {
				return out
			}
		case []any:
			out := make([]string, 0, len(t))
			for _, item := range t {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

func ensurePrefix(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.Contains(addr, "/") {
		return addr
	}
	if strings.Contains(addr, ":") {
		return addr + "/128"
	}
	return addr + "/32"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
