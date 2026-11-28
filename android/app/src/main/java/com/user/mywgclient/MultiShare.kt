package com.user.mywgclient

import org.yaml.snakeyaml.Yaml
import java.util.Base64

/**
 * Clash YAML, sing-box JSON, and common proxy URIs.
 * Parsing stays on device. Unsupported protocols return a Chinese error.
 */

internal const val SING_BOX_VERSION = "1.14.6"

internal fun isClashText(text: String): Boolean {
    val low = text.lowercase()
    return low.startsWith("proxies:") || low.contains("\nproxies:")
}

internal fun isJsonText(text: String): Boolean {
    val trim = text.trim()
    if (trim.startsWith("{")) return true
    if (!trim.startsWith("[") || hasInterface(trim)) return false
    val rest = trim.drop(1).trimStart()
    return rest.startsWith("{") || rest.startsWith("\"") || rest.startsWith("]")
}

internal fun parseKnownShare(line: String): SubscriptionResult? {
    val lower = line.trim().lowercase()
    return when {
        lower.startsWith("vmess://") -> parseVmess(line.trim())
        lower.startsWith("vless://") -> parseVless(line.trim())
        lower.startsWith("trojan://") -> parseTrojan(line.trim())
        lower.startsWith("ss://") -> parseSs(line.trim())
        lower.startsWith("hysteria2://") || lower.startsWith("hy2://") -> parseHy2(line.trim())
        lower.startsWith("socks://") || lower.startsWith("socks5://") -> parseSocks(line.trim())
        lower.startsWith("ssr://") -> SubscriptionResult.Err("不支持的协议：ssr（格式 ssr://）")
        lower.startsWith("snell://") -> SubscriptionResult.Err("不支持的协议：snell（格式 snell://）")
        lower.startsWith("tuic://") -> SubscriptionResult.Err("不支持的协议：tuic（格式 tuic://）")
        lower.startsWith("hysteria://") -> SubscriptionResult.Err("不支持的协议：hysteria（格式 hysteria://，不是 hysteria2）")
        else -> null
    }
}

internal fun parseClashText(text: String): SubscriptionResult {
    val doc = try {
        Yaml().load(text) as? Map<*, *>
    } catch (_: Exception) {
        return SubscriptionResult.Err("订阅 YAML 无效（需要 proxies 列表）")
    } ?: return SubscriptionResult.Err("订阅 YAML 无效（需要 proxies 列表）")
    val proxies = stringKeyMap(doc)["proxies"] as? List<*> ?: return SubscriptionResult.Err("订阅里没有可用节点")
    if (proxies.isEmpty()) return SubscriptionResult.Err("订阅里没有可用节点")
    if (proxies.size > MAX_SUBSCRIPTION_NODES) return SubscriptionResult.Err("订阅节点过多（超过 128 个）")
    val nodes = mutableListOf<ParsedNode>()
    var skipped = 0
    var reason = ""
    proxies.forEachIndexed { index, item ->
        val map = item as? Map<*, *>
        if (map == null) {
            skipped++
            if (reason.isEmpty()) reason = "订阅 YAML 无效"
            return@forEachIndexed
        }
        when (val parsed = clashProxy(stringKeyMap(map), index + 1)) {
            is SubscriptionResult.Ok -> nodes += parsed.nodes
            is SubscriptionResult.Err -> {
                skipped++
                if (reason.isEmpty()) reason = parsed.message
            }
        }
    }
    if (nodes.isEmpty()) return SubscriptionResult.Err(reason.ifBlank { "订阅里没有可用节点" })
    return SubscriptionResult.Ok(nodes, skipped, reason)
}

