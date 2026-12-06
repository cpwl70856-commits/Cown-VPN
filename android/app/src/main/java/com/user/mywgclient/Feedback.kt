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
 * 如何把日志反馈回来：打开「最近日志」，按类别过滤或搜索，再点「复制问题报告」
 * 或「复制错误详情」，粘贴到本仓库的 GitHub Issue。云端测试的结论写在 PR 说明里；
 * 真机测试用同一份问题报告。多次云端结果用 cown-smoke-v1 汇总。日志只在本机，
 * 本阶段不会上传。不要附上原始配置或私钥。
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

    private val secretLine = Regex("(?i)(PrivateKey|PresharedKey)\\s*=\\s*\\S+|\"(private_key|pre_shared_key|password|uuid|id)\"\\s*:\\s*\"[^\"]*\"")
    private val uriSecret = Regex("(?i)((?:wireguard|wg|vless|trojan|ss|hysteria2|hy2|socks5?)://)[^@\\s]+@")
    private val vmessSecret = Regex("(?i)(vmess://)[A-Za-z0-9+/=_-]+")
    private val ssBlob = Regex("(?i)(ss://)[A-Za-z0-9+/=]{8,}")
    private val urlUser = Regex("([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\\s:@]+:[^/\\s@]+@")
    private val querySecret = Regex("(?i)(password|private_key|pre_shared_key|token|uuid)=[^&\\s]+")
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

    fun eventFor(category: String, message: String): String {
        val cat = categoryFor(category, message)
        return when (cat) {
            "missing-aar" -> "missing_aar"
            "missing-binary" -> "missing_binary"
            "parse" -> "parse_failed"
            "connect", "reconnect" -> "connect_failed"
            "feedback" -> "issue_report"
            else -> {
                if (message.contains("下载") && (message.contains("失败") || message.contains("404") || message.contains("网络"))) {
                    "download_failed"
                } else {
                    cat
                }
            }
        }
    }

    fun redact(message: String): String {
        val trimmed = message.trim()
        if (trimmed.isEmpty()) return ""
        val hidden = querySecret.replace(
            urlUser.replace(
                ssBlob.replace(
                    vmessSecret.replace(
                        uriSecret.replace(
                            secretLine.replace(message) { match ->
                                val label = match.groupValues[1].ifBlank { match.groupValues[2].ifBlank { "secret" } }
                                "$label = [已隐藏]"
                            },
                        ) { match -> "${match.groupValues[1]}[已隐藏]@" },
                    ) { match -> "${match.groupValues[1]}[已隐藏]" },
                ) { match -> "${match.groupValues[1]}[已隐藏]" },
            ) { match -> "${match.groupValues[1]}[已隐藏]@" },
        ) { match -> "${match.groupValues[1]}=[已隐藏]" }
        if (hidden.contains("[Interface]") || hidden.contains("[interface]") || hidden.contains("\"outbounds\"")) {
            return "配置内容已隐藏（报告里不包含完整配置或私钥）"
        }
        return hidden
    }

    fun record(context: Context, category: String, message: String) {
        val redacted = redact(message)
        val report = FeedbackReport(
            category = categoryFor(category, redacted),
            message = redacted,
            atMillis = System.currentTimeMillis(),
        )
        append(context, report, eventFor(report.category, redacted))
        reporter.submit(report)
    }

    fun readRaw(context: Context): String {
        val file = File(context.filesDir, "feedback.log")
        if (!file.isFile) return ""
        return try {
            file.readText()
        } catch (_: Exception) {
            ""
        }
    }

    fun filterLogs(raw: String, category: String, query: String): String {
        val needle = query.trim().lowercase()
        val matched = raw.lineSequence().map { it.trim() }.filter { line ->
            line.contains('\t') && categoryMatch(line, category) &&
                (needle.isEmpty() || presentLine(line).lowercase().contains(needle))
        }.map { presentLine(it) }.toList()
        if (matched.isEmpty()) return "没有符合条件的日志。"
        return matched.joinToString("\n")
    }

    fun feedbackHowTo(): String =
        "反馈步骤：打开「最近日志」，按类别过滤或搜索，点「复制问题报告」，粘贴到 GitHub Issue（https://github.com/cpwl70856-commits/Cown-VPN/issues）。云端测试把同一份字段写进 PR 说明；真机测试用这份报告。不要附上私钥或完整配置。"

    fun problemReport(
        atText: String,
        platform: String,
        action: String,
        kind: String,
        error: String,
        snippet: String,
        status: String = "",
        lastAction: String = "",
        summary: String = "",
    ): String {
        val safeError = redact(error).trim().ifBlank { "（无）" }
        val safeSnippet = redact(snippet).trim().ifBlank { "（无）" }
        val safeSummary = redact(summary).trim().ifBlank { "（无）" }
        val whenText = atText.ifBlank { "未知" }
        val where = platform.ifBlank { "未知" }
        val did = action.ifBlank { "未填写" }
        val why = kind.ifBlank { "其他" }
        val now = status.trim().ifBlank { "（无）" }
        val last = lastAction.trim().ifBlank { did }
        return "Cown VPN 问题报告\n" +
            "时间：$whenText\n" +
            "平台：$where\n" +
            "当前状态：$now\n" +
            "最后操作：$last\n" +
            "操作：$did\n" +
            "错误分类：$why\n" +
            "错误：$safeError\n" +
            "配置摘要：$safeSummary\n" +
            "日志片段：\n$safeSnippet\n" +
            "说明：以上内容已去掉私钥和密码，只保存在本机。请粘贴到 GitHub Issue 反馈。本阶段不会自动上传。云端测试结论写在 PR 说明；真机测试使用同一模板。\n" +
            feedbackHowTo()
    }

    private fun categoryMatch(line: String, category: String): Boolean {
        val parts = line.split('\t')
        val cat = parts.getOrNull(1).orEmpty()
        val event = parts.getOrNull(2).orEmpty()
        return when (category.trim()) {
            "", "all", "全部" -> true
            "connect", "连接" -> cat == "connect" || cat == "reconnect" || event == "connect_failed"
            "parse", "解析" -> cat == "parse" || event == "parse_failed"
            "subscription", "订阅" -> cat == "subscription"
            "missing", "缺少程序" -> cat == "missing-aar" || cat == "missing-binary" || event == "missing_aar" || event == "missing_binary"
            "download", "下载" -> event == "download_failed" || line.contains("下载")
            else -> cat == category || event == category
        }
    }

    fun readRecent(context: Context, limit: Int = 40): String {
        val header = "最近日志只保存在本机，已去掉私钥和密码，不会上传。\n" +
            "以后若要接入上报，在进程启动时设置 Feedback.reporter。不要把原始配置附在报告里。\n\n"
        val file = File(context.filesDir, "feedback.log")
        if (!file.isFile) return header + "还没有本地日志。"
        return header + formatRecent(file.readText(), limit)
    }

    fun formatRecent(text: String, limit: Int): String {
        val lines = text.trimEnd().lineSequence().filter { it.isNotBlank() }.toList()
        if (lines.isEmpty()) return "还没有本地日志。"
        val tail = if (lines.size > limit) lines.takeLast(limit) else lines
        return tail.joinToString("\n") { presentLine(it) }
    }

    fun presentLine(line: String): String {
        val parts = line.split('\t')
        if (parts.size >= 3) {
            val copy = parts.toMutableList()
            copy[copy.lastIndex] = redact(copy.last())
            return copy.joinToString("\t")
        }
        return redact(line)
    }

    private fun append(context: Context, report: FeedbackReport, event: String) {
        try {
            val file = File(context.filesDir, "feedback.log")
            if (file.length() > 256 * 1024) {
                val tail = file.readBytes().takeLast(128 * 1024).toByteArray()
                file.writeBytes(tail)
            }
            val line = "${report.atMillis}\t${report.category}\t$event\t${report.message.replace('\n', ' ')}\n"
            file.appendText(line)
        } catch (_: Exception) {
            // Logging must not break connect or import.
        }
    }
}
