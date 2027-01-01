package io.github.croccoc.app

import android.content.Context
import android.os.StatFs
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedWriter
import java.io.File
import java.io.IOException
import java.security.SecureRandom
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.concurrent.thread

enum class Phase { IDLE, PREPARING, WAITING, OFFER, TRANSFERRING, FINISHING, DONE, FAILED, CANCELLED }

data class Session(
    val phase: Phase = Phase.IDLE,
    val sending: Boolean = true,
    val code: String = "",
    val itemCount: Int = 0,
    val offer: List<Entry> = emptyList(),
    val offerSelective: Boolean = false,
    val expectedEntries: List<Entry> = emptyList(),
    val dangerousFiles: List<String> = emptyList(),
    val done: Long = 0,
    val total: Long = 0,
    val speedBytesPerSec: Long = 0,
    val startedAtMs: Long = 0,
    val error: Int = 0,
    val errorDetail: String = "",
    val savedTo: String = "",
    /** The paired device at the other end, when there is one. */
    val peerId: String = "",
    val peerName: String = "",
    val lan: Boolean = false,
    val autoAccepted: Boolean = false,
    val queueId: String = "",
) {
    val running get() = phase !in setOf(Phase.IDLE, Phase.DONE, Phase.FAILED, Phase.CANCELLED)
}

/** Runs one engine process at a time and owns the private staging folders. */
object Transfers {
    var session by mutableStateOf(Session())
        private set

    private var process: Process? = null
    private var input: BufferedWriter? = null
    private var offerId = ""
    private var staging: File? = null

    /** The code of the running session, which both devices know. */
    private var sharedCode = ""
    private var generation = 0

    /** Bytes done at recent moments, for a speed that follows the last seconds. */
    private val samples = ArrayDeque<Pair<Long, Long>>()
    private var bestSpeed = 0L

    private fun binary(context: Context) = File(context.applicationInfo.nativeLibraryDir, "libcroccoc.so")

    private fun builder(context: Context, vararg args: String): ProcessBuilder {
        val work = File(context.cacheDir, "engine").apply { mkdirs() }
        return ProcessBuilder(listOf(binary(context).path) + args).directory(work).apply {
            environment()["HOME"] = context.filesDir.canonicalPath
            environment()["TMPDIR"] = work.canonicalPath
            redirectError(ProcessBuilder.Redirect.to(File("/dev/null")))
        }
    }

    /** Applies the engine's own source rules and digest to [paths]. */
    private fun inspect(context: Context, paths: List<File>): Pair<String, List<Entry>> {
        val child = builder(context, "inspect").start()
        child.outputStream.bufferedWriter().use { it.write(JSONArray(paths.map { p -> p.path }).toString()) }
        val output = child.inputStream.bufferedReader().readText()
        check(child.waitFor() == 0) { "inspection failed" }
        val result = JSONObject(output)
        return result.getString("digest") to Wire.entries(result.getJSONArray("entries"))
    }

    /** Canonical, because the engine refuses a source with a linked ancestor. */
    private fun privateFolder(context: Context, name: String): File {
        val folder = File(File(context.cacheDir.canonicalFile, name), System.nanoTime().toString())
        if (!folder.mkdirs()) throw IOException("cannot create $name")
        return folder
    }

    /** Removes staging left behind by an earlier process. Call once on start. */
    fun cleanUp(context: Context) {
        if (session.running) return
        File(context.cacheDir, "outbox").deleteRecursively()
        File(context.cacheDir, "inbox").deleteRecursively()
    }

    private fun begin(context: Context, next: Session): Int {
        generation++
        offerId = ""
        samples.clear()
        bestSpeed = 0
        session = next
        TransferService.wake(context)
        return generation
    }

    @Synchronized
    private fun update(run: Int, change: (Session) -> Session) {
        if (run == generation && session.running) session = change(session)
    }