internal fun parseJsonSubscription(text: String): SubscriptionResult {
    val root = try {
        parseJsonValue(text)
    } catch (_: Exception) {
        return SubscriptionResult.Err("订阅 JSON 无效")
    }
    return when (root) {
        is List<*> -> objectsToNodes(root)
        is Map<*, *> -> {
            val map = stringKeyMap(root)
            when {
                map.containsKey("outbounds") || map.containsKey("endpoints") -> {
                    val items = mutableListOf<Any?>()
                    (map["endpoints"] as? List<*>)?.forEach { items.add(it) }
                    (map["outbounds"] as? List<*>)?.forEach { items.add(it) }
                    objectsToNodes(items)
                }
                map["protocol"] is String -> shareFromMap(map, 1)
                map.containsKey("private_key") || map.containsKey("privateKey") -> {
                    val link = "wg://" + Base64.getEncoder().encodeToString(text.toByteArray())
                    parseSubscription(link)
                }
                else -> SubscriptionResult.Err("sing-box 配置无效：没有 outbounds 或 endpoints")
            }
        }
        else -> SubscriptionResult.Err("订阅 JSON 无效")
    }
}

private fun objectsToNodes(items: List<*>): SubscriptionResult {
    if (items.isEmpty()) return SubscriptionResult.Err("订阅里没有可用节点")
    if (items.size > MAX_SUBSCRIPTION_NODES) return SubscriptionResult.Err("订阅节点过多（超过 128 个）")
    val nodes = mutableListOf<ParsedNode>()
    var skipped = 0
    var reason = ""
    items.forEachIndexed { index, item ->
        val map = (item as? Map<*, *>)?.let { stringKeyMap(it) }
        if (map == null) {
            skipped++
            if (reason.isEmpty()) reason = "订阅 JSON 无效"
            return@forEachIndexed
        }
        when (val parsed = singBoxObject(map, index + 1)) {
            null -> Unit
            is SubscriptionResult.Ok -> nodes += parsed.nodes
            is SubscriptionResult.Err -> {
                skipped++
                if (reason.isEmpty()) reason = parsed.message
            }
        }
    }
    if (nodes.isEmpty()) return SubscriptionResult.Err(reason.ifBlank { "订阅里没有可用节点" })
    return SubscriptionResult.Ok(nodes, skipped, reason)
}

private fun singBoxObject(map: Map<String, Any?>, index: Int): SubscriptionResult? {
    val kind = textOf(map, "type").lowercase()
    return when (kind) {
        "", "direct", "block", "dns", "selector", "urltest" -> null
        "wireguard" -> singBoxWireGuard(map, index)
        "vmess", "vless", "trojan", "shadowsocks", "hysteria2", "socks" -> {
            val node = proxyFromMap(map, index, kind)
            checkedShare(node)
        }
        else -> SubscriptionResult.Err("不支持的协议：$kind（格式 sing-box JSON）")
    }
}

private fun clashProxy(map: Map<String, Any?>, index: Int): SubscriptionResult {
    val name = textOf(map, "name").ifBlank { "节点 $index" }
    val kind = textOf(map, "type").lowercase()
    return when (kind) {
        "ss", "shadowsocks" -> {
            if (textOf(map, "plugin").isNotEmpty()) return SubscriptionResult.Err("节点「$name」的字段 plugin 暂不支持")
            checkedShare(Share(name, "shadowsocks", textOf(map, "server"), intOf(map, "port"), method = textOf(map, "cipher", "method"), password = textOf(map, "password")))
        }
        "vmess" -> checkedShare(baseClash(name, "vmess", map).copy(uuid = textOf(map, "uuid"), alterId = intOf(map, "alterId", "alter_id"), security = textOf(map, "cipher", "security").ifBlank { "auto" }))
        "vless" -> {
            var n = baseClash(name, "vless", map).copy(uuid = textOf(map, "uuid"), flow = textOf(map, "flow"), fingerprint = textOf(map, "client-fingerprint"))
            val reality = map["reality-opts"] as? Map<*, *>
            if (reality != null) {
                val r = stringKeyMap(reality)
                n = n.copy(tls = true, realityPublicKey = textOf(r, "public-key", "public_key"), realityShortId = textOf(r, "short-id", "short_id"))
            }
            checkedShare(n)
        }
        "trojan" -> checkedShare(baseClash(name, "trojan", map).copy(password = textOf(map, "password"), tls = true, sni = textOf(map, "sni").ifBlank { textOf(map, "servername") }))
        "hysteria2", "hy2" -> checkedShare(Share(name, "hysteria2", textOf(map, "server"), intOf(map, "port"), password = textOf(map, "password", "auth"), sni = textOf(map, "sni"), tls = true, insecure = boolOf(map, "skip-cert-verify"), obfs = textOf(map, "obfs"), obfsPassword = textOf(map, "obfs-password")))
        "socks", "socks5" -> checkedShare(Share(name, "socks", textOf(map, "server"), intOf(map, "port"), username = textOf(map, "username"), password = textOf(map, "password")))
        "wireguard" -> clashWireGuard(name, map)
        "ssr", "snell", "tuic", "hysteria" -> SubscriptionResult.Err("不支持的协议：$kind（格式 Clash YAML）")
        "" -> SubscriptionResult.Err("节点「$name」缺少字段：type（格式 Clash YAML）")
        else -> SubscriptionResult.Err("不支持的协议：$kind（格式 Clash YAML）")
    }
}

