package com.user.mywgclient

import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.system.OsConstants
import io.nekohasekai.libbox.BridgeOptions
import io.nekohasekai.libbox.BridgeSession
import io.nekohasekai.libbox.CommandServer
import io.nekohasekai.libbox.CommandServerHandler
import io.nekohasekai.libbox.ConnectionOwner
import io.nekohasekai.libbox.InterfaceUpdateListener
import io.nekohasekai.libbox.Libbox
import io.nekohasekai.libbox.LocalDNSTransport
import io.nekohasekai.libbox.NeighborUpdateListener
import io.nekohasekai.libbox.NetworkInterfaceIterator
import io.nekohasekai.libbox.Notification
import io.nekohasekai.libbox.OverrideOptions
import io.nekohasekai.libbox.PlatformInterface
import io.nekohasekai.libbox.PlatformUser
import io.nekohasekai.libbox.SetupOptions
import io.nekohasekai.libbox.ShellSession
import io.nekohasekai.libbox.StringIterator
import io.nekohasekai.libbox.SystemProxyStatus
import io.nekohasekai.libbox.TunOptions
import io.nekohasekai.libbox.WIFIState
import org.json.JSONObject
import java.io.File
import java.net.InetSocketAddress
import java.net.NetworkInterface
import io.nekohasekai.libbox.NetworkInterface as BoxInterface

/**
 * libbox from sing-box 1.14.6, following SagerNet/sing-box-for-android:
 * Libbox.setup, CommandServer, then startOrReloadService. OpenTun is the
 * only place a VPN interface is created.
 *
 * This file is compiled only when android/app/libs/libbox.aar exists.
 */
internal object SingBoxRuntime : CommandServerHandler, PlatformInterface {
    const val available: Boolean = true

    @Volatile
    var running: Boolean = false

    private var commandServer: CommandServer? = null
    private var service: CownVpnService? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private var interfaceListener: InterfaceUpdateListener? = null

    fun start(vpn: CownVpnService, configJson: String): String? {
        if (configJson.isBlank()) return "sing-box 配置无效"
        service = vpn
        return try {
            val base = vpn.filesDir
            val work = vpn.getExternalFilesDir(null) ?: vpn.filesDir
            val temp = vpn.cacheDir
            Libbox.setup(
                SetupOptions().also {
                    it.basePath = base.path
                    it.workingPath = work.path
                    it.tempPath = temp.path
                    it.fixAndroidStack = true
                    it.logMaxLines = 3000
                    it.debug = false
                    it.crashReportSource = "CownVPN"
                    it.appVersion = "1"
                    it.appMarketingVersion = "0.1.0"
                    it.platformMetadata = JSONObject().apply {
                        put("os", "Android " + Build.VERSION.RELEASE)
                        put("sdk", Build.VERSION.SDK_INT)
                    }.toString()
                },
            )
            Libbox.setLocale("zh-CN")
            val server = CommandServer(this, this)
            server.start()
            commandServer = server
            server.startOrReloadService(configJson, OverrideOptions())
            running = true
            null
        } catch (error: Throwable) {
            stop()
            val detail = error.message?.take(180)?.ifBlank { null } ?: error.javaClass.simpleName
            "连接失败：$detail"
        }
    }

    fun stop() {
        running = false
        val server = commandServer
        commandServer = null
        if (server != null) {
            runCatching { server.closeService() }
            runCatching { server.close() }
        }
        closeMonitor()
        service = null
    }

    override fun serviceStop() {
        if (!running) return
        running = false
        TunnelController.noteEngineDropped()
    }

    override fun serviceReload() {}

    override fun getSystemProxyStatus(): SystemProxyStatus {
        val status = SystemProxyStatus()
        status.available = false
        status.enabled = false
        return status
    }

    override fun setSystemProxyEnabled(enabled: Boolean) {}

    override fun triggerNativeCrash() {}

    override fun writeDebugMessage(message: String?) {
        if (!message.isNullOrBlank()) {
            TunnelState.message.postValue(message.take(180))
        }
    }

    override fun connectSSHAgent(): Int = error("未启用")

    override fun localDNSTransport(): LocalDNSTransport? = null

    override fun usePlatformAutoDetectInterfaceControl(): Boolean = true

    override fun autoDetectInterfaceControl(fd: Int) {
        service?.protectSocket(fd)
    }

