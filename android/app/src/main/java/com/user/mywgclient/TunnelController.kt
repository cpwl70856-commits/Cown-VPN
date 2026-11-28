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
 */
internal object TunnelController {
    private const val TAG = "CownVpn"
    private val mainHandler = Handler(Looper.getMainLooper())

    @Volatile
    private var appContext: Context? = null

    @Volatile
    private var userStopped = false

    @Volatile
    private var desiredUp = false

    @Volatile
    private var reachedUp = false

    @Volatile
    private var reconnectArmed = false

    @Volatile
    private var reconnectAttempt = 0

    @Volatile
    private var reconnectQueued = false

    private val reconnectTask = Runnable {
        reconnectQueued = false
        val ctx = appContext ?: return@Runnable
        if (userStopped || !desiredUp || !reconnectArmed) return@Runnable
        if (!NodeStore.load(ctx).autoReconnect) return@Runnable
        if (reconnectAttempt >= 5) {
            desiredUp = false
            reconnectArmed = false
            reachedUp = false
            TunnelState.message.postValue(ctx.getString(R.string.reconnect_gave_up))
            return@Runnable
        }
        reconnectAttempt += 1
        val node = connectTarget(ctx)
        if (node == null) {
            desiredUp = false
            reconnectArmed = false
            TunnelState.message.postValue(ctx.getString(R.string.err_no_node))
            return@Runnable
        }
        TunnelState.status.postValue("connecting")
        TunnelState.message.postValue(ctx.getString(R.string.reconnecting, reconnectAttempt))
        bringUp(ctx, node, reconnecting = true)
    }

    fun enqueueConnect(context: Context, node: WgNode) {
        val app = context.applicationContext
        appContext = app
        userStopped = false
        desiredUp = true
        reachedUp = false
        reconnectArmed = false
        reconnectAttempt = 0
        cancelReconnect()
        TunnelState.status.postValue("connecting")
        bringUp(app, node, reconnecting = false)
    }

    fun enqueueDisconnect(context: Context) {
        val app = context.applicationContext
        appContext = app
        userStopped = true
        desiredUp = false
        reachedUp = false
        reconnectArmed = false
        cancelReconnect()
        bringDown(app)
        TunnelState.message.postValue("")
    }

    fun noteRevoked() {
        userStopped = true
        desiredUp = false
        reachedUp = false
        reconnectArmed = false
        cancelReconnect()
        TunnelState.status.postValue("disconnected")
    }

    fun noteEngineUp() {
        reachedUp = true
        reconnectArmed = false
        reconnectAttempt = 0
        TunnelState.status.postValue("connected")
        TunnelState.stats.postValue("sing-box $SING_BOX_VERSION")
        TunnelState.message.postValue("")
    }

    fun noteEngineDropped() {
        if (userStopped || !desiredUp || !reachedUp) {
            TunnelState.status.postValue("disconnected")
            return
        }
        reachedUp = false
        reconnectArmed = true
        TunnelState.status.postValue("disconnected")
        TunnelState.appendLog("sing-box 已退出，准备重连")
        scheduleReconnect()
    }

    fun noteEngineFailure(message: String) {
        val ctx = appContext
        Log.w(TAG, "engine failed")
        if (reconnectArmed && desiredUp && !userStopped && reconnectAttempt < 5 && ctx != null && NodeStore.load(ctx).autoReconnect) {
            TunnelState.status.postValue("disconnected")
            TunnelState.message.postValue(message)
            if (ctx != null) Feedback.record(ctx, "reconnect", message)
            scheduleReconnect()
            return
        }
        desiredUp = false
        reachedUp = false
        reconnectArmed = false
        TunnelState.status.postValue("disconnected")
        TunnelState.stats.postValue("")
        TunnelState.message.postValue(message)
        if (ctx != null) Feedback.record(ctx, "connect", message)
    }

    fun publishState() {
        if (SingBoxRuntime.running) {
            reachedUp = true
            TunnelState.status.postValue("connected")
        } else if (TunnelState.status.value != "connecting") {
            TunnelState.status.postValue("disconnected")
        }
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
            val message = error.message ?: "连接失败"
            if (reconnecting && desiredUp && !userStopped) {
                TunnelState.message.postValue(message)
                Feedback.record(context, "reconnect", message)
                reconnectArmed = true
                scheduleReconnect()
                return
            }
            noteEngineFailure(message)
        }
    }

    private fun bringDown(context: Context) {
        SingBoxRuntime.stop()
        context.startService(Intent(context, CownVpnService::class.java).setAction(CownVpnService.ACTION_STOP))
        TunnelState.status.postValue("disconnected")
        TunnelState.stats.postValue("")
    }

    private fun scheduleReconnect() {
        if (reconnectQueued || userStopped || !desiredUp) return
        val ctx = appContext ?: return
        if (!NodeStore.load(ctx).autoReconnect) return
        reconnectQueued = true
        reconnectArmed = true
        mainHandler.postDelayed(reconnectTask, 3_000)
    }

    private fun cancelReconnect() {
        reconnectQueued = false
        mainHandler.removeCallbacks(reconnectTask)
    }
}
