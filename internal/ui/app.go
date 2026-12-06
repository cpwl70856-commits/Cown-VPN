// Package ui provides the Fyne desktop interface for mywgclient.
package ui

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/user/mywgclient/internal/config"
	"github.com/user/mywgclient/internal/crypto"
	"github.com/user/mywgclient/internal/diag"
	"github.com/user/mywgclient/internal/engine"
	"github.com/user/mywgclient/internal/errs"
	"github.com/user/mywgclient/internal/node"
	"github.com/user/mywgclient/internal/platform"
	"github.com/user/mywgclient/internal/tunnel"
)

const connectTimeout = 20 * time.Second
const handshakeTestTimeout = 15 * time.Second

// Run launches the mywgclient window and blocks until quit.
func Run() {
	tunnel.GuardPanic(func() {
		a := app.NewWithID("com.user.mywgclient")
		a.SetIcon(theme.ComputerIcon())
		applySystemTheme(a)

		w := a.NewWindow("Cown VPN")
		w.Resize(fyne.NewSize(880, 820))

		tun := tunnel.New()
		ui := newClientUI(a, w, tun)
		w.SetContent(ui.build())
		ui.setupTray()
		ui.setupDragDrop()
		ui.appendLog("info", "就绪。简单模式一键连接；高级模式可管理节点、查看日志和路由。导入支持 WireGuard、Clash、sing-box 和常见分享链接。")
		ui.noteMissingEngine()
		ui.refreshPrivilegeBanner()
		_ = config.EnsureMigratedProfile()
		ui.loadInitialProfile()

		w.SetCloseIntercept(func() {
			if ui.settings != nil && ui.settings.MinimizeToTray {
				w.Hide()
				ui.appendLog("info", "已最小化到系统托盘（托盘菜单可退出并清理路由）。")
				return
			}
			ui.quitApp()
		})

		w.Show()
		if ui.shouldShowOnboarding() {
			ui.showOnboarding()
		} else if ui.shouldShowWizard() {
			ui.showWizard()
		}
		a.Run()
		tunnel.ForceCleanup("app-exit")
	})
}

type clientUI struct {
	app    fyne.App
	win    fyne.Window
	tun    *tunnel.Tunnel
	mu     sync.Mutex
	logBuf strings.Builder
	logs   []logLine

	settings *config.Settings
	plat     platform.Info

	statusLabel   *widget.Label
	statusDot     *widget.Label
	progress      *widget.ProgressBarInfinite
	virtIP        *widget.Label
	rxLabel       *widget.Label
	txLabel       *widget.Label
	rateLabel     *widget.Label
	handshakeLbl  *widget.Label
	connectedLbl  *widget.Label
	logEntry      *widget.Entry
	logFilter     *widget.Select
	privBanner    *widget.Label
	routeSelect   *widget.Select
	pubDerived    *widget.Label
	autoReconnect *widget.Check
	autostartChk  *widget.Check
	profileSelect *widget.Select
	profileIDs    []string
	activeProfile string

	privateKey *widget.Entry
	address    *widget.Entry
	endpoint   *widget.Entry
	publicKey  *widget.Entry
	allowedIPs *widget.Entry
	psk        *widget.Entry
	keepalive  *widget.Entry
	listenPort *widget.Entry
	mtu        *widget.Entry

	connectBtn      *widget.Button
	statsStop       chan struct{}
	watchStop       chan struct{}
	userStop        bool
	connecting      sync.Mutex // prevent double-connect races from tray+button
	sessionStatus   tunnel.Status
	engineSess      *engine.Session
	modeSelect      *widget.Select
	modeNote        *widget.Label
	failDetail      *widget.Label
	subNote         *widget.Label
	connectFailed   bool
	failBox         *fyne.Container
	connectTickStop chan struct{}
	connectStarted  time.Time
	connectDetail   string
	subBusy         bool
	pageHost        *fyne.Container
	simpleBody      fyne.CanvasObject
	advancedBody    fyne.CanvasObject
	currentNode     *widget.Label
	latencyBtn      *widget.Button
	lastAction      string

	trayStatus     *fyne.MenuItem
	trayConnect    *fyne.MenuItem
	trayDisconnect *fyne.MenuItem
}

type logLine struct {
	Level string
	Text  string
}

