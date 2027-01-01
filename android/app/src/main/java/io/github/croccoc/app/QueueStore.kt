package io.github.croccoc.app

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import org.json.JSONArray
import org.json.JSONObject
import java.security.SecureRandom

data class QueueEntry(
    val id: String,
    val kind: String,
    val label: String,
    val payload: String,
    val priority: Int,
    val state: String,
    val attempts: Int = 0,
    val createdAtMs: Long,
    val expiresAtMs: Long,
    val nextAttemptAtMs: Long = createdAtMs,
    /** The paired device that gets this item. Empty items wait for the user. */
    val recipientId: String = "",
    val recipientName: String = "",
    val zip: Boolean = false,
    val error: String = "",
)

/** Persistent offline send queue with 7-day expiry, priority ordering, and retry backoff. */
class QueueManager(
    private val clockMs: () -> Long = System::currentTimeMillis,
    private val onPersist: (String) -> Unit = {},
) {
    private val items = linkedMapOf<String, QueueEntry>()

    @Synchronized
    fun load(raw: String) {
        items.clear()
        if (raw.isBlank()) return
        runCatching {
            val arr = JSONArray(raw)
            for (i in 0 until arr.length()) {
                val o = arr.getJSONObject(i)
                val entry = QueueEntry(
                    id = o.getString("id"),
                    kind = o.getString("kind"),
                    label = o.getString("label"),
                    payload = o.getString("payload"),
                    priority = o.getInt("priority").coerceIn(0, 2),
                    // A send does not survive the end of the process.
                    state = o.getString("state").let { if (it == "sending") "pending" else it },
                    attempts = o.optInt("attempts", 0),
                    createdAtMs = o.getLong("createdAtMs"),
                    expiresAtMs = o.getLong("expiresAtMs"),
                    nextAttemptAtMs = o.optLong("nextAttemptAtMs", o.getLong("createdAtMs")),
                    recipientId = o.optString("recipientId"),
                    recipientName = o.optString("recipientName"),
                    zip = o.optBoolean("zip"),
                    error = o.optString("error"),
                )
                items[entry.id] = entry
            }
        }
        expireNow()
    }

    private fun persist() {
        val arr = JSONArray()
        items.values.forEach {
            arr.put(
                JSONObject()
                    .put("id", it.id)
                    .put("kind", it.kind)
                    .put("label", it.label)
                    .put("payload", it.payload)
                    .put("priority", it.priority)
                    .put("state", it.state)
                    .put("attempts", it.attempts)
                    .put("createdAtMs", it.createdAtMs)
                    .put("expiresAtMs", it.expiresAtMs)
                    .put("nextAttemptAtMs", it.nextAttemptAtMs)
                    .put("recipientId", it.recipientId)
                    .put("recipientName", it.recipientName)
                    .put("zip", it.zip)
                    .put("error", it.error),
            )
        }
        onPersist(arr.toString())
    }

    private fun expireNow() {
        val now = clockMs()
        var changed = false
        items.entries.toList().forEach { (id, e) ->
            if (e.state !in setOf("completed", "cancelled", "expired") && e.expiresAtMs <= now) {
                items[id] = e.copy(state = "expired")
                changed = true
            }
        }
        if (changed) persist()
    }

    @Synchronized
    fun enqueue(
        kind: String,
        label: String,
        payload: String,
        priority: Int = 1,
        recipientId: String = "",
        recipientName: String = "",
        zip: Boolean = false,
    ): QueueEntry {
        require(kind in setOf("file", "folder", "text", "url", "contact")) { "invalid kind" }
        require(payload.isNotBlank() && payload.length <= 2 * 1024 * 1024) { "invalid payload" }
        if (kind == "url") require(payload.startsWith("https://") || payload.startsWith("http://")) { "invalid url" }
        expireNow()
        require(items.size < MAX_ITEMS) { "queue full" }
        val now = clockMs()
        val id = "q-" + ByteArray(8).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        val entry = QueueEntry(
            id = id,
            kind = kind,
            label = label.trim().ifBlank { kind }.take(120),
            payload = payload,
            priority = priority.coerceIn(0, 2),
            state = "pending",
            createdAtMs = now,
            expiresAtMs = now + TTL_MS,
            nextAttemptAtMs = now,
            recipientId = recipientId,
            recipientName = recipientName,
            zip = zip,
        )
        items[id] = entry
        persist()
        return entry
    }

    @Synchronized
    fun list(): List<QueueEntry> {
        expireNow()
        return items.values.sortedWith(compareByDescending<QueueEntry> { it.priority }.thenBy { it.createdAtMs })
    }

    @Synchronized
    fun action(id: String, action: String, priority: Int = 1): QueueEntry? {
        expireNow()
        if (action == "delete") {
            val removed = items.remove(id)
            if (removed != null) persist()
            return removed
        }
        val current = items[id] ?: return null
        val now = clockMs()
        val next = when (action) {
            "pause" -> if (current.state in setOf("pending", "failed")) current.copy(state = "paused") else current
            "resume", "retry_now" -> if (current.state in setOf("pending", "paused", "failed")) {
                current.copy(state = "pending", attempts = 0, nextAttemptAtMs = now, error = "")
            } else {
                current
            }
            "cancel" -> if (current.state !in setOf("completed", "expired")) current.copy(state = "cancelled") else current
            "priority" -> current.copy(priority = priority.coerceIn(0, 2))
            else -> current
        }
        items[id] = next
        persist()
        return next
    }

    /** The next item for one of [ready] devices, marked as being sent. */
    @Synchronized
    fun claim(ready: Set<String>): QueueEntry? {
        val now = clockMs()
        val next = list().firstOrNull { it.state == "pending" && it.recipientId in ready && it.nextAttemptAtMs <= now } ?: return null
        return next.copy(state = "sending").also { items[it.id] = it; persist() }
    }

    /** Marks one chosen item as being sent. */
    @Synchronized
    fun take(id: String): QueueEntry? {
        expireNow()
        val current = items[id]?.takeIf { it.state in setOf("pending", "paused", "failed") } ?: return null
        return current.copy(state = "sending").also { items[id] = it; persist() }
    }

    /** Ends an attempt. A [retry] waits longer each time; the last one needs the user. */
    @Synchronized
    fun settle(id: String, error: String, retry: Boolean) {
        val current = items[id] ?: return
        if (current.state != "sending") return
        val attempts = current.attempts + 1
        items[id] = when {
            error.isEmpty() -> current.copy(state = "completed", attempts = attempts, error = "")
            retry && attempts < MAX_ATTEMPTS -> current.copy(
                state = "pending",
                attempts = attempts,
                error = error,
                nextAttemptAtMs = clockMs() + (BACKOFF_MS shl (attempts - 1)).coerceAtMost(15 * 60_000L),
            )
            else -> current.copy(state = "failed", attempts = attempts, error = error)
        }
        persist()
    }

    /** Puts an item back without counting an attempt, for a device that just left or is busy. */
    @Synchronized
    fun postpone(id: String) {
        val current = items[id] ?: return
        if (current.state != "sending") return
        items[id] = current.copy(state = "pending", nextAttemptAtMs = clockMs() + BACKOFF_MS)
        persist()
    }

    @Synchronized
    fun pruneExpired(): Int {
        expireNow()
        val toRemove = items.values.filter { it.state in setOf("expired", "cancelled", "completed") }.map { it.id }
        toRemove.forEach { items.remove(it) }
        if (toRemove.isNotEmpty()) persist()
        return toRemove.size
    }

    companion object {
        const val TTL_MS = 7L * 24 * 60 * 60 * 1000L
        const val MAX_ITEMS = 256
        const val MAX_ATTEMPTS = 8
        private const val BACKOFF_MS = 15_000L
    }
}

class QueueStore private constructor(context: Context) {
    private val prefs = context.getSharedPreferences("croccoc_queue", Context.MODE_PRIVATE)

    /** Grows with every change, so screens know when to read the list again. */
    var revision by mutableIntStateOf(0)
        private set

    val manager: QueueManager = QueueManager(
        onPersist = {
            prefs.edit().putString("items", it).apply()
            revision++
        },
    ).also {
        it.load(prefs.getString("items", "") ?: "")
    }

    companion object {
        private var instance: QueueStore? = null

        @Synchronized
        fun get(context: Context): QueueStore =
            instance ?: QueueStore(context.applicationContext).also { instance = it }
    }
}
