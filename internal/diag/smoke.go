package diag

import (
	"fmt"
	"strings"
	"time"
)

// SmokeRow is one cown-smoke-v1 record. Concatenate rows from several runs
// and pass them to SummarizeSmoke. Detail is redacted. Nothing is uploaded.
func SmokeRow(at time.Time, surface string, widthDp, heightDp, dpi int, check, result, detail string) string {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if strings.TrimSpace(surface) == "" {
		surface = "unknown"
	}
	surface = strings.ReplaceAll(surface, "\t", "_")
	check = strings.TrimSpace(check)
	if check == "" {
		check = "check"
	}
	check = strings.ReplaceAll(strings.ReplaceAll(check, "\t", "_"), "\n", " ")
	switch strings.TrimSpace(result) {
	case "pass", "fail", "skip", "info":
		result = strings.TrimSpace(result)
	default:
		result = "fail"
	}
	detail = strings.ReplaceAll(strings.ReplaceAll(Redact(detail), "\t", " "), "\n", " ")
	detail = strings.TrimSpace(detail)
	return fmt.Sprintf("%s\t%s\t%d\t%d\t%d\t%s\t%s\t%s",
		at.UTC().Format(time.RFC3339), surface, widthDp, heightDp, dpi, check, result, detail)
}

// SummarizeSmoke folds cown-smoke-v1 rows into one text block.
// Lines that do not have eight tab-separated fields are ignored.
func SummarizeSmoke(rows string) string {
	passed, failed, skipped, info := 0, 0, 0, 0
	var fails, skips []string
	for _, raw := range strings.Split(rows, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "cown-smoke") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 8 {
			continue
		}
		width, height, dpi := parts[2], parts[3], parts[4]
		check, result, detail := parts[5], parts[6], parts[7]
		switch result {
		case "pass":
			passed++
		case "fail":
			failed++
			fails = append(fails, fmt.Sprintf("- %s\t%sx%sdp@%sdpi\t%s", check, width, height, dpi, detail))
		case "skip":
			skipped++
			skips = append(skips, "- "+check+"\t"+detail)
		case "info":
			info++
		default:
			failed++
			fails = append(fails, fmt.Sprintf("- %s\t%sx%sdp@%sdpi\t%s", check, width, height, dpi, detail))
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Cown VPN 测试汇总\n格式：cown-smoke-v1\n通过：%d\n失败：%d\n跳过：%d\n信息：%d\n失败项：\n",
		passed, failed, skipped, info)
	if len(fails) == 0 {
		b.WriteString("（无）\n")
	} else {
		for _, line := range fails {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	b.WriteString("跳过项：\n")
	if len(skips) == 0 {
		b.WriteString("（无）")
	} else {
		b.WriteString(strings.Join(skips, "\n"))
	}
	return b.String()
}
