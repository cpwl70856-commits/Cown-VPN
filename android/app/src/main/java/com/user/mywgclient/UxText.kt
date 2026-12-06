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
    fastest && (latencyMs ?: 0) > 0 -> "优先 ${latencyMs} ms"
    (latencyMs ?: 0) > 0 -> "${latencyMs} ms"
    latencyMs == -1 -> "无响应"
    else -> "未测"
}
