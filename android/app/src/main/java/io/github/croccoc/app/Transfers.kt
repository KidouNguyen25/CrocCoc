package io.github.croccoc.app

import android.content.Context
import android.content.Intent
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
    val offer: List<Entry> = emptyList(),
    val done: Long = 0,
    val total: Long = 0,
    val error: Int = 0,
    val errorDetail: String = "",
    val savedTo: String = "",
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
    private var generation = 0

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
        session = next
        context.startForegroundService(Intent(context, TransferService::class.java))
        return generation
    }

    @Synchronized
    private fun update(run: Int, change: (Session) -> Session) {
        if (run == generation && session.running) session = change(session)
    }

    private fun finish(context: Context, run: Int, phase: Phase, error: Int = 0, detail: String = "") {
        val current: Session
        synchronized(this) {
            if (run != generation || !session.running) return
            session = session.copy(phase = phase, error = error, errorDetail = detail)
            current = session
        }
        process?.destroy()
        process = null
        staging?.deleteRecursively()
        staging = null
        Settings(context).addHistory(HistoryItem(System.currentTimeMillis(), current.sending, phase.name))
    }

    fun reset() {
        if (!session.running) session = Session()
    }

    fun cancel(context: Context) = finish(context, generation, Phase.CANCELLED)

    fun send(context: Context, sources: List<Source>) {
        val app = context.applicationContext
        if (session.running || sources.isEmpty()) return
        val code = ByteArray(16).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        val run = begin(app, Session(Phase.PREPARING, sending = true, code = code))
        thread {
            try {
                val outbox = privateFolder(app, "outbox")
                staging = outbox
                var roots = Files.stage(app, sources, outbox)
                if (run != generation || !session.running) {
                    outbox.deleteRecursively()
                    return@thread
                }
                // The start frame is bounded; many roots travel inside one folder instead.
                if (roots.sumOf { it.path.toByteArray().size + 4 } > Wire.MAX_REQUEST_BYTES - 1024) {
                    val bundle = File(outbox, "CrocCoc")
                    check(bundle.mkdir())
                    roots.forEach { check(it.renameTo(File(bundle, it.name))) }
                    roots = listOf(bundle)
                }
                val (digest, entries) = inspect(app, roots)
                update(run) { it.copy(total = entries.sumOf { entry -> entry.size }) }
                val settings = Settings(app)
                val request = Wire.sendRequest(code, settings.relayAddress, settings.relayPassword, roots.map { it.path }, digest)
                pump(app, run, request)
            } catch (error: Exception) {
                finish(app, run, Phase.FAILED, R.string.error_source)
            }
        }
    }

    fun receive(context: Context, rawCode: String) {
        val app = context.applicationContext
        if (session.running) return
        val code = Wire.normalizeCode(rawCode)
        if (code.isEmpty()) {
            session = Session(Phase.FAILED, sending = false, error = R.string.error_code)
            return
        }
        val run = begin(app, Session(Phase.PREPARING, sending = false))
        thread {
            try {
                val settings = Settings(app)
                pump(app, run, Wire.receiveRequest(code, settings.relayAddress, settings.relayPassword))
            } catch (error: Exception) {
                finish(app, run, Phase.FAILED, R.string.error_engine)
            }
        }
    }

    /** The user's answer to the offer. Nothing is written without an accept. */
    fun decide(context: Context, accept: Boolean) {
        val app = context.applicationContext
        val run = generation
        if (session.phase != Phase.OFFER) return
        var target: File? = null
        if (accept) {
            if (StatFs(app.cacheDir.path).availableBytes < session.total * 2 + 256L * 1024 * 1024) {
                return finish(app, run, Phase.FAILED, R.string.error_space)
            }
            target = runCatching { privateFolder(app, "inbox") }.getOrNull()
                ?: return finish(app, run, Phase.FAILED, R.string.error_save)
            staging = target
        }
        session = session.copy(phase = if (accept) Phase.TRANSFERRING else Phase.FINISHING)
        val frame = Wire.decision(offerId, accept, target?.path)
        thread {
            runCatching { input?.apply { write(frame); newLine(); flush() } }
                .onFailure { finish(app, run, Phase.FAILED, R.string.error_engine) }
        }
    }

    /** Starts the engine, sends the request and follows its events to the end. */
    private fun pump(context: Context, run: Int, request: String) {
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
                    EngineEvent.WaitingForPeer -> update(run) { it.copy(phase = Phase.WAITING) }
                    EngineEvent.Transferring -> update(run) { it.copy(phase = Phase.TRANSFERRING) }
                    is EngineEvent.Progress -> update(run) { it.copy(phase = Phase.TRANSFERRING, done = it.done + event.bytes) }
                    is EngineEvent.Offer -> {
                        offerId = event.offerId
                        update(run) { it.copy(phase = Phase.OFFER, offer = event.entries, total = event.entries.sumOf { e -> e.size }) }
                    }
                    is EngineEvent.Finished -> return conclude(context, run, event.status)
                    EngineEvent.Ignored -> Unit
                }
            }
        }
        finish(context, run, Phase.FAILED, R.string.error_engine)
    }

    private fun conclude(context: Context, run: Int, status: String) {
        if (status == "rejected" || status == "cancelled") return finish(context, run, Phase.CANCELLED)
        if (status != "completed") return finish(context, run, Phase.FAILED, R.string.error_status, status)
        if (session.sending) return finish(context, run, Phase.DONE)

        update(run) { it.copy(phase = Phase.FINISHING) }
        val target = staging ?: return finish(context, run, Phase.FAILED, R.string.error_save)
        val staged = runCatching { inspect(context, target.listFiles().orEmpty().toList()).second }.getOrNull()
        if (staged == null || !Wire.matchesOffer(session.offer, staged)) {
            return finish(context, run, Phase.FAILED, R.string.error_verify)
        }
        val folder = "CrocCoc/" + SimpleDateFormat("yyyy-MM-dd HH-mm-ss", Locale.US).format(Date())
        if (runCatching { Files.publish(context, target, folder) }.isFailure) {
            return finish(context, run, Phase.FAILED, R.string.error_save)
        }
        update(run) { it.copy(savedTo = folder) }
        finish(context, run, Phase.DONE)
    }
}
