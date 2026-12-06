package com.user.mywgclient

import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.util.Log
import androidx.core.content.ContextCompat
import java.io.File

/**
 * Starts and stops sing-box. One service per process. Auto-reconnect runs only
 * after the engine has been up and then drops without the user disconnecting
 * and without the system revoking the VPN.
 *
 * The branch decisions live in [ConnectSnap] so they can be tested without a device.
 * Failures are still written to the local redacted feedback.log. Nothing is uploaded.
 */
internal object TunnelController {
    private const val TAG = "CownVpn"
    private val mainHandler = Handler(Looper.getMainLooper())

    @Volatile
    private var appContext: Context? = null

    @Volatile
    private var snap = ConnectSnap()

    @Volatile
    private var reconnectQueued = false

    private val reconnectTask = Runnable {
        reconnectQueued = false
        val ctx = appContext ?: return@Runnable
        val node = connectTarget(ctx)
        val auto = NodeStore.load(ctx).autoReconnect
        val result = snapOnRetry(snap, auto, node != null)
        snap = result.snap
        if (result.gaveUp) {
            TunnelState.message.postValue(ctx.getString(R.string.reconnect_gave_up))
            return@Runnable
        }
        if (result.missingNode) {
            TunnelState.message.postValue(ctx.getString(R.string.err_no_node))
            return@Runnable
        }
        if (!result.proceed || node == null) return@Runnable
        TunnelState.status.postValue("connecting")
        TunnelState.message.postValue(ctx.getString(R.string.reconnecting, snap.reconnectAttempt))
        bringUp(ctx, node, reconnecting = true)
    }

    fun enqueueConnect(context: Context, node: WgNode) {
        val app = context.applicationContext
        appContext = app
        snap = snapOnConnect(snap)
        cancelReconnect()
        TunnelState.status.postValue(snap.status)
        bringUp(app, node, reconnecting = false)
    }

    fun enqueueDisconnect(context: Context) {
        val app = context.applicationContext
        appContext = app
        snap = snapOnUserStop(snap)
        cancelReconnect()
        bringDown(app)
        TunnelState.message.postValue("")
    }

    fun noteRevoked() {
        snap = snapOnUserStop(snap)
        cancelReconnect()
        TunnelState.status.postValue(snap.status)
    }

    fun noteEngineUp() {
        snap = snapOnEngineUp(snap)
        TunnelState.status.postValue("connected")
        TunnelState.stats.postValue("sing-box $SING_BOX_VERSION")
        TunnelState.message.postValue("")
    }

    fun noteEngineDropped() {
        val ctx = appContext
        val auto = ctx != null && NodeStore.load(ctx).autoReconnect
        val result = snapOnDrop(snap, auto)
        snap = result.snap
        TunnelState.status.postValue(snap.status)
        if (!result.schedule) return
        TunnelState.appendLog("sing-box 已退出，准备重连")
        scheduleReconnect()
    }

    fun noteEngineFailure(message: String) {
        val ctx = appContext
        Log.w(TAG, "engine failed")
        val auto = ctx != null && NodeStore.load(ctx).autoReconnect
        val result = snapOnFail(snap, auto)
        snap = result.snap
        val explained = explainFailure(message)
        TunnelState.status.postValue("failed")
        TunnelState.message.postValue(explained)
        TunnelState.appendLog("连接失败：$explained")
        if (result.schedule) {
            if (ctx != null) Feedback.record(ctx, "reconnect", explained)
            scheduleReconnect()
            return
        }
        TunnelState.stats.postValue("")
        if (ctx != null) Feedback.record(ctx, "connect", explained)
    }

    fun publishState() {
        if (SingBoxRuntime.running) {
            snap = snap.copy(reachedUp = true)
            TunnelState.status.postValue("connected")
            return
        }
        val current = TunnelState.status.value
        if (current == "connecting" || current == "failed") return
        TunnelState.status.postValue("disconnected")
    }

    private fun connectTarget(context: Context): WgNode? {
        val book = NodeStore.load(context)
        return if (UiMode.isSimple(context)) book.simplePick() else book.selectedOrDefault()
    }

    private fun bringUp(context: Context, node: WgNode, reconnecting: Boolean) {
        try {
            val book = NodeStore.load(context)
            val mode = UiMode.route(context)
            val json = renderSingBox(node, mode, if (UiMode.isSimple(context)) book.nodes else listOf(node))
            File(context.filesDir, "singbox.json").writeText(json)
            ConfStore.write(context, node.configText)
            ContextCompat.startForegroundService(context, Intent(context, CownVpnService::class.java))
            if (!reconnecting) {
                val routeLabel = if (mode == "global") "全局" else "分流"
                TunnelState.message.postValue(context.getString(R.string.connecting_detail, node.name, node.protocol, routeLabel))
                TunnelState.appendLog("正在连接 ${node.name}（${node.protocol}，$routeLabel）")
            }
        } catch (error: Exception) {
            if (reconnecting) snap = snap.copy(reconnectArmed = true)
            noteEngineFailure(error.message ?: "连接失败")
        }
    }

    private fun bringDown(context: Context) {
        SingBoxRuntime.stop()
        context.startService(Intent(context, CownVpnService::class.java).setAction(CownVpnService.ACTION_STOP))
        TunnelState.status.postValue("disconnected")
        TunnelState.stats.postValue("")
    }

    private fun scheduleReconnect() {
        if (reconnectQueued || snap.userStopped || !snap.desiredUp) return
        val ctx = appContext ?: return
        if (!NodeStore.load(ctx).autoReconnect) return
        reconnectQueued = true
        snap = snap.copy(reconnectArmed = true)
        mainHandler.postDelayed(reconnectTask, 3_000)
    }

    private fun cancelReconnect() {
        reconnectQueued = false
        mainHandler.removeCallbacks(reconnectTask)
    }
}
