package com.user.mywgclient

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.ServerSocket
import java.util.Base64

class NodeManagementTest {
    @Test
    fun emptyInvalidAndUnsupportedSubscriptions() {
        val cases = listOf(
            "  \n" to "订阅内容为空",
            "this is not a wireguard config" to "无法解析",
            """
            [Interface]
            Address = 10.8.0.2/24

            [Peer]
            PublicKey = $PUB
            AllowedIPs = 0.0.0.0/0
            """.trimIndent() to "PrivateKey",
            """
            [Interface]
            PrivateKey = $PRIV
            Address = 10.8.0.2/24
            """.trimIndent() to "Peer",
            """
            [Interface]
            PrivateKey = $PRIV
            Address = 10.8.0.2/24

            [Peer]
            PublicKey = $PUB
            Endpoint = vpn.example.com:51820
            """.trimIndent() to "AllowedIPs",
            """
            [Interface]
            PrivateKey = not-a-key
            Address = 10.8.0.2/24

            [Peer]
            PublicKey = $PUB
            AllowedIPs = 0.0.0.0/0
            """.trimIndent() to "密钥无效",
            """{"outbounds":[{"type":"wireguard","private_key":"abc"}]}""" to "sing-box",
            "proxies:\n  - name: a\n    type: wireguard\n" to "缺少字段",
            "<!DOCTYPE html><html><body>login</body></html>" to "网页",
        )
        for ((input, want) in cases) {
            val result = parseSubscription(input)
            assertTrue("input expecting $want got $result", result is SubscriptionResult.Err)
            val message = (result as SubscriptionResult.Err).message
            assertTrue("message=$message want $want", message.contains(want))
            assertFalse(message.contains(PRIV))
        }
    }

    @Test
    fun oversizedSubscriptionIsRejected() {
        val result = parseSubscription("a".repeat(MAX_SUBSCRIPTION_CHARS + 1))
        assertTrue((result as SubscriptionResult.Err).message.contains("过大"))
    }

    @Test
    fun listBase64AndUri() {
        val body = "# 香港 01\n" + conf("hk.example.com:51820") + "\n# 日本 02\n" + conf("jp.example.com:51820")
        val parsed = parseSubscription(body) as SubscriptionResult.Ok
        assertEquals(2, parsed.nodes.size)
        assertEquals(0, parsed.skipped)
        assertEquals("香港 01", parsed.nodes[0].name)
        assertEquals("hk.example.com:51820", parsed.nodes[0].endpoint)
        assertEquals("日本 02", parsed.nodes[1].name)

        val wrapped = Base64.getEncoder().encodeToString(body.toByteArray()).chunked(76).joinToString("\n")
        val decoded = parseSubscription(wrapped) as SubscriptionResult.Ok
        assertEquals("香港 01", decoded.nodes[0].name)

        val line = "vpn://" + Base64.getEncoder().encodeToString(conf("10.1.2.3:51820").toByteArray())
        val one = parseSubscription(line) as SubscriptionResult.Ok
        assertEquals("10.1.2.3:51820", one.nodes[0].endpoint)

        val uri = "wireguard://$PRIV@vpn.example.com:51820?publickey=$PUB&address=10.8.0.2/24&allowedips=0.0.0.0/0&dns=1.1.1.1&mtu=1280&keepalive=25#香港"
        val fromUri = parseSubscription(uri) as SubscriptionResult.Ok
        assertEquals("香港", fromUri.nodes[0].name)
        assertEquals("vpn.example.com:51820", fromUri.nodes[0].endpoint)
        assertTrue(fromUri.nodes[0].configText.contains("MTU = 1280"))
        assertTrue(fromUri.nodes[0].configText.contains("PersistentKeepalive = 25"))

        val missing = parseSubscription("wireguard://$PRIV@vpn.example.com:51820?publickey=$PUB&address=10.8.0.2/24#noname")
        assertTrue((missing as SubscriptionResult.Err).message.contains("AllowedIPs"))

        val json = """{"private_key":"$PRIV","peer_public_key":"$PUB","local_address":"10.8.0.2/24","peer_endpoint":"json.example.com:51820","allowed_ips":["0.0.0.0/0"],"remarks":"JSON节点"}"""
        val link = "wg://" + Base64.getEncoder().encodeToString(json.toByteArray())
        val fromJson = parseSubscription(link) as SubscriptionResult.Ok
        assertEquals("JSON节点", fromJson.nodes[0].name)
        assertEquals("json.example.com:51820", fromJson.nodes[0].endpoint)
    }

