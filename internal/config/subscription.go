package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/user/mywgclient/internal/crypto"
)

const (
	maxSubscriptionBytes = 1 << 20
	maxSubscriptionNodes = 128
)

// ImportedNode is one WireGuard config taken from pasted text or a subscription body.
type ImportedNode struct {
	Name   string
	Config *Config
}

// Subscription is a successful parse. Skipped counts blocks that were not valid
// WireGuard configs. When every block fails, ParseSubscription returns an error
// instead of a partial result.
type Subscription struct {
	Nodes      []ImportedNode
	Skipped    int
	SkipReason string
}

// ParseSubscription accepts the subscription and import formats documented in the
// root README. The body is parsed locally. This function does not fetch a URL
// and does not send the text anywhere.
//
// Supported:
//   - one wg-quick document
//   - several wg-quick documents, each starting with [Interface];
//     a comment line directly above [Interface] becomes the node name
//   - the whole body Base64-encoded (standard or URL-safe), including MIME line breaks
//   - one node per line: wg-quick text is unusual on one line, so lines are
//     vpn://, wireguard://, wg://, or Base64 of one config / one JSON object
//   - wireguard://privateKey@host:port?publickey=&address=&allowedips= URIs
//
// This function stays WireGuard-only. Multi-protocol subscriptions are parsed
// by internal/node.Parse, which calls this for wg-quick documents. HTML pages
// are rejected. Clash and sing-box documents are rejected here on purpose so
// a WireGuard-only caller cannot mistake them for a config.
func ParseSubscription(raw string) (*Subscription, error) {
	text := strings.TrimSpace(strings.TrimPrefix(raw, "\uFEFF"))
	if text == "" {
		return nil, errors.New("订阅内容为空")
	}
	if len(text) > maxSubscriptionBytes {
		return nil, errors.New("订阅内容过大（超过 1MB）")
	}
	if htmlLike(text) {
		return nil, errors.New("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。")
	}
	if unwrapped, ok := unwrapOuterBase64(text); ok {
		if len(unwrapped) > maxSubscriptionBytes {
			return nil, errors.New("订阅内容过大（超过 1MB）")
		}
		text = strings.TrimSpace(unwrapped)
		if text == "" {
			return nil, errors.New("订阅内容为空")
		}
		if htmlLike(text) {
			return nil, errors.New("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。")
		}
	}
	text = stripWrappedConfPrefix(text)
	if clashOrSingBox(text) && !hasInterface(text) {
		return nil, errors.New("不支持该订阅格式（疑似 sing-box 或 Clash）。本阶段仅支持 WireGuard 配置列表与标准 wg-quick 文本，不会解析 sing-box。")
	}
	if blocks := splitWGBlocks(text); len(blocks) > 0 {
		return nodesFromBlocks(blocks)
	}
	return parseLineList(text)
}

// ValidateSubscriptionURL checks a user-entered subscription URL.
// The returned string is safe to pass to FetchSubscription.
func ValidateSubscriptionURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("订阅地址为空")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return "", errors.New("订阅地址无效")
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http":
	default:
		return "", errors.New("仅支持 http 或 https 订阅链接")
	}
	if u.Hostname() == "" {
		return "", errors.New("订阅地址无效")
	}
	if u.User != nil {
		return "", errors.New("订阅链接不应包含账号密码")
	}
	return u.String(), nil
}

