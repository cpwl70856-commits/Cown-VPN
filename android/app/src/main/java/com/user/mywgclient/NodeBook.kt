package com.user.mywgclient

import android.content.Context
import java.io.File
import java.util.UUID

internal data class WgNode(
    val id: String,
    val name: String,
    val configText: String,
    val endpoint: String,
    val updatedAt: Long,
    val latencyMs: Int?,
    val protocol: String = "wireguard",
)

internal data class NodeBook(
    val selectedId: String = "",
    val defaultId: String = "",
    val autoReconnect: Boolean = false,
    val nodes: List<WgNode> = emptyList(),
    val subscriptionUrl: String = "",
    val subscriptionUpdatedAt: Long = 0,
) {
    fun selectedOrDefault(): WgNode? =
        nodes.firstOrNull { it.id == selectedId }
            ?: nodes.firstOrNull { it.id == defaultId }
            ?: nodes.firstOrNull()

    /** Simple mode: lowest measured latency, otherwise default, then selected. */
    fun simplePick(): WgNode? {
        val measured = nodes.filter { (it.latencyMs ?: 0) > 0 }.minByOrNull { it.latencyMs ?: Int.MAX_VALUE }
        if (measured != null) return measured
        nodes.firstOrNull { it.id == defaultId }?.let { return it }
        nodes.firstOrNull { it.id == selectedId }?.let { return it }
        return nodes.firstOrNull()
    }

    fun added(incoming: List<ParsedNode>, now: Long, newId: (Int) -> String = { UUID.randomUUID().toString() }): NodeBook {
        if (incoming.isEmpty()) return this
        val names = nodes.map { it.name }.toMutableSet()
        val created = incoming.mapIndexed { index, node ->
            var name = node.name.ifBlank { "节点 ${nodes.size + index + 1}" }
            val base = name
            var n = 2
            while (!names.add(name)) {
                name = "$base $n"
                n++
            }
            WgNode(
                id = newId(index),
                name = name,
                configText = node.configText,
                endpoint = node.endpoint,
                updatedAt = now,
                latencyMs = null,
                protocol = node.protocol.ifBlank { "wireguard" },
            )
        }
        val first = created.first().id
        return copy(
            nodes = nodes + created,
            selectedId = first,
            defaultId = if (nodes.isEmpty() || defaultId.isBlank()) first else defaultId,
        )
    }

    fun renamed(id: String, name: String): NodeBook {
        val clean = name.trim()
        if (clean.isEmpty()) return this
        return copy(nodes = nodes.map { if (it.id == id) it.copy(name = clean.take(64)) else it })
    }

    fun deleted(id: String): NodeBook {
        val rest = nodes.filter { it.id != id }
        var selected = selectedId
        var def = defaultId
        if (def == id) def = rest.firstOrNull()?.id.orEmpty()
        if (selected == id || rest.none { it.id == selected }) {
            selected = rest.firstOrNull { it.id == def }?.id ?: rest.firstOrNull()?.id.orEmpty()
        }
        return copy(nodes = rest, selectedId = selected, defaultId = def)
    }

    fun withSelected(id: String): NodeBook = if (nodes.none { it.id == id }) this else copy(selectedId = id)

    fun withDefault(id: String): NodeBook = if (nodes.none { it.id == id }) this else copy(defaultId = id)

    fun withLatency(id: String, latencyMs: Int?): NodeBook =
        copy(nodes = nodes.map { if (it.id == id) it.copy(latencyMs = latencyMs) else it })

    fun withAutoReconnect(on: Boolean): NodeBook = copy(autoReconnect = on)

    fun withSubscription(url: String, updatedAt: Long): NodeBook =
        copy(subscriptionUrl = url.trim(), subscriptionUpdatedAt = updatedAt)

    /**
     * Re-applies a subscription. Nodes with the same name are updated in place.
     * Other nodes stay. New names are appended.
     */
    fun refreshed(incoming: List<ParsedNode>, now: Long, newId: (Int) -> String = { UUID.randomUUID().toString() }): NodeBook {
        if (incoming.isEmpty()) return copy(subscriptionUpdatedAt = if (now > 0) now else subscriptionUpdatedAt)
        val usedNames = mutableSetOf<String>()
        val replaced = nodes.map { old ->
            val inc = incoming.firstOrNull { it.name.isNotBlank() && it.name == old.name && it.name !in usedNames }
            if (inc == null) {
                old
            } else {
                usedNames += inc.name
                old.copy(
                    name = inc.name,
                    configText = inc.configText,
                    endpoint = inc.endpoint,
                    protocol = inc.protocol.ifBlank { old.protocol },
                    updatedAt = now,
                )
            }
        }
        val extras = incoming.filter { it.name.isBlank() || it.name !in usedNames }
        val base = copy(nodes = replaced, subscriptionUpdatedAt = now)
        if (extras.isEmpty()) return base
        val grown = base.added(extras, now, newId)
        return if (selectedId.isNotBlank() && grown.nodes.any { it.id == selectedId }) {
            grown.copy(selectedId = selectedId)
        } else {
            grown
        }
    }

    fun encode(): String = buildString {
        append("{\"selectedId\":").append(jsonQuote(selectedId))
        append(",\"defaultId\":").append(jsonQuote(defaultId))
        append(",\"autoReconnect\":").append(if (autoReconnect) "true" else "false")
        append(",\"subscriptionUrl\":").append(jsonQuote(subscriptionUrl))
        append(",\"subscriptionUpdatedAt\":").append(subscriptionUpdatedAt)
        append(",\"nodes\":[")
        nodes.forEachIndexed { index, node ->
            if (index > 0) append(',')
            append("{\"id\":").append(jsonQuote(node.id))
            append(",\"name\":").append(jsonQuote(node.name))
            append(",\"config\":").append(jsonQuote(node.configText))
            append(",\"endpoint\":").append(jsonQuote(node.endpoint))
            append(",\"protocol\":").append(jsonQuote(node.protocol.ifBlank { "wireguard" }))
            append(",\"updatedAt\":").append(node.updatedAt)
            append(",\"latencyMs\":")
            if (node.latencyMs == null) append("null") else append(node.latencyMs)
            append('}')
        }
        append("]}")
    }
}

