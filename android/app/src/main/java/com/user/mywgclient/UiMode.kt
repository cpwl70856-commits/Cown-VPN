package com.user.mywgclient

import android.content.Context

/** Simple mode is one-tap connect. Advanced mode keeps the full node list. */
internal object UiMode {
    private const val PREFS = "cown_ui"
    private const val KEY_MODE = "mode"
    private const val KEY_ROUTE = "route"

    fun isSimple(context: Context): Boolean = prefs(context).getString(KEY_MODE, "simple") != "advanced"

    fun setSimple(context: Context, simple: Boolean) {
        prefs(context).edit().putString(KEY_MODE, if (simple) "simple" else "advanced").apply()
    }

    fun route(context: Context): String = if (prefs(context).getString(KEY_ROUTE, "split") == "global") "global" else "split"

    fun setRoute(context: Context, route: String) {
        prefs(context).edit().putString(KEY_ROUTE, if (route == "global") "global" else "split").apply()
    }

    private fun prefs(context: Context) = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
}
