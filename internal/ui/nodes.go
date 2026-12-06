package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/diag"
	"github.com/user/mywgclient/internal/errs"
	"github.com/user/mywgclient/internal/node"
)

func (ui *clientUI) rememberSelection(id string) {
	ui.activeProfile = id
	if ui.settings == nil {
		ui.settings = config.DefaultSettings()
	}
	ui.settings.SelectedProfileID = id
	if ui.settings.RouteMode == "" {
		ui.settings.RouteMode = string(ui.routeMode())
	}
	_ = config.SaveSettings(ui.settings)
}

func (ui *clientUI) ensureActiveProfile() {
	if ui.activeProfile != "" {
		return
	}
	id := ""
	if ui.settings != nil && ui.settings.SelectedProfileID != "" {
		id = ui.settings.SelectedProfileID
	} else if ui.settings != nil && ui.settings.DefaultProfileID != "" {
		id = ui.settings.DefaultProfileID
	} else {
		_, def, _ := config.ListProfiles()
		id = def
	}
	if id == "" {
		return
	}
	cfg, meta, err := config.LoadNamedProfile(id)
	if err != nil {
		return
	}
	ui.rememberSelection(meta.ID)
	ui.applyConfig(cfg)
	ui.refreshProfileSelect()
}

// configForConnect uses the selected node, or the default node when nothing
// is selected. With no saved nodes it falls back to the form so the wizard
// still works.
func (ui *clientUI) configForConnect() (*config.Config, error) {
	ui.ensureActiveProfile()
	cfg, err := ui.formConfig()
	if err != nil && ui.activeProfile != "" {
		loaded, _, lerr := config.LoadNamedProfile(ui.activeProfile)
		if lerr == nil {
			ui.applyConfig(loaded)
			return loaded, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if ui.activeProfile != "" {
		name := strings.TrimSpace(cfg.Name)
		if name == "" || name == "profile" || name == "imported" {
			if _, meta, lerr := config.LoadNamedProfile(ui.activeProfile); lerr == nil && meta != nil && meta.Name != "" {
				name = meta.Name
			} else {
				name = "未命名"
			}
		}
		if _, serr := config.SaveNamedProfile(ui.activeProfile, name, cfg); serr != nil {
			ui.appendLog("warn", "保存当前节点失败: "+serr.Error())
		}
	}
	return cfg, nil
}

func (ui *clientUI) importText(text, source string) int {
	ui.noteAction("导入")
	parsed, err := node.Parse(text)
	if err != nil {
		diag.Record(diag.Category("parse", err.Error()), err.Error())
		ui.appendLog("error", source+"导入失败: "+err.Error())
		ui.showCopyableError(source+"导入失败", errs.Friendly(err), false)
		return 0
	}
	return ui.addImportedNodes(parsed, source)
}

func (ui *clientUI) rememberSubscription(url string, updated bool) {
	if ui.settings == nil {
		ui.settings = config.DefaultSettings()
	}
	ui.settings.SubscriptionURL = strings.TrimSpace(url)
	if updated {
		ui.settings.SubscriptionUpdatedAt = time.Now()
	}
	_ = config.SaveSettings(ui.settings)
	ui.refreshSubscriptionNote()
}

func (ui *clientUI) refreshSubscriptionNote() {
	if ui.subNote == nil {
		return
	}
	if ui.settings == nil || ui.settings.SubscriptionUpdatedAt.IsZero() {
		if ui.settings != nil && strings.TrimSpace(ui.settings.SubscriptionURL) != "" {
			ui.subNote.SetText("已保存订阅链接，还没有成功更新。可以点「刷新订阅」。")
			return
		}
		ui.subNote.SetText("还没有订阅更新记录。导入订阅链接后可以手动刷新。")
		return
	}
	ui.subNote.SetText("上次订阅更新：" + ui.settings.SubscriptionUpdatedAt.Local().Format("2006-01-02 15:04"))
}

func (ui *clientUI) refreshSubscription() {
	ui.noteAction("刷新订阅")
	url := ""
	if ui.settings != nil {
		url = strings.TrimSpace(ui.settings.SubscriptionURL)
	}
	if url == "" {
		dialog.ShowInformation("刷新订阅", "还没有保存订阅链接。请先用「订阅链接」导入一次，之后就可以在这里刷新，并看到上次更新时间。", ui.win)
		return
	}
	if _, err := config.ValidateSubscriptionURL(url); err != nil {
		diag.Record("subscription", err.Error())
		ui.showCopyableError("刷新订阅", errs.SubscriptionFailure(errs.Friendly(err)), true)
		return
	}
	if ui.subBusy {
		ui.subNote.SetText(errs.SubscriptionPhase("download"))
		return
	}
	ui.subBusy = true
	ui.subNote.SetText(errs.SubscriptionPhase("download"))
	ui.appendLog("info", errs.SubscriptionPhase("download"))
	go func() {
		body, err := config.FetchSubscription(context.Background(), url)
		fyne.Do(func() {
			if err != nil {
				ui.subBusy = false
				diag.Record(diag.Category("subscription", err.Error()), err.Error())
				shown := errs.SubscriptionFailure(errs.Friendly(err))
				ui.subNote.SetText(shown)
				ui.appendLog("error", "订阅刷新失败: "+err.Error())
				ui.showCopyableError("订阅刷新失败", shown, true)
				return
			}
			ui.subNote.SetText(errs.SubscriptionPhase("parse"))
			ui.appendLog("info", errs.SubscriptionPhase("parse"))
			parsed, perr := node.Parse(body)
			ui.subBusy = false
			if perr != nil {
				diag.Record(diag.Category("parse", perr.Error()), perr.Error())
				shown := errs.SubscriptionFailure(errs.Friendly(perr))
				ui.subNote.SetText(shown)
				ui.appendLog("error", "订阅刷新失败: "+perr.Error())
				ui.showCopyableError("订阅刷新失败", shown, true)
				return
			}
			if ui.addImportedNodesMode(parsed, "订阅刷新", true) > 0 {
				ui.rememberSubscription(url, true)
				diag.Record("subscription", "订阅刷新成功")
			} else if ui.subNote != nil {
				ui.subNote.SetText("订阅已下载，但没有写入节点。可以再点「刷新订阅」。")
			}
		})
	}()
}

func (ui *clientUI) addImportedNodes(parsed *node.Subscription, source string) int {
	return ui.addImportedNodesMode(parsed, source, false)
}

func (ui *clientUI) addImportedNodesMode(parsed *node.Subscription, source string, refresh bool) int {
	if parsed == nil || len(parsed.Nodes) == 0 {
		dialog.ShowError(fmt.Errorf("没有可导入的节点"), ui.win)
		return 0
	}
	list, _, _ := config.ListProfiles()
	byName := map[string]string{}
	for _, meta := range list {
		if byName[meta.Name] == "" {
			byName[meta.Name] = meta.ID
		}
	}
	var first string
	var firstNode *node.Node
	added := 0
	for _, item := range parsed.Nodes {
		name := item.Name
		if strings.TrimSpace(name) == "" {
			name = "导入节点"
			item.Name = name
		}
		id := ""
		if refresh {
			id = byName[name]
			if id == "" {
				id = config.ProfileIDByName(list, name)
			}
		}
		saved, err := node.Save(id, item)
		if err != nil {
			diag.Record("import", err.Error())
			ui.appendLog("warn", "保存节点失败: "+errs.Friendly(err))
			continue
		}
		if refresh {
			byName[name] = saved
		}
		added++
		if first == "" {
			first = saved
			firstNode = item
		}
	}
	if added == 0 {
		dialog.ShowError(fmt.Errorf("节点已解析，但保存失败"), ui.win)
		return 0
	}
	if !refresh || ui.activeProfile == "" {
		ui.rememberSelection(first)
		if firstNode != nil {
			ui.showNode(firstNode)
		}
	} else if n, err := node.Load(ui.activeProfile); err == nil {
		ui.showNode(n)
		ui.refreshProfileSelect()
	} else {
		ui.refreshProfileSelect()
	}
	ui.refreshProfileSelect()
	extra := ""
	if parsed.Skipped > 0 {
		extra = fmt.Sprintf("，跳过 %d 个无法解析的条目", parsed.Skipped)
		if parsed.SkipReason != "" {
			ui.appendLog("warn", "部分节点已跳过: "+parsed.SkipReason)
			diag.Record(diag.Category("parse", parsed.SkipReason), parsed.SkipReason)
		}
	}
	ui.appendLog("info", fmt.Sprintf("已从%s导入 %d 个节点%s", source, added, extra))
	if refresh {
		dialog.ShowInformation("订阅已刷新", fmt.Sprintf("已更新 %d 个节点%s。同名节点会就地更新，不会另外复制一份。上次更新时间显示在窗口上方。", added, extra), ui.win)
		return added
	}
	dialog.ShowInformation("导入成功", fmt.Sprintf("已导入 %d 个节点%s。当前已选中第一个。可在「管理节点」里重命名、设为默认或测试延迟。", added, extra), ui.win)
	return added
}

func (ui *clientUI) importSubscriptionDialog() {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("https://example.com/wg-sub")
	hint := widget.NewLabel("只会向这个地址发送 GET，不会把订阅内容转发到其他服务。支持 Clash YAML、sing-box JSON、Base64 分享链接（vmess / vless / trojan / ss / hysteria2 / socks）以及原来的 WireGuard 格式。")
	hint.Wrapping = fyne.TextWrapWord
	form := container.NewBorder(hint, nil, nil, nil, entry)
	dialog.ShowCustomConfirm("订阅链接", "下载", "取消", form, func(ok bool) {
		if !ok {
			return
		}
		raw := strings.TrimSpace(entry.Text)
		if _, err := config.ValidateSubscriptionURL(raw); err != nil {
			diag.Record("subscription", err.Error())
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		ui.rememberSubscription(raw, false)
		ui.subNote.SetText(errs.SubscriptionPhase("download"))
		ui.appendLog("info", errs.SubscriptionPhase("download"))
		go func() {
			body, err := config.FetchSubscription(context.Background(), raw)
			fyne.Do(func() {
				if err != nil {
					diag.Record(diag.Category("subscription", err.Error()), err.Error())
					shown := errs.SubscriptionFailure(errs.Friendly(err))
					ui.subNote.SetText(shown)
					ui.appendLog("error", "订阅下载失败: "+err.Error())
					ui.showCopyableError("订阅下载失败", shown, true)
					return
				}
				ui.subNote.SetText(errs.SubscriptionPhase("parse"))
				if ui.importText(body, "订阅") > 0 {
					ui.rememberSubscription(raw, true)
					diag.Record("subscription", "订阅导入成功")
				} else if ui.subNote != nil {
					ui.subNote.SetText("订阅没有导入成功。可以再点「刷新订阅」。")
				}
			})
		}()
	}, ui.win)
}

func (ui *clientUI) probeProfile(id, name, endpoint string) {
	if strings.TrimSpace(endpoint) == "" {
		dialog.ShowError(fmt.Errorf("该节点没有 Endpoint，无法测试延迟"), ui.win)
		return
	}
	ui.appendLog("info", "正在测试「"+name+"」的 Endpoint 延迟（ICMP ping，不是握手）…")
	go func() {
		ms, err := config.ProbeEndpointLatency(endpoint)
		fyne.Do(func() {
			if err != nil {
				if errors.Is(err, config.ErrNoPingReply) {
					_ = config.SetProfileLatency(id, -1)
					ui.refreshProfileSelect()
					dialog.ShowInformation("延迟", name+"：无响应\n\n这是对 Endpoint 主机的一次 ICMP ping，不是 WireGuard 握手，也不会发送私钥。很多服务器不回复 ping，无响应不代表节点不可用。", ui.win)
					return
				}
				diag.Record("latency", err.Error())
				dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
				return
			}
			_ = config.SetProfileLatency(id, ms)
			ui.refreshProfileSelect()
			dialog.ShowInformation("延迟", fmt.Sprintf("%s：%d ms\n\n测量方式：系统 ping 到 Endpoint 主机，不是隧道握手。", name, ms), ui.win)
		})
	}()
}

func (ui *clientUI) importFilePath(path, source string) {
	data, err := os.ReadFile(path)
	if err != nil {
		diag.Record("import", err.Error())
		dialog.ShowError(fmt.Errorf("打开配置文件失败：%s", errs.Friendly(err)), ui.win)
		ui.appendLog("error", "导入失败: "+err.Error())
		return
	}
	ui.importText(string(data), source)
}
