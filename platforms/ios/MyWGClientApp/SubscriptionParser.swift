import Foundation

public struct ParsedNode: Equatable {
    public var name: String
    public var configText: String
    public var endpoint: String
    public init(name: String, configText: String, endpoint: String) {
        self.name = name
        self.configText = configText
        self.endpoint = endpoint
    }
}

public enum SubscriptionResult: Equatable {
    case ok(nodes: [ParsedNode], skipped: Int, skipReason: String)
    case err(String)
}

public let maxSubscriptionChars = 1024 * 1024
public let maxSubscriptionNodes = 128

/// Local parser. Supported formats match the root README. sing-box is rejected.
public func parseSubscription(_ raw: String) -> SubscriptionResult {
    var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.hasPrefix("\u{feff}") { text.removeFirst() }
    text = text.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.isEmpty { return .err("订阅内容为空") }
    if text.count > maxSubscriptionChars { return .err("订阅内容过大（超过 1MB）") }
    if htmlLike(text) { return .err("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。") }
    if let decoded = unwrapOuterBase64(text) {
        if decoded.count > maxSubscriptionChars { return .err("订阅内容过大（超过 1MB）") }
        text = decoded.trimmingCharacters(in: .whitespacesAndNewlines)
        if text.isEmpty { return .err("订阅内容为空") }
        if htmlLike(text) { return .err("订阅返回了网页而不是配置。请检查链接是否正确，或该地址是否需要登录。") }
    }
    text = stripWrappedConfPrefix(text)
    if clashOrSingBox(text) && !hasInterface(text) {
        return .err("不支持该订阅格式（疑似 sing-box 或 Clash）。本阶段仅支持 WireGuard 配置列表与标准 wg-quick 文本，不会解析 sing-box。")
    }
    let blocks = splitWgBlocks(text)
    if !blocks.isEmpty { return nodesFromBlocks(blocks) }
    return parseLineList(text)
}

public func subscriptionURLError(_ raw: String) -> String? {
    let text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.isEmpty { return "订阅地址为空" }
    guard let url = URL(string: text), let scheme = url.scheme?.lowercased(), !scheme.isEmpty else {
        return "订阅地址无效"
    }
    if scheme != "https" && scheme != "http" { return "仅支持 http 或 https 订阅链接" }
    if url.host?.isEmpty != false { return "订阅地址无效" }
    if url.user != nil || url.password != nil { return "订阅链接不应包含账号密码" }
    return nil
}

private struct WgBlock {
    var name: String
    var body: String
}

private func nodesFromBlocks(_ blocks: [WgBlock]) -> SubscriptionResult {
    if blocks.count > maxSubscriptionNodes { return .err("订阅节点过多（超过 128 个）") }
    var nodes: [ParsedNode] = []
    var skipped = 0
    var reason = ""
    for (index, block) in blocks.enumerated() {
        switch acceptConf(block.body, preferred: block.name, index: index + 1) {
        case let .ok(node):
            nodes.append(node)
        case let .err(message):
            skipped += 1
            if reason.isEmpty { reason = message }
        }
    }
    if nodes.isEmpty {
        return .err("无法解析订阅：\(reason.isEmpty ? "未找到有效的 WireGuard 配置" : reason)")
    }
    return .ok(nodes: nodes, skipped: skipped, skipReason: reason)
}

private func parseLineList(_ text: String) -> SubscriptionResult {
    let lines = contentLines(text)
    if lines.isEmpty { return .err("订阅内容为空") }
    for line in lines {
        if let scheme = unsupportedScheme(line) {
            return .err("不支持该订阅格式（检测到 \(scheme)://）。本阶段仅支持 WireGuard 配置列表、标准 wg-quick 文本、Base64，以及 vpn:// / wireguard:// 链接。不支持 sing-box、Clash 或其他代理协议。")
        }
    }
    if lines.count > maxSubscriptionNodes { return .err("订阅节点过多（超过 128 个）") }
    var nodes: [ParsedNode] = []
    var skipped = 0
    var reason = ""
    for (index, line) in lines.enumerated() {
        switch parseOneShare(line, index: index + 1) {
        case let .ok(parsed, _, _):
            nodes.append(contentsOf: parsed)
        case let .err(message):
            skipped += 1
            if reason.isEmpty { reason = message }
        }
    }
    if nodes.isEmpty {
        let detail = reason.isEmpty ? "未找到有效的 WireGuard 配置" : reason
        if detail.contains("无法解析") { return .err(detail) }
        return .err("无法解析订阅：\(detail)")
    }
    return .ok(nodes: nodes, skipped: skipped, skipReason: reason)
}

