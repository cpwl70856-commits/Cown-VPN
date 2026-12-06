package com.user.mywgclient

import java.util.Base64

internal const val MAX_SUBSCRIPTION_CHARS = 1024 * 1024
internal const val MAX_SUBSCRIPTION_NODES = 128

internal data class ParsedNode(
    val name: String,
    val configText: String,
    val endpoint: String,
    val protocol: String = "wireguard",
)

internal sealed class SubscriptionResult {
    data class Ok(
        val nodes: List<ParsedNode>,
        val skipped: Int,
        val skipReason: String,
    ) : SubscriptionResult()

    data class Err(val message: String) : SubscriptionResult()
}

/**
 * Local parser for the formats documented in the README.
 * Nothing in the text is sent off the device.
 *
 * Supported: Phase 1 WireGuard text, Clash YAML proxies, sing-box JSON,
 * and vmess / vless / trojan / ss / hysteria2 / socks links. The body stays
 * on device.
 */
internal fun parseSubscription(raw: String): SubscriptionResult {
    var text = raw.trim().removePrefix("\uFEFF").trim()
    if (text.isEmpty()) return SubscriptionResult.Err(adviseParse("订阅内容为空"))
    if (text.length > MAX_SUBSCRIPTION_CHARS) return SubscriptionResult.Err("订阅内容过大（超过 1MB）")
    if (htmlLike(text)) return SubscriptionResult.Err("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。")
    unwrapOuterBase64(text)?.let { decoded ->
        if (decoded.length > MAX_SUBSCRIPTION_CHARS) return SubscriptionResult.Err("订阅内容过大（超过 1MB）")
        text = decoded.trim()
        if (text.isEmpty()) return SubscriptionResult.Err(adviseParse("订阅内容为空"))
        if (htmlLike(text)) return SubscriptionResult.Err("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。")
    }
    text = stripWrappedConfPrefix(text)
    if (isClashText(text)) return tagFormat("Clash YAML", parseClashText(text))
    if (isJsonText(text)) return tagFormat("sing-box JSON", parseJsonSubscription(text))
    val blocks = splitWgBlocks(text)
    if (blocks.isNotEmpty()) return tagFormat("WireGuard（wg-quick）", nodesFromBlocks(blocks))
    return tagFormat("分享链接", parseLineList(text))
}

private fun withFormat(format: String, message: String): String {
    if (message.contains("已尝试解析")) return message
    return "已尝试解析 $format：$message"
}

internal fun adviseParse(message: String): String = when {
    message.contains("请补上标出的字段") || message.contains("请改用 vmess") -> message
    message.contains("缺少字段") -> message + "。请补上标出的字段后重新导入；如果来自订阅，也可以刷新订阅后再试。"
    message.contains("不支持") -> message + "。请改用 vmess、vless、trojan、ss、hysteria2、socks 或 wireguard，或从订阅里去掉这一条。"
    message.contains("订阅内容为空") -> message + "。请确认链接返回的是配置正文，而不是空白页。"
    else -> message
}

private fun tagFormat(format: String, result: SubscriptionResult): SubscriptionResult = when (result) {
    is SubscriptionResult.Err -> SubscriptionResult.Err(adviseParse(withFormat(format, result.message)))
    is SubscriptionResult.Ok -> result.copy(
        skipReason = if (result.skipReason.isBlank()) "" else withFormat(format, result.skipReason),
    )
}

private data class WgBlock(val name: String, val body: String)

private fun nodesFromBlocks(blocks: List<WgBlock>): SubscriptionResult {
    if (blocks.size > MAX_SUBSCRIPTION_NODES) return SubscriptionResult.Err("订阅节点过多（超过 128 个）")
    val nodes = mutableListOf<ParsedNode>()
    var skipped = 0
    var reason = ""
    blocks.forEachIndexed { index, block ->
        val (node, error) = acceptConf(block.body, block.name, index + 1)
        if (node == null) {
            skipped++
            if (reason.isEmpty()) reason = error ?: "无法解析"
        } else {
            nodes += node
        }
    }
    if (nodes.isEmpty()) {
        val detail = reason.ifBlank { "未找到有效的 WireGuard 配置" }
        return SubscriptionResult.Err("无法解析订阅：$detail")
    }
    return SubscriptionResult.Ok(nodes, skipped, reason)
}

