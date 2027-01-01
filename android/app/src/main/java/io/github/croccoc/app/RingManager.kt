package io.github.croccoc.app

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.media.AudioAttributes
import android.media.MediaPlayer
import android.media.RingtoneManager
import android.os.Handler
import android.os.Looper
import android.os.PersistableBundle
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONObject
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.util.concurrent.Callable
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

data class OnlineDevice(val address: String, val seenAtMs: Long, val busy: Boolean)

/** A quick text from a paired device. It is kept in memory only. */
data class InboxItem(val id: Long, val peerName: String, val kind: String, val body: String, val atMs: Long)

/** The relay both ends of a session with a paired device use. Empty means the relay in Settings. */
data class PeerRoute(val name: String, val address: String = "", val password: String = "") {
    val lan get() = address.isNotEmpty()

    companion object {
        const val SENDER = "sender"
        const val RECEIVER = "receiver"
        const val DEFAULT = "default"
    }
}

/** Keeps this phone and its paired devices in touch while the app is open or in ready mode. */
object RingManager {
    private const val TICK_MS = 5_000L
    private const val REFRESH_MS = 15_000L
    private const val KNOWN_HOST_MS = 30_000L
    private const val OFFLINE_MS = 40_000L
    private const val LINGER_MS = 60_000L
    private const val PROBE_MS = 2_000
    private const val FIND_MS = 30_000L
    private const val MAX_INBOX = 20
    private const val PLATFORM = "android"

    var active by mutableStateOf(false)
        private set
    var online by mutableStateOf<Map<String, OnlineDevice>>(emptyMap())
        private set

    /** Labels of CrocCoc devices on this network that are not paired. */
    var nearby by mutableStateOf<List<String>>(emptyList())
        private set
    var inbox by mutableStateOf<List<InboxItem>>(emptyList())
        private set

    /** The name of the device that is looking for this phone. */
    var findingFrom by mutableStateOf("")
        private set

    /** Grows when a paired device changes, so screens know when to read the list again. */
    var revision by mutableIntStateOf(0)
        private set

    private val main = Handler(Looper.getMainLooper())
    private val workers = Executors.newCachedThreadPool()
    private val kicks = LinkedBlockingQueue<Unit>()
    private val lastTry = mutableMapOf<String, Long>()
    private var server: RingServer? = null
    private var player: MediaPlayer? = null

    /** True when paired devices can call this phone. */
    val listening get() = server != null
    private var nextInboxId = 1L

    @Volatile
    private var running = false

    /** Counts the starts, so a loop that outlives a stop ends instead of running twice. */
    @Volatile
    private var turn = 0

    @Volatile
    var foreground = false
        private set

    @Volatile
    private var leftAt = 0L

    fun peersChanged() {
        revision++
        kick()
    }

    fun kick() {
        kicks.offer(Unit)
    }

    /** The app is on screen. */
    fun enter(context: Context) {
        foreground = true
        refresh(context)
    }

    fun leave(context: Context) {
        foreground = false
        leftAt = System.currentTimeMillis()
        if (Transfers.session.phase == Phase.OFFER) Alerts.phase(context.applicationContext, Transfers.session)
    }

    private fun wanted(context: Context): Boolean {
        val runtime = RuntimeStore(context)
        return runtime.onboardingDone && runtime.autoDiscovery && (
            foreground || runtime.backgroundReady || Transfers.session.running ||
                System.currentTimeMillis() - leftAt < LINGER_MS
            )
    }

    /** Brings the network services in line with the settings. */
    @Synchronized
    fun refresh(context: Context) {
        val app = context.applicationContext
        if (!wanted(app)) return stop()
        val identity = IdentityStore.get(app).manager
        if (identity.visibility == VISIBILITY_HIDDEN) {
            DiscoveryManager.stop()
        } else {
            DiscoveryManager.start(app) { IdentityCodec.presenceId(identity.publicKey, System.currentTimeMillis()) }
        }
        if (server == null) {
            // Another copy of the app may hold the port. Sending still works then.
            server = runCatching {
                RingServer(Ring.PORT, { self(identity) }, identity::ringPeer) { caller, request ->
                    handle(app, caller, request)
                }
            }.getOrNull()
        }
        if (!running) {
            running = true
            active = true
            val mine = ++turn
            thread(name = "croccoc-ring", isDaemon = true) { loop(app, mine) }
        }
        kick()
    }

