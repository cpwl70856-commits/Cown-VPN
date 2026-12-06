package com.user.mywgclient

/**
 * Builds a sing-box 1.14 config. WireGuard is an endpoint. Other protocols are outbounds.
 * A simple-mode group of proxy nodes becomes a selector. WireGuard is emitted alone,
 * because each WireGuard endpoint would open its own interface.
 */
internal fun renderSingBox(node: WgNode, mode: String, group: List<WgNode> = listOf(node)): String {
    val route = if (mode == "global") "global" else "split"
    val members = group.ifEmpty { listOf(node) }
    val picked = members.firstOrNull { it.id == node.id } ?: node
    if (picked.protocol == "wireguard" || members.any { it.protocol == "wireguard" }) {
        return renderOne(picked, route)
    }
    return renderProxyGroup(members, picked, route)
}

private fun renderOne(node: WgNode, mode: String): String {
    val tag = safeTag(node.name, 0, emptySet())
    val outboundOrEndpoint = if (node.protocol == "wireguard") {
        ""
    } else {
        proxyOutbound(node, tag)
    }
    val endpoint = if (node.protocol == "wireguard") wgEndpoint(node, tag, mode) else ""
    val finalTag = tag
    val route = routeBlock(node, finalTag, mode)
    return assemble(endpoint, listOf(outboundOrEndpoint).filter { it.isNotEmpty() }, finalTag, route, dnsServer(node))
}

private fun renderProxyGroup(members: List<WgNode>, picked: WgNode, mode: String): String {
    val used = mutableSetOf("direct", "proxy", "tun-in")
    val tags = mutableListOf<String>()
    val bodies = mutableListOf<String>()
    var pickedTag = ""
    members.forEachIndexed { index, member ->
        val tag = safeTag(member.name, index, used)
        used += tag
        tags += tag
        if (member.id == picked.id) pickedTag = tag
        bodies += proxyOutbound(member, tag)
    }
    if (pickedTag.isEmpty()) pickedTag = tags.first()
    val selector = buildString {
        append("{\"type\":\"selector\",\"tag\":\"proxy\",\"default\":").append(jsonQuote(pickedTag))
        append(",\"outbounds\":[")
        tags.forEachIndexed { i, tag ->
            if (i > 0) append(',')
            append(jsonQuote(tag))
        }
        append("]}")
    }
    val route = routeBlock(picked, "proxy", mode)
    return assemble("", listOf(selector) + bodies, "proxy", route, dnsServer(picked))
}

private fun assemble(endpoint: String, outbounds: List<String>, detour: String, route: String, dns: String): String {
    val outs = outbounds.toMutableList()
    outs += """{"type":"direct","tag":"direct"}"""
    return buildString {
        append("{\n  \"log\": {\"level\": \"info\", \"timestamp\": true},\n")
        append("  \"dns\": {\n    \"servers\": [\n")
        append("      {\"type\": \"udp\", \"tag\": \"dns-bootstrap\", \"server\": \"1.1.1.1\"},\n")
        append("      {\"type\": \"udp\", \"tag\": \"dns-remote\", \"server\": ").append(jsonQuote(dns))
        append(", \"detour\": ").append(jsonQuote(detour))
        append(", \"domain_resolver\": \"dns-bootstrap\"}\n    ],\n")
        append("    \"final\": \"dns-remote\",\n    \"strategy\": \"prefer_ipv4\"\n  },\n")
        append("  \"inbounds\": [{\n")
        append("    \"type\": \"tun\", \"tag\": \"tun-in\",\n")
        append("    \"address\": [\"172.19.0.1/30\", \"fdfe:dcba:9876::1/126\"],\n")
        append("    \"mtu\": 1408, \"auto_route\": true, \"strict_route\": true, \"stack\": \"mixed\"\n  }],\n")
        if (endpoint.isNotEmpty()) {
            append("  \"endpoints\": [").append(endpoint).append("],\n")
        }
        append("  \"outbounds\": [")
        outs.forEachIndexed { index, item ->
            if (index > 0) append(',')
            append(item)
        }
        append("],\n  \"route\": ").append(route).append("\n}\n")
    }
}