// FetchSubscription downloads a subscription with GET and returns the body.
// The request goes only to the URL the user entered. The body is not forwarded.
func FetchSubscription(ctx context.Context, rawURL string) (string, error) {
	canonical, err := ValidateSubscriptionURL(rawURL)
	if err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, canonical, nil)
	if err != nil {
		return "", errors.New("订阅地址无效")
	}
	req.Header.Set("User-Agent", "CownVPN/0.1")
	req.Header.Set("Accept", "text/plain, application/octet-stream, */*")
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("订阅重定向过多")
			}
			if req.URL == nil {
				return errors.New("订阅重定向到了不支持的地址")
			}
			switch strings.ToLower(req.URL.Scheme) {
			case "https", "http":
			default:
				return errors.New("订阅重定向到了不支持的地址")
			}
			if req.URL.User != nil {
				return errors.New("订阅链接不应包含账号密码")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("订阅下载失败：请检查网络和链接")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("订阅下载失败：服务器返回 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBytes+1))
	if err != nil {
		return "", errors.New("订阅下载失败：请检查网络和链接")
	}
	if len(body) > maxSubscriptionBytes {
		return "", errors.New("订阅内容过大（超过 1MB）")
	}
	if strings.TrimSpace(string(body)) == "" {
		return "", errors.New("订阅内容为空")
	}
	return string(body), nil
}

type wgBlock struct {
	name string
	body string
}

func nodesFromBlocks(blocks []wgBlock) (*Subscription, error) {
	if len(blocks) > maxSubscriptionNodes {
		return nil, errors.New("订阅节点过多（超过 128 个）")
	}
	nodes := make([]ImportedNode, 0, len(blocks))
	skipped := 0
	reason := ""
	for i, block := range blocks {
		cfg, err := LoadString(block.body)
		if err != nil {
			skipped++
			if reason == "" {
				reason = err.Error()
			}
			continue
		}
		if err := validateImportedKeys(cfg); err != nil {
			skipped++
			if reason == "" {
				reason = err.Error()
			}
			continue
		}
		name := strings.TrimSpace(block.name)
		if name == "" {
			name = defaultNodeName(cfg, i+1)
		}
		name = sanitizeProfileName(name)
		cfg.Name = name
		nodes = append(nodes, ImportedNode{Name: name, Config: cfg})
	}
	if len(nodes) == 0 {
		if reason == "" {
			reason = "未找到有效的 WireGuard 配置"
		}
		return nil, fmt.Errorf("无法解析订阅：%s", reason)
	}
	return &Subscription{Nodes: nodes, Skipped: skipped, SkipReason: reason}, nil
}

func parseLineList(text string) (*Subscription, error) {
	lines := contentLines(text)
	if len(lines) == 0 {
		return nil, errors.New("订阅内容为空")
	}
	for _, line := range lines {
		if scheme, ok := unsupportedScheme(line); ok {
			return nil, fmt.Errorf("不支持该订阅格式（检测到 %s://）。本阶段仅支持 WireGuard 配置列表、标准 wg-quick 文本、Base64，以及 vpn:// / wireguard:// 链接。不支持 sing-box、Clash 或其他代理协议。", scheme)
		}
	}
	if len(lines) > maxSubscriptionNodes {
		return nil, errors.New("订阅节点过多（超过 128 个）")
	}
	nodes := make([]ImportedNode, 0, len(lines))
	skipped := 0
	reason := ""
	for i, line := range lines {
		node, err := parseOneShare(line, i+1)
		if err != nil {
			skipped++
			if reason == "" {
				reason = err.Error()
			}
			continue
		}
		nodes = append(nodes, *node)
	}
	if len(nodes) == 0 {
		if reason == "" {
			reason = "未找到有效的 WireGuard 配置"
		}
		if strings.Contains(reason, "无法解析") {
			return nil, errors.New(reason)
		}
		return nil, fmt.Errorf("无法解析订阅：%s", reason)
	}
	return &Subscription{Nodes: nodes, Skipped: skipped, SkipReason: reason}, nil
}

func parseOneShare(line string, index int) (*ImportedNode, error) {
	line = strings.TrimSpace(line)
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "vpn://") {
		return parseOneShare(strings.TrimSpace(line[len("vpn://"):]), index)
	}
	if strings.HasPrefix(lower, "wireguard://") || strings.HasPrefix(lower, "wg://") {
		return parseWGURI(line, index)
	}
	if hasInterface(line) {
		cfg, err := LoadString(line)
		if err != nil {
			return nil, err
		}
		if err := validateImportedKeys(cfg); err != nil {
			return nil, err
		}
		name := sanitizeProfileName(defaultNodeName(cfg, index))
		cfg.Name = name
		return &ImportedNode{Name: name, Config: cfg}, nil
	}
	decoded, err := decodeMaybeBase64(strings.Join(strings.Fields(line), ""))
	if err != nil {
		return nil, errors.New("无法解析：请提供 WireGuard 配置、Base64，或 wireguard:// 链接")
	}
	decoded = strings.TrimSpace(decoded)
	if strings.HasPrefix(decoded, "{") {
		return parseWGJSON(decoded, "", index)
	}
	if hasInterface(decoded) {
		return parseOneShare(decoded, index)
	}
	return nil, errors.New("无法解析：请提供 WireGuard 配置、Base64，或 wireguard:// 链接")
}

