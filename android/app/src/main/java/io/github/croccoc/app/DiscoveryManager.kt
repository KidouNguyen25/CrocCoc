package io.github.croccoc.app

import android.content.Context
import android.net.wifi.WifiManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.io.ByteArrayOutputStream
import java.net.DatagramPacket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.MulticastSocket
import java.net.NetworkInterface
import java.util.Locale
import kotlin.concurrent.thread

/**
 * Opt-in LAN discovery speaking the same `_croccoc._udp.local.` PTR record as
 * the desktop Go discovery package. Never advertises codes, filenames or paths.
 */
object DiscoveryManager {
    private const val GROUP = "224.0.0.251"
    private const val PORT = 5353
    private const val SERVICE = "_croccoc._udp.local."
    private val ID_HEX = Regex("^[0-9a-f]{16}$")

    var enabled by mutableStateOf(false)
        private set
    var localLabel by mutableStateOf("")
        private set

    private class Sighting(val ip: String, val expiresAt: Long)

    private var seen = mapOf<String, Sighting>()

    @Volatile
    private var running = false

    /** Counts the starts, so a thread that outlives a stop ends instead of running twice. */
    @Volatile
    private var turn = 0

    /** Mobile data, VPN and dummy interfaces never lead to a device next to this one. */
    private val notLocal = Regex("^(rmnet|ccmni|pdp|tun|ppp|dummy|ipsec|clat).*")

    /** The local network interfaces with their private IPv4 address. */
    fun localInterfaces(): List<Pair<NetworkInterface, String>> = runCatching {
        NetworkInterface.getNetworkInterfaces().toList()
            .filter { it.isUp && !it.isLoopback && !notLocal.matches(it.name) }
            .flatMap { nic ->
                nic.inetAddresses.toList().filter { it is Inet4Address && it.isSiteLocalAddress }
                    .map { nic to it.hostAddress.orEmpty() }
            }
    }.getOrDefault(emptyList())

    /** The ids seen in the last 30 s and the address each came from. */
    @Synchronized
    fun sightings(): Map<String, String> {
        val now = System.currentTimeMillis()
        return seen.filterValues { it.expiresAt > now }.mapValues { it.value.ip }
    }

    @Synchronized
    private fun remember(ids: List<String>, ip: String, now: Long) {
        seen = seen.filterValues { it.expiresAt > now } + ids.associateWith { Sighting(ip, now + 30_000L) }
    }

    private fun writeName(out: ByteArrayOutputStream, name: String) {
        name.trimEnd('.').split('.').forEach { part ->
            val bytes = part.toByteArray(Charsets.US_ASCII)
            out.write(bytes.size)
            out.write(bytes)
        }
        out.write(0)
    }

    private fun buildAdvertisement(id: String): ByteArray {
        val ptrName = "$id.$SERVICE"
        val ptrBuf = ByteArrayOutputStream().apply { writeName(this, ptrName) }.toByteArray()
        return ByteArrayOutputStream().apply {
            // Header: ID=0, Flags=0x8400 (Response+Authoritative), QD=0, AN=1, NS=0, AR=0
            write(byteArrayOf(0, 0, 0x84.toByte(), 0, 0, 0, 0, 1, 0, 0, 0, 0))
            writeName(this, SERVICE)
            write(byteArrayOf(0, 12, 0, 1)) // PTR, IN
            write(byteArrayOf(0, 0, 0, 30)) // TTL 30s
            write(byteArrayOf((ptrBuf.size shr 8).toByte(), ptrBuf.size.toByte()))
            write(ptrBuf)
        }.toByteArray()
    }

    private fun parsePeerIds(data: ByteArray, length: Int): List<String> {
        if (length < 12 || length > 2048) return emptyList()
        val text = String(data, 0, length, Charsets.ISO_8859_1).lowercase(Locale.ROOT)
        return Regex("([0-9a-f]{16})\\._croccoc").findAll(text).map { it.groupValues[1] }.filter { ID_HEX.matches(it) }.toList()
    }

    /** Announces the current id from [presence] and listens for others. */
    @Synchronized
    fun start(context: Context, presence: () -> String) {
        if (running) return
        val wm = context.applicationContext.getSystemService(WifiManager::class.java)
        running = true
        enabled = true
        seen = emptyMap()

        val mine = ++turn
        thread(name = "croccoc-lan", isDaemon = true) {
            val lock = wm?.createMulticastLock("croccoc:lan")?.apply { setReferenceCounted(false) }
            runCatching {
                lock?.acquire()
                MulticastSocket(PORT).use { listen(it, mine, presence) }
            }
            runCatching { lock?.release() }
            synchronized(this) { if (turn == mine) stop() }
        }
    }

    private fun listen(sock: MulticastSocket, mine: Int, presence: () -> String) {
        sock.timeToLive = 255
        sock.soTimeout = 2000
        val group = InetAddress.getByName(GROUP)
        val recvBuf = ByteArray(2048)
        var lastAnnounce = 0L
        while (running && turn == mine) {
            val now = System.currentTimeMillis()
            val ownId = presence()
            if (now - lastAnnounce >= 10_000L) {
                localLabel = IdentityCodec.formatLabel(ownId)
                val adv = buildAdvertisement(ownId)
                localInterfaces().map { it.first }.distinctBy { it.name }.forEach { nic ->
                    // The network can change while discovery is on. Joining twice fails and changes nothing.
                    runCatching { sock.joinGroup(InetSocketAddress(group, PORT), nic) }
                    runCatching {
                        sock.networkInterface = nic
                        sock.send(DatagramPacket(adv, adv.size, group, PORT))
                    }
                }
                lastAnnounce = now
            }
            runCatching {
                val packet = DatagramPacket(recvBuf, recvBuf.size)
                sock.receive(packet)
                val ids = parsePeerIds(packet.data, packet.length).filter { it != ownId }
                val ip = packet.address
                if (ids.isNotEmpty() && Ring.isLocal(ip)) remember(ids, ip.hostAddress.orEmpty(), now)
            }
        }
    }

    @Synchronized
    fun stop() {
        running = false
        enabled = false
    }
}
