package com.user.mywgclient

/**
 * cown-smoke-v1 rows. Several emulator runs can be concatenated and passed to [summarizeSmoke].
 * Detail text is redacted. Nothing here is uploaded.
 */
internal fun smokeRow(
    atText: String,
    surface: String,
    widthDp: Int,
    heightDp: Int,
    dpi: Int,
    check: String,
    result: String,
    detail: String,
): String {
    val whenText = atText.ifBlank { "未知" }
    val where = surface.ifBlank { "unknown" }.replace('\t', '_')
    val name = check.ifBlank { "check" }.replace('\t', '_').replace('\n', ' ')
    val outcome = when (result.trim()) {
        "pass", "fail", "skip", "info" -> result.trim()
        else -> "fail"
    }
    val note = Feedback.redact(detail).replace('\t', ' ').replace('\n', ' ').trim()
    return "$whenText\t$where\t$widthDp\t$heightDp\t$dpi\t$name\t$outcome\t$note"
}

internal fun summarizeSmoke(rows: String): String {
    var passed = 0
    var failed = 0
    var skipped = 0
    var info = 0
    val fails = mutableListOf<String>()
    val skips = mutableListOf<String>()
    for (raw in rows.lineSequence()) {
        val line = raw.trim()
        if (line.isEmpty() || line.startsWith("#") || line.startsWith("cown-smoke")) continue
        val parts = line.split('\t')
        if (parts.size < 8) continue
        val width = parts[2]
        val height = parts[3]
        val dpi = parts[4]
        val check = parts[5]
        val result = parts[6]
        val detail = parts[7]
        when (result) {
            "pass" -> passed++
            "fail" -> {
                failed++
                fails.add("- $check\t${width}x${height}dp@${dpi}dpi\t$detail")
            }
            "skip" -> {
                skipped++
                skips.add("- $check\t$detail")
            }
            "info" -> info++
            else -> {
                failed++
                fails.add("- $check\t${width}x${height}dp@${dpi}dpi\t$detail")
            }
        }
    }
    val lines = mutableListOf(
        "Cown VPN 测试汇总",
        "格式：cown-smoke-v1",
        "通过：$passed",
        "失败：$failed",
        "跳过：$skipped",
        "信息：$info",
        "失败项：",
    )
    if (fails.isEmpty()) lines.add("（无）") else lines.addAll(fails)
    lines.add("跳过项：")
    if (skips.isEmpty()) lines.add("（无）") else lines.addAll(skips)
    return lines.joinToString("\n")
}
