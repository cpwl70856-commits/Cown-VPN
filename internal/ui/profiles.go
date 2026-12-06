package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/errs"
	"github.com/user/mywgclient/internal/node"
)

func (ui *clientUI) refreshProfileSelect() {
	list, defID, err := config.ListProfiles()
	if err != nil {
		ui.appendLog("warn", "读取档案列表失败: "+err.Error())
		return
	}
	names := make([]string, 0, len(list)+1)
	ids := make([]string, 0, len(list)+1)
	names = append(names, "（当前表单）")
	ids = append(ids, "")
	selected := "（当前表单）"
	fastestID := ""
	fastest := 0
	for _, p := range list {
		if p.LatencyMs > 0 && (fastest == 0 || p.LatencyMs < fastest) {
			fastest = p.LatencyMs
			fastestID = p.ID
		}
	}
	for _, p := range list {
		label := p.Name
		if p.ID == defID {
			label += " ★"
		}
		if strings.TrimSpace(p.Endpoint) == "" && p.LatencyMs == 0 {
			label += " · 无地址"
		} else {
			label += " · " + errs.LatencyMark(p.LatencyMs, p.ID == fastestID && p.LatencyMs > 0)
		}
		names = append(names, label)
		ids = append(ids, p.ID)
		if ui.activeProfile != "" && p.ID == ui.activeProfile {
			selected = label
		} else if ui.activeProfile == "" && p.ID == defID {
			selected = label
			ui.activeProfile = defID
		}
	}
	ui.profileIDs = ids
	ui.profileSelect.Options = names
	ui.profileSelect.SetSelected(selected)
	ui.profileSelect.Refresh()
	ui.refreshCurrentNode()
}

func (ui *clientUI) onProfileSelected(name string) {
	if name == "" || name == "（当前表单）" {
		return
	}
	// Map display name back to id.
	idx := -1
	for i, opt := range ui.profileSelect.Options {
		if opt == name {
			idx = i
			break
		}
	}
	if idx < 0 || idx >= len(ui.profileIDs) {
		return
	}
	id := ui.profileIDs[idx]
	if id == "" || id == ui.activeProfile {
		return
	}
	n, err := node.Load(id)
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	ui.rememberSelection(id)
	ui.showNode(n)
	ui.appendLog("info", "已切换节点: "+n.Name)
}

func (ui *clientUI) loadInitialProfile() {
	_ = config.EnsureMigratedProfile()
	ui.refreshProfileSelect()
	if ui.settings != nil && ui.settings.SelectedProfileID != "" {
		n, err := node.Load(ui.settings.SelectedProfileID)
		if err == nil {
			ui.rememberSelection(ui.settings.SelectedProfileID)
			ui.showNode(n)
			ui.refreshProfileSelect()
			ui.appendLog("info", "已加载上次选择的节点: "+n.Name)
			return
		}
	}
	if ui.settings != nil && ui.settings.DefaultProfileID != "" {
		if n, err := node.Load(ui.settings.DefaultProfileID); err == nil {
			ui.rememberSelection(ui.settings.DefaultProfileID)
			ui.showNode(n)
			ui.refreshProfileSelect()
			ui.appendLog("info", "已加载默认节点: "+n.Name)
			return
		}
	}
	list, defID, _ := config.ListProfiles()
	if defID != "" {
		if n, err := node.Load(defID); err == nil {
			ui.rememberSelection(defID)
			ui.showNode(n)
			ui.refreshProfileSelect()
			ui.appendLog("info", "已加载默认节点: "+n.Name)
			return
		}
	}
	if len(list) > 0 {
		if n, err := node.Load(list[0].ID); err == nil {
			ui.rememberSelection(list[0].ID)
			ui.showNode(n)
			ui.refreshProfileSelect()
			ui.appendLog("info", "已加载节点: "+n.Name)
			return
		}
	}
	// Fall back to legacy profile.conf
	path, err := config.DefaultProfilePath()
	if err != nil {
		return
	}
	cfg, err := config.LoadFile(path)
	if err != nil {
		ui.appendLog("info", "尚无已保存配置（可通过向导或导入创建）")
		return
	}
	ui.applyConfig(cfg)
	ui.appendLog("info", "已加载 "+path)
}