private func parseOneShare(_ line: String, index: Int) -> SubscriptionResult {
    let text = line.trimmingCharacters(in: .whitespacesAndNewlines)
    let lower = text.lowercased()
    if lower.hasPrefix("vpn://") {
        return parseOneShare(String(text.dropFirst("vpn://".count)).trimmingCharacters(in: .whitespaces), index: index)
    }
    if lower.hasPrefix("wireguard://") || lower.hasPrefix("wg://") {
        return parseWgURI(text, index: index)
    }
    if hasInterface(text) { return single(acceptConf(text, preferred: "", index: index)) }
    guard let decoded = decodeBase64Loose(text.filter { !$0.isWhitespace }) else {
        return .err("无法解析：请提供 WireGuard 配置、Base64，或 wireguard:// 链接")
    }
    let body = decoded.trimmingCharacters(in: .whitespacesAndNewlines)
    if body.hasPrefix("{") { return parseWgJSON(body, fragment: "", index: index) }
    if hasInterface(body) { return parseOneShare(body, index: index) }
    return .err("无法解析：请提供 WireGuard 配置、Base64，或 wireguard:// 链接")
}

private func parseWgURI(_ raw: String, index: Int) -> SubscriptionResult {
    var text = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    var fragment = ""
    if let hash = text.lastIndex(of: "#") {
        fragment = decodeURIComponent(String(text[text.index(after: hash)...]))
        text = String(text[..<hash])
    }
    let lower = text.lowercased()
    let rest: String
    if lower.hasPrefix("wireguard://") {
        rest = String(text.dropFirst("wireguard://".count)).trimmingCharacters(in: .whitespaces)
    } else if lower.hasPrefix("wg://") {
        rest = String(text.dropFirst("wg://".count)).trimmingCharacters(in: .whitespaces)
    } else {
        return .err("无法解析 WireGuard 分享链接")
    }
    if rest.contains("@") && rest.contains("?") { return parseUserInfoURI(rest, fragment: fragment, index: index) }
    if hasInterface(rest) { return single(acceptConf(rest, preferred: fragment, index: index)) }
    guard let decoded = decodeBase64Loose(rest.filter { !$0.isWhitespace }) else {
        return .err("无法解析 WireGuard 分享链接")
    }
    let body = decoded.trimmingCharacters(in: .whitespacesAndNewlines)
    if body.hasPrefix("{") { return parseWgJSON(body, fragment: fragment, index: index) }
    if hasInterface(body) { return single(acceptConf(body, preferred: fragment, index: index)) }
    return .err("无法解析 WireGuard 分享链接")
}

private func parseUserInfoURI(_ rest: String, fragment: String, index: Int) -> SubscriptionResult {
    guard let qIdx = rest.firstIndex(of: "?") else { return .err("WireGuard 分享链接缺少参数") }
    let authority = String(rest[..<qIdx])
    let query = String(rest[rest.index(after: qIdx)...])
    guard let at = authority.lastIndex(of: "@"), at != authority.startIndex, authority.index(after: at) != authority.endIndex else {
        return .err("WireGuard 分享链接缺少私钥或 Endpoint")
    }
    let priv = decodeURIComponent(String(authority[..<at])).trimmingCharacters(in: .whitespaces)
    let endpoint = decodeURIComponent(String(authority[authority.index(after: at)...])).trimmingCharacters(in: .whitespaces)
    if priv.isEmpty { return .err("密钥无效（PrivateKey）") }
    if endpoint.isEmpty { return .err("WireGuard 分享链接缺少 Endpoint") }
    let values = parseQuery(query)
    let pub = firstQuery(values, ["publickey", "public_key", "peer_public_key", "peerpublickey"])
    let address = firstQuery(values, ["address", "local_address", "ip"])
    let allowed = firstQuery(values, ["allowedips", "allowed_ips", "allowedip"])
    if pub.isEmpty { return .err("WireGuard 分享链接缺少 PublicKey") }
    if address.isEmpty { return .err("WireGuard 分享链接缺少 Address") }
    if allowed.isEmpty { return .err("WireGuard 分享链接缺少 AllowedIPs") }
    let conf = buildWgQuick(
        priv: priv, address: address, dns: firstQuery(values, ["dns"]),
        mtu: Int(firstQuery(values, ["mtu"])) ?? 0, pub: pub, endpoint: endpoint, allowed: allowed,
        psk: firstQuery(values, ["presharedkey", "preshared_key", "psk"]),
        keepalive: Int(firstQuery(values, ["keepalive", "persistentkeepalive"])) ?? 0
    )
    let name = fragment.isEmpty ? firstQuery(values, ["name", "remarks", "remark"]) : fragment
    return single(acceptConf(conf, preferred: name, index: index))
}