func newClientUI(a fyne.App, w fyne.Window, t *tunnel.Tunnel) *clientUI {
	s, err := config.LoadSettings()
	if err != nil {
		s = config.DefaultSettings()
	}
	ui := &clientUI{app: a, win: w, tun: t, settings: s, plat: platform.Snapshot()}
	ui.statusDot = widget.NewLabel("○")
	ui.statusLabel = widget.NewLabel("未连接")
	ui.progress = widget.NewProgressBarInfinite()
	ui.progress.Hide()
	ui.virtIP = widget.NewLabel("—")
	ui.rxLabel = widget.NewLabel("↓ 0 B")
	ui.txLabel = widget.NewLabel("↑ 0 B")
	ui.rateLabel = widget.NewLabel("速率 —")
	ui.handshakeLbl = widget.NewLabel("最近握手: —")
	ui.connectedLbl = widget.NewLabel("已连接时长: —")
	ui.logEntry = widget.NewMultiLineEntry()
	ui.logEntry.SetMinRowsVisible(6)
	ui.logEntry.Wrapping = fyne.TextWrapWord
	ui.logEntry.Disable()
	ui.privBanner = widget.NewLabel("")
	ui.privBanner.Wrapping = fyne.TextWrapWord
	ui.pubDerived = widget.NewLabel("本地公钥: （输入私钥后自动派生）")
	ui.pubDerived.Wrapping = fyne.TextWrapBreak

	ui.privateKey = widget.NewPasswordEntry()
	ui.privateKey.SetPlaceHolder("本机私钥 PrivateKey（base64）")
	ui.privateKey.OnChanged = func(s string) {
		ui.updateDerivedPublic(s)
	}
	ui.address = widget.NewEntry()
	ui.address.SetPlaceHolder("10.8.0.2/24")
	ui.address.SetText("10.8.0.2/24")
	ui.endpoint = widget.NewEntry()
	ui.endpoint.SetPlaceHolder("vpn.example.com:51820")
	ui.publicKey = widget.NewEntry()
	ui.publicKey.SetPlaceHolder("服务器公钥 PublicKey（base64）")
	ui.allowedIPs = widget.NewEntry()
	ui.allowedIPs.SetText("10.8.0.0/24")
	ui.psk = widget.NewPasswordEntry()
	ui.psk.SetPlaceHolder("可选预共享密钥 PresharedKey")
	ui.keepalive = widget.NewEntry()
	ui.keepalive.SetText("25")
	ui.listenPort = widget.NewEntry()
	ui.listenPort.SetPlaceHolder("0 = 系统分配")
	ui.mtu = widget.NewEntry()
	ui.mtu.SetText("1420")

	ui.autoReconnect = widget.NewCheck("断线自动重连", func(on bool) {
		if ui.settings == nil {
			ui.settings = config.DefaultSettings()
		}
		ui.settings.AutoReconnect = on
		_ = config.SaveSettings(ui.settings)
		if on {
			ui.appendLog("info", "已开启自动重连：隧道异常断开后将尝试重新连接。")
		} else {
			ui.appendLog("info", "已关闭自动重连。")
		}
	})
	if s != nil && s.AutoReconnect {
		ui.autoReconnect.SetChecked(true)
	}

	ui.autostartChk = widget.NewCheck("开机自启（尽力）", func(on bool) {
		ui.toggleAutostart(on)
	})
	if st := platform.AutostartStatus(); st.Enabled {
		ui.autostartChk.SetChecked(true)
	}

	level := "全部"
	if s != nil {
		switch s.LogLevel {
		case "info":
			level = "信息+"
		case "warn":
			level = "警告+"
		case "error":
			level = "仅错误"
		}
	}
	ui.logFilter = widget.NewSelect([]string{"全部", "信息+", "警告+", "仅错误"}, func(v string) {
		if ui.settings == nil {
			ui.settings = config.DefaultSettings()
		}
		switch v {
		case "信息+":
			ui.settings.LogLevel = "info"
		case "警告+":
			ui.settings.LogLevel = "warn"
		case "仅错误":
			ui.settings.LogLevel = "error"
		default:
			ui.settings.LogLevel = "all"
		}
		_ = config.SaveSettings(ui.settings)
		ui.refreshLogView()
	})
	ui.logFilter.SetSelected(level)

	mode := "分流模式 (split)"
	if s != nil && s.RouteMode == string(tunnel.RouteModeGlobal) {
		mode = "全局模式 (global)"
	}
	ui.routeSelect = widget.NewSelect([]string{"分流模式 (split)", "全局模式 (global)"}, func(v string) {
		if ui.settings == nil {
			ui.settings = config.DefaultSettings()
		}
		if strings.Contains(v, "global") {
			ui.settings.RouteMode = string(tunnel.RouteModeGlobal)
			ui.allowedIPs.SetText("0.0.0.0/0")
			ui.appendLog("info", "已切换为全局模式：连接时安装 0.0.0.0/1 与 128.0.0.0/1；断开必清理。")
		} else {
			ui.settings.RouteMode = string(tunnel.RouteModeSplit)
			if strings.TrimSpace(ui.allowedIPs.Text) == "0.0.0.0/0" {
				ui.allowedIPs.SetText("10.8.0.0/24")
			}
			ui.appendLog("info", "已切换为分流模式：仅路由 AllowedIPs 中的网段。")
		}
		_ = config.SaveSettings(ui.settings)
	})
	ui.routeSelect.SetSelected(mode)

	ui.profileSelect = widget.NewSelect([]string{}, func(name string) {
		ui.onProfileSelected(name)
	})
	ui.refreshProfileSelect()

	ui.connectBtn = widget.NewButton("连接", ui.toggleConnect)
	ui.connectBtn.Importance = widget.HighImportance
	ui.failDetail = widget.NewLabel("")
	ui.failDetail.Wrapping = fyne.TextWrapWord
	ui.failDetail.Hide()
	ui.failBox = container.NewHBox()
	ui.failBox.Hide()
	ui.subNote = widget.NewLabel("")
	ui.subNote.Wrapping = fyne.TextWrapWord
	ui.setStatus(tunnel.StatusDisconnected)
	return ui
}