private fun parseLineList(text: String): SubscriptionResult {
    val lines = contentLines(text)
    if (lines.isEmpty()) return SubscriptionResult.Err("订阅内容为空")
    if (lines.size > MAX_SUBSCRIPTION_NODES) return SubscriptionResult.Err("订阅节点过多（超过 128 个）")
    val nodes = mutableListOf<ParsedNode>()
    var skipped = 0
    var reason = ""
    lines.forEachIndexed { index, line ->
        when (val parsed = parseOneShare(line, index + 1)) {
            is SubscriptionResult.Ok -> nodes += parsed.nodes
            is SubscriptionResult.Err -> {
                skipped++
                if (reason.isEmpty()) reason = parsed.message
            }
        }
    }
    if (nodes.isEmpty()) {
        val detail = reason.ifBlank { "未找到有效的 WireGuard 配置" }
        return if (detail.contains("无法解析")) {
            SubscriptionResult.Err(detail)
        } else {
            SubscriptionResult.Err("无法解析订阅：$detail")
        }
    }
    return SubscriptionResult.Ok(nodes, skipped, reason)
}

private fun parseOneShare(line: String, index: Int): SubscriptionResult {
    val text = line.trim()
    val lower = text.lowercase()
    if (lower.startsWith("vpn://")) return parseOneShare(text.substring("vpn://".length).trim(), index)
    parseKnownShare(text)?.let { return it }
    if (lower.startsWith("wireguard://") || lower.startsWith("wg://")) return parseWgUri(text, index)
    if (hasInterface(text)) {
        val (node, error) = acceptConf(text, "", index)
        return if (node == null) SubscriptionResult.Err(error ?: "无法解析") else SubscriptionResult.Ok(listOf(node), 0, "")
    }
    val decoded = decodeBase64Loose(text.filter { !it.isWhitespace() })
        ?: return SubscriptionResult.Err("无法解析：请提供 WireGuard 配置、Base64，或 wireguard:// 链接")
    val body = decoded.trim()
    if (body.startsWith("{")) return parseWgJson(body, "", index)
    if (hasInterface(body)) return parseOneShare(body, index)
    return SubscriptionResult.Err("无法解析：请提供 WireGuard 配置、Base64，或 wireguard:// 链接")
}

private fun parseWgUri(raw: String, index: Int): SubscriptionResult {
    var text = raw.trim()
    var fragment = ""
    val hash = text.lastIndexOf('#')
    if (hash >= 0) {
        fragment = decodeURIComponent(text.substring(hash + 1))
        text = text.substring(0, hash)
    }
    val lower = text.lowercase()
    val rest = when {
        lower.startsWith("wireguard://") -> text.substring("wireguard://".length)
        lower.startsWith("wg://") -> text.substring("wg://".length)
        else -> return SubscriptionResult.Err("无法解析 WireGuard 分享链接")
    }.trim()
    if (rest.contains('@') && rest.contains('?')) return parseUserInfoUri(rest, fragment, index)
    if (hasInterface(rest)) {
        val (node, error) = acceptConf(rest, fragment, index)
        return if (node == null) SubscriptionResult.Err(error ?: "无法解析") else SubscriptionResult.Ok(listOf(node), 0, "")
    }
    val decoded = decodeBase64Loose(rest.filter { !it.isWhitespace() })
        ?: return SubscriptionResult.Err("无法解析 WireGuard 分享链接")
    val body = decoded.trim()
    if (body.startsWith("{")) return parseWgJson(body, fragment, index)
    if (hasInterface(body)) {
        val (node, error) = acceptConf(body, fragment, index)
        return if (node == null) SubscriptionResult.Err(error ?: "无法解析") else SubscriptionResult.Ok(listOf(node), 0, "")
    }
    return SubscriptionResult.Err("无法解析 WireGuard 分享链接")
}