private fun wgEndpoint(node: WgNode, tag: String, mode: String): String {
    val fields = readWg(node.configText)
    val allowed = if (mode == "global") listOf("0.0.0.0/0", "::/0") else fields.allowed
    return buildString {
        append("{\"type\":\"wireguard\",\"tag\":").append(jsonQuote(tag))
        append(",\"system\":false,\"mtu\":").append(if (fields.mtu > 0) fields.mtu else 1408)
        append(",\"private_key\":").append(jsonQuote(fields.privateKey))
        append(",\"address\":[").append(jsonQuote(fields.address)).append(']')
        append(",\"domain_resolver\":\"dns-bootstrap\",\"peers\":[{")
        append("\"address\":").append(jsonQuote(fields.host))
        append(",\"port\":").append(fields.port)
        append(",\"public_key\":").append(jsonQuote(fields.publicKey))
        append(",\"allowed_ips\":[")
        allowed.forEachIndexed { i, cidr ->
            if (i > 0) append(',')
            append(jsonQuote(cidr.trim()))
        }
        append("]")
        if (fields.psk.isNotEmpty()) append(",\"pre_shared_key\":").append(jsonQuote(fields.psk))
        if (fields.keepalive > 0) append(",\"persistent_keepalive_interval\":").append(fields.keepalive)
        append("}]}")
    }
}

private fun proxyOutbound(node: WgNode, tag: String): String {
    val share = decodeShare(node.configText) ?: throw IllegalArgumentException("节点「${node.name}」的配置无效")
    val error = share.validate()
    if (error != null) throw IllegalArgumentException(error)
    val type = if (share.protocol == "shadowsocks") "shadowsocks" else share.protocol
    return buildString {
        append("{\"type\":").append(jsonQuote(type))
        append(",\"tag\":").append(jsonQuote(tag))
        append(",\"server\":").append(jsonQuote(share.server))
        append(",\"server_port\":").append(share.port)
        append(",\"domain_resolver\":\"dns-bootstrap\"")
        when (share.protocol) {
            "shadowsocks" -> {
                append(",\"method\":").append(jsonQuote(share.method))
                append(",\"password\":").append(jsonQuote(share.password))
            }
            "vmess" -> {
                append(",\"uuid\":").append(jsonQuote(share.uuid))
                append(",\"security\":").append(jsonQuote(if (share.security.isBlank()) "auto" else share.security))
                append(",\"alter_id\":").append(share.alterId)
            }
            "vless" -> {
                append(",\"uuid\":").append(jsonQuote(share.uuid))
                if (share.flow.isNotEmpty()) append(",\"flow\":").append(jsonQuote(share.flow))
            }
            "trojan", "hysteria2" -> append(",\"password\":").append(jsonQuote(share.password))
            "socks" -> {
                append(",\"version\":\"5\"")
                if (share.username.isNotEmpty()) append(",\"username\":").append(jsonQuote(share.username))
                if (share.password.isNotEmpty()) append(",\"password\":").append(jsonQuote(share.password))
            }
        }
        if (share.protocol == "hysteria2" && share.obfs == "salamander") {
            append(",\"obfs\":{\"type\":\"salamander\",\"password\":").append(jsonQuote(share.obfsPassword)).append('}')
        }
        if (share.tls || share.realityPublicKey.isNotEmpty() || share.protocol == "trojan" || share.protocol == "hysteria2") {
            append(",\"tls\":{\"enabled\":true")
            val sni = share.sni.ifBlank { share.host }.ifBlank { if (share.server.looksLikeIp()) "" else share.server }
            if (sni.isNotEmpty()) append(",\"server_name\":").append(jsonQuote(sni))
            if (share.insecure) append(",\"insecure\":true")
            if (share.fingerprint.isNotEmpty() || share.realityPublicKey.isNotEmpty()) {
                val fp = share.fingerprint.ifBlank { "chrome" }
                append(",\"utls\":{\"enabled\":true,\"fingerprint\":").append(jsonQuote(fp)).append('}')
            }
            if (share.realityPublicKey.isNotEmpty()) {
                append(",\"reality\":{\"enabled\":true,\"public_key\":").append(jsonQuote(share.realityPublicKey))
                if (share.realityShortId.isNotEmpty()) append(",\"short_id\":").append(jsonQuote(share.realityShortId))
                append('}')
            }
            append('}')
        }
        if ((share.protocol == "vmess" || share.protocol == "vless" || share.protocol == "trojan") && share.network.equals("ws", true)) {
            append(",\"transport\":{\"type\":\"ws\"")
            if (share.path.isNotEmpty()) append(",\"path\":").append(jsonQuote(share.path))
            if (share.host.isNotEmpty()) append(",\"headers\":{\"Host\":").append(jsonQuote(share.host)).append('}')
            append('}')
        }
        append('}')
    }
}