func (ui *clientUI) build() fyne.CanvasObject {
	header := container.NewVBox(
		container.NewHBox(
			ui.statusDot,
			ui.statusLabel,
			widget.NewLabel("  |  虚拟 IP:"),
			ui.virtIP,
			widget.NewLabel("  |  "),
			ui.rxLabel,
			widget.NewLabel("  "),
			ui.txLabel,
			widget.NewLabel("  |  "),
			ui.rateLabel,
		),
		container.NewHBox(ui.handshakeLbl, widget.NewLabel("  |  "), ui.connectedLbl),
		ui.progress,
		ui.failDetail,
		ui.failBox,
		ui.privBanner,
	)

	form := widget.NewForm(
		widget.NewFormItem("节点", ui.profileSelect),
		widget.NewFormItem("私钥 PrivateKey", ui.privateKey),
		widget.NewFormItem("派生公钥", ui.pubDerived),
		widget.NewFormItem("地址 Address", ui.address),
		widget.NewFormItem("服务器 Endpoint", ui.endpoint),
		widget.NewFormItem("服务器公钥", ui.publicKey),
		widget.NewFormItem("AllowedIPs", ui.allowedIPs),
		widget.NewFormItem("路由模式", ui.routeSelect),
		widget.NewFormItem("自动重连", ui.autoReconnect),
		widget.NewFormItem("开机自启", ui.autostartChk),
		widget.NewFormItem("PresharedKey", ui.psk),
		widget.NewFormItem("Keepalive (秒)", ui.keepalive),
		widget.NewFormItem("Listen Port", ui.listenPort),
		widget.NewFormItem("MTU", ui.mtu),
	)

	wizardBtn := widget.NewButton("快速向导", ui.showWizard)
	clipBtn := widget.NewButton("剪贴板一键导入", ui.importFromClipboard)
	pasteBtn := widget.NewButton("粘贴配置…", ui.pasteConfDialog)
	qrBtn := widget.NewButton("导入二维码图片…", ui.importQRImage)
	importBtn := widget.NewButton("导入 .conf…", ui.importConf)
	exportBtn := widget.NewButton("导出 .conf…", ui.exportConf)

	profilesBtn := widget.NewButton("管理节点…", ui.showProfileManager)
	subBtn := widget.NewButton("订阅链接…", ui.importSubscriptionDialog)
	copyIPBtn := widget.NewButton("复制虚拟 IP", ui.copyVirtualIP)
	logsBtn := widget.NewButton("详细日志", ui.showLogsDialog)
	diagBtn := widget.NewButton("连接诊断", ui.runDiagnostics)
	testCfgBtn := widget.NewButton("测试配置", ui.testConfig)
	testTUNBtn := widget.NewButton("测试 TUN", ui.testTUN)
	sudoBtn := widget.NewButton("复制提权命令", ui.copySudoCommand)
	saveBtn := widget.NewButton("保存到档案", ui.saveCurrentToProfile)
	loadBtn := widget.NewButton("加载默认档案", ui.loadInitialProfile)
	routeCmdBtn := widget.NewButton("全局路由命令", ui.showGlobalRouteCommands)
	onboardBtn := widget.NewButton("使用说明", ui.showOnboarding)
	exportLogBtn := widget.NewButton("导出日志", ui.exportLogs)
	clearLog := widget.NewButton("清空日志", func() {
		ui.mu.Lock()
		ui.logBuf.Reset()
		ui.logs = nil
		ui.mu.Unlock()
		ui.logEntry.SetText("")
	})

	refreshSub := widget.NewButton("刷新订阅", ui.refreshSubscription)
	recentLogs := widget.NewButton("最近日志", ui.showRecentLogs)
	row1 := container.NewHBox(wizardBtn, clipBtn, pasteBtn, qrBtn, importBtn, subBtn, refreshSub, exportBtn, recentLogs)
	row2 := container.NewHBox(diagBtn, testCfgBtn, testTUNBtn, sudoBtn, routeCmdBtn, copyIPBtn, logsBtn)
	row3 := container.NewHBox(profilesBtn, saveBtn, loadBtn, onboardBtn, exportLogBtn, clearLog,
		widget.NewLabel("日志级别"), ui.logFilter)

	viewCfg := widget.NewButton("查看 sing-box 配置", ui.showGeneratedConfig)
	viewRoute := widget.NewButton("查看路由规则", ui.showRouteRules)
	editRaw := widget.NewButton("编辑节点配置", ui.editNodeText)
	row4 := container.NewHBox(viewCfg, viewRoute, editRaw)

	logBox := container.NewBorder(
		widget.NewLabelWithStyle("日志", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		nil, nil, nil, ui.logEntry,
	)
	ui.advancedBody = container.NewBorder(nil, nil, nil, nil, container.NewVBox(row1, row2, row3, row4, form, logBox))

	simpleHint := widget.NewLabel("一键连接。连接时会依次显示准备、启动隧道、等待响应。连上后显示「可以正常使用」和已连接时长。失败时给出原因和下一步。已测过延迟时自动选最快的节点，否则用默认节点。延迟按钮会写成「未测 · 点此刷新」或「优先」，点它即可重测。")
	simpleHint.Wrapping = fyne.TextWrapWord
	ui.latencyBtn = widget.NewButton("未测 · 点此刷新", ui.refreshVisibleLatency)
	ui.simpleBody = container.NewVBox(
		simpleHint,
		container.NewHBox(
			widget.NewButton("剪贴板导入", ui.importFromClipboard),
			widget.NewButton("粘贴…", ui.pasteConfDialog),
			widget.NewButton("导入文件…", ui.importConf),
			widget.NewButton("订阅链接…", ui.importSubscriptionDialog),
			widget.NewButton("刷新订阅", ui.refreshSubscription),
			ui.latencyBtn,
			widget.NewButton("最近日志", ui.showRecentLogs),
		),
	)

	ui.currentNode = widget.NewLabel("当前节点：还没有节点。请先导入。")
	ui.currentNode.Wrapping = fyne.TextWrapWord
	ui.modeSelect = widget.NewSelect([]string{"简单模式", "高级模式"}, nil)
	if ui.simpleMode() {
		ui.modeSelect.SetSelected("简单模式")
	} else {
		ui.modeSelect.SetSelected("高级模式")
	}
	ui.modeSelect.OnChanged = ui.onUIMode
	ui.modeNote = widget.NewLabel("")
	ui.modeNote.Wrapping = fyne.TextWrapWord
	ui.refreshModeNote()
	ui.pageHost = container.NewMax(ui.simpleBody)
	ui.applyPage()
	ui.refreshCurrentNode()
	ui.refreshSubscriptionNote()

	return container.NewBorder(
		container.NewVBox(
			container.NewHBox(
				widget.NewLabelWithStyle("Cown VPN", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				ui.modeSelect,
				ui.connectBtn,
			),
			header,
			ui.modeNote,
			ui.subNote,
			ui.currentNode,
			widget.NewSeparator(),
		),
		nil, nil, nil,
		ui.pageHost,
	)
}

func (ui *clientUI) setupDragDrop() {
	ui.win.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		for _, u := range uris {
			path := u.Path()
			if path == "" {
				continue
			}
			lower := strings.ToLower(path)
			if strings.HasSuffix(lower, ".conf") || strings.HasSuffix(lower, ".txt") ||
				strings.HasSuffix(lower, ".json") || strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
				ui.importFilePath(path, "拖放文件")
				return
			}
			if strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".jpg") ||
				strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".gif") {
				text, err := config.DecodeQRImage(path)
				if err != nil {
					dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
					return
				}
				ui.importText(text, "拖放二维码")
				return
			}
		}
		dialog.ShowInformation("拖放", "请拖放配置文件（.conf / .txt / .json / .yaml）或二维码图片。", ui.win)
	})
}

