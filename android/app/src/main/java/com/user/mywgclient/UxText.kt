package com.user.mywgclient

import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

internal fun connectionStatusText(status: String?): String = when (status) {
    "connected" -> "已连接"
    "connecting" -> "正在连接…"
    "failed" -> "连接失败"
    else -> "未连接"
}

internal fun connectAdvice(message: String): String {
    if (message.contains("建议：")) return ""
    return when {
        message.contains("未找到 libbox") || message.contains("fetch_libbox") || message.contains("fetchLibbox") ->
            "建议：在电脑上运行 ./android/scripts/fetch_libbox.sh。脚本会显示下载进度，失败会自动重试，并尽可能断点续传。只有下载失败才需要完整编译环境，生成后要重新编译安装。"
        message.contains("缺少字段") || message.contains("配置无效") || message.contains("sing-box 配置") ->
            "建议：这是配置问题。请检查节点是否缺少服务器、端口或密钥，或重新导入、刷新订阅。"
        message.contains("未授予 VPN") || message.contains("VPN 权限") ->
            "建议：请允许创建 VPN 连接后再试。"
        message.contains("Endpoint") || message.contains("无法解析") ->
            "建议：这像是节点地址问题。请核对服务器和端口，或换一个节点。"
        else ->
            "建议：检查节点和网络。可打开「最近日志」查看本机记录（已去掉私钥，不会上传）。"
    }
}

internal fun explainFailure(message: String): String {
    val advice = connectAdvice(message)
    if (advice.isBlank() || message.contains(advice)) return message
    return message.trim() + "\n" + advice
}

internal fun formatLocalTime(millis: Long): String {
    if (millis <= 0L) return ""
    return SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.CHINA).format(Date(millis))
}

internal fun nodeLatencyMark(latencyMs: Int?, fastest: Boolean): String = when {
    fastest && (latencyMs ?: 0) > 0 -> "优先 · ${latencyMs} ms"
    (latencyMs ?: 0) > 0 -> "${latencyMs} ms · 点此重测"
    latencyMs == -1 -> "无响应 · 点此重测"
    else -> "未测 · 点此刷新"
}

internal data class NextStep(val id: String, val label: String)

internal fun failureKind(message: String): String {
    val lower = message.lowercase()
    return when {
        message.contains("未找到 libbox") || message.contains("fetch_libbox") || message.contains("fetchLibbox") ||
            message.contains("未找到 sing-box") || message.contains("fetch-sing-box") -> "missing-program"
        message.contains("未授予") || message.contains("VPN 权限") || message.contains("权限") || lower.contains("permission") ->
            "permission"
        message.contains("缺少字段") || message.contains("配置无效") || message.contains("密钥") || message.contains("sing-box 配置") ->
            "config"
        message.contains("Endpoint") || message.contains("无法解析") || lower.contains("no such host") -> "endpoint"
        message.contains("超时") || lower.contains("timeout") || message.contains("网络") || message.contains("不可达") -> "network"
        else -> "other"
    }
}

internal fun failureKindLabel(kind: String): String = when (kind) {
    "missing-program" -> "缺少程序"
    "config" -> "配置问题"
    "permission" -> "权限"
    "endpoint" -> "节点地址"
    "network" -> "网络"
    "parse" -> "解析失败"
    else -> "其他"
}

internal fun failureSteps(message: String): List<NextStep> = when (failureKind(message)) {
    "missing-program" -> listOf(NextStep("copy_command", "复制获取命令"), NextStep("open_logs", "打开最近日志"))
    "config" -> listOf(
        NextStep("copy_error", "复制错误详情"),
        NextStep("refresh_sub", "刷新订阅"),
        NextStep("open_logs", "打开最近日志"),
    )
    "permission" -> listOf(NextStep("retry", "重试连接"), NextStep("open_logs", "打开最近日志"))
    "endpoint" -> listOf(
        NextStep("test_latency", "刷新延迟"),
        NextStep("retry", "重试连接"),
        NextStep("open_logs", "打开最近日志"),
    )
    "network" -> listOf(NextStep("retry", "重试连接"), NextStep("open_logs", "打开最近日志"))
    else -> listOf(
        NextStep("retry", "重试连接"),
        NextStep("copy_error", "复制错误详情"),
        NextStep("open_logs", "打开最近日志"),
    )
}

internal fun parseSteps(allowRetry: Boolean): List<NextStep> = if (allowRetry) {
    listOf(NextStep("copy_error", "复制错误详情"), NextStep("refresh_sub", "重试刷新"), NextStep("open_logs", "打开最近日志"))
} else {
    listOf(NextStep("copy_error", "复制错误详情"), NextStep("open_logs", "打开最近日志"))
}

internal fun subscriptionSteps(): List<NextStep> = listOf(
    NextStep("refresh_sub", "重试刷新"),
    NextStep("open_logs", "打开最近日志"),
)