private fun clashWireGuard(name: String, map: Map<String, Any?>): SubscriptionResult {
    val ip = textOf(map, "ip", "ipv4", "address", "local_address")
    if (ip.isEmpty()) return SubscriptionResult.Err("节点「$name」缺少字段：address（格式 Clash YAML，协议 wireguard）")
    val allowed = textList(map, "allowed-ips", "allowed_ips").ifEmpty { "0.0.0.0/0" }
    val conf = buildWgQuick(
        priv = textOf(map, "private-key", "private_key"),
        address = ensurePrefix(ip),
        dns = "",
        mtu = intOf(map, "mtu"),
        pub = textOf(map, "public-key", "public_key", "peer-public-key"),
        endpoint = hostPort(textOf(map, "server"), intOf(map, "port")),
        allowed = allowed,
        psk = "",
        keepalive = intOf(map, "persistent-keepalive", "keepalive"),
    )
    val (node, error) = acceptConf(conf, name, 1)
    return if (node == null) SubscriptionResult.Err(error ?: "无法解析") else SubscriptionResult.Ok(listOf(node), 0, "")
}

private fun baseClash(name: String, protocol: String, map: Map<String, Any?>): Share {
    var path = ""
    var host = textOf(map, "host")
    val ws = map["ws-opts"] as? Map<*, *>
    if (ws != null) {
        val w = stringKeyMap(ws)
        path = textOf(w, "path")
        val headers = w["headers"] as? Map<*, *>
        if (headers != null) host = textOf(stringKeyMap(headers), "Host", "host").ifBlank { host }
    }
    return Share(
        name = name,
        protocol = protocol,
        server = textOf(map, "server"),
        port = intOf(map, "port"),
        network = textOf(map, "network").ifBlank { "tcp" },
        path = path.ifBlank { textOf(map, "path") },
        host = host,
        sni = textOf(map, "servername", "sni"),
        tls = boolOf(map, "tls"),
        insecure = boolOf(map, "skip-cert-verify"),
    )
}

private fun proxyFromMap(map: Map<String, Any?>, index: Int, kind: String): Share {
    val protocol = if (kind == "shadowsocks") "shadowsocks" else kind
    val name = textOf(map, "tag").ifBlank { "节点 $index" }
    var share = Share(
        name = name,
        protocol = protocol,
        server = textOf(map, "server"),
        port = intOf(map, "server_port", "port"),
        password = textOf(map, "password"),
        method = textOf(map, "method"),
        uuid = textOf(map, "uuid"),
        alterId = intOf(map, "alter_id"),
        security = textOf(map, "security"),
        username = textOf(map, "username"),
        flow = textOf(map, "flow"),
        network = "tcp",
    )
    val tls = map["tls"] as? Map<*, *>
    if (tls != null) {
        val t = stringKeyMap(tls)
        if (boolOf(t, "enabled")) {
            share = share.copy(tls = true, sni = textOf(t, "server_name"), insecure = boolOf(t, "insecure"))
            val utls = t["utls"] as? Map<*, *>
            if (utls != null) share = share.copy(fingerprint = textOf(stringKeyMap(utls), "fingerprint"))
            val reality = t["reality"] as? Map<*, *>
            if (reality != null && boolOf(stringKeyMap(reality), "enabled")) {
                val r = stringKeyMap(reality)
                share = share.copy(realityPublicKey = textOf(r, "public_key"), realityShortId = textOf(r, "short_id"))
            }
        }
    }
    val transport = map["transport"] as? Map<*, *>
    if (transport != null) {
        val tr = stringKeyMap(transport)
        var host = ""
        val headers = tr["headers"] as? Map<*, *>
        if (headers != null) host = textOf(stringKeyMap(headers), "Host", "host")
        share = share.copy(network = textOf(tr, "type").ifBlank { "tcp" }, path = textOf(tr, "path"), host = host)
    }
    return share
}