private func parseWgJSON(_ text: String, fragment: String, index: Int) -> SubscriptionResult {
    guard let data = text.data(using: .utf8),
          let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
        return .err("不支持该订阅格式（无法识别的 JSON）。本阶段不解析 sing-box。")
    }
    var lower: [String: Any] = [:]
    for (key, value) in obj {
        lower[key.lowercased().replacingOccurrences(of: "-", with: "_")] = value
    }
    if lower["outbounds"] != nil || lower["inbounds"] != nil || lower["proxies"] != nil {
        return .err("不支持该订阅格式（疑似 sing-box 或 Clash）。本阶段仅支持 WireGuard 配置列表与标准 wg-quick 文本，不会解析 sing-box。")
    }
    let priv = jsonString(lower, ["private_key", "privatekey"])
    let pub = jsonString(lower, ["peer_public_key", "public_key", "publickey", "peerpublickey"])
    let address = jsonString(lower, ["local_address", "address"])
    let endpoint = jsonString(lower, ["peer_endpoint", "endpoint", "server"])
    let allowed = jsonList(lower, ["allowed_ips", "allowedips"])
    if priv.isEmpty && pub.isEmpty && address.isEmpty {
        return .err("不支持该订阅格式（JSON 里没有 WireGuard 字段）。")
    }
    if priv.isEmpty { return .err("密钥无效（PrivateKey）") }
    if pub.isEmpty { return .err("WireGuard 分享链接缺少 PublicKey") }
    if address.isEmpty { return .err("WireGuard 分享链接缺少 Address") }
    if endpoint.isEmpty { return .err("WireGuard 分享链接缺少 Endpoint") }
    if allowed.isEmpty { return .err("WireGuard 分享链接缺少 AllowedIPs") }
    let conf = buildWgQuick(
        priv: priv, address: address, dns: jsonList(lower, ["dns"]),
        mtu: Int(jsonString(lower, ["mtu"])) ?? 0, pub: pub, endpoint: endpoint, allowed: allowed,
        psk: jsonString(lower, ["preshared_key", "presharedkey"]),
        keepalive: Int(jsonString(lower, ["keepalive", "persistent_keepalive"])) ?? 0
    )
    let name = fragment.isEmpty ? jsonString(lower, ["remarks", "remark", "name"]) : fragment
    return single(acceptConf(conf, preferred: name, index: index))
}

private enum Accept {
    case ok(ParsedNode)
    case err(String)
}

private func single(_ accept: Accept) -> SubscriptionResult {
    switch accept {
    case let .ok(node): return .ok(nodes: [node], skipped: 0, skipReason: "")
    case let .err(message): return .err(message)
    }
}

private func acceptConf(_ text: String, preferred: String, index: Int) -> Accept {
    let normalized = stripDirectives(text)
    guard hasPeer(normalized) else { return .err("至少需要一个 [Peer]") }
    switch parseWgQuick(normalized) {
    case let .failure(error):
        return .err(error.message)
    case let .success(fields):
        let name = sanitizeName(preferred.isEmpty ? endpointName(fields.endpoint, index: index) : preferred)
        return .ok(ParsedNode(name: name, configText: normalized, endpoint: fields.endpoint))
    }
}

private struct WgFields {
    var endpoint = ""
}

private struct ParseFailure: Error { var message: String }

