package com.user.mywgclient

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class FeedbackLoopTest {
    @Test
    fun statusHeadlineAndConnectingSteps() {
        assertEquals("○ 未连接", connectionHeadline("disconnected", 0))
        assertEquals("◐ 正在连接 · 正在准备连接", connectionHeadline("connecting", 0))
        assertEquals("◐ 正在连接 · 正在启动隧道", connectionHeadline("connecting", 3))
        assertEquals("◐ 正在连接 · 正在等待节点响应", connectionHeadline("connecting", 8))
        assertEquals("第 3 秒 · 正在启动隧道", connectingDetailLine(3))
        assertEquals("● 已连接 · 可以正常使用 · 已连接时长 1分5秒", connectionHeadline("connected", 65))
        assertEquals("✕ 连接失败", connectionHeadline("failed", 0))
        assertEquals("已连接", connectionStatusText("connected"))
        assertEquals("正在连接…", connectionStatusText("connecting"))
    }

    @Test
    fun failureStepsMatchTheReason() {
        val missing = LibboxSetup.missingMessage()
        assertEquals("missing-program", failureKind(missing))
        assertEquals("缺少程序", failureKindLabel("missing-program"))
        assertEquals("copy_command", failureSteps(missing).first().id)
        assertTrue(recoveryCommand(missing).contains("fetch_libbox.sh"))
        assertEquals("permission", failureKind("未授予 VPN 权限，无法连接"))
        assertEquals("retry", failureSteps("未授予 VPN 权限，无法连接").first().id)
        assertEquals("config", failureKind("节点缺少字段：uuid"))
        assertEquals("endpoint", failureKind("无法解析 Endpoint vpn.example.com"))
        assertEquals("test_latency", failureSteps("无法解析 Endpoint").first().id)
        assertEquals("network", failureKind("连接超时"))
        assertTrue(failureSteps("连接超时").any { it.id == "retry" })
        assertEquals("复制错误详情", parseSteps(true).first().label)
        assertTrue(parseSteps(true).any { it.id == "refresh_sub" })
        assertFalse(parseSteps(false).any { it.id == "refresh_sub" })
        val hint = subscriptionFailureText("订阅下载失败：网络")
        assertTrue(hint.contains("重试刷新"))
        assertEquals(hint, subscriptionFailureText(hint))
        assertTrue(subscriptionPhaseText("download").contains("正在下载订阅"))
        assertEquals("正在解析订阅…", subscriptionPhaseText("parse"))
        assertEquals("正在下载…", subscriptionButtonText("download"))
        assertEquals("正在解析…", subscriptionButtonText("parse"))
        assertEquals("重试刷新", subscriptionButtonText("retry"))
        assertTrue(failureButtonsFit(360))
        assertTrue(failureButtonsFit(480))
        assertTrue(failureButtonsFit(640))
        assertFalse(failureButtonsFit(240))
        assertTrue(logsPaneHeightPx(800, 1f) in 48..240)
        assertTrue(logsPaneHeightPx(480, 2f) <= 240 * 2)
    }

    @Test
    fun logsFilterSearchAndProblemReportStayRedacted() {
        val key = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
        val raw = listOf(
            "1\tconnect\tconnect_failed\t连接超时",
            "2\tparse\tparse_failed\t缺少字段：uuid",
            "3\tsubscription\tdownload_failed\t订阅下载失败：网络",
            "4\tmissing-aar\tmissing_aar\t未找到 libbox PrivateKey = $key",
            "noise",
        ).joinToString("\n")
        val all = Feedback.filterLogs(raw, "全部", "")
        assertTrue(all.contains("connect_failed"))
        assertTrue(all.contains("parse_failed"))
        assertFalse(all.contains("noise"))
        assertFalse(all.contains(key))
        assertTrue(all.contains("已隐藏"))
        val parsed = Feedback.filterLogs(raw, "解析", "uuid")
        assertTrue(parsed.contains("uuid"))
        assertFalse(parsed.contains("connect_failed"))
        assertEquals("没有符合条件的日志。", Feedback.filterLogs(raw, "连接", "不存在的词"))
        assertTrue(Feedback.filterLogs(raw, "下载", "").contains("download_failed"))
        assertTrue(Feedback.filterLogs(raw, "缺少程序", "").contains("missing_aar"))
        val summary = configSummary(true, "split", 1, false, true, "wireguard", "vpn.example.com:51820")
        assertTrue(summary.contains("已保存订阅"))
        assertTrue(summary.contains("连接程序未就绪"))
        assertFalse(summary.contains("http"))
        assertFalse(summary.contains(key))
        assertEquals("—", safeEndpoint("vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443"))
        val report = Feedback.problemReport(
            "2026-12-06 16:42",
            "Android",
            "连接",
            "网络",
            "连接超时 PrivateKey = $key",
            Feedback.filterLogs(raw, "连接", ""),
            "✕ 连接失败",
            "连接",
            summary + " https://user:token@example.com/sub PrivateKey = $key",
        )
        assertTrue(report.contains("Cown VPN 问题报告"))
        assertTrue(report.contains("平台：Android"))
        assertTrue(report.contains("当前状态：✕ 连接失败"))
        assertTrue(report.contains("最后操作：连接"))
        assertTrue(report.contains("配置摘要："))
        assertTrue(report.contains("反馈步骤"))
        assertTrue(report.contains("GitHub Issue"))
        assertTrue(report.contains("不会自动上传"))
        assertFalse(report.contains(key))
        assertFalse(report.contains("token@"))
        assertEquals("issue_report", Feedback.eventFor("feedback", "已复制问题报告"))
        val rows = listOf(
            smokeRow("2026-12-06T17:00:00Z", "emulator", 320, 533, 240, "failure_buttons", "pass", "复制获取命令可见"),
            smokeRow("2026-12-06T17:00:01Z", "emulator", 320, 533, 240, "logs_search", "fail", "搜索框被遮挡 PrivateKey = $key"),
            smokeRow("2026-12-06T17:00:02Z", "static", 0, 0, 0, "emulator_runtime", "skip", "未安装模拟器"),
        ).joinToString("\n")
        assertFalse(rows.contains(key))
        val summaryText = summarizeSmoke(rows)
        assertTrue(summaryText.contains("通过：1"))
        assertTrue(summaryText.contains("失败：1"))
        assertTrue(summaryText.contains("跳过：1"))
        assertTrue(summaryText.contains("logs_search\t320x533dp@240dpi"))
        assertTrue(summaryText.contains("格式：cown-smoke-v1"))
    }

    @Test
    fun connectSessionRetriesOnlyAfterARealDrop() {
        var snap = snapOnConnect(ConnectSnap())
        assertEquals("connecting", snap.status)
        assertEquals(0, snap.reconnectAttempt)
        snap = snapOnEngineUp(snap)
        assertEquals("connected", snap.status)
        val dropped = snapOnDrop(snap, autoReconnect = true)
        assertTrue(dropped.schedule)
        assertEquals("disconnected", dropped.snap.status)
        assertFalse(snapOnDrop(snap, autoReconnect = false).schedule)
        assertFalse(snapOnDrop(snapOnUserStop(snap), autoReconnect = true).schedule)
        assertFalse(snapOnDrop(ConnectSnap(desiredUp = true, userStopped = false, reachedUp = false), true).schedule)

        val armed = dropped.snap
        val failed = snapOnFail(armed, autoReconnect = true)
        assertTrue(failed.schedule)
        assertTrue(failed.snap.desiredUp)
        val stopped = snapOnFail(armed, autoReconnect = false)
        assertFalse(stopped.schedule)
        assertFalse(stopped.snap.desiredUp)

        val retry = snapOnRetry(armed, autoReconnect = true, hasNode = true)
        assertTrue(retry.proceed)
        assertEquals(1, retry.snap.reconnectAttempt)
        assertEquals("connecting", retry.snap.status)
        val fifth = snapOnRetry(armed.copy(reconnectAttempt = 5), true, true)
        assertTrue(fifth.gaveUp)
        assertFalse(fifth.proceed)
        val noNode = snapOnRetry(armed, true, false)
        assertTrue(noNode.missingNode)
        assertFalse(snapOnRetry(snapOnUserStop(armed), true, true).proceed)
    }

    @Test
    fun downloadAndParseStaySeparate() {
        val server = java.net.ServerSocket(0)
        val body = "[Interface]\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\nAddress = 10.8.0.2/24\n\n[Peer]\nPublicKey = HIgo9xNzJMWLKASShiTqIybxZ0U3wGLiUeJ1PKf8ykw=\nEndpoint = fetched.example.com:51820\nAllowedIPs = 0.0.0.0/0\n"
        val thread = Thread {
            server.accept().use { socket ->
                val reader = socket.getInputStream().bufferedReader()
                while (true) {
                    val line = reader.readLine() ?: break
                    if (line.isEmpty()) break
                }
                val bytes = body.toByteArray()
                val header = "HTTP/1.1 200 OK\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n\r\n"
                socket.getOutputStream().write(header.toByteArray())
                socket.getOutputStream().write(bytes)
                socket.getOutputStream().flush()
            }
        }
        thread.start()
        val downloaded = downloadSubscription("http://127.0.0.1:${server.localPort}/sub")
        thread.join(5_000)
        server.close()
        val text = (downloaded as DownloadResult.Body).text
        assertTrue(text.contains("[Interface]"))
        val parsed = parseSubscription(text) as SubscriptionResult.Ok
        assertEquals("fetched.example.com:51820", parsed.nodes[0].endpoint)
        assertTrue(downloadSubscription("file:///tmp/a.conf") is DownloadResult.Err)
    }
}