    @Synchronized
    private fun stop() {
        running = false
        active = false
        server?.close()
        server = null
        DiscoveryManager.stop()
        synchronized(lastTry) { lastTry.clear() }
        online = emptyMap()
        nearby = emptyList()
        kick()
    }

    private fun loop(context: Context, mine: Int) {
        while (running && turn == mine) {
            runCatching {
                if (!wanted(context)) return@runCatching refresh(context)
                pingKnown(context)
                QueueRunner.dispatch(context)
            }
            kicks.poll(TICK_MS, TimeUnit.MILLISECONDS)
            kicks.clear()
        }
    }

    private fun self(identity: IdentityManager) = RingSelf(identity.deviceId, identity.publicKey, identity::sign)

    private fun sameHost(address: String, ip: String) = address.substringBefore(':') == ip

    @Synchronized
    private fun markOnline(context: Context, peerId: String, address: String, name: String, platform: String, busy: Boolean) {
        val identity = IdentityStore.get(context).manager
        val before = identity.peer(peerId) ?: return
        identity.updatePeerContact(peerId, name, platform, address)
        val after = identity.peer(peerId)
        val wasOnline = peerId in online
        if (running) online = online + (peerId to OnlineDevice(address, System.currentTimeMillis(), busy))
        if (after?.displayName != before.displayName || after?.platform != before.platform) revision++
        if (!wasOnline) kick()
    }

    /** Asks paired devices seen on the network, and known addresses now and then, whether they are there. */
    private fun pingKnown(context: Context) {
        val identity = IdentityStore.get(context).manager
        val now = System.currentTimeMillis()
        val seen = mutableMapOf<String, String>()
        val strangers = mutableListOf<String>()
        DiscoveryManager.sightings().forEach { (id, ip) ->
            val peer = identity.peerByPresence(id)
            if (peer != null) seen[peer.deviceId] = ip else strangers += IdentityCodec.formatLabel(id)
        }
        strangers.sorted().let { if (it != nearby) nearby = it }
        val tasks = identity.listPeers().filter { it.usable }.mapNotNull { peer ->
            val visible = seen[peer.deviceId]
            val address = if (visible == null || sameHost(peer.lastHost, visible)) peer.lastHost else visible
            val device = online[peer.deviceId]
            val wait = if (visible != null || device != null) REFRESH_MS else KNOWN_HOST_MS
            val due = synchronized(lastTry) {
                (now - (lastTry[peer.deviceId] ?: 0L) >= wait && now - (device?.seenAtMs ?: 0L) >= REFRESH_MS)
                    .also { if (it) lastTry[peer.deviceId] = now }
            }
            if (address.isEmpty() || !due) null else Callable { runCatching { ping(context, peer, address, 0) } }
        }
        workers.invokeAll(tasks)
        // A device can come online on another thread meanwhile.
        synchronized(this) {
            val present = online.filterValues { System.currentTimeMillis() - it.seenAtMs <= OFFLINE_MS }
            if (present.size != online.size) online = present
        }
    }

    private fun ping(context: Context, peer: TrustedPeer, address: String, probePort: Int): JSONObject {
        val request = JSONObject().put("type", "ping")
        if (probePort > 0) request.put("probePort", probePort)
        val answer = ask(context, peer, address, request)
        markOnline(context, peer.deviceId, address, answer.optString("name"), answer.optString("platform"), answer.optBoolean("busy"))
        return answer
    }

    private fun ask(context: Context, peer: TrustedPeer, address: String, request: JSONObject): JSONObject {
        if (!peer.usable) throw RingException(Ring.UNTRUSTED)
        val identity = IdentityStore.get(context).manager
        val answer = Ring.call(address, self(identity), peer.deviceId, peer.publicKeyBase64, request)
        if (!answer.optBoolean("ok")) throw RingException(answer.optString("error", Ring.PROTOCOL))
        return answer
    }