func parseWGURI(raw string, index int) (*ImportedNode, error) {
	s := strings.TrimSpace(raw)
	fragment := ""
	if i := strings.LastIndex(s, "#"); i >= 0 {
		fragment, _ = url.PathUnescape(s[i+1:])
		s = s[:i]
	}
	lower := strings.ToLower(s)
	var rest string
	switch {
	case strings.HasPrefix(lower, "wireguard://"):
		rest = s[len("wireguard://"):]
	case strings.HasPrefix(lower, "wg://"):
		rest = s[len("wg://"):]
	default:
		return nil, errors.New("无法解析 WireGuard 分享链接")
	}
	rest = strings.TrimSpace(rest)
	if strings.Contains(rest, "@") && strings.Contains(rest, "?") {
		return parseUserInfoURI(rest, fragment, index)
	}
	if cfg, err := LoadString(rest); err == nil {
		if err := validateImportedKeys(cfg); err != nil {
			return nil, err
		}
		return namedNode(cfg, fragment, index), nil
	}
	decoded, err := decodeMaybeBase64(strings.Join(strings.Fields(rest), ""))
	if err != nil {
		return nil, errors.New("无法解析 WireGuard 分享链接")
	}
	decoded = strings.TrimSpace(decoded)
	if strings.HasPrefix(decoded, "{") {
		return parseWGJSON(decoded, fragment, index)
	}
	if hasInterface(decoded) {
		cfg, err := LoadString(decoded)
		if err != nil {
			return nil, err
		}
		if err := validateImportedKeys(cfg); err != nil {
			return nil, err
		}
		return namedNode(cfg, fragment, index), nil
	}
	return nil, errors.New("无法解析 WireGuard 分享链接")
}