private fun singBoxWireGuard(map: Map<String, Any?>, index: Int): SubscriptionResult {
    val name = textOf(map, "tag").ifBlank { "节点 $index" }
    val peers = map["peers"] as? List<*>
    if (peers.isNullOrEmpty()) {
        val key = textOf(map, "private_key")
        if (key.isNotEmpty() && key.length < 40) {
            return SubscriptionResult.Err("sing-box 配置无效：WireGuard 密钥无效（private_key）")
        }
        return SubscriptionResult.Err("节点「$name」缺少字段：peers（格式 sing-box JSON，协议 wireguard）")
    }
    val peer = stringKeyMap(peers.first() as? Map<*, *> ?: return SubscriptionResult.Err("订阅 JSON 无效"))
    val addresses = textList(map, "address", "local_address")
    val conf = buildWgQuick(
        priv = textOf(map, "private_key"),
        address = addresses.substringBefore(",").ifBlank { addresses },
        dns = "",
        mtu = intOf(map, "mtu"),
        pub = textOf(peer, "public_key"),
        endpoint = hostPort(textOf(peer, "address", "server"), intOf(peer, "port", "server_port")),
        allowed = textList(peer, "allowed_ips").ifBlank { "0.0.0.0/0" },
        psk = textOf(peer, "pre_shared_key"),
        keepalive = intOf(peer, "persistent_keepalive_interval"),
    )
    val (node, error) = acceptConf(conf, name, index)
    return if (node == null) {
        val detail = error ?: "无法解析"
        if (detail.contains("密钥") || detail.contains("PrivateKey") || detail.contains("PublicKey")) {
            SubscriptionResult.Err("sing-box 配置无效：$detail")
        } else {
            SubscriptionResult.Err(detail)
        }
    } else {
        SubscriptionResult.Ok(listOf(node), 0, "")
    }
}

private fun shareFromMap(map: Map<String, Any?>, index: Int): SubscriptionResult {
    val share = Share(
        name = textOf(map, "name").ifBlank { "节点 $index" },
        protocol = textOf(map, "protocol"),
        server = textOf(map, "server"),
        port = intOf(map, "port"),
        method = textOf(map, "method"),
        password = textOf(map, "password"),
        username = textOf(map, "username"),
        uuid = textOf(map, "uuid"),
        alterId = intOf(map, "alter_id"),
        security = textOf(map, "security"),
        network = textOf(map, "network").ifBlank { "tcp" },
        path = textOf(map, "path"),
        host = textOf(map, "host"),
        sni = textOf(map, "sni"),
        flow = textOf(map, "flow"),
        tls = boolOf(map, "tls"),
        insecure = boolOf(map, "insecure"),
        fingerprint = textOf(map, "fingerprint"),
        realityPublicKey = textOf(map, "reality_public_key"),
        realityShortId = textOf(map, "reality_short_id"),
    )
    return checkedShare(share)
}

