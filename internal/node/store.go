package node

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/user/mywgclient/internal/config"
)

// Save writes a node into the existing profile index.
// WireGuard nodes stay as .conf files. Other protocols are JSON beside them.
func Save(id string, n *Node) (string, error) {
	if n == nil {
		return "", errEmpty()
	}
	if err := n.Validate(); err != nil {
		return "", err
	}
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = "未命名"
	}
	if n.Protocol == ProtocolWireGuard {
		cfg, err := n.WireGuardConfig()
		if err != nil {
			return "", err
		}
		saved, err := config.SaveNamedProfile(id, name, cfg)
		if err != nil {
			return "", err
		}
		_ = config.SetProfileEndpoint(saved, n.Endpoint())
		return saved, nil
	}
	body, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return "", err
	}
	return config.SaveRawProfile(id, name, string(n.Protocol), n.Endpoint(), body)
}

// Load reads a node saved by Save, including Phase 1 WireGuard profiles.
func Load(id string) (*Node, error) {
	meta, path, err := config.LookupProfile(id)
	if err != nil {
		return nil, err
	}
	if meta.Protocol == "" || meta.Protocol == string(ProtocolWireGuard) {
		cfg, _, err := config.LoadNamedProfile(id)
		if err != nil {
			return nil, err
		}
		n, err := FromConfig(cfg)
		if err != nil {
			return nil, err
		}
		if meta.Name != "" {
			n.Name = meta.Name
		}
		return n, nil
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var n Node
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, err
	}
	if meta.Name != "" {
		n.Name = meta.Name
	}
	if err := n.Validate(); err != nil {
		return nil, err
	}
	return &n, nil
}

func errEmpty() error {
	return errString("配置为空")
}

type errString string

func (e errString) Error() string { return string(e) }