func parseUserInfoURI(rest, fragment string, index int) (*ImportedNode, error) {
	qIdx := strings.IndexByte(rest, '?')
	if qIdx < 0 {
		return nil, errors.New("WireGuard 分享链接缺少参数")
	}
	authority := rest[:qIdx]
	query := rest[qIdx+1:]
	at := strings.LastIndex(authority, "@")
	if at <= 0 || at == len(authority)-1 {
		return nil, errors.New("WireGuard 分享链接缺少私钥或 Endpoint")
	}
	privRaw, err := url.PathUnescape(authority[:at])
	if err != nil {
		return nil, errors.New("密钥无效（PrivateKey）")
	}
	endpoint, err := url.PathUnescape(authority[at+1:])
	if err != nil || strings.TrimSpace(endpoint) == "" {
		return nil, errors.New("WireGuard 分享链接缺少 Endpoint")
	}
	values, err := url.ParseQuery(query)
	if err != nil {
		return nil, errors.New("WireGuard 分享链接参数无效")
	}
	pub := firstQuery(values, "publickey", "public_key", "peer_public_key", "peerpublickey")
	address := firstQuery(values, "address", "local_address", "ip")
	allowed := firstQuery(values, "allowedips", "allowed_ips", "allowedip")
	if strings.TrimSpace(privRaw) == "" {
		return nil, errors.New("密钥无效（PrivateKey）")
	}
	if pub == "" {
		return nil, errors.New("WireGuard 分享链接缺少 PublicKey")
	}
	if address == "" {
		return nil, errors.New("WireGuard 分享链接缺少 Address")
	}
	if allowed == "" {
		return nil, errors.New("WireGuard 分享链接缺少 AllowedIPs")
	}
	cfg := FromForm(
		privRaw,
		address,
		endpoint,
		pub,
		allowed,
		firstQuery(values, "presharedkey", "preshared_key", "psk"),
		atoiOr(firstQuery(values, "keepalive", "persistentkeepalive"), 0),
		0,
		atoiOr(firstQuery(values, "mtu"), 0),
	)
	dns := firstQuery(values, "dns")
	if dns != "" {
		cfg.DNS = splitCSV(dns)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := validateImportedKeys(cfg); err != nil {
		return nil, err
	}
	name := fragment
	if name == "" {
		name = firstQuery(values, "name", "remarks", "remark")
	}
	return namedNode(cfg, name, index), nil
}

func parseWGJSON(text, fragment string, index int) (*ImportedNode, error) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, errors.New("不支持该订阅格式（无法识别的 JSON）。本阶段不解析 sing-box。")
	}
	lower := map[string]any{}
	for k, v := range raw {
		lower[strings.ToLower(strings.ReplaceAll(k, "-", "_"))] = v
	}
	if _, ok := lower["outbounds"]; ok {
		return nil, errors.New("不支持该订阅格式（疑似 sing-box 或 Clash）。本阶段仅支持 WireGuard 配置列表与标准 wg-quick 文本，不会解析 sing-box。")
	}
	priv := jsonString(lower, "private_key", "privatekey")
	pub := jsonString(lower, "peer_public_key", "public_key", "publickey", "peerpublickey")
	address := jsonString(lower, "local_address", "address")
	endpoint := jsonString(lower, "peer_endpoint", "endpoint", "server")
	allowed := jsonStringList(lower, "allowed_ips", "allowedips")
	if priv == "" && pub == "" && address == "" {
		return nil, errors.New("不支持该订阅格式（JSON 里没有 WireGuard 字段）。")
	}
	if priv == "" {
		return nil, errors.New("密钥无效（PrivateKey）")
	}
	if pub == "" {
		return nil, errors.New("WireGuard 分享链接缺少 PublicKey")
	}
	if address == "" {
		return nil, errors.New("WireGuard 分享链接缺少 Address")
	}
	if endpoint == "" {
		return nil, errors.New("WireGuard 分享链接缺少 Endpoint")
	}
	if allowed == "" {
		return nil, errors.New("WireGuard 分享链接缺少 AllowedIPs")
	}
	cfg := FromForm(priv, address, endpoint, pub, allowed, jsonString(lower, "preshared_key", "presharedkey"), atoiOr(jsonString(lower, "keepalive", "persistent_keepalive"), 0), 0, atoiOr(jsonString(lower, "mtu"), 0))
	if dns := jsonStringList(lower, "dns"); dns != "" {
		cfg.DNS = splitCSV(dns)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := validateImportedKeys(cfg); err != nil {
		return nil, err
	}
	name := fragment
	if name == "" {
		name = jsonString(lower, "remarks", "remark", "name")
	}
	return namedNode(cfg, name, index), nil
}

func namedNode(cfg *Config, name string, index int) *ImportedNode {
	name = strings.TrimSpace(name)
	if name == "" {
		name = defaultNodeName(cfg, index)
	}
	name = sanitizeProfileName(name)
	cfg.Name = name
	return &ImportedNode{Name: name, Config: cfg}
}

func defaultNodeName(cfg *Config, index int) string {
	if cfg != nil {
		if peer := cfg.PrimaryPeer(); peer != nil && peer.Endpoint != "" {
			if host, err := EndpointHost(peer.Endpoint); err == nil && host != "" {
				return host
			}
		}
	}
	return fmt.Sprintf("节点 %d", index)
}

func validateImportedKeys(cfg *Config) error {
	if cfg == nil {
		return errors.New("配置为空")
	}
	if _, err := crypto.ParseKey(cfg.PrivateKey); err != nil {
		return errors.New("密钥无效（PrivateKey）")
	}
	for i, peer := range cfg.Peers {
		if _, err := crypto.ParseKey(peer.PublicKey); err != nil {
			return fmt.Errorf("密钥无效（Peer %d PublicKey）", i+1)
		}
		if strings.TrimSpace(peer.PresharedKey) != "" {
			if _, err := crypto.ParseKey(peer.PresharedKey); err != nil {
				return errors.New("密钥无效（PresharedKey）")
			}
		}
	}
	return nil
}

