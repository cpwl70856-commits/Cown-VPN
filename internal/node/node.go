// Package node is the shared multi-protocol node model.
//
// Subscription bodies are parsed locally into Node values, then rendered as a
// sing-box 1.14 config. Nothing in the body is sent to a third party.
// WireGuard nodes become sing-box wireguard endpoints (not a second tunnel).
package node

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/crypto"
)

// SingBoxVersion is the latest stable sing-box release this phase targets.
// Verified against https://github.com/SagerNet/sing-box/releases on 2026-11-28.
// 1.15.0-alpha.15 is a pre-release and is not used.
const SingBoxVersion = "1.14.6"

const (
	maxBytes = 1 << 20
	maxNodes = 128
)

// Protocol is the unified node type.
type Protocol string

const (
	ProtocolWireGuard   Protocol = "wireguard"
	ProtocolVMess       Protocol = "vmess"
	ProtocolVLESS       Protocol = "vless"
	ProtocolTrojan      Protocol = "trojan"
	ProtocolShadowsocks Protocol = "shadowsocks"
	ProtocolHysteria2   Protocol = "hysteria2"
	ProtocolSOCKS       Protocol = "socks"
)

// Subscription is a local parse result. Skipped counts entries that were not
// imported. If every entry fails, Parse returns an error instead.
type Subscription struct {
	Nodes      []*Node
	Skipped    int
	SkipReason string
}

// Node is one proxy or WireGuard peer in the internal model.
// Secrets stay in this struct and in the local profile file. They are not logged.
type Node struct {
	Name     string   `json:"name"`
	Protocol Protocol `json:"protocol"`
	Server   string   `json:"server,omitempty"`
	Port     int      `json:"port,omitempty"`

	Method   string `json:"method,omitempty"`
	Password string `json:"password,omitempty"`
	Username string `json:"username,omitempty"`

	UUID     string `json:"uuid,omitempty"`
	AlterID  int    `json:"alter_id,omitempty"`
	Security string `json:"security,omitempty"`

	Network     string `json:"network,omitempty"`
	Path        string `json:"path,omitempty"`
	Host        string `json:"host,omitempty"`
	SNI         string `json:"sni,omitempty"`
	Flow        string `json:"flow,omitempty"`
	TLS         bool   `json:"tls,omitempty"`
	Insecure    bool   `json:"insecure,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`

	RealityPublicKey string `json:"reality_public_key,omitempty"`
	RealityShortID   string `json:"reality_short_id,omitempty"`

	Obfs         string `json:"obfs,omitempty"`
	ObfsPassword string `json:"obfs_password,omitempty"`

	DNS []string `json:"dns,omitempty"`
	WG  *WGNode  `json:"wg,omitempty"`
}

// WGNode is the WireGuard portion of a node. Generated configs place it under
// sing-box endpoints, which is the 1.14 wireguard shape.
type WGNode struct {
	PrivateKey string   `json:"private_key"`
	Address    []string `json:"address"`
	ListenPort int      `json:"listen_port,omitempty"`
	MTU        int      `json:"mtu,omitempty"`
	Peers      []WGPeer `json:"peers"`
}

// WGPeer is one WireGuard peer.
type WGPeer struct {
	PublicKey    string   `json:"public_key"`
	PresharedKey string   `json:"pre_shared_key,omitempty"`
	Address      string   `json:"address"`
	Port         int      `json:"port"`
	AllowedIPs   []string `json:"allowed_ips"`
	Keepalive    int      `json:"keepalive,omitempty"`
}

// Endpoint returns host:port for latency probes. Empty if the node has none.
func (n *Node) Endpoint() string {
	if n == nil {
		return ""
	}
	if n.Protocol == ProtocolWireGuard && n.WG != nil && len(n.WG.Peers) > 0 {
		p := n.WG.Peers[0]
		if p.Address == "" {
			return ""
		}
		if p.Port > 0 {
			return net.JoinHostPort(p.Address, strconv.Itoa(p.Port))
		}
		return p.Address
	}
	if n.Server == "" || n.Port <= 0 {
		return ""
	}
	return net.JoinHostPort(n.Server, strconv.Itoa(n.Port))
}

