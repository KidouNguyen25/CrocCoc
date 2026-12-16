package io.github.croccoc.app

import org.json.JSONArray
import org.json.JSONObject

/** One manifest item, as the engine reports it. */
data class Entry(val path: String, val directory: Boolean, val size: Long)

sealed interface EngineEvent {
    data object WaitingForPeer : EngineEvent
    data object Transferring : EngineEvent
    data class Progress(val bytes: Long) : EngineEvent
    data class Offer(val offerId: String, val entries: List<Entry>) : EngineEvent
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

    fun decision(offerId: String, accept: Boolean, payloadDir: String?): String {
        val frame = JSONObject().put("version", VERSION).put("offerID", offerId).put("accept", accept)
        if (accept && payloadDir != null) frame.put("payloadDir", payloadDir)
        return frame.toString()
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
            "awaiting_decision" -> EngineEvent.Offer(frame.getString("offerID"), entries(frame.optJSONArray("entries")))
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
        fun files(list: List<Entry>) = list.filterNot { it.directory }.map { it.path to it.size }.toSet()
        if (files(offered) != files(staged)) return false
        val stagedDirs = staged.filter { it.directory }.map { it.path }.toSet()
        if (!offered.filter { it.directory }.all { it.path in stagedDirs }) return false
        val allowed = offered.flatMap { entry ->
            val parts = entry.path.split('/')
            (1 until parts.size).map { parts.take(it).joinToString("/") } +
                if (entry.directory) listOf(entry.path) else emptyList()
        }.toSet()
        return allowed.containsAll(stagedDirs)
    }
}
