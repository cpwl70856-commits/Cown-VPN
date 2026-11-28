package com.user.mywgclient

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import java.util.concurrent.Executors

/**
 * VPN service for the sing-box engine. libbox opens the TUN through
 * [SingBoxRuntime]; this class owns the foreground notification and the
 * [VpnService.Builder] session. It does not start a second WireGuard tunnel.
 */
class CownVpnService : VpnService() {
    private val mainHandler = Handler(Looper.getMainLooper())
    private val io = Executors.newSingleThreadExecutor()

    @Volatile
    private var destroyed = false

    @Volatile
    var tunFd: ParcelFileDescriptor? = null

    override fun onCreate() {
        createNotificationChannel()
        startInForeground(getString(R.string.notif_connecting))
        instance = this
        super.onCreate()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startInForeground(getString(R.string.notif_connecting))
        if (intent?.action == ACTION_STOP) {
            stopEngine()
            stopSelf()
            return START_NOT_STICKY
        }
        val config = try {
            java.io.File(filesDir, "singbox.json").readText()
        } catch (_: Exception) {
            ""
        }
        io.execute {
            val error = SingBoxRuntime.start(this, config)
            mainHandler.post {
                if (destroyed) return@post
                if (error != null) {
                    TunnelController.noteEngineFailure(error)
                    stopSelf()
                } else {
                    TunnelController.noteEngineUp()
                    startInForeground(getString(R.string.notif_connected, "sing-box"))
                }
            }
        }
        return START_NOT_STICKY
    }

    override fun onRevoke() {
        TunnelController.noteRevoked()
        TunnelState.message.postValue(getString(R.string.vpn_revoked))
        stopEngine()
        super.onRevoke()
    }

    override fun onDestroy() {
        destroyed = true
        if (instance === this) instance = null
        stopEngine()
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        super.onDestroy()
    }

    fun protectSocket(fd: Int): Boolean = protect(fd)

    private fun stopEngine() {
        SingBoxRuntime.stop()
        try {
            tunFd?.close()
        } catch (_: Exception) {
        }
        tunFd = null
    }

    private fun createNotificationChannel() {
        val manager = getSystemService(NotificationManager::class.java)
        val channel = NotificationChannel(
            CHANNEL_ID,
            getString(R.string.notif_channel),
            NotificationManager.IMPORTANCE_LOW,
        )
        channel.description = getString(R.string.notif_channel_desc)
        channel.setShowBadge(false)
        manager.createNotificationChannel(channel)
    }

    private fun startInForeground(text: String) {
        val notification = NotificationCompat.Builder(this, CHANNEL_ID)
            .setContentTitle(getString(R.string.app_name))
            .setContentText(text)
            .setSmallIcon(R.drawable.ic_stat_vpn)
            .setContentIntent(contentIntent())
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
        val foregroundType = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            android.content.pm.ServiceInfo.FOREGROUND_SERVICE_TYPE_SYSTEM_EXEMPTED
        } else {
            0
        }
        ServiceCompat.startForeground(this, NOTIF_ID, notification, foregroundType)
    }

    private fun contentIntent(): PendingIntent {
        val intent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        return PendingIntent.getActivity(this, 0, intent, flags)
    }

    companion object {
        const val ACTION_STOP = "com.user.mywgclient.STOP"
        private const val CHANNEL_ID = "cown_vpn"
        private const val NOTIF_ID = 1

        @Volatile
        var instance: CownVpnService? = null
    }
}
