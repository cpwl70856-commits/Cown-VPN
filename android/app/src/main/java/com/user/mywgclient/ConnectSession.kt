package com.user.mywgclient

/**
 * Pure reconnect decisions for [TunnelController].
 * The controller still starts the service and writes the redacted log.
 * These functions do not read a private key or open a tunnel.
 */
internal data class ConnectSnap(
    val userStopped: Boolean = false,
    val desiredUp: Boolean = false,
    val reachedUp: Boolean = false,
    val reconnectArmed: Boolean = false,
    val reconnectAttempt: Int = 0,
    val status: String = "disconnected",
)

internal data class DropResult(val snap: ConnectSnap, val schedule: Boolean)

internal data class FailResult(val snap: ConnectSnap, val schedule: Boolean)

internal data class RetryResult(val snap: ConnectSnap, val proceed: Boolean, val gaveUp: Boolean, val missingNode: Boolean)

internal fun snapOnConnect(s: ConnectSnap): ConnectSnap = s.copy(
    userStopped = false,
    desiredUp = true,
    reachedUp = false,
    reconnectArmed = false,
    reconnectAttempt = 0,
    status = "connecting",
)

internal fun snapOnUserStop(s: ConnectSnap): ConnectSnap = s.copy(
    userStopped = true,
    desiredUp = false,
    reachedUp = false,
    reconnectArmed = false,
    status = "disconnected",
)

internal fun snapOnEngineUp(s: ConnectSnap): ConnectSnap = s.copy(
    reachedUp = true,
    reconnectArmed = false,
    reconnectAttempt = 0,
    status = "connected",
)

internal fun snapOnDrop(s: ConnectSnap, autoReconnect: Boolean): DropResult {
    if (s.userStopped || !s.desiredUp || !s.reachedUp) {
        return DropResult(s.copy(status = "disconnected"), false)
    }
    val next = s.copy(reachedUp = false, reconnectArmed = true, status = "disconnected")
    return DropResult(next, autoReconnect)
}

internal fun snapOnFail(s: ConnectSnap, autoReconnect: Boolean): FailResult {
    val canRetry = s.reconnectArmed && s.desiredUp && !s.userStopped && s.reconnectAttempt < 5 && autoReconnect
    if (canRetry) {
        return FailResult(s.copy(status = "failed"), true)
    }
    return FailResult(
        s.copy(status = "failed", desiredUp = false, reachedUp = false, reconnectArmed = false),
        false,
    )
}

internal fun snapOnRetry(s: ConnectSnap, autoReconnect: Boolean, hasNode: Boolean): RetryResult {
    if (s.userStopped || !s.desiredUp || !s.reconnectArmed || !autoReconnect) {
        return RetryResult(s, proceed = false, gaveUp = false, missingNode = false)
    }
    if (s.reconnectAttempt >= 5) {
        return RetryResult(
            s.copy(desiredUp = false, reconnectArmed = false, reachedUp = false),
            proceed = false,
            gaveUp = true,
            missingNode = false,
        )
    }
    if (!hasNode) {
        return RetryResult(
            s.copy(desiredUp = false, reconnectArmed = false),
            proceed = false,
            gaveUp = false,
            missingNode = true,
        )
    }
    return RetryResult(
        s.copy(reconnectAttempt = s.reconnectAttempt + 1, status = "connecting"),
        proceed = true,
        gaveUp = false,
        missingNode = false,
    )
}