private fun checkedShare(share: Share): SubscriptionResult {
    val error = share.validate()
    if (error != null) return SubscriptionResult.Err(error)
    val endpoint = if (share.server.isBlank() || share.port <= 0) "" else "${share.server}:${share.port}"
    return SubscriptionResult.Ok(listOf(ParsedNode(share.name, share.encode(), endpoint, share.protocol)), 0, "")
}

private fun parseVmess(line: String): SubscriptionResult {
    val (payload, nameFromLink) = splitHash(line.removePrefix("vmess://").removePrefix("VMESS://"))
    val decoded = decodeBase64Loose(payload.filter { !it.isWhitespace() })
        ?: return SubscriptionResult.Err("vmess 链接的 JSON 无效（需要 Base64 JSON，字段 add、port、id）")
    val obj = try {
        parseJsonValue(decoded) as? Map<*, *>
    } catch (_: Exception) {
        null
    } ?: return SubscriptionResult.Err("vmess 链接的 JSON 无效（需要字段 add、port、id）")
    val map = stringKeyMap(obj)
    val name = nameFromLink.ifBlank { textOf(map, "ps", "remarks") }.ifBlank { "vmess" }
    val tls = textOf(map, "tls").equals("tls", ignoreCase = true)
    return checkedShare(
        Share(
            name = name,
            protocol = "vmess",
            server = textOf(map, "add"),
            port = intOf(map, "port"),
            uuid = textOf(map, "id"),
            alterId = intOf(map, "aid"),
            security = textOf(map, "scy").ifBlank { "auto" },
            network = textOf(map, "net").ifBlank { "tcp" },
            path = textOf(map, "path"),
            host = textOf(map, "host"),
            sni = textOf(map, "sni"),
            tls = tls,
        ),
    )
}

private fun parseVless(line: String): SubscriptionResult = parseUserUri(line, "vless") { user, host, port, query, name ->
    val enc = query["encryption"].orEmpty()
    if (enc.isNotEmpty() && !enc.equals("none", ignoreCase = true)) {
        return@parseUserUri SubscriptionResult.Err("节点「$name」的加密方式 $enc 暂不支持")
    }
    val security = query["security"].orEmpty()
    checkedShare(
        Share(
            name = name.ifBlank { "vless" },
            protocol = "vless",
            server = host,
            port = port,
            uuid = user,
            network = query["type"].orEmpty().ifBlank { "tcp" },
            flow = query["flow"].orEmpty(),
            sni = query["sni"].orEmpty().ifBlank { query["servername"].orEmpty() },
            path = query["path"].orEmpty(),
            host = query["host"].orEmpty(),
            fingerprint = query["fp"].orEmpty(),
            tls = security.equals("tls", true) || security.equals("reality", true),
            realityPublicKey = query["pbk"].orEmpty(),
            realityShortId = query["sid"].orEmpty(),
            insecure = query["allowInsecure"] == "1" || query["insecure"] == "1",
        ),
    )
}

private fun parseTrojan(line: String): SubscriptionResult = parseUserUri(line, "trojan") { user, host, port, query, name ->
    checkedShare(
        Share(
            name = name.ifBlank { "trojan" },
            protocol = "trojan",
            server = host,
            port = port,
            password = user,
            tls = true,
            network = query["type"].orEmpty().ifBlank { "tcp" },
            sni = query["sni"].orEmpty().ifBlank { query["peer"].orEmpty() },
            path = query["path"].orEmpty(),
            host = query["host"].orEmpty(),
            insecure = query["allowInsecure"] == "1",
        ),
    )
}