    @Test
    fun invalidSiblingIsSkipped() {
        val body = conf("ok.example.com:51820") + "\n[Interface]\nPrivateKey = not-a-key\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = $PUB\nAllowedIPs = 0.0.0.0/0\n"
        val parsed = parseSubscription(body) as SubscriptionResult.Ok
        assertEquals(1, parsed.nodes.size)
        assertEquals(1, parsed.skipped)
        assertTrue(parsed.skipReason.contains("密钥无效"))
    }

    @Test
    fun multiProtocolParseAndSingBoxConfig() {
        val ss = parseSubscription("ss://YWVzLTI1Ni1nY206cGFzcw==@1.2.3.4:8388#hk") as SubscriptionResult.Ok
        assertEquals("shadowsocks", ss.nodes[0].protocol)
        assertEquals("1.2.3.4:8388", ss.nodes[0].endpoint)
        val generated = renderSingBox(
            WgNode("1", ss.nodes[0].name, ss.nodes[0].configText, ss.nodes[0].endpoint, 0L, null, ss.nodes[0].protocol),
            "split",
        )
        assertTrue(generated.contains("\"type\":\"shadowsocks\"") || generated.contains("\"type\": \"shadowsocks\""))
        assertTrue(generated.contains("10.0.0.0/8"))

        val clash = parseSubscription("proxies:\n  - name: ss1\n    type: ss\n    server: 9.9.9.9\n    port: 8388\n    cipher: aes-256-gcm\n    password: pass\n  - name: bad\n    type: ssr\n    server: 1.1.1.1\n    port: 1\n") as SubscriptionResult.Ok
        assertEquals(1, clash.nodes.size)
        assertEquals(1, clash.skipped)
        assertTrue(clash.skipReason.contains("不支持的协议"))

        val ssr = parseSubscription("ssr://example")
        assertTrue((ssr as SubscriptionResult.Err).message.contains("不支持的协议"))
        val badYaml = parseSubscription("proxies: [\n  -")
        assertTrue((badYaml as SubscriptionResult.Err).message.contains("YAML"))
        val emptyJson = parseSubscription("{\"outbounds\":[]}")
        assertTrue((emptyJson as SubscriptionResult.Err).message.contains("没有可用节点"))

        val book = NodeBook(
            nodes = listOf(
                WgNode("slow", "慢", "a", "a:1", 0L, 40, "vmess"),
                WgNode("fast", "快", "b", "b:1", 0L, 9, "trojan"),
                WgNode("def", "默认", "c", "c:1", 0L, null, "wireguard"),
            ),
            defaultId = "def",
            selectedId = "slow",
        )
        assertEquals("fast", book.simplePick()?.id)
        assertEquals("def", book.copy(nodes = book.nodes.map { it.copy(latencyMs = null) }).simplePick()?.id)
    }

    @Test
    fun nodeBookSelectDefaultDeleteAndRoundTrip() {
        val first = parseSubscription(conf("a.example.com:51820")) as SubscriptionResult.Ok
        val second = parseSubscription("# 乙\n" + conf("b.example.com:51820")) as SubscriptionResult.Ok
        var book = NodeBook().added(first.nodes, 1L) { "a" }.added(second.nodes, 2L) { "b" }
        assertEquals("a", book.defaultId)
        assertEquals("b", book.selectedId)
        assertEquals("b", book.selectedOrDefault()?.id)
        book = book.withDefault("b").withSelected("a")
        assertEquals("a", book.selectedOrDefault()?.id)
        book = book.renamed("a", "甲").withLatency("a", 12).withAutoReconnect(true)
        book = book.deleted("b")
        assertEquals("a", book.selectedId)
        assertEquals("a", book.defaultId)
        assertEquals("甲", book.nodes.single().name)
        val again = decodeNodeBook(book.encode())
        assertEquals(book.selectedId, again.selectedId)
        assertEquals(book.defaultId, again.defaultId)
        assertTrue(again.autoReconnect)
        assertEquals(12, again.nodes.single().latencyMs)
        assertTrue(again.nodes.single().configText.contains("a.example.com:51820"))
        val cleared = again.deleted("a")
        assertTrue(cleared.nodes.isEmpty())
        assertEquals("", cleared.selectedId)
    }