    private fun known(context: Context, peerId: String): Pair<TrustedPeer, String> {
        val peer = IdentityStore.get(context).manager.peer(peerId) ?: throw RingException(Ring.UNTRUSTED)
        val address = online[peerId]?.address ?: peer.lastHost
        if (address.isEmpty()) throw RingException(Ring.OFFLINE)
        return peer to address
    }

    /** Runs [block] off the main thread and gives its error code, or "" when it worked. */
    private fun run(onResult: (String) -> Unit, block: () -> Unit) {
        workers.execute {
            val code = try {
                block()
                ""
            } catch (error: RingException) {
                error.code
            } catch (error: Exception) {
                "FAILED"
            }
            main.post { onResult(code) }
        }
    }

    /** Sends a short text, link or clipboard content at once. Call off the main thread. */
    fun deliverText(context: Context, peerId: String, kind: String, body: String) {
        if (body.isEmpty() || body.toByteArray().size > Ring.MAX_TEXT_BYTES) throw RingException("FAILED")
        val (peer, address) = known(context, peerId)
        ask(context, peer, address, JSONObject().put("type", "text").put("kind", kind).put("body", body))
    }

    fun sendText(context: Context, peerId: String, kind: String, body: String, onResult: (String) -> Unit) =
        run(onResult) { deliverText(context.applicationContext, peerId, kind, body) }

    fun findDevice(context: Context, peerId: String, onResult: (String) -> Unit) = run(onResult) {
        val (peer, address) = known(context.applicationContext, peerId)
        ask(context.applicationContext, peer, address, JSONObject().put("type", "find"))
    }

    /** Tells the other device that this phone declined or stopped the transfer. */
    fun reportEnd(context: Context, peerId: String, code: String) = run({}) {
        val (peer, address) = known(context, peerId)
        ask(context, peer, address, JSONObject().put("type", "end").put("code", code))
    }

    /** Stores an address typed by the user after the device there has proved its key. */
    fun setAddress(context: Context, peerId: String, address: String, onResult: (String) -> Unit) = run(onResult) {
        val peer = IdentityStore.get(context).manager.peer(peerId) ?: throw RingException(Ring.UNTRUSTED)
        ping(context.applicationContext, peer, address.trim(), 0)
    }

    /** The pairing payload shown as a QR code, with the addresses where this phone answers. */
    fun pairingPayload(context: Context): String {
        val hosts = if (server == null) emptyList() else DiscoveryManager.localInterfaces().map { it.second }
        return IdentityStore.get(context).manager.createPairingPayload(hosts = hosts).toJson()
    }

    /**
     * Stores the device whose QR code was scanned and asks it to store this phone too.
     * The result has the device name, whether the other side confirmed, and an error code.
     */
    fun pair(context: Context, raw: String, onResult: (name: String, mutual: Boolean, error: String) -> Unit) {
        val app = context.applicationContext
        workers.execute {
            val identity = IdentityStore.get(app).manager
            val payload = runCatching { PairingPayload.fromJson(raw) }.getOrNull()
            val peer = runCatching { identity.verifyAndPair(payload!!) }.getOrNull()
            if (payload == null || peer == null) {
                main.post { onResult("", false, "PAIRING_INVALID") }
                return@execute
            }
            peersChanged()
            val request = JSONObject().put("type", "pair").put("payload", pairingPayload(app)).put("nonce", payload.nonce)
            val mutual = payload.hosts.any { host ->
                runCatching {
                    ask(app, peer, host, request)
                    runCatching { ping(app, peer, host, 0) }
                }.isSuccess
            }
            main.post { onResult(peer.displayName, mutual, "") }
        }
    }

