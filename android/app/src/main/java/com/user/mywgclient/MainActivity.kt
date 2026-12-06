package com.user.mywgclient

import android.Manifest
import android.content.ClipData
import android.content.ClipboardManager
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.InputType
import android.view.View
import android.view.ViewGroup
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.Spinner
import com.google.android.material.button.MaterialButton
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import com.user.mywgclient.databinding.ActivityMainBinding
import com.user.mywgclient.databinding.ItemNodeBinding
import java.util.concurrent.Executors

class MainActivity : AppCompatActivity() {
    private lateinit var binding: ActivityMainBinding
    private val io = Executors.newSingleThreadExecutor()
    private val clock = Handler(Looper.getMainLooper())
    private var pendingConnect = false
    private var pendingSwitchId: String? = null
    private var rendering = false
    private var connectStartedAt = 0L
    private var connectedAt = 0L
    private var statsBase = ""
    private var lastError = ""
    private var lastErrorCategory = ""
    private var lastAction = "打开应用"
    private var sessionNote = ""
    private var subBusy = false
    private val tick = object : Runnable {
        override fun run() {
            renderLiveStatus()
            clock.postDelayed(this, 1000)
        }
    }

    private val openConf = registerForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@registerForActivityResult
        io.execute {
            try {
                val text = contentResolver.openInputStream(uri)?.use { input ->
                    input.bufferedReader().readText()
                }.orEmpty()
                runOnUiThread {
                    if (!isDestroyed) importText(text, getString(R.string.action_file))
                }
            } catch (e: Exception) {
                runOnUiThread {
                    if (!isDestroyed) showError("import", getString(R.string.import_failed, e.message ?: ""))
                }
            }
        }
    }

    private val notifPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (!granted) showError("permission", getString(R.string.notif_denied))
        if (pendingConnect) {
            pendingConnect = false
            prepareVpn()
        }
    }

    private val cameraPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) launchScanner() else showError("permission", getString(R.string.camera_denied))
    }

    private val scanQr = registerForActivityResult(ScanContract()) { result ->
        val text = result.contents
        if (text.isNullOrBlank()) {
            if (result.contents != null) showError("import", getString(R.string.qr_empty))
            return@registerForActivityResult
        }
        importText(text, getString(R.string.action_scan))
    }

    private val vpnConsent = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
        if (result.resultCode == RESULT_OK) {
            startTunnel()
        } else {
            showError("permission", getString(R.string.vpn_denied))
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)
        ViewCompat.setOnApplyWindowInsetsListener(binding.root) { view, insets ->
            val bars = insets.getInsets(
                WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.ime(),
            )
            val extra = (16 * resources.displayMetrics.density).toInt()
            view.setPadding(bars.left + extra, bars.top + extra, bars.right + extra, bars.bottom + extra)
            WindowInsetsCompat.CONSUMED
        }

        TunnelState.status.observe(this) { status ->
            when (status) {
                "connecting" -> {
                    connectedAt = 0L
                    if (connectStartedAt == 0L) connectStartedAt = System.currentTimeMillis()
                }
                "connected" -> {
                    connectStartedAt = 0L
                    if (connectedAt == 0L) connectedAt = System.currentTimeMillis()
                }
                else -> {
                    connectStartedAt = 0L
                    connectedAt = 0L
                }
            }
            binding.connect.text = if (status == "connected" || status == "connecting") {
                getString(R.string.action_disconnect)
            } else {
                getString(R.string.action_connect)
            }
            if (status != "failed") hideFailureSteps()
            renderLiveStatus()
            if (status == "disconnected" && pendingSwitchId != null) {
                pendingSwitchId = null
                onConnectClicked()
            }
        }
        TunnelState.stats.observe(this) {
            statsBase = it.orEmpty()
            renderLiveStatus()
        }
        TunnelState.message.observe(this) { text ->
            val shown = Feedback.redact(text.orEmpty())
            binding.message.text = shown
            binding.message.movementMethod = android.text.method.ScrollingMovementMethod.getInstance()
            val fromEngine = shown.contains("建议：") || shown.contains("未找到 libbox") || shown.contains("连接失败：")
            if (TunnelState.status.value == "failed" && fromEngine) {
                lastError = shown
                if (lastErrorCategory.isBlank()) lastErrorCategory = "connect"
                renderFailureSteps(failureSteps(shown))
            }
        }
        TunnelState.log.observe(this) { binding.logView.text = it.orEmpty() }

        binding.modeHint.movementMethod = android.text.method.ScrollingMovementMethod.getInstance()
        binding.stats.movementMethod = android.text.method.ScrollingMovementMethod.getInstance()
        binding.modeSimple.setOnClickListener {
            lastAction = "切换到简单模式"
            UiMode.setSimple(this, true)
            render()
        }
        binding.modeAdvanced.setOnClickListener {
            lastAction = "切换到高级模式"
            UiMode.setSimple(this, false)
            render()
        }
        binding.viewConfig.setOnClickListener { showGenerated("config") }
        binding.viewRoute.setOnClickListener { showGenerated("route") }
        binding.editNode.setOnClickListener { editSelected() }
        binding.routeMode.setOnClickListener {
            val next = if (UiMode.route(this) == "global") "split" else "global"
            UiMode.setRoute(this, next)
            render()
        }

        binding.autoReconnect.setOnCheckedChangeListener { _, checked ->
            if (rendering) return@setOnCheckedChangeListener
            NodeStore.save(this, NodeStore.load(this).withAutoReconnect(checked))
        }
        binding.pasteConf.setOnClickListener {
            lastAction = "粘贴"
            askPaste()
        }
        binding.importConf.setOnClickListener {
            lastAction = "导入文件"
            openConf.launch(arrayOf("text/*", "application/octet-stream", "*/*"))
        }
        binding.scanQr.setOnClickListener {
            lastAction = "扫码"
            startScan()
        }
        binding.subscribe.setOnClickListener {
            lastAction = "订阅"
            askSubscription()
        }
        binding.refreshSub.setOnClickListener {
            lastAction = "刷新订阅"
            refreshSubscription()
        }
        binding.recentLogs.setOnClickListener { showRecentLogs() }
        binding.validateConf.setOnClickListener { validateSelected(announce = true) }
        binding.connect.setOnClickListener { onConnectClicked() }
        clock.post(tick)
        render()
        if (!SingBoxRuntime.available) {
            TunnelState.status.value = "failed"
            showError("missing-aar", LibboxSetup.missingMessage())
        }
    }

    override fun onResume() {
        super.onResume()
        TunnelController.publishState()
        render()
    }

    override fun onDestroy() {
        clock.removeCallbacks(tick)
        io.shutdownNow()
        super.onDestroy()
    }

    private fun renderLiveStatus() {
        val status = TunnelState.status.value
        val now = System.currentTimeMillis()
        val elapsed = when (status) {
            "connecting" -> if (connectStartedAt > 0L) (now - connectStartedAt) / 1000 else 0L
            "connected" -> if (connectedAt > 0L) (now - connectedAt) / 1000 else 0L
            else -> 0L
        }
        val headline = connectionHeadline(status, elapsed)
        if (binding.status.text?.toString() != headline) binding.status.text = headline
        val statsText = when (status) {
            "connecting" -> connectingDetailLine(elapsed)
            "connected" -> {
                val duration = "可以正常使用 · 已连接时长 " + formatConnected(elapsed)
                if (statsBase.isBlank()) duration else "$duration · $statsBase"
            }
            else -> if (statsBase.isBlank()) sessionNote else sessionNote + "\n" + statsBase
        }
        if (binding.stats.text?.toString() != statsText) binding.stats.text = statsText
    }

    private fun render() {
        val book = NodeStore.load(this)
        val simple = UiMode.isSimple(this)
        rendering = true
        binding.autoReconnect.isChecked = book.autoReconnect
        rendering = false
        binding.modeSimple.text = getString(if (simple) R.string.mode_simple_current else R.string.mode_simple)
        binding.modeAdvanced.text = getString(if (simple) R.string.mode_advanced else R.string.mode_advanced_current)
        val statusNow = TunnelState.status.value
        var hint = getString(if (simple) R.string.mode_simple_hint else R.string.mode_advanced_hint)
        if (statusNow == "connected" || statusNow == "connecting") {
            hint += "\n" + getString(R.string.mode_next_connect)
        }
        if (!simple) hint += "\n" + getString(R.string.node_order_hint)
        binding.modeHint.text = hint
        binding.routeMode.text = getString(if (UiMode.route(this) == "global") R.string.route_global else R.string.route_split)
        val picked = if (simple) book.simplePick() else book.selectedOrDefault()
        val note = buildList {
            if (book.nodes.isEmpty()) add(getString(R.string.first_run_hint))
            if (!SingBoxRuntime.available) add(getString(R.string.first_run_no_libbox))
            if (picked != null && simple) {
                add("将连接：" + picked.name + " · " + picked.protocol + " · " + picked.endpoint.ifBlank { "—" })
            }
            add(subscriptionLine(book))
        }
        sessionNote = note.joinToString("\n")
        if (picked != null && simple) {
            val fastest = (picked.latencyMs ?: 0) > 0
            val mark = nodeLatencyMark(picked.latencyMs, fastest)
            binding.probeSimple.visibility = View.VISIBLE
            binding.probeSimple.text = mark
            binding.probeSimple.contentDescription = mark
            binding.probeSimple.setOnClickListener {
                lastAction = "刷新延迟"
                testLatency(picked)
            }
        } else {
            binding.probeSimple.visibility = View.GONE
        }
        binding.advancedTools.visibility = if (simple) android.view.View.GONE else android.view.View.VISIBLE
        binding.logView.visibility = if (simple) android.view.View.GONE else android.view.View.VISIBLE
        binding.nodeScroll.visibility = if (simple) android.view.View.GONE else android.view.View.VISIBLE
        binding.empty.visibility = if (!simple && book.nodes.isEmpty()) android.view.View.VISIBLE else android.view.View.GONE
        binding.nodeList.removeAllViews()
        val stroke = (2 * resources.displayMetrics.density).toInt()
        for (node in book.nodes) {
            val row = ItemNodeBinding.inflate(layoutInflater, binding.nodeList, false)
            row.name.text = node.name
            row.endpoint.text = (if (node.protocol == "wireguard") "" else node.protocol + " · ") + node.endpoint.ifBlank { "—" }
            val badges = buildList {
                if (node.id == book.selectedId) add("当前")
                if (node.id == book.defaultId) add("默认")
            }
            val fastestId = book.nodes.filter { (it.latencyMs ?: 0) > 0 }.minByOrNull { it.latencyMs ?: Int.MAX_VALUE }?.id
            val latency = nodeLatencyMark(node.latencyMs, node.id == fastestId)
            row.meta.text = if (badges.isEmpty()) "" else badges.joinToString(" · ")
            row.meta.visibility = if (badges.isEmpty()) View.GONE else View.VISIBLE
            row.meta.setOnClickListener {
                lastAction = "刷新延迟"
                testLatency(node)
            }
            row.testLatency.text = latency
            row.testLatency.contentDescription = latency
            row.card.strokeWidth = if (node.id == book.selectedId) stroke else 0
            row.card.setOnClickListener { selectNode(node.id, switchIfConnected = true) }
            row.selectNode.setOnClickListener { selectNode(node.id, switchIfConnected = false) }
            row.makeDefault.setOnClickListener {
                NodeStore.save(this, NodeStore.load(this).withDefault(node.id))
                show(getString(R.string.set_default_done, node.name))
                render()
            }
            row.renameNode.setOnClickListener { askRename(node) }
            row.testLatency.setOnClickListener {
                lastAction = "刷新延迟"
                testLatency(node)
            }
            row.deleteNode.setOnClickListener { confirmDelete(node) }
            binding.nodeList.addView(row.root)
        }
        renderLiveStatus()
    }

    private fun selectNode(id: String, switchIfConnected: Boolean) {
        val book = NodeStore.load(this).withSelected(id)
        NodeStore.save(this, book)
        val node = book.nodes.firstOrNull { it.id == id }
        render()
        val status = TunnelState.status.value
        if (switchIfConnected && (status == "connected" || status == "connecting") && node != null) {
            pendingSwitchId = id
            show(getString(R.string.switching, node.name))
            TunnelController.enqueueDisconnect(this)
            return
        }
        if (node != null) show(getString(R.string.selected_done, node.name))
    }

    private fun onConnectClicked() {
        val status = TunnelState.status.value
        if (status == "connected" || status == "connecting") {
            lastAction = "断开"
            pendingSwitchId = null
            TunnelController.enqueueDisconnect(this)
            return
        }
        lastAction = "连接"
        val book = NodeStore.load(this)
        val node = if (UiMode.isSimple(this)) book.simplePick() else book.selectedOrDefault()
        if (node == null) {
            showError("connect", getString(R.string.err_no_node))
            return
        }
        if (UiMode.isSimple(this)) {
            NodeStore.save(this, book.withSelected(node.id))
        }
        if (!validateNode(node, announce = false)) return
        ConfStore.write(this, node.configText)
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            pendingConnect = true
            notifPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
            return
        }
        prepareVpn()
    }

    private fun prepareVpn() {
        val intent = VpnService.prepare(this)
        if (intent != null) {
            vpnConsent.launch(intent)
        } else {
            startTunnel()
        }
    }

    private fun startTunnel() {
        TunnelState.status.value = "connecting"
        TunnelState.message.value = ""
        val book = NodeStore.load(this)
        val node = if (UiMode.isSimple(this)) book.simplePick() else book.selectedOrDefault()
        if (node == null) {
            showError("connect", getString(R.string.err_no_node))
            return
        }
        TunnelController.enqueueConnect(this, node)
    }

    private fun validateSelected(announce: Boolean) {
        val node = NodeStore.load(this).selectedOrDefault()
        if (node == null) {
            showError("import", getString(R.string.err_no_node))
            return
        }
        validateNode(node, announce)
    }

    private fun validateNode(node: WgNode, announce: Boolean): Boolean {
        if (node.protocol != "wireguard") {
            return try {
                renderSingBox(node, UiMode.route(this), listOf(node))
                if (announce) show(node.protocol + " · " + node.endpoint.ifBlank { "—" })
                true
            } catch (error: Exception) {
                showError("import", error.message ?: getString(R.string.err_invalid, ""))
                false
            }
        }
        return validate(node.configText, announce)
    }

    private fun showGenerated(kind: String) {
        val node = NodeStore.load(this).selectedOrDefault()
        if (node == null) {
            showError("import", getString(R.string.err_no_node))
            return
        }
        val json = try {
            renderSingBox(node, UiMode.route(this), listOf(node))
        } catch (error: Exception) {
            showError("import", error.message ?: "配置无效")
            return
        }
        val text = if (kind == "route") json.substringAfter("\"route\"").take(1200) else json
        MaterialAlertDialogBuilder(this)
            .setTitle(if (kind == "route") R.string.action_view_route else R.string.action_view_config)
            .setMessage(text)
            .setPositiveButton(R.string.action_ok, null)
            .show()
    }

    private fun editSelected() {
        val node = NodeStore.load(this).selectedOrDefault() ?: run {
            showError("import", getString(R.string.err_no_node))
            return
        }
        askText(getString(R.string.edit_title), getString(R.string.edit_hint), multiline = true, initial = node.configText) { text ->
            when (val parsed = parseSubscription(text)) {
                is SubscriptionResult.Err -> showError("import", parsed.message)
                is SubscriptionResult.Ok -> {
                    if (parsed.nodes.size != 1) {
                        showError("import", "请一次编辑一个节点")
                        return@askText
                    }
                    val incoming = parsed.nodes[0]
                    val book = NodeStore.load(this)
                    val updated = book.nodes.map {
                        if (it.id == node.id) {
                            it.copy(
                                name = incoming.name.ifBlank { it.name },
                                configText = incoming.configText,
                                endpoint = incoming.endpoint,
                                protocol = incoming.protocol,
                            )
                        } else {
                            it
                        }
                    }
                    NodeStore.save(this, book.copy(nodes = updated))
                    render()
                }
            }
        }
    }

    private fun validate(text: String, announce: Boolean): Boolean {
        return when (val inspection = inspectConfig(text)) {
            is ConfigInspection.Rejected -> {
                showError("import", configFailureText(this, inspection.failure))
                false
            }
            is ConfigInspection.Ready -> {
                if (announce) {
                    val summary = inspection.summary
                    show(
                        getString(
                            R.string.validated,
                            summary.address,
                            summary.endpoint.ifEmpty { "—" },
                            summary.dns.ifEmpty { "—" },
                            summary.routes,
                        ),
                    )
                }
                true
            }
        }
    }

    private fun importText(text: String, source: String) {
        if (text.length > MAX_SUBSCRIPTION_CHARS) {
            showError("import", getString(R.string.import_too_large))
            return
        }
        when (val parsed = parseSubscription(text)) {
            is SubscriptionResult.Err -> showError("import", parsed.message)
            is SubscriptionResult.Ok -> {
                val book = NodeStore.load(this).added(parsed.nodes, System.currentTimeMillis())
                NodeStore.save(this, book)
                val extra = if (parsed.skipped > 0) getString(R.string.import_skipped, parsed.skipped) else ""
                show(getString(R.string.imported_nodes, parsed.nodes.size, source) + extra)
                render()
            }
        }
    }

    private fun askPaste() {
        askText(getString(R.string.paste_title), getString(R.string.paste_hint), multiline = true) { text ->
            importText(text, getString(R.string.action_paste))
        }
    }

    private fun askSubscription() {
        askText(getString(R.string.subscribe_title), getString(R.string.subscribe_hint), multiline = false) { text ->
            val problem = subscriptionUrlError(text)
            if (problem != null) {
                showError("subscription", problem)
                return@askText
            }
            val existing = NodeStore.load(this)
            NodeStore.save(this, existing.withSubscription(text.trim(), existing.subscriptionUpdatedAt))
            beginSubscription(text.trim(), refresh = false)
        }
    }

    private fun subscriptionLine(book: NodeBook): String {
        return if (book.subscriptionUpdatedAt > 0L) {
            getString(R.string.sub_updated, formatLocalTime(book.subscriptionUpdatedAt))
        } else if (book.subscriptionUrl.isNotBlank()) {
            getString(R.string.sub_saved_not_updated)
        } else {
            getString(R.string.sub_never)
        }
    }

    private fun refreshSubscription() {
        val book = NodeStore.load(this)
        if (book.subscriptionUrl.isBlank()) {
            showError("subscription", getString(R.string.sub_refresh_need_url))
            return
        }
        beginSubscription(book.subscriptionUrl, refresh = true)
    }

    private fun beginSubscription(url: String, refresh: Boolean) {
        if (subBusy) {
            show(subscriptionPhaseText("download"), keepSteps = true)
            return
        }
        subBusy = true
        binding.refreshSub.isEnabled = false
        binding.refreshSub.text = subscriptionButtonText("download")
        show(subscriptionPhaseText("download"))
        io.execute {
            val downloaded = downloadSubscription(url)
            if (downloaded is DownloadResult.Err) {
                runOnUiThread {
                    if (isDestroyed) return@runOnUiThread
                    finishSubscription(refresh, url, SubscriptionResult.Err(downloaded.message))
                }
                return@execute
            }
            runOnUiThread {
                if (!isDestroyed) {
                    show(subscriptionPhaseText("parse"))
                    binding.refreshSub.text = subscriptionButtonText("parse")
                }
            }
            val parsed = parseSubscription((downloaded as DownloadResult.Body).text)
            runOnUiThread {
                if (isDestroyed) return@runOnUiThread
                finishSubscription(refresh, url, parsed)
            }
        }
    }

    private fun finishSubscription(refresh: Boolean, url: String, parsed: SubscriptionResult) {
        subBusy = false
        binding.refreshSub.isEnabled = true
        when (parsed) {
            is SubscriptionResult.Err -> {
                binding.refreshSub.text = subscriptionButtonText("retry")
                val message = subscriptionFailureText(parsed.message)
                val category = if (Feedback.categoryFor("subscription", message) == "parse") "parse" else "subscription"
                showError(category, message)
            }
            is SubscriptionResult.Ok -> {
                binding.refreshSub.text = subscriptionButtonText("idle")
                val now = System.currentTimeMillis()
                val book = NodeStore.load(this)
                val next = if (refresh) {
                    book.refreshed(parsed.nodes, now).withSubscription(url, now)
                } else {
                    book.added(parsed.nodes, now).withSubscription(url, now)
                }
                NodeStore.save(this, next)
                val extra = if (parsed.skipped > 0) getString(R.string.import_skipped, parsed.skipped) else ""
                val note = if (refresh) {
                    getString(R.string.sub_refreshed, parsed.nodes.size)
                } else {
                    getString(R.string.imported_nodes, parsed.nodes.size, getString(R.string.action_subscribe))
                }
                Feedback.record(this, "subscription", if (refresh) "订阅刷新成功" else "订阅导入成功")
                show(note + extra)
                render()
            }
        }
    }

    private fun reportSummary(): String {
        val book = NodeStore.load(this)
        val node = if (UiMode.isSimple(this)) book.simplePick() else book.selectedOrDefault()
        return configSummary(
            UiMode.isSimple(this),
            UiMode.route(this),
            book.nodes.size,
            SingBoxRuntime.available,
            book.subscriptionUrl.isNotBlank(),
            node?.protocol.orEmpty(),
            node?.endpoint.orEmpty(),
        )
    }

    private fun buildProblemReport(snippet: String): String {
        val action = if (lastErrorCategory.isBlank()) "查看最近日志" else lastErrorCategory
        return Feedback.problemReport(
            formatLocalTime(System.currentTimeMillis()),
            "Android " + Build.VERSION.RELEASE,
            action,
            failureKindLabel(if (lastError.isBlank()) "other" else failureKind(lastError)),
            lastError,
            snippet,
            binding.status.text?.toString().orEmpty(),
            lastAction,
            reportSummary(),
        )
    }

    private fun showRecentLogs() {
        val raw = Feedback.readRaw(this)
        val density = resources.displayMetrics.density
        val pad = (12 * density).toInt()
        val screenH = resources.displayMetrics.heightPixels
        val body = android.widget.TextView(this).apply {
            setTextIsSelectable(true)
            setPadding(pad, pad, pad, pad)
        }
        var selected = "全部"
        val search = EditText(this).apply {
            hint = getString(R.string.logs_search_hint)
            contentDescription = getString(R.string.logs_search_hint)
            inputType = InputType.TYPE_CLASS_TEXT
            maxLines = 1
        }
        val spinner = Spinner(this)
        spinner.adapter = ArrayAdapter(this, android.R.layout.simple_spinner_dropdown_item, logFilterLabels)
        spinner.contentDescription = getString(R.string.logs_filter_label)
        fun visibleLogs(): String = Feedback.filterLogs(raw, selected, search.text?.toString().orEmpty())
        fun refresh() {
            body.text = Feedback.feedbackHowTo() + "\n\n" + visibleLogs()
        }
        spinner.onItemSelectedListener = object : AdapterView.OnItemSelectedListener {
            override fun onItemSelected(parent: AdapterView<*>?, view: android.view.View?, position: Int, id: Long) {
                selected = logFilterLabels[position]
                refresh()
            }
            override fun onNothingSelected(parent: AdapterView<*>?) = Unit
        }
        search.addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) = Unit
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
            override fun afterTextChanged(s: android.text.Editable?) { refresh() }
        })
        refresh()
        val copiedNote = android.widget.TextView(this).apply {
            setPadding(0, pad / 2, 0, 0)
            text = ""
        }
        val buttonHeight = (48 * density).toInt()
        val copyLogs = MaterialButton(this, null, com.google.android.material.R.attr.materialButtonOutlinedStyle).apply {
            text = getString(R.string.action_copy_logs)
            contentDescription = "copy_logs"
            minimumHeight = buttonHeight
            setOnClickListener {
                copyText(visibleLogs(), "已复制最近日志")
                copiedNote.text = getString(R.string.copied_local)
            }
        }
        val copyReport = MaterialButton(this, null, com.google.android.material.R.attr.materialButtonOutlinedStyle).apply {
            text = getString(R.string.action_copy_report)
            contentDescription = "copy_report"
            minimumHeight = buttonHeight
            setOnClickListener {
                val report = buildProblemReport(visibleLogs())
                copyText(report, "已复制问题报告")
                lastAction = "复制问题报告"
                copiedNote.text = getString(R.string.copied_local)
            }
        }
        val actionRow = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            val gap = (4 * density).toInt()
            val full = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            full.bottomMargin = gap
            addView(copyLogs, full)
            addView(copyReport, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        }
        body.maxHeight = logsPaneHeightPx(screenH, density)
        body.movementMethod = android.text.method.ScrollingMovementMethod.getInstance()
        val column = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(pad, pad, pad, 0)
            val wrap = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            addView(spinner, wrap)
            addView(search, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            addView(actionRow, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            addView(copiedNote, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            addView(body, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        }
        MaterialAlertDialogBuilder(this)
            .setTitle(R.string.recent_logs_title)
            .setView(column)
            .setPositiveButton(R.string.action_ok, null)
            .show()
    }

    private fun askRename(node: WgNode) {
        askText(getString(R.string.rename_title), node.name, multiline = false, initial = node.name) { text ->
            if (text.isBlank()) {
                showError("import", getString(R.string.err_empty))
                return@askText
            }
            NodeStore.save(this, NodeStore.load(this).renamed(node.id, text))
            render()
        }
    }

    private fun confirmDelete(node: WgNode) {
        MaterialAlertDialogBuilder(this)
            .setTitle(R.string.delete_title)
            .setMessage(getString(R.string.delete_body, node.name))
            .setNegativeButton(R.string.action_cancel, null)
            .setPositiveButton(R.string.action_delete) { _, _ ->
                val removingSelected = NodeStore.load(this).selectedId == node.id
                if (removingSelected && (TunnelState.status.value == "connected" || TunnelState.status.value == "connecting")) {
                    TunnelController.enqueueDisconnect(this)
                }
                NodeStore.save(this, NodeStore.load(this).deleted(node.id))
                render()
            }
            .show()
    }

    private fun testLatency(node: WgNode) {
        show(getString(R.string.latency_testing, node.name))
        io.execute {
            val result = probeEndpointLatency(node.endpoint)
            runOnUiThread {
                if (isDestroyed) return@runOnUiThread
                val book = NodeStore.load(this)
                when (result) {
                    is LatencyResult.Ok -> {
                        NodeStore.save(this, book.withLatency(node.id, result.millis))
                        show(getString(R.string.latency_ok, node.name, result.millis))
                    }
                    LatencyResult.NoResponse -> {
                        NodeStore.save(this, book.withLatency(node.id, -1))
                        show(getString(R.string.latency_none, node.name))
                    }
                    is LatencyResult.Failed -> {
                        showError("latency", getString(R.string.latency_bad, result.message))
                    }
                }
                render()
            }
        }
    }

    private fun startScan() {
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED) {
            cameraPermission.launch(Manifest.permission.CAMERA)
            return
        }
        launchScanner()
    }

    private fun launchScanner() {
        val options = ScanOptions()
        options.setDesiredBarcodeFormats(ScanOptions.QR_CODE)
        options.setPrompt(getString(R.string.scan_prompt))
        options.setBeepEnabled(false)
        options.setOrientationLocked(false)
        scanQr.launch(options)
    }

    private fun askText(
        title: String,
        hint: String,
        multiline: Boolean,
        initial: String = "",
        onOk: (String) -> Unit,
    ) {
        val density = resources.displayMetrics.density
        val input = EditText(this).apply {
            this.hint = hint
            setText(initial)
            inputType = if (multiline) {
                InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE
            } else {
                InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            }
            minLines = if (multiline) 8 else 1
            gravity = if (multiline) android.view.Gravity.TOP else android.view.Gravity.CENTER_VERTICAL
        }
        val pad = (16 * density).toInt()
        val wrap = FrameLayout(this).apply {
            setPadding(pad, pad / 2, pad, 0)
            addView(
                input,
                FrameLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT,
                ),
            )
        }
        MaterialAlertDialogBuilder(this)
            .setTitle(title)
            .setView(wrap)
            .setNegativeButton(R.string.action_cancel, null)
            .setPositiveButton(R.string.action_ok) { _, _ -> onOk(input.text?.toString().orEmpty()) }
            .show()
    }

    private fun showError(category: String, message: String) {
        val connectLike = category == "connect" || category == "missing-aar" || category == "reconnect" ||
            (category == "permission" && message.contains("VPN"))
        val explained = if (connectLike) explainFailure(message) else message
        val shown = Feedback.redact(explained)
        lastError = shown
        lastErrorCategory = category
        Feedback.record(this, category, shown)
        if (connectLike) TunnelState.status.value = "failed"
        val kind = Feedback.categoryFor(category, shown)
        val steps = when {
            connectLike -> failureSteps(shown)
            kind == "parse" -> parseSteps(category == "subscription" || category == "parse")
            category == "subscription" -> subscriptionSteps()
            else -> emptyList()
        }
        show(shown, keepSteps = true)
        renderFailureSteps(steps)
    }

    private fun renderFailureSteps(steps: List<NextStep>) {
        val row = binding.failureActionRow
        row.removeAllViews()
        if (steps.isEmpty()) {
            binding.failureActions.visibility = View.GONE
            return
        }
        val gap = (8 * resources.displayMetrics.density).toInt()
        for (step in steps) {
            val button = MaterialButton(this, null, com.google.android.material.R.attr.materialButtonOutlinedStyle)
            button.text = step.label
            button.contentDescription = step.id
            button.setOnClickListener { runFailureStep(step.id) }
            val params = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            params.marginEnd = gap
            row.addView(button, params)
        }
        binding.failureActions.visibility = View.VISIBLE
    }

    private fun hideFailureSteps() {
        binding.failureActionRow.removeAllViews()
        binding.failureActions.visibility = View.GONE
    }

    private fun runFailureStep(id: String) {
        when (id) {
            "retry" -> onConnectClicked()
            "copy_command" -> copyText(recoveryCommand(lastError), "已复制获取命令")
            "open_logs" -> showRecentLogs()
            "refresh_sub" -> refreshSubscription()
            "copy_error" -> copyText(lastError, "已复制错误详情")
            "test_latency" -> {
                val book = NodeStore.load(this)
                val node = if (UiMode.isSimple(this)) book.simplePick() else book.selectedOrDefault()
                if (node == null) showError("connect", getString(R.string.err_no_node)) else testLatency(node)
            }
        }
    }

    private fun copyText(text: String, note: String) {
        val clipboard = getSystemService(ClipboardManager::class.java)
        clipboard?.setPrimaryClip(ClipData.newPlainText("cown", Feedback.redact(text)))
        Feedback.record(this, "feedback", note)
        show(getString(R.string.copied_local), keepSteps = true)
    }

    private fun show(message: String, keepSteps: Boolean = false) {
        TunnelState.message.value = message
        if (!keepSteps) hideFailureSteps()
    }
}