func splitWGBlocks(text string) []wgBlock {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var starts []int
	for i, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), "[Interface]") {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		return nil
	}
	type span struct{ start, end int }
	spans := make([]span, 0, len(starts))
	for i, start := range starts {
		end := len(lines)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		for end > start+1 {
			line := strings.TrimSpace(lines[end-1])
			if line == "" || isComment(line) {
				end--
				continue
			}
			break
		}
		spans = append(spans, span{start: start, end: end})
	}
	out := make([]wgBlock, 0, len(spans))
	for i, sp := range spans {
		preFrom := 0
		if i > 0 {
			preFrom = spans[i-1].end
		}
		body := strings.TrimSpace(strings.Join(lines[sp.start:sp.end], "\n"))
		out = append(out, wgBlock{
			name: nameFromPreamble(strings.Join(lines[preFrom:sp.start], "\n")),
			body: body,
		})
	}
	return out
}

func nameFromPreamble(pre string) string {
	var last string
	for _, line := range strings.Split(pre, "\n") {
		line = strings.TrimSpace(line)
		if !isComment(line) {
			continue
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "#;"))
		if i := strings.IndexAny(line, ":="); i >= 0 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			switch key {
			case "name", "名称", "remark", "remarks":
				line = strings.TrimSpace(line[i+1:])
			}
		}
		if line != "" {
			last = line
		}
	}
	return last
}

func contentLines(text string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isComment(line) {
			continue
		}
		out = append(out, line)
	}
	return out
}

func isComment(line string) bool {
	return strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";")
}

func stripWrappedConfPrefix(text string) string {
	trim := strings.TrimSpace(text)
	lower := strings.ToLower(trim)
	for _, prefix := range []string{"vpn://", "wireguard://", "wg://"} {
		if !strings.HasPrefix(lower, prefix) {
			continue
		}
		rest := strings.TrimSpace(trim[len(prefix):])
		if hasInterface(rest) {
			return rest
		}
	}
	return text
}

func hasInterface(text string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "[Interface]") {
			return true
		}
	}
	return false
}

func htmlLike(text string) bool {
	trim := strings.TrimSpace(text)
	low := strings.ToLower(trim)
	return strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html") || strings.HasPrefix(low, "<head")
}

func clashOrSingBox(text string) bool {
	trim := strings.TrimSpace(text)
	low := strings.ToLower(trim)
	if strings.HasPrefix(trim, "{") || strings.HasPrefix(trim, "[") {
		if strings.Contains(low, "\"outbounds\"") || strings.Contains(low, "\"inbounds\"") || strings.Contains(low, "\"proxies\"") {
			return true
		}
	}
	return strings.HasPrefix(low, "proxies:") || strings.Contains(low, "\nproxies:")
}

func unwrapOuterBase64(text string) (string, bool) {
	if strings.Contains(text, "[") || strings.Contains(text, "://") {
		return text, false
	}
	compact := strings.Join(strings.Fields(text), "")
	if len(compact) < 24 || strings.Contains(compact, "://") || !base64Like(compact) {
		return text, false
	}
	decoded, err := decodeMaybeBase64(compact)
	if err != nil {
		return text, false
	}
	decoded = strings.TrimSpace(decoded)
	if decoded == "" || strings.ContainsRune(decoded, 0) {
		return text, false
	}
	low := strings.ToLower(decoded)
	if strings.Contains(low, "[interface]") || strings.Contains(low, "wireguard://") || strings.Contains(low, "vpn://") || strings.Contains(low, "wg://") || strings.HasPrefix(decoded, "{") {
		return decoded, true
	}
	return text, false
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

func unsupportedScheme(line string) (string, bool) {
	low := strings.ToLower(strings.TrimSpace(line))
	for _, scheme := range []string{"ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "hy2", "tuic", "socks", "socks5", "snell"} {
		if strings.HasPrefix(low, scheme+"://") {
			return scheme, true
		}
	}
	return "", false
}

func firstQuery(v url.Values, keys ...string) string {
	for _, key := range keys {
		if s := strings.TrimSpace(v.Get(key)); s != "" {
			return s
		}
	}
	return ""
}

func jsonString(m map[string]any, keys ...string) string {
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
		case float64:
			return fmt.Sprintf("%d", int(t))
		}
	}
	return ""
}

func jsonStringList(m map[string]any, keys ...string) string {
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
		case []any:
			parts := make([]string, 0, len(t))
			for _, item := range t {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					parts = append(parts, strings.TrimSpace(s))
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	}
	return ""
}

func atoiOr(s string, fallback int) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return fallback
		}
		n = n*10 + int(r-'0')
	}
	return n
}