func (ui *clientUI) updateDerivedPublic(priv string) {
	priv = strings.TrimSpace(priv)
	if priv == "" {
		ui.pubDerived.SetText("本地公钥: （输入私钥后自动派生）")
		return
	}
	k, err := crypto.ParseKey(priv)
	if err != nil {
		ui.pubDerived.SetText("本地公钥: 私钥格式无效")
		return
	}
	pub, err := crypto.PublicFromPrivate(k)
	if err != nil {
		ui.pubDerived.SetText("本地公钥: 派生失败")
		return
	}
	ui.pubDerived.SetText("本地公钥: " + crypto.KeyToBase64(pub))
}

func (ui *clientUI) routeMode() tunnel.RouteMode {
	if ui.settings != nil && ui.settings.RouteMode == string(tunnel.RouteModeGlobal) {
		return tunnel.RouteModeGlobal
	}
	return tunnel.RouteModeSplit
}

func (ui *clientUI) setStatus(s tunnel.Status) {
	ui.sessionStatus = s
	ui.connectFailed = false
	if ui.failDetail != nil {
		ui.failDetail.SetText("")
		ui.failDetail.Hide()
	}
	ui.hideFailureSteps()
	switch s {
	case tunnel.StatusConnected:
		ui.stopConnectTick()
		ui.statusDot.SetText("●")
		ui.statusLabel.SetText("● 已连接 · 可以正常使用")
		ui.connectBtn.SetText("断开")
		ui.connectBtn.Importance = widget.DangerImportance
		ui.connectBtn.Enable()
		ui.connectBtn.Refresh()
		ui.progress.Stop()
		ui.progress.Hide()
		ui.setFormEnabled(false)
		ui.updateTrayMenu(tunnel.StatusConnected)
	case tunnel.StatusConnecting, tunnel.StatusTesting:
		ui.statusDot.SetText("◐")
		if s == tunnel.StatusTesting {
			ui.stopConnectTick()
			ui.statusLabel.SetText("测试配置中…")
		} else {
			ui.statusLabel.SetText(errs.ConnectingStatus(ui.connectDetail, 0))
			ui.startConnectTick()
		}
		ui.connectBtn.SetText("取消")
		ui.connectBtn.Importance = widget.MediumImportance
		ui.connectBtn.Refresh()
		ui.progress.Show()
		ui.progress.Start()
		ui.setFormEnabled(false)
		ui.updateTrayMenu(s)
	default:
		ui.stopConnectTick()
		ui.statusDot.SetText("○")
		ui.statusLabel.SetText(errs.DisconnectedStatus())
		ui.connectBtn.SetText("连接")
		ui.connectBtn.Importance = widget.HighImportance
		ui.connectBtn.Enable()
		ui.connectBtn.Refresh()
		ui.progress.Stop()
		ui.progress.Hide()
		ui.setFormEnabled(true)
		ui.virtIP.SetText("—")
		ui.rxLabel.SetText("↓ 0 B")
		ui.txLabel.SetText("↑ 0 B")
		ui.rateLabel.SetText("速率 —")
		ui.handshakeLbl.SetText("最近握手: —")
		ui.connectedLbl.SetText("已连接时长: —")
		ui.updateTrayMenu(tunnel.StatusDisconnected)
	}
	ui.refreshModeNote()
}

