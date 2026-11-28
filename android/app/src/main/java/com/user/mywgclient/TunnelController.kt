package com.user.mywgclient

import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.util.Log
import com.wireguard.android.backend.GoBackend
import com.wireguard.android.backend.Tunnel
import java.util.concurrent.Executors

/**
 * Starts and stops the tunnel with [GoBackend.setState]. One backend per process: the
 * library keeps the running VPN service in a static future.
 *
 * Auto-reconnect runs only after the tunnel has been up and then drops without the
 * user tapping disconnect and without the system revoking the VPN. It retries the
 * selected node (or the default node) up to five times, three seconds apart.
 */
internal object TunnelController {
    private const val TAG = "CownVpn"
    private val io = Executors.newSingleThreadExecutor { runnable -> Thread(runnable, "cown-tunnel") }
    private val mainHandler = Handler(Looper.getMainLooper())
    private val tunnel = CownTunnel()

    @Volatile
    private var backend: GoBackend? = null

    @Volatile
    private var polling = false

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

    private val statsTask = object : Runnable {
        override fun run() {
            if (!polling) return
            val current = backend
            if (current != null) {
                try {
                    val stats = current.getStatistics(tunnel)
                    var handshake = 0L
                    for (key in stats.peers()) {
                        val at = stats.peer(key)?.latestHandshakeEpochMillis ?: 0L
                        if (at > handshake) handshake = at
                    }
                    TunnelState.stats.postValue(formatTunnelStats(stats.totalRx(), stats.totalTx(), handshake))
                } catch (error: Exception) {
                    Log.w(TAG, "stats failed", error)
                }
            }
            if (polling) mainHandler.postDelayed(this, 2_000)
        }
    }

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
        val attempt = reconnectAttempt
        val node = NodeStore.load(ctx).selectedOrDefault()
        if (node == null) {
            desiredUp = false
            reconnectArmed = false
            TunnelState.message.postValue(ctx.getString(R.string.err_no_node))
            return@Runnable
        }
        TunnelState.status.postValue("connecting")
        TunnelState.message.postValue(ctx.getString(R.string.reconnecting, attempt))
        io.execute {
            when (val inspection = inspectConfig(node.configText)) {
                is ConfigInspection.Rejected -> fail(ctx, configFailureText(ctx, inspection.failure))
                is ConfigInspection.Ready -> bringUp(ctx, inspection.summary, reconnecting = true)
            }
        }
    }

    fun enqueueConnect(context: Context, confText: String) {
        val app = context.applicationContext
        appContext = app
        userStopped = false
        desiredUp = true
        reachedUp = false
        reconnectArmed = false
        reconnectAttempt = 0
        cancelReconnect()
        io.execute {
            when (val inspection = inspectConfig(confText)) {
                is ConfigInspection.Rejected -> fail(app, configFailureText(app, inspection.failure))
                is ConfigInspection.Ready -> bringUp(app, inspection.summary, reconnecting = false)
            }
        }
    }

    fun enqueueDisconnect(context: Context) {
        val app = context.applicationContext
        appContext = app
        userStopped = true
        desiredUp = false
        reachedUp = false
        reconnectArmed = false
        cancelReconnect()
        io.execute {
            try {
                bringDown(app)
                TunnelState.message.postValue("")
            } catch (error: Exception) {
                Log.w(TAG, "disconnect failed: ${error.javaClass.simpleName}")
                TunnelState.message.postValue(startFailureText(app, error))
            }
        }
    }

    /** System VPN revoke is a user or OS stop. Do not auto-reconnect. */
    fun noteRevoked() {
        userStopped = true
        desiredUp = false
        reachedUp = false
        reconnectArmed = false
        cancelReconnect()
    }

    fun publishState() {
        val current = backend ?: return
        val up = current.getState(tunnel) == Tunnel.State.UP
        val shown = TunnelState.status.value
        if (up) {
            reachedUp = true
            TunnelState.status.postValue("connected")
            onUp()
        } else if (shown != "connecting") {
            TunnelState.status.postValue("disconnected")
            onDown()
        }
    }

    private fun bringUp(context: Context, summary: ConfigSummary, reconnecting: Boolean) {
        try {
            val state = backend(context).setState(tunnel, Tunnel.State.UP, summary.config)
            if (state != Tunnel.State.UP) {
                throw IllegalStateException("隧道未进入连接状态")
            }
            reachedUp = true
            reconnectArmed = false
            reconnectAttempt = 0
            CownVpnService.showConnected(summary.address)
            TunnelState.message.postValue("")
        } catch (error: Throwable) {
            Log.w(TAG, "connect failed: ${error.javaClass.simpleName}")
            abandon(context)
            if (reconnecting && desiredUp && !userStopped && reconnectAttempt < 5 && NodeStore.load(context).autoReconnect) {
                TunnelState.status.postValue("disconnected")
                TunnelState.message.postValue(startFailureText(context, error))
                Feedback.record(context, "reconnect", startFailureText(context, error))
                scheduleReconnect()
                return
            }
            fail(context, startFailureText(context, error))
        }
    }

    private fun bringDown(context: Context) {
        onDown()
        val current = backend
        if (current != null && current.getState(tunnel) == Tunnel.State.UP) {
            current.setState(tunnel, Tunnel.State.DOWN, null)
        }
        context.stopService(Intent(context, CownVpnService::class.java))
        TunnelState.status.postValue("disconnected")
        TunnelState.stats.postValue("")
    }

    private fun abandon(context: Context) {
        try {
            bringDown(context)
        } catch (error: Throwable) {
            Log.w(TAG, "cleanup after failed start", error)
            context.stopService(Intent(context, CownVpnService::class.java))
        }
    }

    private fun fail(context: Context, message: String) {
        desiredUp = false
        reconnectArmed = false
        reachedUp = false
        cancelReconnect()
        onDown()
        TunnelState.status.postValue("disconnected")
        TunnelState.stats.postValue("")
        TunnelState.message.postValue(message)
        Feedback.record(context, "connect", message)
        context.stopService(Intent(context, CownVpnService::class.java))
    }

    private fun scheduleReconnect() {
        if (reconnectQueued || userStopped || !desiredUp || !reconnectArmed) return
        val ctx = appContext ?: return
        if (!NodeStore.load(ctx).autoReconnect) return
        reconnectQueued = true
        mainHandler.postDelayed(reconnectTask, 3_000)
    }

    private fun cancelReconnect() {
        reconnectQueued = false
        mainHandler.removeCallbacks(reconnectTask)
    }

    private fun backend(context: Context): GoBackend {
        backend?.let { return it }
        return synchronized(this) {
            backend ?: GoBackend(WireGuardBackendContext(context)).also { backend = it }
        }
    }

    private fun onUp() {
        polling = true
        mainHandler.removeCallbacks(statsTask)
        mainHandler.post(statsTask)
    }

    private fun onDown() {
        polling = false
        mainHandler.removeCallbacks(statsTask)
    }

    private class CownTunnel : Tunnel {
        override fun getName(): String = "cown"

        override fun onStateChange(newState: Tunnel.State) {
            if (newState == Tunnel.State.UP) {
                reachedUp = true
                reconnectArmed = false
                reconnectAttempt = 0
                TunnelState.status.postValue("connected")
                onUp()
            } else {
                val wasUp = reachedUp
                reachedUp = false
                TunnelState.status.postValue("disconnected")
                TunnelState.stats.postValue("")
                onDown()
                if (wasUp && desiredUp && !userStopped) {
                    reconnectArmed = true
                    scheduleReconnect()
                }
            }
        }
    }
}