private fun parseSs(line: String): SubscriptionResult {
    val (rest, name) = splitHash(line.substring(line.indexOf("://") + 3))
    val decodedUser: String
    val hostport: String
    val at = rest.lastIndexOf('@')
    if (at > 0) {
        decodedUser = decodeBase64Loose(rest.substring(0, at))
            ?: return SubscriptionResult.Err("Shadowsocks（ss://）链接无效：用户信息需要是 method:password")
        hostport = rest.substring(at + 1)
    } else {
        val whole = decodeBase64Loose(rest)
            ?: return SubscriptionResult.Err("Shadowsocks（ss://）链接无效：整段需要是 Base64 的 method:password@host:port")
        val at2 = whole.lastIndexOf('@')
        if (at2 <= 0) return SubscriptionResult.Err("Shadowsocks（ss://）链接缺少字段：server（需要 method:password@host:port）")
        decodedUser = whole.substring(0, at2)
        hostport = whole.substring(at2 + 1)
    }
    val colon = decodedUser.indexOf(':')
    if (colon <= 0) return SubscriptionResult.Err("Shadowsocks（ss://）链接缺少字段：method 或 password")
    val method = decodedUser.substring(0, colon)
    val password = decodedUser.substring(colon + 1)
    val hp = splitHostPort(hostport) ?: return SubscriptionResult.Err("节点「shadowsocks」缺少字段：server")
    return checkedShare(Share(name.ifBlank { "shadowsocks" }, "shadowsocks", hp.first, hp.second, method = method, password = password))
}

private fun parseHy2(line: String): SubscriptionResult {
    val rest = when {
        line.lowercase().startsWith("hysteria2://") -> line.substring("hysteria2://".length)
        else -> line.substring("hy2://".length)
    }
    return parseUserUri("hysteria2://$rest", "hysteria2") { user, host, port, query, name ->
        checkedShare(
            Share(
                name = name.ifBlank { "hysteria2" },
                protocol = "hysteria2",
                server = host,
                port = port,
                password = user,
                tls = true,
                sni = query["sni"].orEmpty(),
                insecure = query["insecure"] == "1",
                obfs = query["obfs"].orEmpty(),
                obfsPassword = query["obfs-password"].orEmpty(),
            ),
        )
    }
}

private fun parseSocks(line: String): SubscriptionResult {
    val rest = if (line.lowercase().startsWith("socks5://")) line.substring("socks5://".length) else line.substring("socks://".length)
    if (!rest.contains('@')) {
        val (bare, name) = splitHash(rest)
        val hp = splitHostPort(bare) ?: return SubscriptionResult.Err("节点「socks」缺少字段：server")
        return checkedShare(Share(name.ifBlank { "socks" }, "socks", hp.first, hp.second))
    }
    return parseUserUri("socks://$rest", "socks") { user, host, port, _, name ->
        val colon = user.indexOf(':')
        val username = if (colon >= 0) user.substring(0, colon) else user
        val password = if (colon >= 0) user.substring(colon + 1) else ""
        checkedShare(Share(name.ifBlank { "socks" }, "socks", host, port, username = username, password = password))
    }
}

private fun parseUserUri(
    line: String,
    scheme: String,
    build: (user: String, host: String, port: Int, query: Map<String, String>, name: String) -> SubscriptionResult,
): SubscriptionResult {
    val body = line.substringAfter("://")
    val (noHash, name) = splitHash(body)
    val qIdx = noHash.indexOf('?')
    val main = if (qIdx >= 0) noHash.substring(0, qIdx) else noHash
    val query = if (qIdx >= 0) parseQueryLoose(noHash.substring(qIdx + 1)) else emptyMap()
    val at = main.lastIndexOf('@')
    if (at <= 0) return SubscriptionResult.Err("无法解析 $scheme 链接：缺少 user@host:port")
    val user = decodeURIComponent(main.substring(0, at))
    val hp = splitHostPort(decodeURIComponent(main.substring(at + 1)))
        ?: return SubscriptionResult.Err("节点缺少字段：server（格式 $scheme://）")
    if (user.isBlank()) return SubscriptionResult.Err("无法解析 $scheme 链接：用户信息为空")
    return build(user, hp.first, hp.second, query, name)
}