func (ui *clientUI) showConnectFailed(err error, notify bool) {
	if err == nil {
		return
	}
	ui.setStatus(tunnel.StatusDisconnected)
	ui.connectFailed = true
	friendly := errs.Friendly(err)
	advice := errs.ConnectAdvice(err)
	detail := friendly
	if advice != "" && !strings.Contains(friendly, advice) {
		detail += "\n" + advice
	}
	ui.statusDot.SetText("✕")
	ui.statusLabel.SetText(errs.FailedStatus(err.Error()))
	if ui.failDetail != nil {
		ui.failDetail.SetText(detail)
		ui.failDetail.Show()
	}
	ui.showFailureSteps(err.Error())
	if ui.trayStatus != nil {
		ui.trayStatus.Label = "状态: 连接失败"
		ui.refreshTrayMenu()
	}
	ui.refreshModeNote()
	diag.Record(diag.Category("connect", err.Error()), err.Error())
	ui.appendLog("error", "连接失败: "+err.Error())
	if notify {
		dialog.ShowError(fmt.Errorf("%s", detail), ui.win)
	}
}

func (ui *clientUI) setFormEnabled(on bool) {
	entries := []*widget.Entry{
		ui.privateKey, ui.address, ui.endpoint, ui.publicKey,
		ui.allowedIPs, ui.psk, ui.keepalive, ui.listenPort, ui.mtu,
	}
	for _, e := range entries {
		if on {
			e.Enable()
		} else {
			e.Disable()
		}
	}
	if on {
		ui.routeSelect.Enable()
		ui.autoReconnect.Enable()
		ui.autostartChk.Enable()
		ui.profileSelect.Enable()
	} else {
		ui.routeSelect.Disable()
		ui.autoReconnect.Disable()
		ui.autostartChk.Disable()
		ui.profileSelect.Disable()
	}
}

func (ui *clientUI) appendLog(level, msg string) {
	if level == "" {
		level = "info"
	}
	line := fmt.Sprintf("%s  [%s] %s\n", time.Now().Format("15:04:05"), strings.ToUpper(level), msg)
	ui.mu.Lock()
	ui.logs = append(ui.logs, logLine{Level: level, Text: line})
	ui.logBuf.WriteString(line)
	ui.mu.Unlock()
	ui.refreshLogView()
}

func (ui *clientUI) refreshLogView() {
	min := "all"
	if ui.settings != nil && ui.settings.LogLevel != "" {
		min = ui.settings.LogLevel
	}
	ui.mu.Lock()
	var b strings.Builder
	for _, l := range ui.logs {
		if !logLevelVisible(l.Level, min) {
			continue
		}
		b.WriteString(l.Text)
	}
	text := b.String()
	ui.mu.Unlock()
	ui.logEntry.SetText(text)
	ui.logEntry.CursorRow = strings.Count(text, "\n")
}

func logLevelVisible(level, min string) bool {
	rank := func(l string) int {
		switch strings.ToLower(l) {
		case "error":
			return 3
		case "warn", "warning":
			return 2
		case "info":
			return 1
		default:
			return 0
		}
	}
	switch min {
	case "error":
		return rank(level) >= 3
	case "warn":
		return rank(level) >= 2
	case "info":
		return rank(level) >= 1
	default:
		return true
	}
}