private fun routeBlock(node: WgNode, finalTag: String, mode: String): String {
    if (mode != "split") {
        return """{"auto_detect_interface":true,"rules":[],"final":${jsonQuote(finalTag)}}"""
    }
    if (node.protocol == "wireguard") {
        val fields = readWg(node.configText)
        val specific = fields.allowed.map { it.trim() }.filter { it != "0.0.0.0/0" && it != "::/0" }
        if (specific.isEmpty()) {
            return """{"auto_detect_interface":true,"rules":[],"final":${jsonQuote(finalTag)}}"""
        }
        val cidrs = specific.joinToString(",") { jsonQuote(it) }
        return """{"auto_detect_interface":true,"rules":[{"action":"route","outbound":${jsonQuote(finalTag)},"ip_cidr":[$cidrs]}],"final":"direct"}"""
    }
    val privateNets = listOf("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "169.254.0.0/16", "fc00::/7", "fe80::/10")
        .joinToString(",") { jsonQuote(it) }
    return """{"auto_detect_interface":true,"rules":[{"action":"route","outbound":"direct","ip_cidr":[$privateNets]}],"final":${jsonQuote(finalTag)}}"""
}

private fun dnsServer(node: WgNode): String {
    if (node.protocol == "wireguard") {
        val dns = readWg(node.configText).dns.substringBefore(",").trim()
        if (dns.looksLikeIp()) return dns
    }
    return "1.1.1.1"
}

private data class WgFields(
    val privateKey: String,
    val address: String,
    val dns: String,
    val mtu: Int,
    val publicKey: String,
    val host: String,
    val port: Int,
    val allowed: List<String>,
    val psk: String,
    val keepalive: Int,
)

private fun readWg(text: String): WgFields {
    var section = ""
    val values = linkedMapOf<String, String>()
    for (raw in text.replace("\r\n", "\n").lineSequence()) {
        val line = raw.trim()
        if (line.isEmpty() || line.startsWith("#") || line.startsWith(";")) continue
        if (line.startsWith("[") && line.endsWith("]")) {
            section = line.substring(1, line.length - 1).lowercase()
            continue
        }
        val eq = line.indexOf('=')
        if (eq <= 0) continue
        val key = section + "." + line.substring(0, eq).trim().lowercase()
        values[key] = line.substring(eq + 1).trim()
    }
    val endpoint = values["peer.endpoint"].orEmpty()
    val host: String
    val port: Int
    if (endpoint.startsWith("[")) {
        val end = endpoint.indexOf(']')
        host = if (end > 1) endpoint.substring(1, end) else ""
        port = endpoint.substringAfter("]:", "").toIntOrNull() ?: 0
    } else {
        val colon = endpoint.lastIndexOf(':')
        host = if (colon > 0) endpoint.substring(0, colon) else endpoint
        port = if (colon > 0) endpoint.substring(colon + 1).toIntOrNull() ?: 0 else 0
    }
    val allowed = values["peer.allowedips"].orEmpty().split(',').map { it.trim() }.filter { it.isNotEmpty() }
    if (values["interface.privatekey"].isNullOrBlank() || values["peer.publickey"].isNullOrBlank() || allowed.isEmpty() || host.isEmpty() || port == 0) {
        throw IllegalArgumentException("WireGuard 配置无效")
    }
    return WgFields(
        privateKey = values["interface.privatekey"].orEmpty(),
        address = values["interface.address"].orEmpty().substringBefore(",").trim(),
        dns = values["interface.dns"].orEmpty(),
        mtu = values["interface.mtu"]?.toIntOrNull() ?: 0,
        publicKey = values["peer.publickey"].orEmpty(),
        host = host,
        port = port,
        allowed = allowed,
        psk = values["peer.presharedkey"].orEmpty(),
        keepalive = values["peer.persistentkeepalive"]?.toIntOrNull() ?: 0,
    )
}

private fun safeTag(name: String, index: Int, used: Set<String>): String {
    val cleaned = buildString {
        for (ch in name.trim()) {
            when {
                ch.isLetterOrDigit() || ch == '-' || ch == '_' || ch in '\u4e00'..'\u9fff' -> append(ch)
                ch == ' ' -> append('-')
            }
        }
    }.ifBlank { "node-${index + 1}" }.take(48)
    var tag = cleaned
    var n = 2
    while (tag == "direct" || tag == "proxy" || tag == "tun-in" || tag in used) {
        tag = "$cleaned-$n"
        n++
    }
    return tag
}

private fun String.looksLikeIp(): Boolean {
    val parts = split('.')
    if (parts.size == 4 && parts.all { part -> part.toIntOrNull() in 0..255 }) return true
    return contains(':') && !any { it.isLetter() }
}
