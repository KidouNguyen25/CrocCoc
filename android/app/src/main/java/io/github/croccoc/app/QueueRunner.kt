package io.github.croccoc.app

import android.content.Context
import android.content.Intent
import android.net.Uri
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import kotlin.concurrent.thread

/** Sends queued items by themselves when their device is there and nothing else runs. */
object QueueRunner {
    /** Errors that go away by themselves, without counting an attempt. */
    private val transient = setOf(Ring.OFFLINE, "BUSY", "HIDDEN", "RATE_LIMITED", "MOBILE_DATA")

    private fun folder(context: Context) = File(context.filesDir.canonicalFile, "queue")

    /**
     * Queues [sources] for each device. The items must stay readable after a restart, so
     * a source without a lasting permission is copied into private storage first.
     */
    fun add(context: Context, sources: List<Source>, peers: List<TrustedPeer>, zip: Boolean, onDone: (Boolean) -> Unit = {}) {
        val app = context.applicationContext
        thread {
            val ok = runCatching {
                peers.ifEmpty { listOf(null) }.forEach { peer ->
                    val kept = sources.map { keep(app, it) }
                    QueueStore.get(app).manager.enqueue(
                        kind = if (sources.size == 1 && sources[0].folder) "folder" else "file",
                        label = sources.joinToString(", ") { it.name },
                        payload = encode(kept),
                        recipientId = peer?.deviceId.orEmpty(),
                        recipientName = peer?.displayName.orEmpty(),
                        zip = zip,
                    )
                }
            }.isSuccess
            RingManager.kick()
            android.os.Handler(app.mainLooper).post { onDone(ok) }
        }
    }

    private fun keep(context: Context, source: Source): Source {
        val uri = source.uri ?: return source
        val lasting = runCatching {
            context.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }.isSuccess
        if (lasting) return source
        val copy = File(folder(context), System.nanoTime().toString())
        check(copy.mkdirs())
        return try {
            Source(source.name, folder = source.folder, path = Files.stage(context, listOf(source), copy).single().path)
        } catch (error: Exception) {
            copy.deleteRecursively()
            throw error
        }
    }

    fun encode(sources: List<Source>): String = JSONArray().apply {
        sources.forEach {
            put(
                JSONObject().put("name", it.name).put("uri", it.uri?.toString().orEmpty()).put("folder", it.folder)
                    .put("text", it.text.orEmpty()).put("path", it.path.orEmpty()),
            )
        }
    }.toString()

    fun sources(entry: QueueEntry): List<Source> {
        val items = runCatching { JSONArray(entry.payload) }.getOrNull()
        if (entry.kind == "file" || entry.kind == "folder") {
            if (items != null) {
                return List(items.length()) {
                    val item = items.getJSONObject(it)
                    Source(
                        item.getString("name"),
                        item.optString("uri").ifEmpty { null }?.let(Uri::parse),
                        item.optBoolean("folder"),
                        item.optString("text").ifEmpty { null },
                        item.optString("path").ifEmpty { null },
                    )
                }
            }
            // Items stored by version 0.3 are plain Uri lines.
            return entry.payload.lines().filter { it.startsWith("content://") }.map {
                val uri = Uri.parse(it)
                Source(Files.safeName(uri.lastPathSegment), uri, entry.kind == "folder")
            }
        }
        val name = when (entry.kind) {
            "url" -> "link.txt"
            "contact" -> "contact.vcf"
            else -> "message.txt"
        }
        return listOf(Source(name, text = entry.payload))
    }

    /** Starts the next ready item. Runs on the ring thread. */
    fun dispatch(context: Context) {
        if (Transfers.session.running) return
        val manager = QueueStore.get(context).manager
        val ready = RingManager.online.filterValues { !it.busy }.keys
        val entry = manager.claim(ready) ?: return
        val quick = entry.kind == "text" || entry.kind == "url"
        if (quick && entry.payload.toByteArray().size <= Ring.MAX_TEXT_BYTES) {
            val error = try {
                RingManager.deliverText(context, entry.recipientId, entry.kind, entry.payload)
                ""
            } catch (error: RingException) {
                error.code
            }
            settle(context, entry.id, error)
            RingManager.kick()
            return
        }
        val peer = IdentityStore.get(context).manager.peer(entry.recipientId)
        val sources = sources(entry)
        when {
            peer == null || sources.isEmpty() -> manager.settle(entry.id, "FAILED", retry = false)
            // The user started something else at the same moment.
            !Transfers.send(context, sources, peer, entry.zip, entry.id) -> manager.postpone(entry.id)
        }
    }

    /** Sends an item without a device: the user shares its code. */
    fun sendWithCode(context: Context, id: String): Boolean {
        val manager = QueueStore.get(context).manager
        if (Transfers.session.running) return false
        val entry = manager.take(id) ?: return false
        if (Transfers.send(context, sources(entry), queueId = id)) return true
        manager.settle(id, "FAILED", retry = false)
        return false
    }

    /** Ends the attempt that a session made for a queue item. */
    fun settle(context: Context, id: String, error: String, retry: Boolean = true) {
        val manager = QueueStore.get(context).manager
        if (error in transient) return manager.postpone(id)
        manager.settle(id, error, retry)
        if (error.isEmpty()) release(context, id)
    }

    /** Removes an item; a running send of it is cancelled. */
    fun delete(context: Context, id: String) {
        if (Transfers.session.running && Transfers.session.queueId == id) Transfers.cancel(context)
        release(context, id)
        QueueStore.get(context).manager.action(id, "delete")
    }

    fun prune(context: Context) {
        QueueStore.get(context).manager.pruneExpired()
        cleanUp(context)
    }

    private fun release(context: Context, id: String) {
        val manager = QueueStore.get(context).manager
        val entry = manager.list().firstOrNull { it.id == id } ?: return
        if (entry.kind == "file" || entry.kind == "folder") {
            sources(entry).mapNotNull { it.path }.forEach { File(it).parentFile?.deleteRecursively() }
        }
    }

    /** Removes private copies and read permissions that no waiting item needs. Call on start. */
    fun cleanUp(context: Context) {
        val app = context.applicationContext
        thread {
            val waiting = QueueStore.get(app).manager.list().filter { it.state !in setOf("completed", "cancelled", "expired") }
                .flatMap { if (it.kind == "file" || it.kind == "folder") sources(it) else emptyList() }
            val paths = waiting.mapNotNull { it.path?.let(::File)?.parentFile?.name }.toSet()
            val hourAgo = System.currentTimeMillis() - 3_600_000L
            // A young folder may belong to an item that is still being copied.
            folder(app).listFiles().orEmpty().filter { it.name !in paths && it.lastModified() < hourAgo }
                .forEach { it.deleteRecursively() }
            val uris = waiting.mapNotNull { it.uri }.toSet()
            app.contentResolver.persistedUriPermissions.filter { it.uri !in uris && it.persistedTime < hourAgo }.forEach {
                runCatching { app.contentResolver.releasePersistableUriPermission(it.uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) }
            }
        }
    }
}