internal fun jsonQuote(value: String): String = buildString {
    append('"')
    for (ch in value) {
        when (ch) {
            '\\' -> append("\\\\")
            '"' -> append("\\\"")
            '\n' -> append("\\n")
            '\r' -> append("\\r")
            '\t' -> append("\\t")
            else -> append(ch)
        }
    }
    append('"')
}

internal fun decodeNodeBook(text: String): NodeBook {
    if (text.isBlank()) return NodeBook()
    val root = try {
        parseJsonValue(text) as? Map<*, *>
    } catch (_: Exception) {
        null
    } ?: return NodeBook()
    val nodes = (root["nodes"] as? List<*>).orEmpty().mapNotNull { item ->
        val obj = item as? Map<*, *> ?: return@mapNotNull null
        val id = obj["id"] as? String ?: return@mapNotNull null
        val config = obj["config"] as? String ?: return@mapNotNull null
        if (id.isBlank() || config.isBlank()) return@mapNotNull null
        WgNode(
            id = id,
            name = (obj["name"] as? String)?.ifBlank { "节点" } ?: "节点",
            configText = config,
            endpoint = obj["endpoint"] as? String ?: "",
            updatedAt = (obj["updatedAt"] as? Number)?.toLong() ?: 0L,
            latencyMs = (obj["latencyMs"] as? Number)?.toInt(),
            protocol = (obj["protocol"] as? String)?.ifBlank { "wireguard" } ?: "wireguard",
        )
    }
    return NodeBook(
        selectedId = root["selectedId"] as? String ?: "",
        defaultId = root["defaultId"] as? String ?: "",
        autoReconnect = root["autoReconnect"] as? Boolean ?: false,
        nodes = nodes,
        subscriptionUrl = root["subscriptionUrl"] as? String ?: "",
        subscriptionUpdatedAt = (root["subscriptionUpdatedAt"] as? Number)?.toLong() ?: 0L,
    )
}

/** App-private node list. Excluded from backup together with the rest of filesDir. */
internal object NodeStore {
    private const val FILE = "nodes.json"

    fun load(context: Context): NodeBook {
        val file = File(context.filesDir, FILE)
        val book = if (file.isFile) decodeNodeBook(file.readText()) else NodeBook()
        if (book.nodes.isNotEmpty()) return book
        return migrateLastConf(context, book)
    }

    fun save(context: Context, book: NodeBook) {
        val dst = File(context.filesDir, FILE)
        val tmp = File(context.filesDir, "$FILE.tmp")
        tmp.writeText(book.encode())
        if (!tmp.renameTo(dst)) {
            dst.writeText(book.encode())
            tmp.delete()
        }
        book.selectedOrDefault()?.let { ConfStore.write(context, it.configText) }
    }

    private fun migrateLastConf(context: Context, book: NodeBook): NodeBook {
        val text = ConfStore.read(context) ?: return book
        val parsed = parseSubscription(text)
        if (parsed !is SubscriptionResult.Ok || parsed.nodes.isEmpty()) return book
        val named = if (parsed.nodes.size == 1) {
            listOf(parsed.nodes[0].copy(name = "已保存的配置"))
        } else {
            parsed.nodes
        }
        val migrated = book.added(named, System.currentTimeMillis())
        save(context, migrated)
        return migrated
    }
}
