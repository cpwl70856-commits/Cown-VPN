package com.user.mywgclient

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SetupUxTest {
    @Test
    fun missingAarMessageIncludesCommandAndRebuild() {
        val message = LibboxSetup.missingMessage()
        assertTrue(message.contains("./android/scripts/fetch_libbox.sh"))
        assertTrue(message.contains("./gradlew fetchLibbox"))
        assertTrue(message.contains("优先尝试下载预编译"))
        assertTrue(message.contains("singbox-android/libbox"))
        assertTrue(message.contains("下载失败"))
        assertTrue(message.contains("COWN_FORCE_BUILD_LIBBOX=1"))
        assertTrue(message.contains("SING_BOX_VERSION"))
        assertTrue(message.contains("重新编译"))
        assertTrue(message.contains("1.14.6"))
        assertFalse(message.contains("PrivateKey"))
        assertEquals("missing-aar", Feedback.categoryFor("connect", message))
        assertEquals(message, SingBoxRuntime.missingMessage())
        assertFalse(SingBoxRuntime.available)
    }

    @Test
    fun parseErrorNamesFormatAndMissingField() {
        val clash = parseSubscription(
            """
            proxies:
              - name: 甲
                type: vmess
                server: 1.2.3.4
                port: 443
            """.trimIndent(),
        )
        val message = (clash as SubscriptionResult.Err).message
        assertTrue(message.contains("已尝试解析 Clash YAML"))
        assertTrue(message.contains("缺少字段：uuid"))
        assertTrue(message.contains("协议 vmess"))
        assertTrue(message.contains("请补上标出的字段"))
        assertTrue(message.contains("刷新订阅"))
        assertEquals("parse", Feedback.categoryFor("import", message))

        val ssr = parseSubscription("ssr://example")
        val ssrMessage = (ssr as SubscriptionResult.Err).message
        assertTrue(ssrMessage.contains("不支持的协议：ssr"))
        assertTrue(ssrMessage.contains("ssr://"))
        assertEquals("parse", Feedback.categoryFor("import", ssrMessage))

        val peers = parseSubscription("""{"outbounds":[{"type":"wireguard","tag":"wg"}]}""")
        val peersMessage = (peers as SubscriptionResult.Err).message
        assertTrue(peersMessage.contains("已尝试解析 sing-box JSON"))
        assertTrue(peersMessage.contains("缺少字段：peers"))
    }

    @Test
    fun redactHidesSecretsButKeepsFieldNames() {
        val key = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
        val hidden = Feedback.redact("wireguard://$key@vpn.example.com:51820?password=secret")
        assertFalse(hidden.contains(key))
        assertFalse(hidden.contains("password=secret"))
        assertTrue(hidden.contains("[已隐藏]"))
        val field = Feedback.redact("节点缺少字段：private_key")
        assertTrue(field.contains("private_key"))
        assertFalse(field.contains("已隐藏"))
        val full = Feedback.redact("""{"outbounds":[{"password":"secret"}]}""")
        assertFalse(full.contains("secret"))
        assertFalse(full.contains("outbounds"))
        val link = Feedback.redact("vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443?token=abc")
        assertFalse(link.contains("11111111"))
        assertFalse(link.contains("token=abc"))
        assertEquals("connect_failed", Feedback.eventFor("connect", "连接失败：超时"))
        assertEquals("parse_failed", Feedback.eventFor("import", "已尝试解析 Clash YAML：缺少字段：uuid"))
        assertEquals("missing_aar", Feedback.eventFor("connect", LibboxSetup.missingMessage()))
        assertEquals("download_failed", Feedback.eventFor("subscription", "订阅下载失败：网络"))
        val recent = Feedback.formatRecent("1\tparse\tparse_failed\t节点缺少字段：uuid\n", 10)
        assertTrue(recent.contains("parse_failed"))
        assertTrue(recent.contains("uuid"))
        assertEquals("连接失败", connectionStatusText("failed"))
        assertEquals("正在连接…", connectionStatusText("connecting"))
        assertEquals("已连接", connectionStatusText("connected"))
        val advice = connectAdvice(LibboxSetup.missingMessage())
        assertTrue(advice.contains("下载进度"))
        assertTrue(advice.contains("重试"))
        assertTrue(explainFailure("连接超时").contains("最近日志"))
    }
}