    @Test
    fun refreshUpdatesSameNameAndKeepsLocalNodes() {
        val first = parseSubscription("# 甲\n" + conf("a.example.com:51820")) as SubscriptionResult.Ok
        val local = parseSubscription("# 自建\n" + conf("local.example.com:51820")) as SubscriptionResult.Ok
        var book = NodeBook().added(first.nodes, 1L) { "a" }.added(local.nodes, 2L) { "local" }
        book = book.withSubscription("https://example.com/sub", 1L).withSelected("local")
        val updated = parseSubscription("# 甲\n" + conf("b.example.com:51820")) as SubscriptionResult.Ok
        val next = book.refreshed(updated.nodes, 9L) { "new" }
        assertEquals(2, next.nodes.size)
        assertEquals("a", next.nodes[0].id)
        assertEquals("b.example.com:51820", next.nodes[0].endpoint)
        assertEquals("local", next.nodes[1].id)
        assertEquals("local", next.selectedId)
        assertEquals(9L, next.subscriptionUpdatedAt)
        val decoded = decodeNodeBook(next.encode())
        assertEquals("https://example.com/sub", decoded.subscriptionUrl)
        assertEquals(9L, decoded.subscriptionUpdatedAt)
        assertEquals("优先 · 12 ms", nodeLatencyMark(12, true))
        assertEquals("未测 · 点此刷新", nodeLatencyMark(null, false))
        assertEquals("无响应 · 点此重测", nodeLatencyMark(-1, false))
    }

    @Test
    fun subscriptionUrlErrors() {
        assertEquals("订阅地址为空", subscriptionUrlError("  "))
        assertEquals("仅支持 http 或 https 订阅链接", subscriptionUrlError("file:///tmp/a.conf"))
        assertEquals("订阅链接不应包含账号密码", subscriptionUrlError("https://user:pass@example.com/sub"))
        assertEquals("订阅地址无效", subscriptionUrlError("https://"))
        assertNull(subscriptionUrlError("https://example.com/sub"))
    }

    @Test
    fun endpointHostAndPingText() {
        assertEquals("vpn.example.com", endpointHost("vpn.example.com:51820"))
        assertEquals("2001:db8::1", endpointHost("[2001:db8::1]:51820"))
        assertNull(endpointHost(""))
        assertNull(endpointHost("bad host:1"))
        assertEquals(12, parsePingMillis("64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time=12.3 ms"))
        assertEquals(8, parsePingMillis("Reply from 1.1.1.1: bytes=32 time=8ms TTL=57"))
        assertNull(parsePingMillis("Request timeout"))
        val bad = probeEndpointLatency("")
        assertTrue(bad is LatencyResult.Failed)
    }

    @Test
    fun redactHidesSecrets() {
        val message = Feedback.redact("失败 PrivateKey = $PRIV 重试")
        assertFalse(message.contains(PRIV))
        assertTrue(message.contains("已隐藏"))
        val full = Feedback.redact("[Interface]\nPrivateKey = $PRIV\n")
        assertFalse(full.contains(PRIV))
        assertFalse(full.contains("[Interface]"))
    }

    @Test
    fun fetchLocalSubscriptionDoesNotEchoTheRequestBody() {
        val server = ServerSocket(0)
        val body = conf("fetched.example.com:51820")
        val request = StringBuilder()
        val thread = Thread {
            server.accept().use { socket ->
                val reader = socket.getInputStream().bufferedReader()
                while (true) {
                    val line = reader.readLine() ?: break
                    if (line.isEmpty()) break
                    request.append(line).append('\n')
                }
                val bytes = body.toByteArray()
                val header = "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n\r\n"
                socket.getOutputStream().write(header.toByteArray())
                socket.getOutputStream().write(bytes)
                socket.getOutputStream().flush()
            }
        }
        thread.start()
        val parsed = fetchSubscription("http://127.0.0.1:${server.localPort}/sub")
        thread.join(5_000)
        server.close()
        val ok = parsed as SubscriptionResult.Ok
        assertEquals("fetched.example.com:51820", ok.nodes[0].endpoint)
        assertTrue(request.toString().startsWith("GET "))
        assertFalse(request.contains(PRIV))
    }

    private fun conf(endpoint: String) = """
        [Interface]
        PrivateKey = $PRIV
        Address = 10.8.0.2/24
        DNS = 1.1.1.1

        [Peer]
        PublicKey = $PUB
        Endpoint = $endpoint
        AllowedIPs = 0.0.0.0/0
        PersistentKeepalive = 25
    """.trimIndent()

    companion object {
        private const val PRIV = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
        private const val PUB = "HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw="
    }
}