internal data class Share(
    val name: String,
    val protocol: String,
    val server: String = "",
    val port: Int = 0,
    val method: String = "",
    val password: String = "",
    val username: String = "",
    val uuid: String = "",
    val alterId: Int = 0,
    val security: String = "",
    val network: String = "tcp",
    val path: String = "",
    val host: String = "",
    val sni: String = "",
    val flow: String = "",
    val tls: Boolean = false,
    val insecure: Boolean = false,
    val fingerprint: String = "",
    val realityPublicKey: String = "",
    val realityShortId: String = "",
    val obfs: String = "",
    val obfsPassword: String = "",
) {
    fun validate(): String? {
        val label = name.ifBlank { "未命名" }
        if (server.isBlank()) return "节点「$label」缺少字段：server（协议 $protocol）"
        if (port !in 1..65535) return "节点「$label」缺少字段：port（协议 $protocol）"
        when (protocol) {
            "vmess", "vless" -> if (uuid.isBlank()) return "节点「$label」缺少字段：uuid（协议 $protocol）"
            "trojan", "hysteria2" -> if (password.isBlank()) return "节点「$label」缺少字段：password（协议 $protocol）"
            "shadowsocks" -> {
                if (method.isBlank()) return "节点「$label」缺少字段：method（协议 $protocol）"
                if (password.isBlank()) return "节点「$label」缺少字段：password（协议 $protocol）"
                if (!supportedMethod(method)) return "节点「$label」的加密方式 $method 暂不支持"
            }
        }
        if (protocol == "vmess" || protocol == "vless" || protocol == "trojan") {
            val net = network.ifBlank { "tcp" }.lowercase()
            if (net != "tcp" && net != "ws") return "节点「$label」的传输方式 $net 暂不支持"
        }
        if (protocol == "vless" && flow.isNotEmpty() && flow != "xtls-rprx-vision") {
            return "节点「$label」的 flow $flow 暂不支持"
        }
        if (protocol == "hysteria2" && obfs.isNotEmpty() && obfs != "salamander") {
            return "节点「$label」的混淆方式 $obfs 暂不支持"
        }
        if (protocol !in setOf("vmess", "vless", "trojan", "shadowsocks", "hysteria2", "socks")) {
            return "不支持的协议：$protocol"
        }
        return null
    }

    fun encode(): String = buildString {
        append("{\"protocol\":").append(jsonQuote(protocol))
        append(",\"name\":").append(jsonQuote(name))
        append(",\"server\":").append(jsonQuote(server))
        append(",\"port\":").append(port)
        append(",\"method\":").append(jsonQuote(method))
        append(",\"password\":").append(jsonQuote(password))
        append(",\"username\":").append(jsonQuote(username))
        append(",\"uuid\":").append(jsonQuote(uuid))
        append(",\"alterId\":").append(alterId)
        append(",\"security\":").append(jsonQuote(security))
        append(",\"network\":").append(jsonQuote(network))
        append(",\"path\":").append(jsonQuote(path))
        append(",\"host\":").append(jsonQuote(host))
        append(",\"sni\":").append(jsonQuote(sni))
        append(",\"flow\":").append(jsonQuote(flow))
        append(",\"tls\":").append(tls)
        append(",\"insecure\":").append(insecure)
        append(",\"fingerprint\":").append(jsonQuote(fingerprint))
        append(",\"realityPublicKey\":").append(jsonQuote(realityPublicKey))
        append(",\"realityShortId\":").append(jsonQuote(realityShortId))
        append(",\"obfs\":").append(jsonQuote(obfs))
        append(",\"obfsPassword\":").append(jsonQuote(obfsPassword))
        append('}')
    }
}

internal fun decodeShare(text: String): Share? {
    val root = try {
        parseJsonValue(text) as? Map<*, *>
    } catch (_: Exception) {
        null
    } ?: return null
    val map = stringKeyMap(root)
    val protocol = textOf(map, "protocol")
    if (protocol.isEmpty()) return null
    return Share(
        name = textOf(map, "name"),
        protocol = protocol,
        server = textOf(map, "server"),
        port = intOf(map, "port"),
        method = textOf(map, "method"),
        password = textOf(map, "password"),
        username = textOf(map, "username"),
        uuid = textOf(map, "uuid"),
        alterId = intOf(map, "alterId", "alter_id"),
        security = textOf(map, "security"),
        network = textOf(map, "network").ifBlank { "tcp" },
        path = textOf(map, "path"),
        host = textOf(map, "host"),
        sni = textOf(map, "sni"),
        flow = textOf(map, "flow"),
        tls = boolOf(map, "tls"),
        insecure = boolOf(map, "insecure"),
        fingerprint = textOf(map, "fingerprint"),
        realityPublicKey = textOf(map, "realityPublicKey", "reality_public_key"),
        realityShortId = textOf(map, "realityShortId", "reality_short_id"),
        obfs = textOf(map, "obfs"),
        obfsPassword = textOf(map, "obfsPassword", "obfs_password"),
    )
}

