import XCTest
@testable import CownNodes

final class SubscriptionTests: XCTestCase {
    func testEmptyInvalidAndUnsupported() {
        let cases: [(String, String)] = [
            ("  \n", "订阅内容为空"),
            ("this is not a wireguard config", "无法解析"),
            ("[Interface]\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = \(pub)\nAllowedIPs = 0.0.0.0/0\n", "PrivateKey"),
            ("[Interface]\nPrivateKey = \(priv)\nAddress = 10.8.0.2/24\n", "Peer"),
            ("[Interface]\nPrivateKey = \(priv)\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = \(pub)\nEndpoint = vpn.example.com:51820\n", "AllowedIPs"),
            ("[Interface]\nPrivateKey = not-a-key\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = \(pub)\nAllowedIPs = 0.0.0.0/0\n", "密钥无效"),
            ("ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#hk", "不支持该订阅格式"),
            (#"{"outbounds":[{"type":"wireguard","private_key":"abc"}]}"#, "sing-box"),
            ("proxies:\n  - name: a\n    type: wireguard\n", "sing-box"),
            ("<!DOCTYPE html><html><body>login</body></html>", "网页"),
        ]
        for (input, want) in cases {
            guard case let .err(message) = parseSubscription(input) else {
                XCTFail("expected error containing \(want)")
                continue
            }
            XCTAssertTrue(message.contains(want), message)
            XCTAssertFalse(message.contains(priv))
        }
    }

    func testTooLarge() {
        guard case let .err(message) = parseSubscription(String(repeating: "a", count: maxSubscriptionChars + 1)) else {
            return XCTFail("expected error")
        }
        XCTAssertTrue(message.contains("过大"))
    }

    func testListBase64AndURI() throws {
        let body = "# 香港 01\n" + conf("hk.example.com:51820") + "\n# 日本 02\n" + conf("jp.example.com:51820")
        guard case let .ok(nodes, skipped, _) = parseSubscription(body) else { return XCTFail("list") }
        XCTAssertEqual(nodes.count, 2)
        XCTAssertEqual(skipped, 0)
        XCTAssertEqual(nodes[0].name, "香港 01")
        XCTAssertEqual(nodes[0].endpoint, "hk.example.com:51820")
        XCTAssertEqual(nodes[1].name, "日本 02")

        let encoded = Data(body.utf8).base64EncodedString()
        let wrapped = stride(from: 0, to: encoded.count, by: 76).map { offset -> String in
            let start = encoded.index(encoded.startIndex, offsetBy: offset)
            let end = encoded.index(start, offsetBy: 76, limitedBy: encoded.endIndex) ?? encoded.endIndex
            return String(encoded[start..<end])
        }.joined(separator: "\n")
        guard case let .ok(decoded, _, _) = parseSubscription(wrapped) else { return XCTFail("base64") }
        XCTAssertEqual(decoded[0].name, "香港 01")

        let line = "vpn://" + Data(conf("10.1.2.3:51820").utf8).base64EncodedString()
        guard case let .ok(one, _, _) = parseSubscription(line) else { return XCTFail("vpn") }
        XCTAssertEqual(one[0].endpoint, "10.1.2.3:51820")

        let uri = "wireguard://\(priv)@vpn.example.com:51820?publickey=\(pub)&address=10.8.0.2/24&allowedips=0.0.0.0/0&dns=1.1.1.1&mtu=1280&keepalive=25#香港"
        guard case let .ok(fromURI, _, _) = parseSubscription(uri) else { return XCTFail("uri \(parseSubscription(uri))") }
        XCTAssertEqual(fromURI[0].name, "香港")
        XCTAssertEqual(fromURI[0].endpoint, "vpn.example.com:51820")
        XCTAssertTrue(fromURI[0].configText.contains("MTU = 1280"))

        guard case let .err(missing) = parseSubscription("wireguard://\(priv)@vpn.example.com:51820?publickey=\(pub)&address=10.8.0.2/24#noname") else {
            return XCTFail("expected missing allowedips")
        }
        XCTAssertTrue(missing.contains("AllowedIPs"))

        let json = #"{"private_key":"\#(priv)","peer_public_key":"\#(pub)","local_address":"10.8.0.2/24","peer_endpoint":"json.example.com:51820","allowed_ips":["0.0.0.0/0"],"remarks":"JSON节点"}"#
        let link = "wg://" + Data(json.utf8).base64EncodedString()
        guard case let .ok(fromJSON, _, _) = parseSubscription(link) else { return XCTFail("json \(parseSubscription(link))") }
        XCTAssertEqual(fromJSON[0].name, "JSON节点")
        XCTAssertEqual(fromJSON[0].endpoint, "json.example.com:51820")
    }

    func testSkipInvalidSibling() {
        let body = conf("ok.example.com:51820") + "\n[Interface]\nPrivateKey = not-a-key\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = \(pub)\nAllowedIPs = 0.0.0.0/0\n"
        guard case let .ok(nodes, skipped, reason) = parseSubscription(body) else { return XCTFail() }
        XCTAssertEqual(nodes.count, 1)
        XCTAssertEqual(skipped, 1)
        XCTAssertTrue(reason.contains("密钥无效"))
    }

    func testNodeBookAndExport() throws {
        guard case let .ok(first, _, _) = parseSubscription(conf("a.example.com:51820")) else { return XCTFail() }
        guard case let .ok(second, _, _) = parseSubscription("# 乙\n" + conf("b.example.com:51820")) else { return XCTFail() }
        var book = NodeBook().added(first, now: 1) { _ in "a" }.added(second, now: 2) { _ in "b" }
        XCTAssertEqual(book.defaultId, "a")
        XCTAssertEqual(book.selectedOrDefault()?.id, "b")
        book = book.withDefault("b").withSelected("a").renamed("a", name: "甲").deleted("b")
        XCTAssertEqual(book.nodes.count, 1)
        XCTAssertEqual(book.nodes[0].name, "甲")
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try NodeStore.save(book, in: dir)
        let loaded = NodeStore.load(in: dir)
        XCTAssertEqual(loaded.nodes[0].name, "甲")
        XCTAssertTrue(loaded.nodes[0].configText.contains("a.example.com:51820"))
        let file = try NodeExport.writeConf(loaded.nodes[0], to: dir)
        XCTAssertTrue(file.lastPathComponent.hasSuffix(".conf"))
        let text = try String(contentsOf: file, encoding: .utf8)
        XCTAssertTrue(text.contains("[Interface]"))
        XCTAssertTrue(text.contains(priv))
        XCTAssertEqual(NodeExport.qrPayload(loaded.nodes[0]), loaded.nodes[0].configText)
        XCTAssertEqual(NodeExport.wireGuardLaunchURL().scheme, "wireguard")
        let redacted = FeedbackRedaction.redact("失败 PrivateKey = \(priv)")
        XCTAssertFalse(redacted.contains(priv))
        XCTAssertNil(endpointHost(""))
        XCTAssertEqual(endpointHost("vpn.example.com:51820"), "vpn.example.com")
        XCTAssertEqual(subscriptionURLError("file:///tmp/a.conf"), "仅支持 http 或 https 订阅链接")
        XCTAssertNil(subscriptionURLError("https://example.com/sub"))
        XCTAssertTrue(subscriptionPhaseText("download").contains("正在下载订阅"))
        XCTAssertEqual(subscriptionPhaseText("parse"), "正在解析订阅…")
        let hint = subscriptionFailureText("订阅下载失败：网络")
        XCTAssertTrue(hint.contains("刷新订阅"))
        XCTAssertEqual(subscriptionFailureText(hint), hint)
        XCTAssertEqual(connectionMark("connected"), "● 已连接")
        XCTAssertEqual(connectionMark("failed"), "✕ 连接失败")
        XCTAssertEqual(connectionMark("other"), "○ 未连接")
    }

    private func conf(_ endpoint: String) -> String {
        """
        [Interface]
        PrivateKey = \(priv)
        Address = 10.8.0.2/24
        DNS = 1.1.1.1

        [Peer]
        PublicKey = \(pub)
        Endpoint = \(endpoint)
        AllowedIPs = 0.0.0.0/0
        PersistentKeepalive = 25
        """
    }
}

private let priv = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
private let pub = "HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw="
