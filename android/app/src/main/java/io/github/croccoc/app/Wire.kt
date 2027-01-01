package io.github.croccoc.app

import org.json.JSONArray
import org.json.JSONObject

/** One manifest item, as the engine reports it. */
data class Entry(val path: String, val directory: Boolean, val size: Long)

sealed interface EngineEvent {
    data object WaitingForPeer : EngineEvent
    data object Transferring : EngineEvent
    data class Progress(val bytes: Long) : EngineEvent
    data class Offer(val offerId: String, val entries: List<Entry>, val selective: Boolean = false) : EngineEvent
    data class Finished(val status: String) : EngineEvent
    data object Ignored : EngineEvent
}

/**
 * The engine's line protocol (wire version 3): one JSON object per line. It is
 * the same protocol the Windows host speaks to the same worker.
 */
object Wire {
    const val VERSION = 3

    /** The engine refuses a start frame longer than this. */
    const val MAX_REQUEST_BYTES = 8192

    private const val SHARE_PREFIX = "Mã CrocCoc của tôi đây nhé:"
    private val CROCCOC_CODE = Regex("^[a-fA-F0-9]{32}$")
    private val WINDOWS_RESERVED_NAME = Regex("(?i)^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\\..*)?$")

    /** Reject path components that alias devices or alternate streams on Windows. */
    private fun isSafeManifestPath(path: String): Boolean {
        if (path.isEmpty() || '\\' in path || ':' in path || path.any { it.code < 0x20 }) return false
        return path.split('/').all { part ->
            part.isNotEmpty() && part != "." && part != ".." &&
                !part.endsWith('.') && !part.endsWith(' ') &&
                !WINDOWS_RESERVED_NAME.matches(part)
        }
    }

    /** The text to give the receiver. The desktop app reads it as well. */
    fun shareMessage(code: String) = "$SHARE_PREFIX\n$code"

    /** Accepts a bare code or the desktop share message. Returns "" when unusable. */
    fun normalizeCode(input: String): String {
        val value = input.trim()
        if (value.startsWith(SHARE_PREFIX)) {
            val candidate = value.removePrefix(SHARE_PREFIX).trim()
            return if (CROCCOC_CODE.matches(candidate)) candidate else ""
        }
        val usable = value.length in 6..128 && value.none { it == '\n' || it == '\r' || it.code == 0 }
        return if (usable) value else ""
    }

    /** Validates a direct LAN/hotspot host:port entry without DNS lookups. */
    fun validateManualPeer(raw: String): Pair<String, Int>? {
        val value = raw.trim()
        if (value.isEmpty() || value.length > 255 || value.any { it == '\u0000' || it == '\r' || it == '\n' }) return null
        val host: String
        val portStr: String
        if (value.startsWith('[')) {
            val close = value.indexOf(']')
            if (close <= 1 || close + 1 >= value.length || value[close + 1] != ':') return null
            host = value.substring(1, close)
            portStr = value.substring(close + 2)
        } else {
            val colon = value.lastIndexOf(':')
            if (colon <= 0 || value.indexOf(':') != colon) return null
            host = value.substring(0, colon)
            portStr = value.substring(colon + 1)
        }
        val port = portStr.toIntOrNull() ?: return null
        if (port !in 1..65535 || host.isEmpty() || host.length > 253) return null
        if (host == "0.0.0.0" || host == "::" || !Regex("^[A-Za-z0-9.:-]+$").matches(host)) return null
        return host to port
    }

    fun sendRequest(code: String, relay: String, password: String, paths: List<String>, digest: String): String =
        JSONObject()
            .put("version", VERSION).put("mode", "send").put("code", code)
            .put("relayAddress", relay).put("relayPassword", password)
            .put("manifestDigest", digest).put("paths", JSONArray(paths))
            .toString()

    fun receiveRequest(code: String, relay: String, password: String): String =
        JSONObject()
            .put("version", VERSION).put("code", code)
            .put("relayAddress", relay).put("relayPassword", password)
            .put("continuePayload", true)
            .toString()

    fun decision(offerId: String, accept: Boolean, payloadDir: String?, selection: String? = null): String {
        val frame = JSONObject().put("version", VERSION).put("offerID", offerId).put("accept", accept)
        if (accept && payloadDir != null) frame.put("payloadDir", payloadDir)
        if (accept && !selection.isNullOrEmpty()) frame.put("selection", selection)
        return frame.toString()
    }

