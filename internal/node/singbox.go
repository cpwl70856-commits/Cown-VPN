package node

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
)

// RouteMode selects how generated traffic is routed.
// split keeps WireGuard AllowedIPs (or bypasses private ranges for proxy nodes).
// global sends all traffic through the chosen node.
type RouteMode string

const (
	RouteSplit  RouteMode = "split"
	RouteGlobal RouteMode = "global"
)

// Generate builds a sing-box 1.14 config for one node.
// WireGuard is an endpoint. Other protocols are outbounds.
func Generate(n *Node, mode string) (string, error) {
	return GenerateGroup([]*Node{n}, "", mode)
}

// GenerateGroup builds a config for the node simple-mode picked out of the group.
// When every member is a proxy outbound, the others are included in a selector
// whose default is the picked node. WireGuard endpoints are not grouped: each
// endpoint would open its own interface, so a WireGuard pick is emitted alone.
func GenerateGroup(nodes []*Node, pickedName string, mode string) (string, error) {
	usable := make([]*Node, 0, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if err := n.Validate(); err != nil {
			return "", err
		}
		usable = append(usable, n)
	}
	if len(usable) == 0 {
		return "", fmt.Errorf("没有可连接的节点")
	}
	picked := usable[0]
	if pickedName != "" {
		for _, n := range usable {
			if n.Name == pickedName {
				picked = n
				break
			}
		}
	}
	routeMode := RouteSplit
	if strings.EqualFold(mode, string(RouteGlobal)) || mode == "全局" {
		routeMode = RouteGlobal
	}
	if picked.Protocol == ProtocolWireGuard || !allProxy(usable) {
		return marshalConfig(singleConfig(picked, routeMode))
	}
	return marshalConfig(groupConfig(usable, picked, routeMode))
}

func allProxy(nodes []*Node) bool {
	for _, n := range nodes {
		if n.Protocol == ProtocolWireGuard {
			return false
		}
	}
	return true
}

func singleConfig(n *Node, mode RouteMode) map[string]any {
	tag := safeTag(n.Name, 0, nil)
	cfg := baseConfig()
	final := tag
	if n.Protocol == ProtocolWireGuard {
		cfg["endpoints"] = []any{wgEndpoint(n, tag, mode)}
		cfg["outbounds"] = []any{directOutbound()}
	} else {
		cfg["outbounds"] = []any{proxyOutbound(n, tag), directOutbound()}
	}
	cfg["dns"] = dnsSection(n, final)
	cfg["route"] = routeSection(n, final, mode)
	return cfg
}

func groupConfig(nodes []*Node, picked *Node, mode RouteMode) map[string]any {
	cfg := baseConfig()
	used := map[string]bool{"direct": true, "proxy": true, "dns-bootstrap": true, "dns-remote": true}
	tags := make([]string, 0, len(nodes))
	outbounds := []any{}
	var pickedTag string
	for i, n := range nodes {
		tag := safeTag(n.Name, i, used)
		used[tag] = true
		tags = append(tags, tag)
		outbounds = append(outbounds, proxyOutbound(n, tag))
		if n == picked {
			pickedTag = tag
		}
	}
	if pickedTag == "" {
		pickedTag = tags[0]
	}
	selector := map[string]any{
		"type":      "selector",
		"tag":       "proxy",
		"default":   pickedTag,
		"outbounds": tags,
	}
	outbounds = append([]any{selector}, outbounds...)
	outbounds = append(outbounds, directOutbound())
	cfg["outbounds"] = outbounds
	cfg["dns"] = dnsSection(picked, "proxy")
	cfg["route"] = routeSection(picked, "proxy", mode)
	return cfg
}

func baseConfig() map[string]any {
	return map[string]any{
		"log": map[string]any{"level": "info", "timestamp": true},
		"inbounds": []any{
			map[string]any{
				"type":         "tun",
				"tag":          "tun-in",
				"address":      []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
				"mtu":          1408,
				"auto_route":   true,
				"strict_route": true,
				"stack":        "mixed",
			},
		},
	}
}

func wgEndpoint(n *Node, tag string, mode RouteMode) map[string]any {
	wg := n.WG
	peers := make([]any, 0, len(wg.Peers))
	for _, p := range wg.Peers {
		allowed := append([]string(nil), p.AllowedIPs...)
		if mode == RouteGlobal {
			allowed = []string{"0.0.0.0/0", "::/0"}
		}
		peer := map[string]any{
			"address":     p.Address,
			"port":        p.Port,
			"public_key":  p.PublicKey,
			"allowed_ips": allowed,
		}
		if p.PresharedKey != "" {
			peer["pre_shared_key"] = p.PresharedKey
		}
		if p.Keepalive > 0 {
			peer["persistent_keepalive_interval"] = p.Keepalive
		}
		peers = append(peers, peer)
	}
	mtu := wg.MTU
	if mtu <= 0 {
		mtu = 1408
	}
	ep := map[string]any{
		"type":            "wireguard",
		"tag":             tag,
		"system":          false,
		"mtu":             mtu,
		"private_key":     wg.PrivateKey,
		"address":         append([]string(nil), wg.Address...),
		"peers":           peers,
		"domain_resolver": "dns-bootstrap",
	}
	if wg.ListenPort > 0 {
		ep["listen_port"] = wg.ListenPort
	}
	return ep
}