private func parseWgQuick(_ text: String) -> Result<WgFields, ParseFailure> {
    var section = ""
    var priv = ""
    var address = ""
    var pub = ""
    var endpoint = ""
    var allowed = ""
    var psk = ""
    var sawPeer = false
    let lines = text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false)
    for (offset, raw) in lines.enumerated() {
        let line = raw.trimmingCharacters(in: .whitespaces)
        if line.isEmpty || line.hasPrefix("#") || line.hasPrefix(";") { continue }
        if line.hasPrefix("[") && line.hasSuffix("]") {
            let name = line.dropFirst().dropLast().trimmingCharacters(in: .whitespaces).lowercased()
            if name == "interface" { section = "interface"; continue }
            if name == "peer" { section = "peer"; sawPeer = true; continue }
            return .failure(ParseFailure(message: "第 \(offset + 1) 行：未知小节"))
        }
        guard let eq = line.firstIndex(of: "=") else { return .failure(ParseFailure(message: "第 \(offset + 1) 行：应为 Key = Value")) }
        let key = line[..<eq].trimmingCharacters(in: .whitespaces).lowercased()
        let value = line[line.index(after: eq)...].trimmingCharacters(in: .whitespaces)
        switch section {
        case "interface":
            if key == "privatekey" { priv = String(value) }
            if key == "address" { address = String(value).split(separator: ",").first.map { $0.trimmingCharacters(in: .whitespaces) } ?? "" }
        case "peer":
            switch key {
            case "publickey": pub = String(value)
            case "endpoint": endpoint = String(value)
            case "allowedips": allowed = String(value)
            case "presharedkey": psk = String(value)
            default: break
            }
        default:
            return .failure(ParseFailure(message: "第 \(offset + 1) 行：键值不在任何节内"))
        }
    }
    if priv.isEmpty { return .failure(ParseFailure(message: "PrivateKey 为必填项")) }
    if !isWireGuardKey(priv) { return .failure(ParseFailure(message: "密钥无效（PrivateKey）")) }
    if address.isEmpty { return .failure(ParseFailure(message: "Address 为必填项")) }
    if !sawPeer { return .failure(ParseFailure(message: "至少需要一个 [Peer]")) }
    if pub.isEmpty { return .failure(ParseFailure(message: "PublicKey 为必填项")) }
    if !isWireGuardKey(pub) { return .failure(ParseFailure(message: "密钥无效（PublicKey）")) }
    if allowed.trimmingCharacters(in: .whitespaces).isEmpty { return .failure(ParseFailure(message: "AllowedIPs 为必填项")) }
    if !psk.isEmpty && !isWireGuardKey(psk) { return .failure(ParseFailure(message: "密钥无效（PresharedKey）")) }
    return .success(WgFields(endpoint: endpoint))
}

private func buildWgQuick(priv: String, address: String, dns: String, mtu: Int, pub: String, endpoint: String, allowed: String, psk: String, keepalive: Int) -> String {
    var lines = ["[Interface]", "PrivateKey = \(priv.trimmingCharacters(in: .whitespaces))", "Address = \(address.trimmingCharacters(in: .whitespaces))"]
    if mtu > 0 { lines.append("MTU = \(mtu)") }
    if !dns.trimmingCharacters(in: .whitespaces).isEmpty { lines.append("DNS = \(dns.trimmingCharacters(in: .whitespaces))") }
    lines.append("")
    lines.append("[Peer]")
    lines.append("PublicKey = \(pub.trimmingCharacters(in: .whitespaces))")
    if !psk.trimmingCharacters(in: .whitespaces).isEmpty { lines.append("PresharedKey = \(psk.trimmingCharacters(in: .whitespaces))") }
    lines.append("AllowedIPs = \(allowed.trimmingCharacters(in: .whitespaces))")
    if !endpoint.isEmpty { lines.append("Endpoint = \(endpoint)") }
    if keepalive > 0 { lines.append("PersistentKeepalive = \(keepalive)") }
    return lines.joined(separator: "\n") + "\n"
}

private func splitWgBlocks(_ text: String) -> [WgBlock] {
    let lines = text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
    let starts = lines.indices.filter { lines[$0].trimmingCharacters(in: .whitespaces).lowercased() == "[interface]" }
    if starts.isEmpty { return [] }
    struct Span { var start: Int; var end: Int }
    var spans: [Span] = []
    for (i, start) in starts.enumerated() {
        var end = i + 1 < starts.count ? starts[i + 1] : lines.count
        while end > start + 1 {
            let line = lines[end - 1].trimmingCharacters(in: .whitespaces)
            if line.isEmpty || isComment(line) { end -= 1 } else { break }
        }
        spans.append(Span(start: start, end: end))
    }
    return spans.enumerated().map { i, span in
        let preFrom = i == 0 ? 0 : spans[i - 1].end
        let body = lines[span.start..<span.end].joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        return WgBlock(name: nameFromPreamble(lines[preFrom..<span.start].joined(separator: "\n")), body: body)
    }
}