    /** Closes a selected subset with all ancestor folders, matching backend/transfer/receive_selection_wire.go. */
    fun closeSelection(original: List<Entry>, selectedPaths: Set<String>): List<Entry> {
        val byPath = original.associateBy { it.path }
        val keep = linkedSetOf<String>()
        for (rawPath in selectedPaths) {
            val entry = byPath[rawPath] ?: continue
            keep.add(entry.path)
            var idx = entry.path.indexOf('/')
            while (idx >= 0) {
                keep.add(entry.path.substring(0, idx))
                idx = entry.path.indexOf('/', idx + 1)
            }
        }
        return original.filter { it.path in keep }
    }

    /** Encodes selected membership bits in immutable offer order as lowercase hex. */
    fun encodeSelection(original: List<Entry>, selected: List<Entry>): String {
        require(original.isNotEmpty() && selected.isNotEmpty()) { "empty selection" }
        val selectedSet = selected.toSet()
        val bits = ByteArray((original.size + 7) / 8)
        original.forEachIndexed { i, entry ->
            if (entry in selectedSet) {
                bits[i / 8] = (bits[i / 8].toInt() or (1 shl (i % 8))).toByte()
            }
        }
        return bits.joinToString("") { "%02x".format(it) }
    }

    fun entries(array: JSONArray?): List<Entry> {
        if (array == null) return emptyList()
        return List(array.length()) { index ->
            val item = array.getJSONObject(index)
            Entry(item.getString("Path"), item.getBoolean("Directory"), item.getLong("SizeBytes"))
        }
    }

    fun parseEvent(line: String): EngineEvent {
        val frame = JSONObject(line)
        require(frame.getInt("version") == VERSION) { "unexpected wire version" }
        return when (val status = frame.getString("status")) {
            "waiting_for_peer" -> EngineEvent.WaitingForPeer
            "transferring" -> EngineEvent.Transferring
            "progress" -> EngineEvent.Progress(frame.getLong("progressBytes"))
            "awaiting_decision" -> EngineEvent.Offer(
                frame.getString("offerID"),
                entries(frame.optJSONArray("entries")),
                frame.optBoolean("selective", false),
            )
            "resume", "resume_block" -> EngineEvent.Ignored
            else -> EngineEvent.Finished(status)
        }
    }

    /**
     * True when the staged tree is exactly what the user accepted: the same
     * files with the same sizes, every offered folder present, and no folder
     * other than an offered one or a parent of an offered item.
     */
    fun matchesOffer(offered: List<Entry>, staged: List<Entry>): Boolean {
        // Reject ambiguous manifests before set comparison can hide duplicates.
        fun pathKey(path: String) = path.lowercase(java.util.Locale.ROOT)
        fun valid(list: List<Entry>): Boolean =
            list.map { pathKey(it.path) }.toSet().size == list.size && list.all { entry ->
                entry.size >= 0 && isSafeManifestPath(entry.path)
            }
        if (!valid(offered) || !valid(staged)) return false
        // A file cannot also be an ancestor of another manifest entry.
        fun consistentTree(list: List<Entry>): Boolean {
            val filePaths = list.filterNot { it.directory }.map { pathKey(it.path) }.toHashSet()
            return list.none { entry ->
                var separator = entry.path.indexOf('/')
                while (separator >= 0) {
                    if (pathKey(entry.path.substring(0, separator)) in filePaths) return@none true
                    separator = entry.path.indexOf('/', separator + 1)
                }
                false
            }
        }
        if (!consistentTree(offered) || !consistentTree(staged)) return false
        fun files(list: List<Entry>) = list.filterNot { it.directory }.map { pathKey(it.path) to it.size }.toSet()
        if (files(offered) != files(staged)) return false
        val stagedDirs = staged.filter { it.directory }.map { pathKey(it.path) }.toSet()
        if (!offered.filter { it.directory }.all { pathKey(it.path) in stagedDirs }) return false
        val allowed = offered.flatMap { entry ->
            val parts = entry.path.split('/')
            (1 until parts.size).map { pathKey(parts.take(it).joinToString("/")) } +
                if (entry.directory) listOf(pathKey(entry.path)) else emptyList()
        }.toSet()
        return allowed.containsAll(stagedDirs)
    }
}