func (ui *clientUI) formConfig() (*config.Config, error) {
	ka, _ := strconv.Atoi(strings.TrimSpace(ui.keepalive.Text))
	lp, _ := strconv.Atoi(strings.TrimSpace(ui.listenPort.Text))
	mtu, _ := strconv.Atoi(strings.TrimSpace(ui.mtu.Text))
	cfg := config.FromForm(
		ui.privateKey.Text,
		ui.address.Text,
		ui.endpoint.Text,
		ui.publicKey.Text,
		ui.allowedIPs.Text,
		ui.psk.Text,
		ka, lp, mtu,
	)
	if ui.activeProfile != "" {
		if _, meta, err := config.LoadNamedProfile(ui.activeProfile); err == nil && meta != nil {
			cfg.Name = meta.Name
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if peer := cfg.PrimaryPeer(); peer != nil && peer.Endpoint == "" {
		return nil, fmt.Errorf("Endpoint 为必填项（例如 vpn.example.com:51820）")
	}
	return cfg, nil
}

func (ui *clientUI) applyConfig(cfg *config.Config) {
	ui.privateKey.SetText(cfg.PrivateKey)
	ui.updateDerivedPublic(cfg.PrivateKey)
	ui.address.SetText(cfg.Address)
	if cfg.ListenPort > 0 {
		ui.listenPort.SetText(strconv.Itoa(cfg.ListenPort))
	} else {
		ui.listenPort.SetText("")
	}
	if cfg.MTU > 0 {
		ui.mtu.SetText(strconv.Itoa(cfg.MTU))
	}
	if p := cfg.PrimaryPeer(); p != nil {
		ui.publicKey.SetText(p.PublicKey)
		ui.endpoint.SetText(p.Endpoint)
		ui.allowedIPs.SetText(strings.Join(p.AllowedIPs, ", "))
		ui.psk.SetText(p.PresharedKey)
		if p.PersistentKeepalive > 0 {
			ui.keepalive.SetText(strconv.Itoa(p.PersistentKeepalive))
		}
		if tunnelHasFull(p.AllowedIPs) {
			ui.routeSelect.SetSelected("全局模式 (global)")
		} else if ui.settings == nil || ui.settings.RouteMode != string(tunnel.RouteModeGlobal) {
			ui.routeSelect.SetSelected("分流模式 (split)")
		}
	}
}

func tunnelHasFull(allowed []string) bool {
	for _, a := range allowed {
		if strings.TrimSpace(a) == "0.0.0.0/0" {
			return true
		}
	}
	return false
}

func (ui *clientUI) noteAction(action string) {
	if strings.TrimSpace(action) == "" {
		return
	}
	ui.lastAction = action
}

func (ui *clientUI) toggleConnect() {
	st := ui.sessionStatus
	if st == tunnel.StatusConnected || st == tunnel.StatusConnecting || st == tunnel.StatusTesting {
		ui.noteAction("断开")
		ui.userStop = true
		ui.stopWatchers()
		if ui.engineSess != nil {
			ui.engineSess.Stop()
			ui.engineSess = nil
		}
		ui.setStatus(tunnel.StatusDisconnected)
		ui.appendLog("info", "已断开 sing-box。")
		return
	}

	ui.noteAction("连接")
	if !ui.connecting.TryLock() {
		ui.appendLog("warn", "连接操作进行中，忽略重复点击。")
		return
	}
	defer ui.connecting.Unlock()

	n, err := ui.nodeForConnect()
	if err != nil {
		ui.showConnectFailed(err, true)
		return
	}
	ui.userStop = false
	ui.beginConnect(n, false)
}

func (ui *clientUI) beginConnect(n *node.Node, isReconnect bool) {
	if ui.sessionStatus != tunnel.StatusDisconnected {
		ui.appendLog("warn", "已有连接/连接中，跳过重复连接。")
		return
	}
	mode := ui.routeMode()
	modeName := "split"
	if mode == tunnel.RouteModeGlobal {
		modeName = "global"
	}
	var text string
	var genErr error
	if ui.simpleMode() {
		group, _ := ui.loadAllNodes()
		if len(group) == 0 {
			group = []*node.Node{n}
		}
		text, genErr = node.GenerateGroup(group, n.Name, modeName)
	} else {
		text, genErr = node.Generate(n, modeName)
	}
	if genErr != nil {
		ui.showConnectFailed(genErr, true)
		return
	}
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = n.Endpoint()
	}
	if name == "" {
		name = "当前节点"
	}
	ui.connectDetail = fmt.Sprintf("%s（%s，%s）", name, n.Protocol, modeLabel(mode))
	ui.setStatus(tunnel.StatusConnecting)
	target := n.Endpoint()
	if target == "" {
		target = n.Name
	}
	if isReconnect {
		ui.appendLog("info", fmt.Sprintf("自动重连 %s（%s，sing-box）…", target, modeLabel(mode)))
	} else {
		ui.appendLog("info", fmt.Sprintf("正在用 sing-box 连接 %s（%s）…", target, modeLabel(mode)))
	}

	go func() {
		sess, err := engine.Start(text)
		fyne.Do(func() {
			if err != nil {
				if ui.userStop {
					ui.setStatus(tunnel.StatusDisconnected)
					return
				}
				ui.showConnectFailed(err, !isReconnect)
				if isReconnect {
					ui.appendLog("warn", "自动重连失败。可手动再连接。")
				}
				return
			}
			ui.engineSess = sess
			ui.setStatus(tunnel.StatusConnected)
			if n.Protocol == node.ProtocolWireGuard && n.WG != nil && len(n.WG.Address) > 0 {
				ui.virtIP.SetText(stripCIDR(n.WG.Address[0]))
			} else {
				ui.virtIP.SetText("tun")
			}
			ui.appendLog("info", fmt.Sprintf("sing-box 已启动：%s（%s）", n.Name, n.Protocol))
			if mode == tunnel.RouteModeGlobal {
				ui.appendLog("info", "全局模式：流量默认进入所选节点。断开时结束 sing-box 进程。")
			}
			if n.Protocol == node.ProtocolWireGuard {
				if cfg, cerr := n.WireGuardConfig(); cerr == nil {
					if err := config.RememberSuccess(cfg, string(mode)); err != nil {
						ui.appendLog("warn", "记住成功配置失败: "+err.Error())
					}
				}
			}
			if s, err := config.LoadSettings(); err == nil {
				ui.settings = s
				ui.autoReconnect.SetChecked(s.AutoReconnect)
			}
			ui.startStats()
			ui.watchEngine(n)
		})
	}()
}

func modeLabel(m tunnel.RouteMode) string {
	if m == tunnel.RouteModeGlobal {
		return "全局"
	}
	return "分流"
}

func stripCIDR(s string) string {
	if i := strings.IndexByte(s, '/'); i >= 0 {
		return s[:i]
	}
	return s
}

func (ui *clientUI) startStats() {
	ui.stopStats()
	ui.statsStop = make(chan struct{})
	stop := ui.statsStop
	started := time.Now()
	if ui.engineSess != nil {
		started = ui.engineSess.StartedAt()
	}
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				fyne.Do(func() {
					ui.rxLabel.SetText("↓ —")
					ui.txLabel.SetText("↑ —")
					ui.rateLabel.SetText("速率由 sing-box 记录")
					ui.handshakeLbl.SetText("引擎: sing-box " + node.SingBoxVersion)
					elapsed := time.Since(started).Round(time.Second)
					ui.connectedLbl.SetText("已连接时长: " + errs.FormatConnected(elapsed))
					if ui.simpleMode() {
						ui.statusDot.SetText("●")
						ui.statusLabel.SetText(errs.ConnectedStatus(elapsed))
					}
					if ui.trayStatus != nil {
						ui.trayStatus.Label = "状态: 已连接 · sing-box"
						ui.refreshTrayMenu()
					}
				})
			}
		}
	}()
}

