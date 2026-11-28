package com.user.mywgclient

import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import com.wireguard.android.backend.GoBackend

/**
 * Phase 1 redirected GoBackend's service lookup. Connect now starts sing-box inside
 * [CownVpnService]. This wrapper is unused and is not a second VPN path.
 */
internal class WireGuardBackendContext(base: Context) : ContextWrapper(base.applicationContext) {
    override fun startService(service: Intent): android.content.ComponentName? {
        if (service.component?.className != GoBackend.VpnService::class.java.name) {
            return super.startService(service)
        }
        val redirected = Intent(service).setClass(this, CownVpnService::class.java)
        return baseContext.startForegroundService(redirected)
    }
}
