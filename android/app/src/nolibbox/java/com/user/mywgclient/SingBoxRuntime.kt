package com.user.mywgclient

/**
 * Used when app/libs/libbox.aar is not present. Connect fails with a Chinese
 * error instead of falling back to the WireGuard GoBackend, so the process
 * never opens two VPN stacks.
 */
internal object SingBoxRuntime {
    const val available: Boolean = false

    @Volatile
    var running: Boolean = false

    fun start(service: CownVpnService, configJson: String): String? {
        running = false
        if (configJson.isBlank()) return "sing-box 配置无效"
        return missingMessage()
    }

    fun stop() {
        running = false
    }

    fun missingMessage(): String = LibboxSetup.missingMessage()
}
