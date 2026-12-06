package ui

import (
	"encoding/json"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"time"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/diag"
	"github.com/user/mywgclient/internal/engine"
	"github.com/user/mywgclient/internal/errs"
	"github.com/user/mywgclient/internal/node"
	"github.com/user/mywgclient/internal/tunnel"
)

func (ui *clientUI) simpleMode() bool {
	return ui.settings == nil || ui.settings.UIMode != "advanced"
}

func (ui *clientUI) onUIMode(label string) {
	if ui.settings == nil {
		ui.settings = config.DefaultSettings()
	}
	want := "simple"
	if label == "高级模式" {
		want = "advanced"
	}
	if ui.settings.UIMode == want {
		ui.applyPage()
		return
	}
	ui.settings.UIMode = want
	_ = config.SaveSettings(ui.settings)
	ui.applyPage()
	ui.refreshModeNote()
	ui.refreshCurrentNode()
	if want == "simple" {
		ui.appendLog("info", "已切换到简单模式。未连接时，点「连接」会自动选择节点。正在连接或已连接时，这次切换在下次连接才生效。")
	} else {
		ui.appendLog("info", "已切换到高级模式。可以手动选择节点、编辑配置、查看日志和路由。正在连接或已连接时，这次切换在下次连接才生效。")
	}
	ui.refreshModeNote()
}

func (ui *clientUI) refreshModeNote() {
	if ui.modeNote == nil {
		return
	}
	state := "未连接"
	switch ui.sessionStatus {
	case tunnel.StatusConnected:
		state = "已连接"
	case tunnel.StatusConnecting:
		state = "正在连接"
	case tunnel.StatusTesting:
		state = "正在测试配置"
	default:
		if ui.connectFailed {
			state = "连接失败"
		}
	}
	if ui.simpleMode() {
		ui.modeNote.SetText("当前：简单模式（" + state + "）。一键连接会自动选择节点（有延迟用最快的，否则用默认节点）。切换模式不会打断这次连接，下次连接才按新模式选择。")
		return
	}
	ui.modeNote.SetText("当前：高级模式（" + state + "）。请手动选择节点。可以编辑配置、查看日志和路由规则。切换模式不会打断这次连接，下次连接才按新模式选择。")
}

func (ui *clientUI) showRecentLogs() {
	raw, err := diag.ReadRaw()
	if err != nil {
		dialog.ShowError(fmt.Errorf("无法读取最近日志：%s", errs.Friendly(err)), ui.win)
		return
	}
	header := widget.NewLabel(diag.FeedbackHowTo())
	header.Wrapping = fyne.TextWrapWord
	category := widget.NewSelect([]string{"全部", "连接", "解析", "订阅", "缺少程序", "下载"}, nil)
	category.SetSelected("全部")
	search := widget.NewEntry()
	search.SetPlaceHolder("搜索日志")
	body := widget.NewMultiLineEntry()
	body.Wrapping = fyne.TextWrapWord
	body.Disable()
	refresh := func() {
		body.SetText(diag.FilterFeedback(raw, category.Selected, search.Text))
	}
	category.OnChanged = func(string) { refresh() }
	search.OnChanged = func(string) { refresh() }
	refresh()
	copyLog := widget.NewButton("复制可见日志", func() {
		ui.app.Clipboard().SetContent(diag.FilterFeedback(raw, category.Selected, search.Text))
		ui.appendLog("info", "已复制最近日志。内容已脱敏，只在本机，不会上传。")
	})
	copyReport := widget.NewButton("复制问题报告", func() {
		snippet := diag.FilterFeedback(raw, category.Selected, search.Text)
		kind := "日志"
		action := "查看最近日志"
		errText := ""
		if ui.failDetail != nil {
			errText = ui.failDetail.Text
		}
		if errText != "" {
			kind = errs.FailureKindLabel(errs.FailureKind(errText))
			action = "连接"
		}
		report := diag.ProblemReport(time.Now(), "桌面", action, kind, errText, snippet, ui.issueContext())
		ui.app.Clipboard().SetContent(report)
		diag.Record("feedback", "已复制问题报告")
		ui.appendLog("info", "已复制问题报告。请粘贴到 GitHub Issue。本阶段不会上传。")
	})
	top := container.NewVBox(header, category, search, container.NewHBox(copyLog, copyReport))
	content := container.NewBorder(top, nil, nil, nil, container.NewScroll(body))
	d := dialog.NewCustom("最近日志", "关闭", content, ui.win)
	d.Resize(fyne.NewSize(720, 560))
	d.Show()
}