    /** Finds the relay for a send to a paired device. Call off the main thread. */
    fun route(context: Context, peerId: String): PeerRoute {
        val (peer, address) = known(context, peerId)
        val answer = ping(context, peer, address, 0)
        if (answer.optBoolean("busy")) throw RingException("BUSY")
        val runtime = RuntimeStore(context)
        val relay = answer.optJSONObject("relay")
        val host = address.substringBefore(':')
        val port = relay?.optInt("port") ?: 0
        if (runtime.lanDirect && relay != null && probe(host, port)) {
            return PeerRoute(PeerRoute.RECEIVER, "$host:$port", relay.optString("password"))
        }
        if (runtime.routeMode == ROUTE_P2P_ONLY) throw RingException("RELAY_UNREACHABLE")
        return PeerRoute(PeerRoute.DEFAULT)
    }

    /** Hands the code of a waiting send to the device. Call off the main thread. */
    fun offer(context: Context, peerId: String, code: String, route: PeerRoute, count: Int, bytes: Long, label: String) {
        val (peer, address) = known(context, peerId)
        ask(
            context, peer, address,
            JSONObject().put("type", "offer").put("code", code).put("relay", route.name)
                .put("count", count).put("bytes", bytes).put("label", label.take(120)),
        )
    }

    private fun probe(host: String, port: Int): Boolean {
        if (port !in 1..65535) return false
        return try {
            Socket().use { it.connect(InetSocketAddress(host, port), PROBE_MS) }
            true
        } catch (error: IOException) {
            false
        }
    }

    private fun refuse(code: String) = JSONObject().put("ok", false).put("error", code)

    private fun handle(context: Context, caller: RingCaller, request: JSONObject): JSONObject {
        val identity = IdentityStore.get(context).manager
        val ok = JSONObject().put("ok", true)
        val type = request.optString("type")
        if (type == "pair") {
            val peer = runCatching {
                val payload = PairingPayload.fromJson(request.getString("payload"))
                val address = payload.hosts.firstOrNull { sameHost(it, caller.remoteIp) } ?: caller.remoteIp
                identity.acceptPairRequest(payload, request.getString("nonce"), caller.deviceId) to address
            }.getOrNull() ?: return refuse("FAILED")
            markOnline(context, peer.first.deviceId, peer.second, "", "", false)
            peersChanged()
            return ok.put("name", identity.displayName).put("platform", PLATFORM)
        }
        if (identity.visibility == VISIBILITY_HIDDEN) return refuse("HIDDEN")
        val peer = identity.peer(caller.deviceId) ?: return refuse("FAILED")
        // A call through a forwarded port comes from this phone, so it does not tell where the device is.
        val forwarded = peer.lastHost.isNotEmpty() && caller.remoteIp.startsWith("127.")
        val address = if (forwarded || sameHost(peer.lastHost, caller.remoteIp)) peer.lastHost else caller.remoteIp
        markOnline(context, peer.deviceId, address, "", "", false)
        return when (type) {
            "ping" -> {
                val port = request.optInt("probePort")
                ok.put("name", identity.displayName).put("platform", PLATFORM).put("busy", Transfers.session.running)
                    .put("reachable", port > 0 && RuntimeStore(context).lanDirect && probe(caller.remoteIp, port))
            }
            "offer" -> {
                val check = identity.evaluateIncomingOffer(peer.deviceId, caller.publicKey, request.optLong("bytes"), false)
                val error = when {
                    check.reason == "RATE_LIMITED" -> "RATE_LIMITED"
                    !check.allowed -> "BLOCKED"
                    else -> acceptOffer(context, peer, caller.remoteIp, request)
                }
                if (error.isEmpty()) ok else refuse(error)
            }
            "text" -> {
                val body = request.optString("body")
                val kind = request.optString("kind")
                if (body.isEmpty() || body.toByteArray().size > Ring.MAX_TEXT_BYTES || kind !in setOf("text", "url", "clipboard")) {
                    refuse("FAILED")
                } else {
                    receiveText(context, peer, kind, body)
                    ok
                }
            }
            "find" -> {
                startFinding(context, peer.displayName)
                ok
            }
            "end" -> {
                Transfers.endedByPeer(context, peer.deviceId, request.optString("code"))
                ok
            }
            else -> refuse("FAILED")
        }
    }