    private fun finish(context: Context, run: Int, phase: Phase, error: Int = 0, detail: String = "", code: String = "FAILED") {
        val current: Session
        val engine: Process?
        val folder: File?
        val shared: String
        synchronized(this) {
            if (run != generation || !session.running) return
            session = session.copy(phase = phase, error = error, errorDetail = detail)
            current = session
            // The next session can start as soon as the lock is free.
            engine = process
            folder = staging
            shared = sharedCode
            process = null
            staging = null
        }
        engine?.destroy()
        folder?.deleteRecursively()
        val rt = RuntimeStore(context)
        Settings(context).addHistory(
            HistoryItem(System.currentTimeMillis(), current.sending, phase.name),
            maxItems = rt.historyMaxItems,
            retentionDays = rt.historyRetentionDays,
        )
        if (phase != Phase.CANCELLED) {
            StatsStore.get(context).record(current.sending, phase == Phase.DONE, current.total, bestSpeed)
        }
        if (current.queueId.isNotEmpty()) {
            when (phase) {
                Phase.DONE -> QueueRunner.settle(context, current.queueId, "")
                Phase.FAILED -> QueueRunner.settle(context, current.queueId, code)
                // The user here or there said no, so do not try again.
                else -> QueueRunner.settle(context, current.queueId, "CANCELLED", retry = false)
            }
        }
        // The engine alone leaves the other device waiting, for example on an open question to its user.
        val stopped = phase == Phase.CANCELLED || !current.sending && phase == Phase.FAILED
        if (stopped && current.peerId.isNotEmpty() && shared.isNotEmpty()) {
            RingManager.reportEnd(context.applicationContext, current.peerId, shared)
        }
        RingManager.kick()
    }

    /** The other device declined or stopped this transfer. Its engine does not tell ours. */
    fun endedByPeer(context: Context, peerId: String, code: String) {
        val run: Int
        synchronized(this) {
            if (session.phase == Phase.FINISHING || session.peerId != peerId || code.isEmpty() || code != sharedCode) return
            sharedCode = "" // the other device knows already
            run = generation
        }
        finish(context, run, Phase.CANCELLED)
    }

    fun reset() {
        if (!session.running) session = Session()
    }

    fun cancel(context: Context) = finish(context, generation, Phase.CANCELLED)

    private fun mobileDataBlocked(context: Context) = SafetyPolicy.isCellularMetered(context) && !RuntimeStore(context).allowMobileData

    /** Sends to [peer] over the ring, or creates a code to share when there is no peer. */
    @Synchronized
    fun send(context: Context, sources: List<Source>, peer: TrustedPeer? = null, zip: Boolean = false, queueId: String = ""): Boolean {
        val app = context.applicationContext
        if (session.running || sources.isEmpty()) return false
        if (peer == null && mobileDataBlocked(app)) {
            session = Session(Phase.FAILED, sending = true, error = R.string.error_mobile_data)
            return false
        }
        val code = ByteArray(16).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        val run = begin(
            app,
            Session(
                Phase.PREPARING,
                sending = true,
                code = code,
                itemCount = sources.size,
                startedAtMs = System.currentTimeMillis(),
                peerId = peer?.deviceId.orEmpty(),
                peerName = peer?.displayName.orEmpty(),
                queueId = queueId,
            ),
        )
        sharedCode = code
        thread {
            try {
                val route = peer?.let { RingManager.route(app, it.deviceId) } ?: PeerRoute(PeerRoute.DEFAULT)
                // A hotspot shares mobile data, but a direct transfer inside it does not use any.
                if (!route.lan && mobileDataBlocked(app)) throw RingException("MOBILE_DATA")
                update(run) { it.copy(lan = route.lan) }
                val outbox = privateFolder(app, "outbox")
                staging = outbox
                // The user's names stay apart from the folders made here.
                var roots = Files.stage(app, sources, File(outbox, "files").apply { check(mkdir()) })
                if (run != generation || !session.running) {
                    outbox.deleteRecursively()
                    return@thread
                }
                if (zip) {
                    val packed = File(outbox, "zip").apply { check(mkdir()) }
                    val name = roots.singleOrNull()?.nameWithoutExtension
                        ?: ("CrocCoc " + SimpleDateFormat("yyyy-MM-dd HH-mm", Locale.US).format(Date()))
                    val target = File(packed, "$name.zip")
                    SmartZip.pack(roots, target)
                    roots.forEach { it.deleteRecursively() }
                    roots = listOf(target)
                }
                // The start frame is bounded; many roots travel inside one folder instead.
                if (roots.sumOf { it.path.toByteArray().size + 4 } > Wire.MAX_REQUEST_BYTES - 1024) {
                    val bundle = File(outbox, "bundle/CrocCoc")
                    check(bundle.mkdirs())
                    roots.forEach { check(it.renameTo(File(bundle, it.name))) }
                    roots = listOf(bundle)
                }
                val (digest, entries) = inspect(app, roots)
                update(run) { it.copy(total = entries.sumOf { entry -> entry.size }) }
                val settings = Settings(app)
                val request = Wire.sendRequest(
                    code,
                    route.address.ifEmpty { settings.relayAddress },
                    route.password.ifEmpty { settings.relayPassword },
                    roots.map { it.path },
                    digest,
                )
                pump(app, run, request) {
                    if (peer != null) {
                        announce(app, run, peer.deviceId, code, route, sources.size, session.total, sources.joinToString(", ") { it.name })
                    }
                }
            } catch (error: RingException) {
                finish(app, run, Phase.FAILED, peerErrorText(error.code), code = error.code)
            } catch (error: Exception) {
                finish(app, run, Phase.FAILED, R.string.error_source)
            }
        }
        return true
    }