func (ui *clientUI) issueContext() diag.IssueContext {
	status := ""
	if ui.statusLabel != nil {
		status = strings.TrimSpace(ui.statusLabel.Text)
	}
	last := strings.TrimSpace(ui.lastAction)
	if last == "" {
		last = "打开应用"
	}
	return diag.IssueContext{Status: status, LastAction: last, Summary: ui.configSummary()}
}

func (ui *clientUI) configSummary() string {
	simple := ui.simpleMode()
	route := "split"
	hasSub := false
	if ui.settings != nil {
		if ui.settings.RouteMode == "global" {
			route = "global"
		}
		hasSub = strings.TrimSpace(ui.settings.SubscriptionURL) != ""
	}
	nodes := 0
	protocol := ""
	endpoint := ""
	if list, _, err := config.ListProfiles(); err == nil {
		nodes = len(list)
		for _, p := range list {
			if p.ID == ui.activeProfile {
				protocol = p.Protocol
				endpoint = p.Endpoint
				break
			}
		}
	}
	_, err := engine.FindBinary()
	return diag.ConfigSummary(simple, route, nodes, err == nil, hasSub, protocol, endpoint)
}

func (ui *clientUI) noteMissingEngine() {
	if _, err := engine.FindBinary(); err != nil {
		ui.appendLog("warn", errs.Friendly(err))
		diag.Record(diag.Category("connect", err.Error()), err.Error())
	}
}

func (ui *clientUI) applyPage() {
	if ui.pageHost == nil {
		return
	}
	page := ui.advancedBody
	if ui.simpleMode() {
		page = ui.simpleBody
	}
	if page == nil {
		return
	}
	ui.pageHost.Objects = []fyne.CanvasObject{page}
	ui.pageHost.Refresh()
}

func (ui *clientUI) refreshCurrentNode() {
	if ui.currentNode == nil {
		return
	}
	list, def, err := config.ListProfiles()
	if err != nil || len(list) == 0 {
		ui.currentNode.SetText("当前节点：还没有节点。请先用剪贴板、粘贴或订阅导入。若提示缺少 sing-box，点「复制获取命令」。")
		if ui.latencyBtn != nil {
			ui.latencyBtn.SetText(errs.LatencyMark(0, false))
		}
		return
	}
	id := ui.activeProfile
	note := ""
	if ui.simpleMode() {
		id = node.Pick(list, def, ui.activeProfile)
		note = "（简单模式自动选择）"
	}
	if id == "" {
		id = def
	}
	fastestID := ""
	fastest := 0
	for _, p := range list {
		if p.LatencyMs > 0 && (fastest == 0 || p.LatencyMs < fastest) {
			fastest = p.LatencyMs
			fastestID = p.ID
		}
	}
	for _, p := range list {
		if p.ID != id {
			continue
		}
		proto := p.Protocol
		if proto == "" {
			proto = "wireguard"
		}
		where := p.Endpoint
		if where == "" {
			where = "—"
		}
		mark := errs.LatencyMark(p.LatencyMs, p.ID == fastestID && p.LatencyMs > 0)
		ui.currentNode.SetText(fmt.Sprintf("当前节点：%s · %s · %s · %s %s", p.Name, proto, where, mark, note))
		if ui.latencyBtn != nil {
			ui.latencyBtn.SetText(mark)
		}
		return
	}
	ui.currentNode.SetText("当前节点：还没有节点。请先用剪贴板、粘贴或订阅导入。若提示缺少 sing-box，点「复制获取命令」。")
	if ui.latencyBtn != nil {
		ui.latencyBtn.SetText(errs.LatencyMark(0, false))
	}
}

func (ui *clientUI) nodeForConnect() (*node.Node, error) {
	if ui.simpleMode() {
		list, def, err := config.ListProfiles()
		if err != nil {
			return nil, err
		}
		if id := node.Pick(list, def, ui.activeProfile); id != "" {
			n, lerr := node.Load(id)
			if lerr != nil {
				return nil, lerr
			}
			ui.rememberSelection(id)
			ui.showNode(n)
			return n, nil
		}
	}
	return ui.selectedNode()
}