    private fun acceptOffer(context: Context, peer: TrustedPeer, remoteIp: String, request: JSONObject): String {
        val runtime = RuntimeStore(context)
        val route = when (request.optString("relay")) {
            PeerRoute.SENDER -> {
                val port = request.optInt("relayPort")
                if (!runtime.lanDirect || !probe(remoteIp, port)) return "RELAY_UNREACHABLE"
                PeerRoute(PeerRoute.SENDER, "$remoteIp:$port", request.optString("relayPassword"))
            }
            PeerRoute.DEFAULT -> {
                if (runtime.routeMode == ROUTE_P2P_ONLY) return "RELAY_UNREACHABLE"
                PeerRoute(PeerRoute.DEFAULT)
            }
            // This phone never hosts a relay.
            else -> return "RELAY_UNREACHABLE"
        }
        if (Transfers.session.running) return "BUSY"
        return if (Transfers.receive(context, request.optString("code"), peer, route)) "" else "FAILED"
    }

    /** Decides on the real offer of the session, not on what the other device announced before. */
    fun mayAutoReceive(context: Context, peerId: String, entries: List<Entry>): Boolean {
        val peer = IdentityStore.get(context).manager.peer(peerId) ?: return false
        if (!peer.usable || !peer.closeFriend || !peer.permissions.autoReceive || RuntimeStore(context).quietNow) return false
        val files = entries.filterNot { it.directory }
        val limit = peer.permissions.maxAutoBytes
        return files.none { SafetyPolicy.isDangerousFileName(it.path) } && (limit <= 0 || files.sumOf { it.size } <= limit)
    }

    private fun receiveText(context: Context, peer: TrustedPeer, kind: String, body: String) {
        val item = synchronized(this) {
            InboxItem(nextInboxId++, peer.displayName, kind, body, System.currentTimeMillis())
                .also { inbox = (listOf(it) + inbox).take(MAX_INBOX) }
        }
        if (kind == "clipboard" && peer.permissions.clipboardSync) main.post { copyText(context, body) }
        if (!foreground) Alerts.text(context, item)
    }

    fun copyText(context: Context, body: String) {
        val clip = ClipData.newPlainText("CrocCoc", body)
        // The text can be a password, so the system must not show a preview.
        clip.description.extras = PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE", true) }
        context.getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
    }

    @Synchronized
    fun removeText(id: Long) {
        inbox = inbox.filterNot { it.id == id }
    }

    @Synchronized
    fun clearInbox() {
        inbox = emptyList()
    }

    private var stopFindingLater = Runnable { stopFinding() }

    private fun startFinding(context: Context, name: String) = main.post {
        stopFinding()
        stopFindingLater = Runnable {
            stopFinding()
            Alerts.cancel(context, Alerts.FIND)
        }
        findingFrom = name
        val sound = MediaPlayer()
        player = runCatching {
            sound.apply {
                setAudioAttributes(
                    AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build(),
                )
                setDataSource(context, RingtoneManager.getActualDefaultRingtoneUri(context, RingtoneManager.TYPE_ALARM)
                    ?: RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE))
                isLooping = true
                prepare()
                start()
            }
        }.onFailure { sound.release() }.getOrNull()
        main.postDelayed(stopFindingLater, FIND_MS)
        if (!foreground) Alerts.finding(context, name)
    }

    /** Silences the "find my device" sound. Call on the main thread. */
    fun stopFinding() {
        main.removeCallbacks(stopFindingLater)
        player?.release()
        player = null
        findingFrom = ""
    }
}

fun peerErrorText(code: String): Int = when (code) {
    Ring.OFFLINE -> R.string.peer_offline
    Ring.UNTRUSTED -> R.string.peer_untrusted
    "BUSY" -> R.string.peer_busy
    "HIDDEN" -> R.string.peer_hidden
    "BLOCKED" -> R.string.peer_blocked
    "RATE_LIMITED" -> R.string.peer_rate_limited
    "RELAY_UNREACHABLE" -> R.string.peer_no_route
    "PAIRING_INVALID" -> R.string.pairing_invalid
    "CANCELLED" -> R.string.peer_declined
    "MOBILE_DATA" -> R.string.error_mobile_data
    else -> R.string.peer_failed
}