func (ui *clientUI) saveCurrentToProfile() {
	cfg, err := ui.formConfig()
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	nameEntry := widget.NewEntry()
	nameEntry.SetText(cfg.Name)
	if nameEntry.Text == "" || nameEntry.Text == "profile" {
		nameEntry.SetText("我的配置")
	}
	form := widget.NewForm(widget.NewFormItem("档案名称", nameEntry))
	dialog.ShowCustomConfirm("保存到档案", "保存", "取消", form, func(ok bool) {
		if !ok {
			return
		}
		name := strings.TrimSpace(nameEntry.Text)
		id, err := config.SaveNamedProfile(ui.activeProfile, name, cfg)
		if err != nil {
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		ui.rememberSelection(id)
		ui.settings.RouteMode = string(ui.routeMode())
		ui.settings.AutoReconnect = ui.autoReconnect.Checked
		ui.settings.SelectedProfileID = id
		_ = config.SaveSettings(ui.settings)
		ui.refreshProfileSelect()
		ui.appendLog("info", "已保存节点: "+name)
		dialog.ShowInformation("保存成功", "档案「"+name+"」已保存。", ui.win)
	}, ui.win)
}

func (ui *clientUI) showProfileManager() {
	list, defID, err := config.ListProfiles()
	if err != nil {
		dialog.ShowError(err, ui.win)
		return
	}
	if len(list) == 0 {
		dialog.ShowInformation("节点", "还没有节点。请先导入配置、二维码或订阅链接。", ui.win)
		return
	}

	options := make([]string, 0, len(list))
	idByLabel := map[string]string{}
	nameByID := map[string]string{}
	markByID := map[string]string{}
	fastestID := ""
	fastest := 0
	for _, p := range list {
		if p.LatencyMs > 0 && (fastest == 0 || p.LatencyMs < fastest) {
			fastest = p.LatencyMs
			fastestID = p.ID
		}
	}
	for _, p := range list {
		label := p.Name
		if p.ID == defID {
			label += " ★默认"
		}
		mark := errs.LatencyMark(p.LatencyMs, p.ID == fastestID && p.LatencyMs > 0)
		label += " · " + mark
		options = append(options, label)
		idByLabel[label] = p.ID
		nameByID[p.ID] = p.Name
		markByID[p.ID] = mark
	}
	sel := widget.NewSelect(options, nil)
	latencyBtn := widget.NewButton(errs.LatencyMark(0, false), nil)
	sel.OnChanged = func(label string) {
		if mark := markByID[idByLabel[label]]; mark != "" {
			latencyBtn.SetText(mark)
		}
	}
	sel.SetSelected(options[0])

	renameBtn := widget.NewButton("重命名", func() {
		id := idByLabel[sel.Selected]
		if id == "" {
			return
		}
		entry := widget.NewEntry()
		entry.SetText(nameByID[id])
		dialog.ShowCustomConfirm("重命名", "确定", "取消", entry, func(ok bool) {
			if !ok {
				return
			}
			if err := config.RenameProfile(id, entry.Text); err != nil {
				dialog.ShowError(err, ui.win)
				return
			}
			ui.appendLog("info", "已重命名档案")
			ui.refreshProfileSelect()
			ui.showProfileManager()
		}, ui.win)
	})
	defaultBtn := widget.NewButton("设为默认", func() {
		id := idByLabel[sel.Selected]
		if id == "" {
			return
		}
		if err := config.SetDefaultProfile(id); err != nil {
			dialog.ShowError(err, ui.win)
			return
		}
		ui.rememberSelection(id)
		ui.appendLog("info", "已设为默认节点")
		ui.refreshProfileSelect()
		ui.showProfileManager()
	})
	deleteBtn := widget.NewButton("删除", func() {
		id := idByLabel[sel.Selected]
		if id == "" {
			return
		}
		dialog.ShowConfirm("删除档案", "确定删除选中档案？此操作不可恢复。", func(ok bool) {
			if !ok {
				return
			}
			if err := config.DeleteProfile(id); err != nil {
				dialog.ShowError(err, ui.win)
				return
			}
			if ui.activeProfile == id {
				ui.activeProfile = ""
				if ui.settings != nil {
					ui.settings.SelectedProfileID = ""
					_ = config.SaveSettings(ui.settings)
				}
				_, def, _ := config.ListProfiles()
				if def != "" {
					if n, lerr := node.Load(def); lerr == nil {
						ui.rememberSelection(def)
						ui.showNode(n)
					}
				}
			}
			ui.appendLog("info", "已删除节点")
			ui.refreshProfileSelect()
		}, ui.win)
	})
	exportBtn := widget.NewButton("导出 .conf…", func() {
		id := idByLabel[sel.Selected]
		if id == "" {
			return
		}
		dialog.ShowFileSave(func(uc fyne.URIWriteCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			defer uc.Close()
			path := uc.URI().Path()
			if !strings.HasSuffix(strings.ToLower(path), ".conf") {
				path += ".conf"
			}
			if err := config.ExportProfile(id, path); err != nil {
				dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
				return
			}
			ui.appendLog("info", "档案已导出到 "+path)
		}, ui.win)
	})
	switchBtn := widget.NewButton("切换到此档案", func() {
		id := idByLabel[sel.Selected]
		if id == "" {
			return
		}
		n, err := node.Load(id)
		if err != nil {
			dialog.ShowError(err, ui.win)
			return
		}
		ui.rememberSelection(id)
		ui.showNode(n)
		ui.refreshProfileSelect()
		ui.appendLog("info", "已切换节点: "+n.Name)
	})
	latencyBtn.OnTapped = func() {
		id := idByLabel[sel.Selected]
		if id == "" {
			return
		}
		n, err := node.Load(id)
		if err != nil {
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		ui.probeProfile(id, n.Name, n.Endpoint())
	}

	hint := widget.NewLabel("延迟按钮会显示「未测 · 点此刷新」或「优先」。选中节点后点它即可重测，不必再找单独的「刷新延迟」。这是 ICMP ping，不是握手。")
	hint.Wrapping = fyne.TextWrapWord
	body := container.NewVBox(
		widget.NewLabel("选择节点："),
		sel,
		hint,
		container.NewHBox(switchBtn, defaultBtn, renameBtn, deleteBtn, exportBtn, latencyBtn),
	)
	d := dialog.NewCustom("管理节点", "关闭", body, ui.win)
	d.Resize(fyne.NewSize(640, 240))
	d.Show()
}
