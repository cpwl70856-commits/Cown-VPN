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
    }
}