    override fun openTun(options: TunOptions): Int {
        val vpn = service ?: error("VPN 服务未就绪")
        if (VpnService.prepare(vpn) != null) error("缺少 VPN 权限")
        val builder = vpn.Builder().setSession("Cown VPN").setMtu(options.mtu)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) builder.setMetered(false)
        val v4 = options.inet4Address
        while (v4.hasNext()) {
            val address = v4.next()
            builder.addAddress(address.address(), address.prefix())
        }
        val v6 = options.inet6Address
        while (v6.hasNext()) {
            val address = v6.next()
            builder.addAddress(address.address(), address.prefix())
        }
        if (options.autoRoute) {
            val routes = options.inet4RouteRange
            var any = false
            while (routes.hasNext()) {
                val address = routes.next()
                builder.addRoute(address.address(), address.prefix())
                any = true
            }
            val routes6 = options.inet6RouteRange
            while (routes6.hasNext()) {
                val address = routes6.next()
                builder.addRoute(address.address(), address.prefix())
                any = true
            }
            if (!any) builder.addRoute("0.0.0.0", 0)
        }
        val pfd = builder.establish() ?: error("系统没有授予 VPN")
        vpn.tunFd = pfd
        return pfd.fd
    }

    override fun findConnectionOwner(
        ipProtocol: Int,
        sourceAddress: String?,
        sourcePort: Int,
        destinationAddress: String?,
        destinationPort: Int,
    ): ConnectionOwner {
        val vpn = service ?: error("VPN 服务未就绪")
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) error("系统版本不支持查询连接所有者")
        val uid = vpn.getSystemService(ConnectivityManager::class.java).getConnectionOwnerUid(
            ipProtocol,
            InetSocketAddress(sourceAddress, sourcePort),
            InetSocketAddress(destinationAddress, destinationPort),
        )
        return ConnectionOwner().also { it.userId = uid }
    }

    override fun startDefaultInterfaceMonitor(listener: InterfaceUpdateListener?) {
        interfaceListener = listener
        val vpn = service ?: return
        val cm = vpn.getSystemService(ConnectivityManager::class.java)
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                publish(cm, network)
            }

            override fun onLost(network: Network) {
                listener?.updateDefaultInterface("", -1, false, false)
            }
        }
        networkCallback = callback
        cm.registerDefaultNetworkCallback(callback)
        cm.activeNetwork?.let { publish(cm, it) }
    }

    override fun closeDefaultInterfaceMonitor(listener: InterfaceUpdateListener?) {
        closeMonitor()
    }

    override fun getInterfaces(): NetworkInterfaceIterator {
        val vpn = service ?: return InterfaceArray(emptyList<BoxInterface>().iterator())
        val cm = vpn.getSystemService(ConnectivityManager::class.java)
        val found = mutableListOf<BoxInterface>()
        for (network in cm.allNetworks) {
            val link = cm.getLinkProperties(network) ?: continue
            val caps = cm.getNetworkCapabilities(network) ?: continue
            val name = link.interfaceName ?: continue
            val javaIf = NetworkInterface.getByName(name) ?: continue
            val box = BoxInterface()
            box.name = name
            box.index = javaIf.index
            runCatching { box.mtu = javaIf.mtu }
            box.metered = !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
            box.type = when {
                caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> Libbox.InterfaceTypeWIFI
                caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> Libbox.InterfaceTypeCellular
                caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> Libbox.InterfaceTypeEthernet
                else -> Libbox.InterfaceTypeOther
            }
            box.addresses = StringArray(javaIf.interfaceAddresses.map { "${it.address.hostAddress}/${it.networkPrefixLength}" }.iterator())
            box.dnsServer = StringArray(link.dnsServers.mapNotNull { it.hostAddress }.iterator())
            box.gateway = StringArray(emptyList<String>().iterator())
            var flags = 0
            if (caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) {
                flags = flags or OsConstants.IFF_UP or OsConstants.IFF_RUNNING
            }
            box.flags = flags
            found += box
        }
        return InterfaceArray(found.iterator())
    }

    override fun underNetworkExtension(): Boolean = false

    override fun includeAllNetworks(): Boolean = false

    override fun readWIFIState(): WIFIState = WIFIState("", "")

    override fun clearDNSCache() {}

    override fun sendNotification(notification: Notification?) {}

    override fun cancelNotification(identifier: String?, typeID: Int) {}

    override fun startNeighborMonitor(listener: NeighborUpdateListener?) {}

    override fun closeNeighborMonitor(listener: NeighborUpdateListener?) {}

    override fun registerMyInterface(name: String?) {}

    override fun usePlatformShell(): Boolean = false

    override fun checkPlatformShell() {}

    override fun openShellSession(
        user: PlatformUser?,
        command: String?,
        environ: StringIterator?,
        term: String?,
        rows: Int,
        cols: Int,
    ): ShellSession = error("未启用")

    override fun lookupUser(username: String?): PlatformUser = error("未启用")

    override fun lookupSFTPServer(): String = ""

    override fun readSystemSSHHostKey(): String = ""

    override fun tailscaleHostname(): String = ""

    override fun usePlatformBridge(): Boolean = false

    override fun createBridge(options: BridgeOptions?): BridgeSession = error("未启用")

    private fun publish(cm: ConnectivityManager, network: Network) {
        val listener = interfaceListener ?: return
        val link = cm.getLinkProperties(network) ?: return
        val name = link.interfaceName ?: return
        val index = runCatching { NetworkInterface.getByName(name).index }.getOrDefault(-1)
        listener.updateDefaultInterface(name, index, false, false)
    }

    private fun closeMonitor() {
        val vpn = service
        val callback = networkCallback
        networkCallback = null
        interfaceListener = null
        if (vpn != null && callback != null) {
            runCatching { vpn.getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(callback) }
        }
    }

    private class StringArray(private val iterator: Iterator<String>) : StringIterator {
        override fun len(): Int = 0
        override fun hasNext(): Boolean = iterator.hasNext()
        override fun next(): String = if (iterator.hasNext()) iterator.next() else ""
    }

    private class InterfaceArray(private val iterator: Iterator<BoxInterface>) : NetworkInterfaceIterator {
        override fun hasNext(): Boolean = iterator.hasNext()
        override fun next(): BoxInterface? = if (iterator.hasNext()) iterator.next() else null
    }
}