private fun supportedMethod(method: String): Boolean = method.lowercase() in setOf(
    "aes-128-gcm",
    "aes-256-gcm",
    "chacha20-ietf-poly1305",
    "2022-blake3-aes-128-gcm",
    "2022-blake3-aes-256-gcm",
    "2022-blake3-chacha20-poly1305",
)

private fun stringKeyMap(map: Map<*, *>): Map<String, Any?> {
    val out = linkedMapOf<String, Any?>()
    for ((key, value) in map) {
        if (key is String) out[key] = value
    }
    return out
}

private fun textOf(map: Map<String, Any?>, vararg keys: String): String {
    for (key in keys) {
        when (val value = map[key]) {
            is String -> if (value.isNotBlank()) return value.trim()
            is Number -> return value.toInt().toString()
        }
    }
    return ""
}

private fun intOf(map: Map<String, Any?>, vararg keys: String): Int = textOf(map, *keys).toIntOrNull() ?: 0

private fun boolOf(map: Map<String, Any?>, key: String): Boolean = when (val value = map[key]) {
    is Boolean -> value
    is String -> value.equals("true", true) || value == "1"
    else -> false
}

private fun textList(map: Map<String, Any?>, vararg keys: String): String {
    for (key in keys) {
        when (val value = map[key]) {
            is String -> if (value.isNotBlank()) return value
            is List<*> -> {
                val parts = value.mapNotNull { (it as? String)?.trim()?.ifBlank { null } }
                if (parts.isNotEmpty()) return parts.joinToString(", ")
            }
        }
    }
    return ""
}

private fun splitHash(text: String): Pair<String, String> {
    val i = text.lastIndexOf('#')
    if (i < 0) return text to ""
    return text.substring(0, i) to decodeURIComponent(text.substring(i + 1)).trim()
}

private fun splitHostPort(hostport: String): Pair<String, Int>? {
    val value = hostport.trim()
    if (value.startsWith("[")) {
        val end = value.indexOf(']')
        if (end <= 1 || end + 2 >= value.length || value[end + 1] != ':') return null
        val port = value.substring(end + 2).toIntOrNull() ?: return null
        if (port !in 1..65535) return null
        return value.substring(1, end) to port
    }
    val colon = value.lastIndexOf(':')
    if (colon <= 0 || colon == value.length - 1) return null
    val port = value.substring(colon + 1).toIntOrNull() ?: return null
    if (port !in 1..65535) return null
    return value.substring(0, colon) to port
}

private fun hostPort(host: String, port: Int): String = if (host.contains(':')) "[$host]:$port" else "$host:$port"

private fun ensurePrefix(addr: String): String {
    val value = addr.trim()
    if (value.isEmpty() || value.contains('/')) return value
    return if (value.contains(':')) "$value/128" else "$value/32"
}

private fun parseQueryLoose(query: String): Map<String, String> {
    val out = linkedMapOf<String, String>()
    for (part in query.split('&')) {
        if (part.isEmpty()) continue
        val eq = part.indexOf('=')
        val key = decodeURIComponent(if (eq < 0) part else part.substring(0, eq))
        val value = decodeURIComponent(if (eq < 0) "" else part.substring(eq + 1))
        if (key.isNotEmpty() && value.isNotEmpty() && key !in out) out[key] = value
    }
    return out
}

private fun hasInterface(text: String): Boolean =
    text.lineSequence().any { it.trim().equals("[Interface]", ignoreCase = true) }
