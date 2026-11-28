package com.user.mywgclient

import android.Manifest
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.text.InputType
import android.view.ViewGroup
import android.widget.EditText
import android.widget.FrameLayout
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
    private var pendingConnect = false
    private var pendingSwitchId: String? = null
    private var rendering = false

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
            binding.status.text = when (status) {
                "connected" -> getString(R.string.status_connected)
                "connecting" -> getString(R.string.status_connecting)
                else -> getString(R.string.status_disconnected)
            }
            binding.connect.text = if (status == "connected" || status == "connecting") {
                getString(R.string.action_disconnect)
            } else {
                getString(R.string.action_connect)
            }
            if (status == "disconnected" && pendingSwitchId != null) {
                pendingSwitchId = null
                onConnectClicked()
            }
        }
        TunnelState.stats.observe(this) { binding.stats.text = it.orEmpty() }
        TunnelState.message.observe(this) { binding.message.text = it.orEmpty() }

        binding.autoReconnect.setOnCheckedChangeListener { _, checked ->
            if (rendering) return@setOnCheckedChangeListener
            NodeStore.save(this, NodeStore.load(this).withAutoReconnect(checked))
        }
        binding.pasteConf.setOnClickListener { askPaste() }
        binding.importConf.setOnClickListener {
            openConf.launch(arrayOf("text/*", "application/octet-stream", "*/*"))
        }
        binding.scanQr.setOnClickListener { startScan() }
        binding.subscribe.setOnClickListener { askSubscription() }
        binding.validateConf.setOnClickListener { validateSelected(announce = true) }
        binding.connect.setOnClickListener { onConnectClicked() }
        render()
    }

    override fun onResume() {
        super.onResume()
        TunnelController.publishState()
        render()
    }

    override fun onDestroy() {
        io.shutdownNow()
        super.onDestroy()
    }

    private fun render() {
        val book = NodeStore.load(this)
        rendering = true
        binding.autoReconnect.isChecked = book.autoReconnect
        rendering = false
        binding.empty.visibility = if (book.nodes.isEmpty()) android.view.View.VISIBLE else android.view.View.GONE
        binding.nodeList.removeAllViews()
        val stroke = (2 * resources.displayMetrics.density).toInt()
        for (node in book.nodes) {
            val row = ItemNodeBinding.inflate(layoutInflater, binding.nodeList, false)
            row.name.text = node.name
            row.endpoint.text = node.endpoint.ifBlank { "—" }
            val badges = buildList {
                if (node.id == book.selectedId) add("当前")
                if (node.id == book.defaultId) add("默认")
            }
            val latency = when (node.latencyMs) {
                null -> getString(R.string.latency_unknown)
                -1 -> getString(R.string.latency_no_reply)
                else -> "${node.latencyMs} ms"
            }
            val prefix = if (badges.isEmpty()) "" else badges.joinToString(" · ") + " · "
            row.meta.text = getString(R.string.node_meta, prefix, latency)
            row.card.strokeWidth = if (node.id == book.selectedId) stroke else 0
            row.card.setOnClickListener { selectNode(node.id, switchIfConnected = true) }
            row.selectNode.setOnClickListener { selectNode(node.id, switchIfConnected = false) }
            row.makeDefault.setOnClickListener {
                NodeStore.save(this, NodeStore.load(this).withDefault(node.id))
                show(getString(R.string.set_default_done, node.name))
                render()
            }
            row.renameNode.setOnClickListener { askRename(node) }
            row.testLatency.setOnClickListener { testLatency(node) }
            row.deleteNode.setOnClickListener { confirmDelete(node) }
            binding.nodeList.addView(row.root)
        }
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
            pendingSwitchId = null
            TunnelController.enqueueDisconnect(this)
            return
        }
        val node = NodeStore.load(this).selectedOrDefault()
        if (node == null) {
            showError("connect", getString(R.string.err_no_node))
            return
        }
        if (!validate(node.configText, announce = false)) return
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
        val text = NodeStore.load(this).selectedOrDefault()?.configText
            ?: ConfStore.read(this).orEmpty()
        TunnelController.enqueueConnect(this, text)
    }

    private fun validateSelected(announce: Boolean) {
        val node = NodeStore.load(this).selectedOrDefault()
        if (node == null) {
            showError("import", getString(R.string.err_no_node))
            return
        }
        validate(node.configText, announce)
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
            show(getString(R.string.subscribe_loading))
            io.execute {
                val parsed = fetchSubscription(text)
                runOnUiThread {
                    if (isDestroyed) return@runOnUiThread
                    when (parsed) {
                        is SubscriptionResult.Err -> showError("subscription", parsed.message)
                        is SubscriptionResult.Ok -> {
                            val book = NodeStore.load(this).added(parsed.nodes, System.currentTimeMillis())
                            NodeStore.save(this, book)
                            val extra = if (parsed.skipped > 0) getString(R.string.import_skipped, parsed.skipped) else ""
                            show(getString(R.string.imported_nodes, parsed.nodes.size, getString(R.string.action_subscribe)) + extra)
                            render()
                        }
                    }
                }
            }
        }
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
        Feedback.record(this, category, message)
        show(message)
    }

    private fun show(message: String) {
        TunnelState.message.value = message
    }
}