private fun parseUserInfoUri(rest: String, fragment: String, index: Int): SubscriptionResult {
    val qIdx = rest.indexOf('?')
    if (qIdx < 0) return SubscriptionResult.Err("WireGuard 分享链接缺少参数")
    val authority = rest.substring(0, qIdx)
    val query = rest.substring(qIdx + 1)
    val at = authority.lastIndexOf('@')
    if (at <= 0 || at == authority.length - 1) return SubscriptionResult.Err("WireGuard 分享链接缺少私钥或 Endpoint")
    val priv = decodeURIComponent(authority.substring(0, at)).trim()
    val endpoint = decodeURIComponent(authority.substring(at + 1)).trim()
    if (priv.isEmpty()) return SubscriptionResult.Err("密钥无效（PrivateKey）")
    if (endpoint.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 Endpoint")
    val values = parseQuery(query)
    val pub = firstQuery(values, "publickey", "public_key", "peer_public_key", "peerpublickey")
    val address = firstQuery(values, "address", "local_address", "ip")
    val allowed = firstQuery(values, "allowedips", "allowed_ips", "allowedip")
    if (pub.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 PublicKey")
    if (address.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 Address")
    if (allowed.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 AllowedIPs")
    val conf = buildWgQuick(
        priv = priv,
        address = address,
        dns = firstQuery(values, "dns"),
        mtu = firstQuery(values, "mtu").toIntOrNull() ?: 0,
        pub = pub,
        endpoint = endpoint,
        allowed = allowed,
        psk = firstQuery(values, "presharedkey", "preshared_key", "psk"),
        keepalive = firstQuery(values, "keepalive", "persistentkeepalive").toIntOrNull() ?: 0,
    )
    val name = fragment.ifBlank { firstQuery(values, "name", "remarks", "remark") }
    val (node, error) = acceptConf(conf, name, index)
    return if (node == null) SubscriptionResult.Err(error ?: "无法解析") else SubscriptionResult.Ok(listOf(node), 0, "")
}

private fun hasPeer(text: String): Boolean =
    text.lineSequence().any { it.trim().equals("[Peer]", ignoreCase = true) }

private fun parseWgJson(text: String, fragment: String, index: Int): SubscriptionResult {
    val obj = try {
        parseJsonValue(text) as? Map<*, *>
    } catch (_: Exception) {
        null
    } ?: return SubscriptionResult.Err("订阅 JSON 无效")
    val lower = mutableMapOf<String, Any>()
    for ((key, value) in obj) {
        if (key is String && value != null) lower[key.lowercase().replace("-", "_")] = value
    }
    if (lower.containsKey("outbounds") || lower.containsKey("endpoints") || lower.containsKey("protocol")) {
        return parseJsonSubscription(text)
    }
    val priv = jsonString(lower, "private_key", "privatekey")
    val pub = jsonString(lower, "peer_public_key", "public_key", "publickey", "peerpublickey")
    val address = jsonString(lower, "local_address", "address")
    val endpoint = jsonString(lower, "peer_endpoint", "endpoint", "server")
    val allowed = jsonList(lower, "allowed_ips", "allowedips")
    if (priv.isEmpty() && pub.isEmpty() && address.isEmpty()) {
        return SubscriptionResult.Err("不支持该订阅格式（JSON 里没有 WireGuard 字段）。")
    }
    if (priv.isEmpty()) return SubscriptionResult.Err("密钥无效（PrivateKey）")
    if (pub.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 PublicKey")
    if (address.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 Address")
    if (endpoint.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 Endpoint")
    if (allowed.isEmpty()) return SubscriptionResult.Err("WireGuard 分享链接缺少 AllowedIPs")
    val conf = buildWgQuick(
        priv = priv,
        address = address,
        dns = jsonList(lower, "dns"),
        mtu = jsonString(lower, "mtu").toIntOrNull() ?: 0,
        pub = pub,
        endpoint = endpoint,
        allowed = allowed,
        psk = jsonString(lower, "preshared_key", "presharedkey"),
        keepalive = jsonString(lower, "keepalive", "persistent_keepalive").toIntOrNull() ?: 0,
    )
    val name = fragment.ifBlank { jsonString(lower, "remarks", "remark", "name") }
    val (node, error) = acceptConf(conf, name, index)
    return if (node == null) SubscriptionResult.Err(error ?: "无法解析") else SubscriptionResult.Ok(listOf(node), 0, "")
}

internal fun acceptConf(text: String, preferredName: String, index: Int): Pair<ParsedNode?, String?> {
    val normalized = stripWgQuickDirectives(text.trim())
    if (!hasPeer(normalized)) return null to "至少需要一个 [Peer]"
    return when (val inspection = inspectConfig(normalized)) {
        is ConfigInspection.Rejected -> null to failureMessage(inspection.failure)
        is ConfigInspection.Ready -> {
            val name = sanitizeName(
                preferredName.ifBlank { endpointName(inspection.summary.endpoint, index) },
            )
            ParsedNode(name, normalized, inspection.summary.endpoint) to null
        }
    }
}

private fun failureMessage(failure: ConfigFailure): String = when (failure) {
    ConfigFailure.Empty -> "配置内容为空"
    ConfigFailure.TooLarge -> "配置过大"
    ConfigFailure.NoAddress -> "Address 为必填项"
    ConfigFailure.NoRoute -> "AllowedIPs 为必填项"
    is ConfigFailure.Invalid -> failure.detail
}

internal fun buildWgQuick(
    priv: String,
    address: String,
    dns: String,
    mtu: Int,
    pub: String,
    endpoint: String,
    allowed: String,
    psk: String,
    keepalive: Int,
): String = buildString {
    append("[Interface]\n")
    append("PrivateKey = ").append(priv.trim()).append('\n')
    append("Address = ").append(address.trim()).append('\n')
    if (mtu > 0) append("MTU = ").append(mtu).append('\n')
    if (dns.isNotBlank()) append("DNS = ").append(dns.trim()).append('\n')
    append("\n[Peer]\n")
    append("PublicKey = ").append(pub.trim()).append('\n')
    if (psk.isNotBlank()) append("PresharedKey = ").append(psk.trim()).append('\n')
    append("AllowedIPs = ").append(allowed.trim()).append('\n')
    if (endpoint.isNotBlank()) append("Endpoint = ").append(endpoint.trim()).append('\n')
    if (keepalive > 0) append("PersistentKeepalive = ").append(keepalive).append('\n')
}

private fun splitWgBlocks(text: String): List<WgBlock> {
    val lines = text.replace("\r\n", "\n").split('\n')
    val starts = lines.mapIndexedNotNull { index, line ->
        if (line.trim().equals("[Interface]", ignoreCase = true)) index else null
    }
    if (starts.isEmpty()) return emptyList()
    data class Span(val start: Int, val end: Int)
    val spans = starts.mapIndexed { i, start ->
        var end = if (i + 1 < starts.size) starts[i + 1] else lines.size
        while (end > start + 1) {
            val line = lines[end - 1].trim()
            if (line.isEmpty() || isComment(line)) end-- else break
        }
        Span(start, end)
    }
    return spans.mapIndexed { i, span ->
        val preFrom = if (i == 0) 0 else spans[i - 1].end
        val body = lines.subList(span.start, span.end).joinToString("\n").trim()
        WgBlock(nameFromPreamble(lines.subList(preFrom, span.start).joinToString("\n")), body)
    }
}

private fun nameFromPreamble(pre: String): String {
    var last = ""
    for (raw in pre.split('\n')) {
        val line0 = raw.trim()
        if (!isComment(line0)) continue
        var line = line0.trimStart('#', ';', ' ').trim()
        val sep = line.indexOfAny(charArrayOf(':', '='))
        if (sep >= 0) {
            val key = line.substring(0, sep).trim().lowercase()
            if (key == "name" || key == "名称" || key == "remark" || key == "remarks") {
                line = line.substring(sep + 1).trim()
            }
        }
        if (line.isNotEmpty()) last = line
    }
    return last
}

private fun contentLines(text: String): List<String> =
    text.replace("\r\n", "\n").split('\n').map { it.trim() }.filter { it.isNotEmpty() && !isComment(it) }

private fun isComment(line: String) = line.startsWith("#") || line.startsWith(";")

private fun hasInterface(text: String): Boolean =
    text.replace("\r\n", "\n").lineSequence().any { it.trim().equals("[Interface]", ignoreCase = true) }

private fun htmlLike(text: String): Boolean {
    val low = text.trim().lowercase()
    return low.startsWith("<!doctype html") || low.startsWith("<html") || low.startsWith("<head")
}

private fun clashOrSingBox(text: String): Boolean {
    val trim = text.trim()
    val low = trim.lowercase()
    if (trim.startsWith("{") || trim.startsWith("[")) {
        if (low.contains("\"outbounds\"") || low.contains("\"inbounds\"") || low.contains("\"proxies\"")) return true
    }
    return low.startsWith("proxies:") || low.contains("\nproxies:")
}

private fun stripWrappedConfPrefix(text: String): String {
    val trim = text.trim()
    val lower = trim.lowercase()
    for (prefix in listOf("vpn://", "wireguard://", "wg://")) {
        if (!lower.startsWith(prefix)) continue
        val rest = trim.substring(prefix.length).trim()
        if (hasInterface(rest)) return rest
    }
    return text
}

internal fun unwrapOuterBase64(text: String): String? {
    if (text.contains('[') || text.contains("://")) return null
    val compact = text.filter { !it.isWhitespace() }
    if (compact.length < 24 || compact.contains("://") || !base64Like(compact)) return null
    val decoded = decodeBase64Loose(compact)?.trim() ?: return null
    if (decoded.isEmpty() || decoded.contains('\u0000')) return null
    val low = decoded.lowercase()
    if (low.contains("[interface]") || decoded.contains("://") || low.contains("proxies:") || decoded.startsWith("{") || decoded.startsWith("[")) {
        return decoded
    }
    return null
}

private fun base64Like(s: String): Boolean {
    if (s.isEmpty()) return false
    return s.all { it.isLetterOrDigit() || it == '+' || it == '/' || it == '=' || it == '-' || it == '_' }
}

internal fun decodeBase64Loose(raw: String): String? {
    if (raw.isEmpty()) return null
    var s = raw.replace('-', '+').replace('_', '/')
    s += when (s.length % 4) {
        2 -> "=="
        3 -> "="
        else -> ""
    }
    return try {
        String(Base64.getDecoder().decode(s), Charsets.UTF_8)
    } catch (_: IllegalArgumentException) {
        null
    }
}

private fun unsupportedScheme(line: String): String? {
    val low = line.trim().lowercase()
    for (scheme in listOf("ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "hy2", "tuic", "socks", "socks5", "snell")) {
        if (low.startsWith("$scheme://")) return scheme
    }
    return null
}

private fun sanitizeName(name: String): String {
    val cleaned = name.trim().ifEmpty { "节点" }
        .replace(Regex("[^a-zA-Z0-9_\\-\\u4e00-\\u9fff. ]"), "_")
        .take(64)
        .trim()
    return cleaned.ifEmpty { "节点" }
}

private fun endpointName(endpoint: String, index: Int): String {
    val host = endpointHost(endpoint)
    return if (host.isNullOrBlank()) "节点 $index" else host
}

/** Percent-decoding that keeps `+` intact. URLDecoder would turn a WireGuard key's `+` into a space. */
internal fun decodeURIComponent(raw: String): String {
    val out = java.io.ByteArrayOutputStream()
    var i = 0
    while (i < raw.length) {
        val c = raw[i]
        if (c == '%' && i + 2 < raw.length) {
            val byte = raw.substring(i + 1, i + 3).toIntOrNull(16)
            if (byte != null) {
                out.write(byte)
                i += 3
                continue
            }
        }
        out.write(c.toString().toByteArray(Charsets.UTF_8))
        i++
    }
    return out.toByteArray().toString(Charsets.UTF_8)
}

private fun parseQuery(query: String): Map<String, String> {
    val out = linkedMapOf<String, String>()
    if (query.isBlank()) return out
    for (part in query.split('&')) {
        if (part.isEmpty()) continue
        val eq = part.indexOf('=')
        val key = decodeURIComponent(if (eq < 0) part else part.substring(0, eq)).lowercase()
        val value = decodeURIComponent(if (eq < 0) "" else part.substring(eq + 1))
        if (key.isNotEmpty() && value.isNotEmpty() && key !in out) out[key] = value
    }
    return out
}

private fun firstQuery(values: Map<String, String>, vararg keys: String): String {
    for (key in keys) {
        values[key]?.let { if (it.isNotBlank()) return it }
    }
    return ""
}

private fun jsonString(map: Map<String, Any>, vararg keys: String): String {
    for (key in keys) {
        when (val value = map[key]) {
            is String -> if (value.isNotBlank()) return value.trim()
            is Number -> return value.toInt().toString()
        }
    }
    return ""
}

private fun jsonList(map: Map<String, Any>, vararg keys: String): String {
    for (key in keys) {
        when (val value = map[key]) {
            is String -> if (value.isNotBlank()) return value.trim()
            is List<*> -> {
                val parts = value.mapNotNull { item -> (item as? String)?.trim()?.ifBlank { null } }
                if (parts.isNotEmpty()) return parts.joinToString(", ")
            }
        }
    }
    return ""
}
