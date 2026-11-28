package node

import "github.com/user/mywgclient/internal/config"

// Pick chooses the simple-mode node.
// A measured latency (greater than zero) wins, lowest first.
// Otherwise the default node is used, then the selected node, then the first.
func Pick(list []config.ProfileMeta, defaultID, selectedID string) string {
	bestID := ""
	best := 0
	for _, item := range list {
		if item.LatencyMs > 0 && (bestID == "" || item.LatencyMs < best) {
			bestID = item.ID
			best = item.LatencyMs
		}
	}
	if bestID != "" {
		return bestID
	}
	if id := existing(list, defaultID); id != "" {
		return id
	}
	if id := existing(list, selectedID); id != "" {
		return id
	}
	if len(list) > 0 {
		return list[0].ID
	}
	return ""
}

func existing(list []config.ProfileMeta, id string) string {
	if id == "" {
		return ""
	}
	for _, item := range list {
		if item.ID == id {
			return id
		}
	}
	return ""
}