private func nameFromPreamble(_ pre: String) -> String {
    var last = ""
    for raw in pre.split(separator: "\n", omittingEmptySubsequences: false) {
        let line0 = raw.trimmingCharacters(in: .whitespaces)
        guard isComment(line0) else { continue }
        var line = String(line0.drop { $0 == "#" || $0 == ";" || $0 == " " }).trimmingCharacters(in: .whitespaces)
        if let sep = line.firstIndex(where: { $0 == ":" || $0 == "=" }) {
            let key = line[..<sep].trimmingCharacters(in: .whitespaces).lowercased()
            if key == "name" || key == "名称" || key == "remark" || key == "remarks" {
                line = line[line.index(after: sep)...].trimmingCharacters(in: .whitespaces)
            }
        }
        if !line.isEmpty { last = line }
    }
    return last
}

private func contentLines(_ text: String) -> [String] {
    text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty && !isComment($0) }
}

private func isComment(_ line: String) -> Bool { line.hasPrefix("#") || line.hasPrefix(";") }

private func hasInterface(_ text: String) -> Bool {
    text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n").contains { $0.trimmingCharacters(in: .whitespaces).lowercased() == "[interface]" }
}

private func hasPeer(_ text: String) -> Bool {
    text.split(separator: "\n").contains { $0.trimmingCharacters(in: .whitespaces).lowercased() == "[peer]" }
}

private func htmlLike(_ text: String) -> Bool {
    let low = text.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    return low.hasPrefix("<!doctype html") || low.hasPrefix("<html") || low.hasPrefix("<head")
}

private func clashOrSingBox(_ text: String) -> Bool {
    let trim = text.trimmingCharacters(in: .whitespacesAndNewlines)
    let low = trim.lowercased()
    if trim.hasPrefix("{") || trim.hasPrefix("[") {
        if low.contains("\"outbounds\"") || low.contains("\"inbounds\"") || low.contains("\"proxies\"") { return true }
    }
    return low.hasPrefix("proxies:") || low.contains("\nproxies:")
}

