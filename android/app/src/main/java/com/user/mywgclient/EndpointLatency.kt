package com.user.mywgclient

import java.util.concurrent.TimeUnit

internal sealed class LatencyResult {
    data class Ok(val millis: Int) : LatencyResult()
    data object NoResponse : LatencyResult()
    data class Failed(val message: String) : LatencyResult()
}

private val hostPattern = Regex("^[A-Za-z0-9.:_-]+$")
private val pingTime = Regex("(?i)time[=<]([0-9]+(?:\\.[0-9]+)?)\\s*ms")

/** Host portion of `host:port` or `[ipv6]:port`. */
internal fun endpointHost(endpoint: String): String? {
    val text = endpoint.trim()
    if (text.isEmpty()) return null
    val host = if (text.startsWith("[")) {
        val end = text.indexOf(']')
        if (end <= 1) return null
        text.substring(1, end)
    } else {
        val colon = text.lastIndexOf(':')
        if (colon > 0) text.substring(0, colon) else text
    }.trim()
    if (host.isEmpty() || host.any { it.isWhitespace() || it == '/' || it == '\\' }) return null
    if (!hostPattern.matches(host)) return null
    return host
}

/** Reads `time=12.3 ms` from a system ping transcript. */
internal fun parsePingMillis(output: String): Int? {
    val match = pingTime.find(output) ?: return null
    val value = match.groupValues[1].toDoubleOrNull() ?: return null
    if (value < 0) return null
    val ms = (value + 0.5).toInt()
    return if (ms < 1 && value > 0) 1 else ms
}

/**
 * One ICMP echo to the endpoint host via `/system/bin/ping -c 1 -W 2`.
 * This is not a WireGuard handshake and does not use the private key.
 * No reply is [LatencyResult.NoResponse]: many servers drop ping.
 */
internal fun probeEndpointLatency(endpoint: String): LatencyResult {
    val host = endpointHost(endpoint) ?: return LatencyResult.Failed("Endpoint 无效，无法测试延迟")
    return try {
        val process = ProcessBuilder("/system/bin/ping", "-c", "1", "-W", "2", host)
            .redirectErrorStream(true)
            .start()
        val finished = process.waitFor(4, TimeUnit.SECONDS)
        if (!finished) process.destroyForcibly()
        val output = process.inputStream.bufferedReader().use { it.readText() }
        val ms = parsePingMillis(output)
        if (ms != null) LatencyResult.Ok(ms) else LatencyResult.NoResponse
    } catch (_: Exception) {
        LatencyResult.NoResponse
    }
}