func (ui *clientUI) selectedNode() (*node.Node, error) {
	if ui.activeProfile != "" {
		n, err := node.Load(ui.activeProfile)
		if err == nil {
			if n.Protocol == node.ProtocolWireGuard {
				if cfg, ferr := ui.formConfig(); ferr == nil {
					edited, eerr := node.FromConfig(cfg)
					if eerr == nil {
						edited.Name = n.Name
						return edited, nil
					}
				}
			}
			return n, nil
		}
	}
	cfg, err := ui.formConfig()
	if err != nil {
		return nil, err
	}
	return node.FromConfig(cfg)
}

func (ui *clientUI) loadAllNodes() ([]*node.Node, error) {
	list, _, err := config.ListProfiles()
	if err != nil {
		return nil, err
	}
	out := make([]*node.Node, 0, len(list))
	for _, p := range list {
		n, lerr := node.Load(p.ID)
		if lerr != nil {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

func (ui *clientUI) showNode(n *node.Node) {
	if n == nil {
		return
	}
	if n.Protocol == node.ProtocolWireGuard {
		if cfg, err := n.WireGuardConfig(); err == nil {
			ui.applyConfig(cfg)
		}
	} else {
		ui.endpoint.SetText(n.Endpoint())
		ui.publicKey.SetText("")
		ui.privateKey.SetText("")
		ui.address.SetText("")
		ui.allowedIPs.SetText("")
	}
	ui.refreshCurrentNode()
}

func (ui *clientUI) routeModeName() string {
	if ui.routeMode() == tunnel.RouteModeGlobal {
		return "global"
	}
	return "split"
}

func (ui *clientUI) showGeneratedConfig() {
	n, err := ui.selectedNode()
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	text, err := node.Generate(n, ui.routeModeName())
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	ui.showTextDialog("sing-box 配置", text+"\n这份配置只在本机使用，不会上传。")
}

func (ui *clientUI) showRouteRules() {
	n, err := ui.selectedNode()
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	text, err := node.Generate(n, ui.routeModeName())
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(text), &doc); err != nil {
		dialog.ShowError(fmt.Errorf("sing-box 配置无效"), ui.win)
		return
	}
	route, _ := json.MarshalIndent(doc["route"], "", "  ")
	hint := "分流：WireGuard 只路由 AllowedIPs 里的非默认网段，其他协议绕过局域网。全局：流量进入所选节点。"
	ui.showTextDialog("路由规则", hint+"\n\n"+string(route))
}

func (ui *clientUI) editNodeText() {
	initial := ""
	if n, err := ui.selectedNode(); err == nil {
		if n.Protocol == node.ProtocolWireGuard {
			if cfg, cerr := n.WireGuardConfig(); cerr == nil {
				initial = cfg.MarshalWGQuick()
			}
		} else {
			body, _ := json.MarshalIndent(n, "", "  ")
			initial = string(body)
		}
	}
	entry := widget.NewMultiLineEntry()
	entry.SetText(initial)
	entry.Wrapping = fyne.TextWrapWord
	entry.SetMinRowsVisible(16)
	hint := widget.NewLabel("可粘贴一个节点：wg-quick、分享链接，或本应用保存的节点 JSON。保存后替换当前节点。")
	hint.Wrapping = fyne.TextWrapWord
	content := container.NewBorder(hint, nil, nil, nil, entry)
	d := dialog.NewCustomConfirm("编辑节点配置", "保存", "取消", content, func(ok bool) {
		if !ok {
			return
		}
		parsed, err := node.Parse(entry.Text)
		if err != nil {
			diag.Record(diag.Category("parse", err.Error()), err.Error())
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		if len(parsed.Nodes) != 1 {
			dialog.ShowError(fmt.Errorf("请一次编辑一个节点"), ui.win)
			return
		}
		id, err := node.Save(ui.activeProfile, parsed.Nodes[0])
		if err != nil {
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		ui.rememberSelection(id)
		ui.showNode(parsed.Nodes[0])
		ui.appendLog("info", "已更新节点 "+parsed.Nodes[0].Name)
	}, ui.win)
	d.Resize(fyne.NewSize(640, 520))
	d.Show()
}

func (ui *clientUI) showTextDialog(title, text string) {
	entry := widget.NewMultiLineEntry()
	entry.SetText(text)
	entry.Wrapping = fyne.TextWrapWord
	scroll := container.NewScroll(entry)
	scroll.SetMinSize(fyne.NewSize(640, 420))
	d := dialog.NewCustom(title, "关闭", scroll, ui.win)
	d.Resize(fyne.NewSize(700, 520))
	d.Show()
}
