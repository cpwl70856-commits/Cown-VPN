package com.user.mywgclient

/** Small JSON reader for subscription objects and the node book. Avoids android.jar's stubbed org.json. */
internal fun parseJsonValue(text: String): Any? = JsonCursor(text).parseValue()

private class JsonCursor(private val text: String) {
    private var i = 0

    fun parseValue(): Any? {
        skip()
        if (i >= text.length) throw IllegalArgumentException("empty json")
        return when (val c = text[i]) {
            '{' -> parseObject()
            '[' -> parseArray()
            '"' -> parseString()
            't' -> literal("true", true)
            'f' -> literal("false", false)
            'n' -> literal("null", null)
            else -> if (c == '-' || c.isDigit()) parseNumber() else throw IllegalArgumentException("bad json")
        }
    }

    private fun parseObject(): Map<String, Any?> {
        expect('{')
        val out = linkedMapOf<String, Any?>()
        skip()
        if (peek('}')) {
            i++
            return out
        }
        while (i < text.length) {
            skip()
            val key = parseString()
            skip()
            expect(':')
            out[key] = parseValue()
            skip()
            when {
                peek(',') -> i++
                peek('}') -> {
                    i++
                    return out
                }
                else -> throw IllegalArgumentException("bad object")
            }
        }
        throw IllegalArgumentException("unclosed object")
    }

    private fun parseArray(): List<Any?> {
        expect('[')
        val out = mutableListOf<Any?>()
        skip()
        if (peek(']')) {
            i++
            return out
        }
        while (i < text.length) {
            out += parseValue()
            skip()
            when {
                peek(',') -> i++
                peek(']') -> {
                    i++
                    return out
                }
                else -> throw IllegalArgumentException("bad array")
            }
        }
        throw IllegalArgumentException("unclosed array")
    }

    private fun parseString(): String {
        expect('"')
        val sb = StringBuilder()
        while (i < text.length) {
            when (val c = text[i++]) {
                '"' -> return sb.toString()
                '\\' -> {
                    if (i >= text.length) break
                    when (val esc = text[i++]) {
                        '"' -> sb.append('"')
                        '\\' -> sb.append('\\')
                        '/' -> sb.append('/')
                        'b' -> sb.append('\b')
                        'f' -> sb.append('\u000c')
                        'n' -> sb.append('\n')
                        'r' -> sb.append('\r')
                        't' -> sb.append('\t')
                        'u' -> {
                            val hex = text.substring(i, (i + 4).coerceAtMost(text.length))
                            sb.append(hex.toInt(16).toChar())
                            i += 4
                        }
                        else -> sb.append(esc)
                    }
                }
                else -> sb.append(c)
            }
        }
        throw IllegalArgumentException("unclosed string")
    }

    private fun parseNumber(): Number {
        val start = i
        if (peek('-')) i++
        while (i < text.length && (text[i].isDigit() || text[i] == '.')) i++
        val raw = text.substring(start, i)
        val asLong = raw.toLongOrNull()
        if (asLong != null) return asLong
        return raw.toDouble()
    }

    private fun literal(word: String, value: Any?): Any? {
        if (!text.startsWith(word, i)) throw IllegalArgumentException("bad literal")
        i += word.length
        return value
    }

    private fun expect(c: Char) {
        skip()
        if (i >= text.length || text[i] != c) throw IllegalArgumentException("expected $c")
        i++
    }

    private fun peek(c: Char): Boolean = i < text.length && text[i] == c

    private fun skip() {
        while (i < text.length && text[i].isWhitespace()) i++
    }
}