func trayStatusText(connected bool, st tunnel.RateStats) string {
	if !connected {
		return "状态: 未连接"
	}
	hs := "无握手"
	if st.LastHandshakeUnix > 0 {
		hs = "已握手"
	}
	return fmt.Sprintf("状态: 已连接 · %s · ↓%s", hs, formatBytes(st.RxBytes))
}

func (ui *clientUI) stopStats() {
	if ui.statsStop != nil {
		close(ui.statsStop)
		ui.statsStop = nil
	}
}

func (ui *clientUI) stopWatchers() {
	ui.stopStats()
	if ui.watchStop != nil {
		close(ui.watchStop)
		ui.watchStop = nil
	}
}

func (ui *clientUI) watchEngine(n *node.Node) {
	if ui.watchStop != nil {
		close(ui.watchStop)
		ui.watchStop = nil
	}
	if ui.engineSess == nil {
		return
	}
	wait := ui.engineSess.Done()
	ui.watchStop = make(chan struct{})
	stop := ui.watchStop
	go func() {
		select {
		case <-stop:
			return
		case <-wait:
			fyne.Do(func() {
				if ui.userStop {
					return
				}
				ui.stopStats()
				ui.engineSess = nil
				ui.setStatus(tunnel.StatusDisconnected)
				ui.appendLog("warn", "sing-box 意外退出。")
				if ui.settings == nil || !ui.settings.AutoReconnect || ui.userStop {
					ui.showConnectFailed(fmt.Errorf("sing-box 意外退出"), false)
				}
				if ui.settings != nil && ui.settings.AutoReconnect && !ui.userStop {
					ui.appendLog("info", "将在 3 秒后自动重连…")
					go func() {
						time.Sleep(3 * time.Second)
						fyne.Do(func() {
							if ui.userStop || ui.sessionStatus != tunnel.StatusDisconnected {
								return
							}
							if !ui.autoReconnect.Checked {
								return
							}
							next, err := ui.nodeForConnect()
							if err != nil {
								ui.showConnectFailed(err, false)
								ui.appendLog("warn", "自动重连失败。可手动再连接。")
								return
							}
							_ = n
							ui.beginConnect(next, true)
						})
					}()
				}
			})
		}
	}()
}

func (ui *clientUI) importConf() {
	dialog.ShowFileOpen(func(rc fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		if rc == nil {
			return
		}
		defer rc.Close()
		ui.importFilePath(rc.URI().Path(), "文件")
	}, ui.win)
}

func (ui *clientUI) applyImported(cfg *config.Config, logMsg string) {
	ui.applyConfig(cfg)
	ui.appendLog("info", logMsg)
	if ui.settings == nil {
		ui.settings = config.DefaultSettings()
	}
	ui.settings.WizardCompleted = true
	ui.settings.OnboardingDone = true
	_ = config.SaveSettings(ui.settings)
	name := cfg.Name
	if name == "" || name == "imported" || name == "profile" {
		name = "导入配置"
	}
	id, err := config.SaveNamedProfile(ui.activeProfile, name, cfg)
	if err != nil {
		ui.appendLog("warn", "自动保存档案失败: "+err.Error())
	} else {
		ui.activeProfile = id
		ui.refreshProfileSelect()
	}
}

func (ui *clientUI) exportConf() {
	cfg, err := ui.formConfig()
	if err != nil {
		dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
		return
	}
	dialog.ShowFileSave(func(uc fyne.URIWriteCloser, err error) {
		if err != nil {
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			return
		}
		if uc == nil {
			return
		}
		defer uc.Close()
		path := uc.URI().Path()
		if !strings.HasSuffix(strings.ToLower(path), ".conf") {
			path += ".conf"
		}
		if err := config.SaveFile(path, cfg); err != nil {
			dialog.ShowError(fmt.Errorf("%s", errs.Friendly(err)), ui.win)
			ui.appendLog("error", "导出失败: "+err.Error())
			return
		}
		ui.appendLog("info", "已导出到 "+path)
	}, ui.win)
}

