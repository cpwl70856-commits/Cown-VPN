package com.user.mywgclient

import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URI

internal fun subscriptionUrlError(raw: String): String? {
    val text = raw.trim()
    if (text.isEmpty()) return "订阅地址为空"
    val uri = try {
        URI(text)
    } catch (_: Exception) {
        return "订阅地址无效"
    }
    val scheme = uri.scheme?.lowercase().orEmpty()
    if (scheme.isEmpty()) return "订阅地址无效"
    if (scheme != "https" && scheme != "http") return "仅支持 http 或 https 订阅链接"
    if (uri.host.isNullOrBlank()) return "订阅地址无效"
    if (!uri.userInfo.isNullOrBlank()) return "订阅链接不应包含账号密码"
    return null
}

internal sealed class DownloadResult {
    data class Body(val text: String) : DownloadResult()
    data class Err(val message: String) : DownloadResult()
}

/**
 * GET the subscription body. The request is sent only to the URL the user
 * typed. The body is not parsed here and is not forwarded to any other service.
 * Callers show 「正在下载」before this and 「正在解析」before [parseSubscription].
 */
internal fun downloadSubscription(raw: String): DownloadResult {
    val error = subscriptionUrlError(raw)
    if (error != null) return DownloadResult.Err(error)
    return try {
        readHttpBody(URI(raw.trim()), redirectsLeft = 5)
    } catch (_: Exception) {
        DownloadResult.Err("订阅下载失败：请检查网络和链接")
    }
}

/**
 * Download and then parse. Existing callers that do not need a progress
 * update between the two steps keep using this.
 */
internal fun fetchSubscription(raw: String): SubscriptionResult = when (val downloaded = downloadSubscription(raw)) {
    is DownloadResult.Err -> SubscriptionResult.Err(downloaded.message)
    is DownloadResult.Body -> parseSubscription(downloaded.text)
}

private fun readHttpBody(uri: URI, redirectsLeft: Int): DownloadResult {
    val connection = (uri.toURL().openConnection() as HttpURLConnection).apply {
        instanceFollowRedirects = false
        connectTimeout = 20_000
        readTimeout = 20_000
        requestMethod = "GET"
        setRequestProperty("User-Agent", "CownVPN/0.1")
        setRequestProperty("Accept", "text/plain, application/octet-stream, */*")
    }
    try {
        val code = connection.responseCode
        if (code in 300..399) {
            if (redirectsLeft <= 0) return DownloadResult.Err("订阅重定向过多")
            val next = connection.getHeaderField("Location") ?: return DownloadResult.Err("订阅重定向到了不支持的地址")
            val resolved = uri.resolve(next)
            val scheme = resolved.scheme?.lowercase().orEmpty()
            if (scheme != "https" && scheme != "http") return DownloadResult.Err("订阅重定向到了不支持的地址")
            if (!resolved.userInfo.isNullOrBlank()) return DownloadResult.Err("订阅链接不应包含账号密码")
            connection.disconnect()
            return readHttpBody(resolved, redirectsLeft - 1)
        }
        if (code !in 200..299) return DownloadResult.Err("订阅下载失败：服务器返回 $code")
        val bytes = connection.inputStream.use { input ->
            val out = ByteArrayOutputStream()
            val buf = ByteArray(8192)
            var total = 0
            while (true) {
                val n = input.read(buf)
                if (n < 0) break
                total += n
                if (total > MAX_SUBSCRIPTION_CHARS) return DownloadResult.Err("订阅内容过大（超过 1MB）")
                out.write(buf, 0, n)
            }
            out.toByteArray()
        }
        val body = bytes.toString(Charsets.UTF_8)
        if (body.isBlank()) return DownloadResult.Err("订阅内容为空")
        return DownloadResult.Body(body)
    } finally {
        connection.disconnect()
    }
}