    /** Tells the device over the ring that a send waits for it. */
    private fun announce(context: Context, run: Int, peerId: String, code: String, route: PeerRoute, count: Int, bytes: Long, label: String) = thread {
        try {
            // The engine reports that it waits just before it enters the relay room.
            Thread.sleep(300)
            RingManager.offer(context, peerId, code, route, count, bytes, label)
        } catch (error: RingException) {
            finish(context, run, Phase.FAILED, peerErrorText(error.code), code = error.code)
        }
    }

    /** Receives with a code. An offer from a paired device brings its own [peer] and [route]. */
    @Synchronized
    fun receive(context: Context, rawCode: String, peer: TrustedPeer? = null, route: PeerRoute? = null): Boolean {
        val app = context.applicationContext
        if (session.running) return false
        if (route?.lan != true && mobileDataBlocked(app)) {
            session = Session(Phase.FAILED, sending = false, error = R.string.error_mobile_data)
            return false
        }
        val code = Wire.normalizeCode(rawCode)
        if (code.isEmpty()) {
            session = Session(Phase.FAILED, sending = false, error = R.string.error_code)
            return false
        }
        val run = begin(
            app,
            Session(
                Phase.PREPARING,
                sending = false,
                startedAtMs = System.currentTimeMillis(),
                peerId = peer?.deviceId.orEmpty(),
                peerName = peer?.displayName.orEmpty(),
                lan = route?.lan == true,
            ),
        )
        sharedCode = code
        thread {
            try {
                val settings = Settings(app)
                val request = Wire.receiveRequest(
                    code,
                    route?.address.orEmpty().ifEmpty { settings.relayAddress },
                    route?.password.orEmpty().ifEmpty { settings.relayPassword },
                )
                pump(app, run, request)
            } catch (error: Exception) {
                finish(app, run, Phase.FAILED, R.string.error_engine)
            }
        }
        return true
    }

    /** The user's answer to the offer. Nothing is written without an accept. */
    fun decide(context: Context, accept: Boolean, selectedPaths: Set<String>? = null) {
        val app = context.applicationContext
        val run = generation
        if (session.phase != Phase.OFFER) return
        var target: File? = null
        var selectionMask: String? = null
        var expected = session.offer
        if (accept) {
            if (!selectedPaths.isNullOrEmpty() && session.offerSelective) {
                val closed = Wire.closeSelection(session.offer, selectedPaths)
                if (closed.isEmpty()) return finish(app, run, Phase.FAILED, R.string.error_verify)
                expected = closed
                selectionMask = Wire.encodeSelection(session.offer, closed)
            }
            val expectedBytes = expected.filterNot { it.directory }.sumOf { it.size }
            if (StatFs(app.cacheDir.path).availableBytes < expectedBytes * 2 + 256L * 1024 * 1024) {
                return finish(app, run, Phase.FAILED, R.string.error_space)
            }
            target = runCatching { privateFolder(app, "inbox") }.getOrNull()
                ?: return finish(app, run, Phase.FAILED, R.string.error_save)
        }
        synchronized(this) {
            // Either side can end the session while the space check runs.
            if (run != generation || session.phase != Phase.OFFER) {
                target?.deleteRecursively()
                return
            }
            if (target != null) staging = target
            session = session.copy(
                phase = if (accept) Phase.TRANSFERRING else Phase.FINISHING,
                expectedEntries = expected,
                total = expected.filterNot { it.directory }.sumOf { it.size },
            )
        }
        val frame = Wire.decision(offerId, accept, target?.path, selectionMask)
        thread {
            runCatching { input?.apply { write(frame); newLine(); flush() } }
                .onFailure { finish(app, run, Phase.FAILED, R.string.error_engine) }
        }
    }

