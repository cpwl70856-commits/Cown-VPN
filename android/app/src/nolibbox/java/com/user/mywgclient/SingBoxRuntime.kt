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

    fun missingMessage(): String =
        "未找到 libbox（sing-box $SING_BOX_VERSION）。请运行 android/scripts/fetch_libbox.sh 生成 app/libs/libbox.aar 后重新编译。不要把 AAR 提交进 git。当前不会回退到旧的 WireGuard 隧道。"
}