private func stripWrappedConfPrefix(_ text: String) -> String {
    let trim = text.trimmingCharacters(in: .whitespacesAndNewlines)
    let lower = trim.lowercased()
    for prefix in ["vpn://", "wireguard://", "wg://"] where lower.hasPrefix(prefix) {
        let rest = String(trim.dropFirst(prefix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
        if hasInterface(rest) { return rest }
    }
    return text
}

private func unwrapOuterBase64(_ text: String) -> String? {
    if text.contains("[") || text.contains("://") { return nil }
    let compact = text.filter { !$0.isWhitespace }
    if compact.count < 24 || compact.contains("://") || !base64Like(compact) { return nil }
    guard let decoded = decodeBase64Loose(compact)?.trimmingCharacters(in: .whitespacesAndNewlines), !decoded.isEmpty, !decoded.contains("\0") else { return nil }
    let low = decoded.lowercased()
    if low.contains("[interface]") || low.contains("wireguard://") || low.contains("vpn://") || low.contains("wg://") || decoded.hasPrefix("{") {
        return decoded
    }
    return nil
}

private func base64Like(_ s: String) -> Bool {
    !s.isEmpty && s.allSatisfy { $0.isLetter || $0.isNumber || "+/=-_".contains($0) }
}

private func decodeBase64Loose(_ raw: String) -> String? {
    if raw.isEmpty { return nil }
    var s = raw.replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
    switch s.count % 4 {
    case 2: s += "=="
    case 3: s += "="
    default: break
    }
    guard let data = Data(base64Encoded: s) else { return nil }
    return String(data: data, encoding: .utf8)
}

private func unsupportedScheme(_ line: String) -> String? {
    let low = line.trimmingCharacters(in: .whitespaces).lowercased()
    for scheme in ["ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "hy2", "tuic", "socks", "socks5", "snell"] {
        if low.hasPrefix("\(scheme)://") { return scheme }
    }
    return nil
}

private func sanitizeName(_ name: String) -> String {
    let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
    let base = trimmed.isEmpty ? "节点" : trimmed
    let cleaned = String(base.map { ch -> Character in
        if ch.isLetter || ch.isNumber || ch == "_" || ch == "-" || ch == "." || ch == " " || isHan(ch) { return ch }
        return "_"
    }).prefix(64)
    let out = cleaned.trimmingCharacters(in: .whitespaces)
    return out.isEmpty ? "节点" : String(out)
}

private func isHan(_ ch: Character) -> Bool {
    guard let scalar = ch.unicodeScalars.first else { return false }
    return (0x4E00...0x9FFF).contains(Int(scalar.value))
}

private func endpointName(_ endpoint: String, index: Int) -> String {
    if let host = endpointHost(endpoint), !host.isEmpty { return host }
    return "节点 \(index)"
}

public func endpointHost(_ endpoint: String) -> String? {
    let text = endpoint.trimmingCharacters(in: .whitespacesAndNewlines)
    if text.isEmpty { return nil }
    let host: String
    if text.hasPrefix("[") {
        guard let end = text.firstIndex(of: "]"), text.distance(from: text.startIndex, to: end) > 1 else { return nil }
        host = String(text[text.index(after: text.startIndex)..<end])
    } else if let colon = text.lastIndex(of: ":"), colon != text.startIndex {
        host = String(text[..<colon])
    } else {
        host = text
    }
    let trimmed = host.trimmingCharacters(in: .whitespaces)
    if trimmed.isEmpty || trimmed.contains(where: { $0.isWhitespace || $0 == "/" || $0 == "\\" }) { return nil }
    let ok = trimmed.allSatisfy { $0.isLetter || $0.isNumber || ".:_-".contains($0) }
    return ok ? trimmed : nil
}

private func decodeURIComponent(_ raw: String) -> String {
    var bytes = [UInt8]()
    var i = raw.startIndex
    while i < raw.endIndex {
        let ch = raw[i]
        if ch == "%", let a = raw.index(i, offsetBy: 1, limitedBy: raw.endIndex), let b = raw.index(i, offsetBy: 2, limitedBy: raw.endIndex), b < raw.endIndex,
           let value = UInt8(raw[a...b], radix: 16) {
            bytes.append(value)
            i = raw.index(after: b)
            continue
        }
        bytes.append(contentsOf: String(ch).utf8)
        i = raw.index(after: i)
    }
    return String(bytes: bytes, encoding: .utf8) ?? raw
}

private func parseQuery(_ query: String) -> [String: String] {
    var out: [String: String] = [:]
    for part in query.split(separator: "&") where !part.isEmpty {
        let pair = part.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
        let key = decodeURIComponent(String(pair[0])).lowercased()
        let value = pair.count > 1 ? decodeURIComponent(String(pair[1])) : ""
        if !key.isEmpty && !value.isEmpty && out[key] == nil { out[key] = value }
    }
    return out
}

private func firstQuery(_ values: [String: String], _ keys: [String]) -> String {
    for key in keys {
        if let value = values[key], !value.trimmingCharacters(in: .whitespaces).isEmpty { return value }
    }
    return ""
}

private func jsonString(_ map: [String: Any], _ keys: [String]) -> String {
    for key in keys {
        if let value = map[key] as? String, !value.trimmingCharacters(in: .whitespaces).isEmpty { return value.trimmingCharacters(in: .whitespaces) }
        if let value = map[key] as? NSNumber {
            let type = String(cString: value.objCType)
            if type == "c" || type == "B" { continue }
            return value.stringValue
        }
    }
    return ""
}

private func jsonList(_ map: [String: Any], _ keys: [String]) -> String {
    for key in keys {
        if let value = map[key] as? String, !value.trimmingCharacters(in: .whitespaces).isEmpty { return value }
        if let value = map[key] as? [String] {
            let parts = value.map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
            if !parts.isEmpty { return parts.joined(separator: ", ") }
        }
        if let value = map[key] as? [Any] {
            let parts = value.compactMap { $0 as? String }.map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
            if !parts.isEmpty { return parts.joined(separator: ", ") }
        }
    }
    return ""
}

private func isWireGuardKey(_ raw: String) -> Bool {
    let s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard s.count == 43 || s.count == 44 else { return false }
    var padded = s
    switch padded.count % 4 {
    case 2: padded += "=="
    case 3: padded += "="
    default: break
    }
    guard let data = Data(base64Encoded: padded) else { return false }
    return data.count == 32
}

private let droppedDirectives: Set<String> = ["table", "preup", "postup", "predown", "postdown", "saveconfig"]

private func stripDirectives(_ text: String) -> String {
    text.split(separator: "\n", omittingEmptySubsequences: false).filter { raw in
        let line = raw.trimmingCharacters(in: .whitespaces)
        if line.isEmpty || line.hasPrefix("#") || line.hasPrefix(";") { return true }
        guard let eq = line.firstIndex(of: "=") else { return true }
        let key = line[..<eq].trimmingCharacters(in: .whitespaces).lowercased()
        return !droppedDirectives.contains(key)
    }.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
}