    /** Starts the engine, sends the request and follows its events to the end. */
    private fun pump(context: Context, run: Int, request: String, onWaiting: () -> Unit = {}) {
        if (run != generation || !session.running) return
        val child = builder(context).start()
        process = child
        // A cancel may have landed while the process was starting.
        if (run != generation || !session.running) return child.destroy()
        input = child.outputStream.bufferedWriter().apply { write(request); newLine(); flush() }
        child.inputStream.bufferedReader().useLines { lines ->
            for (line in lines) {
                if (run != generation || !session.running) return
                when (val event = Wire.parseEvent(line)) {
                    EngineEvent.WaitingForPeer -> {
                        update(run) { it.copy(phase = Phase.WAITING) }
                        onWaiting()
                    }
                    EngineEvent.Transferring -> update(run) {
                        it.copy(phase = Phase.TRANSFERRING, startedAtMs = if (it.startedAtMs > 0L) it.startedAtMs else System.currentTimeMillis())
                    }
                    is EngineEvent.Progress -> update(run) {
                        val nextDone = it.done + event.bytes
                        it.copy(phase = Phase.TRANSFERRING, done = nextDone, speedBytesPerSec = speed(it.done, nextDone))
                    }
                    is EngineEvent.Offer -> {
                        offerId = event.offerId
                        update(run) {
                            it.copy(
                                phase = Phase.OFFER,
                                offer = event.entries,
                                offerSelective = event.selective,
                                expectedEntries = event.entries,
                                total = event.entries.sumOf { e -> e.size },
                            )
                        }
                        val peerId = session.peerId
                        if (peerId.isNotEmpty() && RingManager.mayAutoReceive(context, peerId, event.entries)) {
                            update(run) { it.copy(autoAccepted = true) }
                            decide(context, accept = true)
                        }
                    }
                    is EngineEvent.Finished -> return conclude(context, run, event.status)
                    EngineEvent.Ignored -> Unit
                }
            }
        }
        finish(context, run, Phase.FAILED, R.string.error_engine)
    }

    /** Average speed of the last three seconds. */
    private fun speed(before: Long, now: Long): Long {
        val at = System.nanoTime() / 1_000_000
        if (samples.isEmpty()) samples.addLast(at to before)
        samples.addLast(at to now)
        while (samples.size > 2 && at - samples.first().first > 3_000) samples.removeFirst()
        val (since, bytes) = samples.first()
        // A burst at the start says nothing about the connection.
        val elapsed = at - since
        val value = (now - bytes) * 1000 / elapsed.coerceAtLeast(250)
        if (elapsed >= 1_000) bestSpeed = maxOf(bestSpeed, value)
        return value
    }

    private fun conclude(context: Context, run: Int, status: String) {
        if (status == "rejected" || status == "cancelled") return finish(context, run, Phase.CANCELLED)
        // When a paired device declines, the connection is lost a moment before its "end" message arrives.
        if (status != "completed" && session.sending && session.peerId.isNotEmpty()) {
            repeat(20) { if (run == generation && session.running) Thread.sleep(100) }
        }
        // The engine reports a lost connection with this general status.
        if (status == "metadata_failed") return finish(context, run, Phase.FAILED, R.string.error_connection)
        if (status != "completed") return finish(context, run, Phase.FAILED, R.string.error_status, status)
        if (session.sending) return finish(context, run, Phase.DONE)

        update(run) { it.copy(phase = Phase.FINISHING) }
        val target = staging ?: return finish(context, run, Phase.FAILED, R.string.error_save)
        val staged = runCatching { inspect(context, target.listFiles().orEmpty().toList()).second }.getOrNull()
        val expected = session.expectedEntries.ifEmpty { session.offer }
        if (staged == null || !Wire.matchesOffer(expected, staged)) {
            return finish(context, run, Phase.FAILED, R.string.error_verify)
        }
        val runtime = RuntimeStore(context)
        val subfolder = runtime.receiveSubfolder.ifBlank { "CrocCoc" }
        fun now(pattern: String) = SimpleDateFormat(pattern, Locale.US).format(Date())
        val mode = runtime.organizeMode
        val shared = when {
            mode == ORGANIZE_DATE -> now("yyyy-MM-dd")
            mode == ORGANIZE_DEVICE && session.peerName.isNotEmpty() -> Files.safeName(session.peerName)
            else -> null
        }
        val folder = runCatching {
            Files.publish(context, target, "$subfolder/" + (shared ?: now("yyyy-MM-dd HH-mm-ss")), runtime.collisionPolicy, shared != null)
        }.getOrNull() ?: return finish(context, run, Phase.FAILED, R.string.error_save)
        val dangerous = expected.filter { !it.directory && SafetyPolicy.isDangerousFileName(it.path) }.map { it.path }
        update(run) { it.copy(savedTo = folder, dangerousFiles = dangerous) }
        finish(context, run, Phase.DONE)
    }
}