func proxyOutbound(n *Node, tag string) map[string]any {
	out := map[string]any{
		"type":            protocolType(n.Protocol),
		"tag":             tag,
		"server":          n.Server,
		"server_port":     n.Port,
		"domain_resolver": "dns-bootstrap",
	}
	switch n.Protocol {
	case ProtocolShadowsocks:
		out["method"] = n.Method
		out["password"] = n.Password
	case ProtocolVMess:
		out["uuid"] = n.UUID
		out["security"] = vmessSecurity(n.Security)
		out["alter_id"] = n.AlterID
	case ProtocolVLESS:
		out["uuid"] = n.UUID
		if n.Flow != "" {
			out["flow"] = n.Flow
		}
	case ProtocolTrojan, ProtocolHysteria2:
		out["password"] = n.Password
	case ProtocolSOCKS:
		out["version"] = "5"
		if n.Username != "" {
			out["username"] = n.Username
		}
		if n.Password != "" {
			out["password"] = n.Password
		}
	}
	if n.Protocol == ProtocolHysteria2 && n.Obfs == "salamander" {
		out["obfs"] = map[string]any{"type": "salamander", "password": n.ObfsPassword}
	}
	if tlsOn(n) {
		tls := map[string]any{"enabled": true}
		sni := n.SNI
		if sni == "" {
			sni = n.Host
		}
		if sni == "" && net.ParseIP(n.Server) == nil {
			sni = n.Server
		}
		if sni != "" {
			tls["server_name"] = sni
		}
		if n.Insecure {
			tls["insecure"] = true
		}
		if n.Fingerprint != "" || n.RealityPublicKey != "" {
			fp := n.Fingerprint
			if fp == "" {
				fp = "chrome"
			}
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
		}
		if n.RealityPublicKey != "" {
			reality := map[string]any{"enabled": true, "public_key": n.RealityPublicKey}
			if n.RealityShortID != "" {
				reality["short_id"] = n.RealityShortID
			}
			tls["reality"] = reality
		}
		out["tls"] = tls
	}
	if (n.Protocol == ProtocolVMess || n.Protocol == ProtocolVLESS || n.Protocol == ProtocolTrojan) && strings.EqualFold(n.Network, "ws") {
		transport := map[string]any{"type": "ws"}
		if n.Path != "" {
			transport["path"] = n.Path
		}
		if n.Host != "" {
			transport["headers"] = map[string]any{"Host": n.Host}
		}
		out["transport"] = transport
	}
	return out
}

func tlsOn(n *Node) bool {
	if n.TLS || n.RealityPublicKey != "" {
		return true
	}
	return n.Protocol == ProtocolTrojan || n.Protocol == ProtocolHysteria2
}

func vmessSecurity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto", "none", "zero", "aes-128-gcm", "chacha20-poly1305":
		if s == "" {
			return "auto"
		}
		return strings.ToLower(s)
	default:
		return "auto"
	}
}

func protocolType(p Protocol) string {
	switch p {
	case ProtocolShadowsocks:
		return "shadowsocks"
	default:
		return string(p)
	}
}

func directOutbound() map[string]any {
	return map[string]any{"type": "direct", "tag": "direct"}
}

func dnsSection(n *Node, detour string) map[string]any {
	remote := "1.1.1.1"
	for _, item := range n.DNS {
		if ip := net.ParseIP(strings.TrimSpace(item)); ip != nil {
			remote = ip.String()
			break
		}
	}
	return map[string]any{
		"servers": []any{
			map[string]any{"type": "udp", "tag": "dns-bootstrap", "server": "1.1.1.1"},
			map[string]any{
				"type":            "udp",
				"tag":             "dns-remote",
				"server":          remote,
				"detour":          detour,
				"domain_resolver": "dns-bootstrap",
			},
		},
		"final":    "dns-remote",
		"strategy": "prefer_ipv4",
	}
}

func routeSection(n *Node, final string, mode RouteMode) map[string]any {
	rules := []any{}
	if mode == RouteSplit {
		if n.Protocol == ProtocolWireGuard {
			var cidrs []string
			if n.WG != nil {
				for _, p := range n.WG.Peers {
					for _, cidr := range p.AllowedIPs {
						if cidr != "0.0.0.0/0" && cidr != "::/0" {
							cidrs = append(cidrs, cidr)
						}
					}
				}
			}
			if len(cidrs) > 0 {
				rules = append(rules, map[string]any{
					"action":   "route",
					"outbound": final,
					"ip_cidr":  cidrs,
				})
				final = "direct"
			}
		} else {
			rules = append(rules, map[string]any{
				"action":   "route",
				"outbound": "direct",
				"ip_cidr":  []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "169.254.0.0/16", "fc00::/7", "fe80::/10"},
			})
		}
	}
	return map[string]any{
		"auto_detect_interface": true,
		"rules":                 rules,
		"final":                 final,
	}
}

func marshalConfig(cfg map[string]any) (string, error) {
	buf, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("sing-box 配置无效")
	}
	return string(buf) + "\n", nil
}

func safeTag(name string, index int, used map[string]bool) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r >= 0x4E00 && r <= 0x9FFF:
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	tag := b.String()
	if tag == "" {
		tag = fmt.Sprintf("node-%d", index+1)
	}
	if len(tag) > 48 {
		tag = tag[:48]
	}
	base := tag
	n := 2
	for tag == "direct" || tag == "proxy" || tag == "tun-in" || (used != nil && used[tag]) {
		tag = fmt.Sprintf("%s-%d", base, n)
		n++
	}
	return tag
}