internal fun recoveryCommand(message: String): String = if (
    message.contains("libbox") || message.contains("fetch_libbox") || message.contains("fetchLibbox")
) {
    "./android/scripts/fetch_libbox.sh\n./gradlew fetchLibbox"
} else {
    "./scripts/fetch-sing-box.sh"
}

internal fun connectingStep(elapsedSec: Long): String = when {
    elapsedSec < 2 -> "正在准备连接"
    elapsedSec < 6 -> "正在启动隧道"
    else -> "正在等待节点响应"
}

internal fun connectionHeadline(status: String?, elapsedSec: Long): String = when (status) {
    "connected" -> "● 已连接 · 可以正常使用 · 已连接时长 " + formatConnected(elapsedSec)
    "connecting" -> "◐ 正在连接 · " + connectingStep(elapsedSec)
    "failed" -> "✕ 连接失败"
    else -> "○ 未连接"
}

internal fun formatConnected(elapsedSec: Long): String {
    val s = elapsedSec.coerceAtLeast(0)
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = s % 60
    return when {
        h > 0 -> "${h}小时${m}分${sec}秒"
        m > 0 -> "${m}分${sec}秒"
        else -> "${sec}秒"
    }
}

internal fun connectingDetailLine(elapsedSec: Long): String =
    "第 ${elapsedSec.coerceAtLeast(0)} 秒 · ${connectingStep(elapsedSec)}"

internal fun subscriptionPhaseText(phase: String): String = when (phase) {
    "parse" -> "正在解析订阅…"
    else -> "正在下载订阅…完成后会继续解析。"
}

internal fun subscriptionButtonText(phase: String): String = when (phase) {
    "parse" -> "正在解析…"
    "download" -> "正在下载…"
    "retry" -> "重试刷新"
    else -> "刷新订阅"
}

/**
 * Dp from the top of the simple page down to the bottom of the failure-action row.
 * The long error text sits below the connect button, so it no longer pushes those
 * buttons off a short screen. The page itself scrolls when the rest does not fit.
 */
internal const val failureRowBottomDp = 32 + 56 + 36 + 96 + 48

internal fun failureButtonsFit(heightDp: Int): Boolean = heightDp >= failureRowBottomDp + 16

/** Dialog log pane height. Short screens keep the filter and copy buttons on screen. */
internal fun logsPaneHeightPx(screenHeightPx: Int, density: Float): Int {
    val preferred = (screenHeightPx * 0.28f).toInt()
    val max = (240 * density).toInt()
    val min = (48 * density).toInt()
    return preferred.coerceIn(min, max)
}

/** Host and port only. Share links, userinfo, and key material become a dash. */
internal fun safeEndpoint(endpoint: String): String {
    val trimmed = endpoint.trim()
    if (trimmed.isEmpty()) return "—"
    val lower = trimmed.lowercase()
    if (
        trimmed.contains("://") ||
        trimmed.contains("[Interface]", ignoreCase = true) ||
        trimmed.contains("PrivateKey", ignoreCase = true) ||
        trimmed.contains("PresharedKey", ignoreCase = true) ||
        lower.contains("password=") ||
        lower.contains("private_key") ||
        trimmed.contains("\"outbounds\"")
    ) {
        return "—"
    }
    val noQuery = trimmed.substringBefore('?').substringBefore('#')
    val host = if (noQuery.contains("@")) noQuery.substringAfterLast('@') else noQuery
    if (host.length > 80) return host.take(80)
    return host
}

/**
 * A short, redacted picture of the current setup. No subscription URL, private key, or full config.
 */
internal fun configSummary(
    simple: Boolean,
    route: String,
    nodeCount: Int,
    engineReady: Boolean,
    hasSubscription: Boolean,
    protocol: String,
    endpoint: String,
): String {
    val mode = if (simple) "简单模式" else "高级模式"
    val routeLabel = if (route == "global") "全局" else "分流"
    val engine = if (engineReady) "连接程序已就绪" else "连接程序未就绪"
    val sub = if (hasSubscription) "已保存订阅" else "无订阅"
    val proto = protocol.ifBlank { "—" }
    val count = if (nodeCount < 0) 0 else nodeCount
    return "$mode · $routeLabel · 节点 $count 个 · $engine · $sub · $proto · ${safeEndpoint(endpoint)}"
}

internal fun subscriptionFailureText(message: String): String {
    val msg = message.trim().ifBlank { "订阅刷新失败" }
    if (msg.contains("重试刷新")) return msg
    return msg + "\n可以点「重试刷新」。失败原因已写入本机日志（已去掉私钥，不会上传）。"
}

internal val logFilterLabels = listOf("全部", "连接", "解析", "订阅", "缺少程序", "下载")
