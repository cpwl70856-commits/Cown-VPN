package com.user.mywgclient

import android.content.Context
import java.io.File

/**
 * A redacted diagnostic event. [message] must not contain a private key or a full config.
 * Implement [FeedbackReporter] and assign [Feedback.reporter] to forward these later.
 * There is no upload backend in this phase.
 */
data class FeedbackReport(
    val category: String,
    val message: String,
    val atMillis: Long,
)

fun interface FeedbackReporter {
    fun submit(report: FeedbackReport)
}

/**
 * Local log plus a replaceable reporter.
 *
 * The default reporter does nothing. To hook automatic debug later, set
 * [reporter] once at process start:
 *
 * ```
 * Feedback.reporter = FeedbackReporter { report ->
 *     // report.message is already redacted. Do not attach the wg-quick text.
 * }
 * ```
 *
 * A copy is always appended to the app-private file `feedback.log`, which is
 * excluded from backup. Lines containing `PrivateKey` or `PresharedKey` are
 * rewritten, and any message that still looks like a full config is replaced.
 */
object Feedback {
    @Volatile
    var reporter: FeedbackReporter = FeedbackReporter { }

    private val secretLine = Regex("(?i)(PrivateKey|PresharedKey)\\s*=\\s*\\S+|\"(private_key|pre_shared_key|password)\"\\s*:\\s*\"[^\"]*\"")
    private val uriSecret = Regex("(?i)((?:wireguard|wg)://)[^@\\s]+@")
    private val querySecret = Regex("(?i)(password|private_key|pre_shared_key)=[^&\\s]+")
    private val parseMarkers = listOf(
        "无法解析",
        "缺少字段",
        "不支持",
        "YAML",
        "JSON",
        "订阅内容",
        "没有可用节点",
        "网页而不是配置",
    )

    fun categoryFor(category: String, message: String): String {
        if (message.contains("未找到 libbox") || message.contains("fetch_libbox.sh") || message.contains("fetchLibbox")) {
            return "missing-aar"
        }
        if (category == "import" || category == "subscription" || category == "parse") {
            if (parseMarkers.any { message.contains(it) }) return "parse"
        }
        return category.ifBlank { "app" }
    }

    fun redact(message: String): String {
        val trimmed = message.trim()
        if (trimmed.isEmpty()) return ""
        val hidden = querySecret.replace(
            uriSecret.replace(
                secretLine.replace(message) { match ->
                    val label = match.groupValues[1].ifBlank { match.groupValues[2].ifBlank { "secret" } }
                    "$label = [已隐藏]"
                },
            ) { match -> "${match.groupValues[1]}[已隐藏]@" },
        ) { match -> "${match.groupValues[1]}=[已隐藏]" }
        if (hidden.contains("[Interface]") || hidden.contains("[interface]") || hidden.contains("\"outbounds\"")) {
            return "配置内容已隐藏（报告里不包含完整配置或私钥）"
        }
        return hidden
    }

    fun record(context: Context, category: String, message: String) {
        val report = FeedbackReport(
            category = categoryFor(category, message),
            message = redact(message),
            atMillis = System.currentTimeMillis(),
        )
        append(context, report)
        reporter.submit(report)
    }

    private fun append(context: Context, report: FeedbackReport) {
        try {
            val file = File(context.filesDir, "feedback.log")
            if (file.length() > 256 * 1024) {
                val tail = file.readBytes().takeLast(128 * 1024).toByteArray()
                file.writeBytes(tail)
            }
            val line = "${report.atMillis}\t${report.category}\t${report.message.replace('\n', ' ')}\n"
            file.appendText(line)
        } catch (_: Exception) {
            // Logging must not break connect or import.
        }
    }
}