func (ui *clientUI) quitApp() {
	ui.userStop = true
	ui.stopWatchers()
	if ui.engineSess != nil {
		ui.engineSess.Stop()
		ui.engineSess = nil
	}
	_ = ui.tun.Disconnect()
	tunnel.ForceCleanup("quit")
	ui.app.Quit()
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.2f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func formatRate(bps float64) string {
	if bps < 0 {
		bps = 0
	}
	return formatBytes(int64(bps))
}

func formatHandshake(unixSec int64) string {
	if unixSec <= 0 {
		return "尚无（等待握手）"
	}
	t := time.Unix(unixSec, 0)
	ago := time.Since(t).Round(time.Second)
	if ago < 0 {
		ago = 0
	}
	return fmt.Sprintf("%s（%s 前）", t.Format("15:04:05"), ago)
}

func formatDurationSince(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t).Round(time.Second)
	if d < 0 {
		d = 0
	}
	return errs.FormatConnected(d)
}

func (ui *clientUI) startConnectTick() {
	ui.stopConnectTick()
	ui.connectStarted = time.Now()
	ui.connectTickStop = make(chan struct{})
	stop := ui.connectTickStop
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				fyne.Do(func() {
					if ui.sessionStatus != tunnel.StatusConnecting {
						return
					}
					elapsed := int(time.Since(ui.connectStarted).Seconds())
					ui.statusDot.SetText("◐")
					ui.statusLabel.SetText(errs.ConnectingStatus(ui.connectDetail, elapsed))
				})
			}
		}
	}()
}

func (ui *clientUI) stopConnectTick() {
	if ui.connectTickStop != nil {
		close(ui.connectTickStop)
		ui.connectTickStop = nil
	}
}

func (ui *clientUI) hideFailureSteps() {
	if ui.failBox == nil {
		return
	}
	ui.failBox.Objects = nil
	ui.failBox.Hide()
	ui.failBox.Refresh()
}

func (ui *clientUI) showFailureSteps(message string) {
	if ui.failBox == nil {
		return
	}
	steps := errs.FailureSteps(message)
	objs := make([]fyne.CanvasObject, 0, len(steps))
	for _, step := range steps {
		step := step
		objs = append(objs, widget.NewButton(step.Label, func() {
			ui.runFailureStep(step.ID, message)
		}))
	}
	ui.failBox.Objects = objs
	if len(objs) == 0 {
		ui.failBox.Hide()
	} else {
		ui.failBox.Show()
	}
	ui.failBox.Refresh()
}

func (ui *clientUI) runFailureStep(id, message string) {
	switch id {
	case "retry":
		ui.connectFailed = false
		ui.toggleConnect()
	case "copy_command":
		ui.app.Clipboard().SetContent(errs.RecoveryCommand(message))
		ui.appendLog("info", "已复制获取命令。命令不含私钥。")
	case "open_logs":
		ui.showRecentLogs()
	case "refresh_sub":
		ui.refreshSubscription()
	case "copy_error":
		ui.app.Clipboard().SetContent(diag.Redact(message))
		diag.Record("feedback", "已复制错误详情")
		ui.appendLog("info", "已复制错误详情。内容已脱敏，只在本机，不会上传。")
	case "test_latency":
		ui.refreshVisibleLatency()
	}
}

func (ui *clientUI) refreshVisibleLatency() {
	list, def, err := config.ListProfiles()
	if err != nil || len(list) == 0 {
		dialog.ShowInformation("延迟", "还没有节点。请先导入。", ui.win)
		return
	}
	id := ui.activeProfile
	if ui.simpleMode() {
		if picked := node.Pick(list, def, ui.activeProfile); picked != "" {
			id = picked
		}
	}
	if id == "" {
		id = def
	}
	if id == "" {
		id = list[0].ID
	}
	name, endpoint := "", ""
	for _, p := range list {
		if p.ID == id {
			name = p.Name
			endpoint = p.Endpoint
			break
		}
	}
	ui.probeProfile(id, name, endpoint)
}

// showCopyableError shows a parse or subscription failure with copy and, when
// allowRetry is set, a button that runs the saved subscription again.
// The caller records the redacted line. This dialog does not upload it.
func (ui *clientUI) showCopyableError(title, message string, allowRetry bool) {
	text := widget.NewLabel(message)
	text.Wrapping = fyne.TextWrapWord
	copy := widget.NewButton("复制错误详情", func() {
		ui.app.Clipboard().SetContent(diag.Redact(message))
		diag.Record("feedback", "已复制错误详情")
	})
	buttons := []fyne.CanvasObject{copy}
	if allowRetry {
		buttons = append(buttons, widget.NewButton("重试刷新", func() {
			ui.refreshSubscription()
		}))
	}
	buttons = append(buttons, widget.NewButton("打开最近日志", ui.showRecentLogs))
	box := container.NewVBox(text, container.NewHBox(buttons...))
	d := dialog.NewCustom(title, "关闭", box, ui.win)
	d.Resize(fyne.NewSize(560, 320))
	d.Show()
}
