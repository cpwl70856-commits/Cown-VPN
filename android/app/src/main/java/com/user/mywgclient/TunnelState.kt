package com.user.mywgclient

import androidx.lifecycle.MutableLiveData

internal object TunnelState {
    val status = MutableLiveData("disconnected")
    val message = MutableLiveData("")
    val stats = MutableLiveData("")
    val log = MutableLiveData("")

    fun appendLog(line: String) {
        val previous = log.value.orEmpty()
        val next = (previous + line.trim() + "\n").takeLast(4000)
        log.postValue(next)
    }
}