// FromConfig converts a Phase 1 WireGuard config into the unified model.
func FromConfig(cfg *config.Config) (*Node, error) {
	if cfg == nil {
		return nil, fmt.Errorf("配置为空")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	peers := make([]WGPeer, 0, len(cfg.Peers))
	for _, p := range cfg.Peers {
		host, port, err := splitEndpoint(p.Endpoint)
		if err != nil {
			return nil, err
		}
		peers = append(peers, WGPeer{
			PublicKey:    p.PublicKey,
			PresharedKey: p.PresharedKey,
			Address:      host,
			Port:         port,
			AllowedIPs:   append([]string(nil), p.AllowedIPs...),
			Keepalive:    p.PersistentKeepalive,
		})
	}
	addr := strings.TrimSpace(cfg.Address)
	n := &Node{
		Name:     cfg.Name,
		Protocol: ProtocolWireGuard,
		DNS:      append([]string(nil), cfg.DNS...),
		WG: &WGNode{
			PrivateKey: cfg.PrivateKey,
			Address:    []string{addr},
			ListenPort: cfg.ListenPort,
			MTU:        cfg.MTU,
			Peers:      peers,
		},
	}
	if err := n.Validate(); err != nil {
		return nil, err
	}
	return n, nil
}

// WireGuardConfig converts a WireGuard node back into a wg-quick config.
func (n *Node) WireGuardConfig() (*config.Config, error) {
	if n == nil || n.Protocol != ProtocolWireGuard || n.WG == nil {
		return nil, fmt.Errorf("该节点不是 WireGuard")
	}
	if len(n.WG.Peers) == 0 {
		return nil, fmt.Errorf("节点「%s」缺少字段：peers", n.displayName())
	}
	peer := n.WG.Peers[0]
	allowed := strings.Join(peer.AllowedIPs, ", ")
	endpoint := ""
	if peer.Address != "" && peer.Port > 0 {
		endpoint = net.JoinHostPort(peer.Address, strconv.Itoa(peer.Port))
	}
	addr := ""
	if len(n.WG.Address) > 0 {
		addr = n.WG.Address[0]
	}
	cfg := config.FromForm(n.WG.PrivateKey, addr, endpoint, peer.PublicKey, allowed, peer.PresharedKey, peer.Keepalive, n.WG.ListenPort, n.WG.MTU)
	if len(n.DNS) > 0 {
		cfg.DNS = append([]string(nil), n.DNS...)
	}
	cfg.Name = n.Name
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks the fields this phase can turn into a sing-box config.
func (n *Node) Validate() error {
	if n == nil {
		return fmt.Errorf("配置为空")
	}
	switch n.Protocol {
	case ProtocolWireGuard:
		return n.validateWG()
	case ProtocolVMess:
		return n.validateProxy(true, false)
	case ProtocolVLESS:
		return n.validateProxy(true, false)
	case ProtocolTrojan, ProtocolShadowsocks, ProtocolHysteria2:
		return n.validateProxy(false, true)
	case ProtocolSOCKS:
		return n.validateProxy(false, false)
	case "":
		return fmt.Errorf("节点「%s」缺少字段：protocol", n.displayName())
	default:
		return fmt.Errorf("不支持的协议：%s", n.Protocol)
	}
}

func (n *Node) validateWG() error {
	if n.WG == nil {
		return fmt.Errorf("节点「%s」缺少字段：private_key", n.displayName())
	}
	if strings.TrimSpace(n.WG.PrivateKey) == "" {
		return fmt.Errorf("节点「%s」缺少字段：private_key", n.displayName())
	}
	if _, err := crypto.ParseKey(n.WG.PrivateKey); err != nil {
		return fmt.Errorf("WireGuard 密钥无效（private_key）")
	}
	if len(n.WG.Address) == 0 || strings.TrimSpace(n.WG.Address[0]) == "" {
		return fmt.Errorf("节点「%s」缺少字段：address", n.displayName())
	}
	if len(n.WG.Peers) == 0 {
		return fmt.Errorf("节点「%s」缺少字段：peers", n.displayName())
	}
	for i, p := range n.WG.Peers {
		if strings.TrimSpace(p.PublicKey) == "" {
			return fmt.Errorf("节点「%s」缺少字段：public_key", n.displayName())
		}
		if _, err := crypto.ParseKey(p.PublicKey); err != nil {
			return fmt.Errorf("WireGuard 密钥无效（public_key）")
		}
		if strings.TrimSpace(p.PresharedKey) != "" {
			if _, err := crypto.ParseKey(p.PresharedKey); err != nil {
				return fmt.Errorf("WireGuard 密钥无效（pre_shared_key）")
			}
		}
		if strings.TrimSpace(p.Address) == "" || p.Port <= 0 || p.Port > 65535 {
			return fmt.Errorf("节点「%s」缺少字段：server", n.displayName())
		}
		if len(p.AllowedIPs) == 0 {
			return fmt.Errorf("节点「%s」缺少字段：allowed_ips", n.displayName())
		}
		_ = i
	}
	return nil
}

func (n *Node) validateProxy(needUUID, needPassword bool) error {
	if strings.TrimSpace(n.Server) == "" {
		return fmt.Errorf("节点「%s」缺少字段：server", n.displayName())
	}
	if n.Port <= 0 || n.Port > 65535 {
		return fmt.Errorf("节点「%s」缺少字段：port", n.displayName())
	}
	if needUUID && strings.TrimSpace(n.UUID) == "" {
		return fmt.Errorf("节点「%s」缺少字段：uuid", n.displayName())
	}
	if needPassword && strings.TrimSpace(n.Password) == "" {
		return fmt.Errorf("节点「%s」缺少字段：password", n.displayName())
	}
	if n.Protocol == ProtocolShadowsocks && strings.TrimSpace(n.Method) == "" {
		return fmt.Errorf("节点「%s」缺少字段：method", n.displayName())
	}
	if n.Protocol == ProtocolShadowsocks {
		if !supportedSSMethod(n.Method) {
			return fmt.Errorf("节点「%s」的加密方式 %s 暂不支持", n.displayName(), n.Method)
		}
	}
	netw := strings.ToLower(strings.TrimSpace(n.Network))
	if netw == "" {
		netw = "tcp"
	}
	switch n.Protocol {
	case ProtocolVMess, ProtocolVLESS, ProtocolTrojan:
		if netw != "tcp" && netw != "ws" {
			return fmt.Errorf("节点「%s」的传输方式 %s 暂不支持", n.displayName(), netw)
		}
	}
	if n.Protocol == ProtocolVLESS && n.Flow != "" && n.Flow != "xtls-rprx-vision" {
		return fmt.Errorf("节点「%s」的 flow %s 暂不支持", n.displayName(), n.Flow)
	}
	if n.RealityPublicKey != "" && strings.TrimSpace(n.SNI) == "" && strings.TrimSpace(n.Host) == "" && strings.TrimSpace(n.Server) == "" {
		return fmt.Errorf("节点「%s」缺少字段：sni", n.displayName())
	}
	if n.Protocol == ProtocolHysteria2 && n.Obfs != "" && n.Obfs != "salamander" {
		return fmt.Errorf("节点「%s」的混淆方式 %s 暂不支持", n.displayName(), n.Obfs)
	}
	return nil
}

func (n *Node) displayName() string {
	if n == nil || strings.TrimSpace(n.Name) == "" {
		return "未命名"
	}
	return n.Name
}

func supportedSSMethod(method string) bool {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305",
		"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
		return true
	default:
		return false
	}
}

func splitEndpoint(endpoint string) (string, int, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return "", 0, fmt.Errorf("WireGuard 分享链接缺少 Endpoint")
	}
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return "", 0, fmt.Errorf("Endpoint 无效")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("Endpoint 无效")
	}
	return host, port, nil
}
