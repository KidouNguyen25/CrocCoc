package io.github.croccoc.app

import org.json.JSONObject
import java.io.DataInputStream
import java.io.IOException
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.nio.ByteBuffer
import java.security.KeyFactory
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import java.util.concurrent.Executors
import java.util.concurrent.Semaphore
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import kotlin.concurrent.thread

class RingException(val code: String) : IOException(code)

/** The local device key. [sign] returns an ASN.1 DER signature. */
class RingSelf(val deviceId: String, val publicKey: String, val sign: (ByteArray) -> ByteArray)

/** What the identity store knows about a device that calls. */
class RingPeer(val publicKey: String, val allowed: Boolean)

/** A device that must be paired again counts as unknown, so it may only ask to pair. */
fun IdentityManager.ringPeer(id: String): RingPeer? =
    peer(id)?.takeIf { it.usable || it.blocked }?.let { RingPeer(it.publicKeyBase64, it.usable) }

/** The authenticated device behind a request. An unknown one may only ask to pair. */
data class RingCaller(val deviceId: String, val publicKey: String, val remoteIp: String, val known: Boolean)

/**
 * The small authenticated LAN channel between paired devices, the twin of
 * backend/ring on the desktop. It carries connection codes, quick texts and
 * "find my device" requests, never file data.
 */
object Ring {
    const val PORT = 47920
    const val MAX_TEXT_BYTES = 16_384
    const val OFFLINE = "PEER_OFFLINE"
    const val UNTRUSTED = "PEER_UNTRUSTED"
    const val PROTOCOL = "PEER_PROTOCOL"

    private const val MAX_FRAME = 65_536
    private const val DIAL_MS = 3_000
    private const val HANDSHAKE_MS = 5_000L
    private const val EXCHANGE_MS = 15_000L
    private const val DOMAIN = "croccoc.ring.v1"
    private const val KEY_INFO = "croccoc.ring.v1 keys"
    private val IPV4 = Regex("^(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})\\.(\\d{1,3})$")

    fun isLocal(address: InetAddress): Boolean =
        address is Inet4Address && (address.isLoopbackAddress || address.isSiteLocalAddress || address.isLinkLocalAddress)

    /** Reads an "IPv4" or "IPv4:port" address on the local network. */
    fun address(raw: String): InetSocketAddress? {
        val value = raw.trim()
        val host = value.substringBefore(':')
        val port = if (':' in value) value.substringAfter(':').toIntOrNull() ?: return null else PORT
        val parts = IPV4.matchEntire(host)?.groupValues?.drop(1)?.map { it.toInt() } ?: return null
        if (parts.any { it > 255 } || port !in 1..65535) return null
        val address = InetAddress.getByAddress(ByteArray(4) { parts[it].toByte() })
        return if (isLocal(address)) InetSocketAddress(address, port) else null
    }

    /**
     * Sends one request and returns the answer. It counts only when the device
     * at [address] holds [peerKey].
     */
    fun call(address: String, self: RingSelf, peerId: String, peerKey: String, request: JSONObject): JSONObject {
        val target = address(address) ?: throw RingException(OFFLINE)
        Socket().use { socket ->
            try {
                socket.connect(target, DIAL_MS)
            } catch (error: IOException) {
                throw RingException(OFFLINE)
            }
            try {
                val link = Link(socket, HANDSHAKE_MS)
                val ephemeral = newKey()
                val first = hello(ephemeral)
                // Something else can own the address now. Without an answer the device is not there.
                val second = try {
                    link.write(first)
                    link.read()
                } catch (error: IOException) {
                    throw RingException(OFFLINE)
                }
                link.secure(ephemeral, second, first, second, initiator = true)
                link.send(proof("initiator", link.transcript, self, self.deviceId, peerId).put("to", peerId))
                // A device that does not trust this one closes the connection here.
                val answer = try {
                    link.receive()
                } catch (error: IOException) {
                    throw RingException(UNTRUSTED)
                }
                if (answer.optString("id") != peerId || answer.optString("pk") != peerKey ||
                    !validProof("responder", link.transcript, answer, self.deviceId, peerId)
                ) {
                    throw RingException(UNTRUSTED)
                }
                link.extend(EXCHANGE_MS)
                link.send(request)
                return link.receive()
            } catch (error: RingException) {
                throw error
            } catch (error: Exception) {
                throw RingException(PROTOCOL)
            }
        }
    }

    /** Answers one connection. Any violation just closes the socket. */
    fun serve(
        socket: Socket,
        self: RingSelf,
        lookup: (String) -> RingPeer?,
        handle: (RingCaller, JSONObject) -> JSONObject,
    ) {
        val link = Link(socket, HANDSHAKE_MS)
        val first = link.read()
        val ephemeral = newKey()
        val second = hello(ephemeral)
        link.secure(ephemeral, first, first, second, initiator = false)
        link.write(second)
        val proof = link.receive()
        val callerId = proof.getString("id")
        val callerKey = proof.getString("pk")
        if (proof.getString("to") != self.deviceId ||
            !validProof("initiator", link.transcript, proof, callerId, self.deviceId)
        ) {
            return
        }
        val known = lookup(callerId)
        if (known != null && (!known.allowed || known.publicKey != callerKey)) return
        link.send(proof("responder", link.transcript, self, callerId, self.deviceId))
        link.extend(EXCHANGE_MS)
        val request = link.receive()
        if (known == null && request.optString("type") != "pair") return
        link.send(handle(RingCaller(callerId, callerKey, socket.inetAddress.hostAddress.orEmpty(), known != null), request))
    }

    private fun newKey(): KeyPair =
        KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()

    private fun hello(key: KeyPair): ByteArray =
        JSONObject().put("v", 1).put("e", Base64.getEncoder().encodeToString(key.public.encoded)).toString().toByteArray()

    private fun proofBytes(role: String, transcript: ByteArray, initiatorId: String, responderId: String): ByteArray {
        val hex = transcript.joinToString("") { "%02x".format(it) }
        return "$DOMAIN|$role|$hex|$initiatorId|$responderId".toByteArray()
    }

    private fun proof(role: String, transcript: ByteArray, self: RingSelf, initiatorId: String, responderId: String): JSONObject =
        JSONObject().put("id", self.deviceId).put("pk", self.publicKey)
            .put("sig", Base64.getEncoder().encodeToString(self.sign(proofBytes(role, transcript, initiatorId, responderId))))

    private fun validProof(role: String, transcript: ByteArray, proof: JSONObject, initiatorId: String, responderId: String): Boolean =
        runCatching {
            val key = Base64.getDecoder().decode(proof.getString("pk"))
            IdentityCodec.deriveDeviceId(key) == proof.getString("id") && IdentityCodec.verifyEcdsa(
                key,
                proofBytes(role, transcript, initiatorId, responderId),
                Base64.getDecoder().decode(proof.getString("sig")),
            )
        }.getOrDefault(false)

    private fun hmac(key: ByteArray, vararg data: ByteArray): ByteArray = Mac.getInstance("HmacSHA256").run {
        init(SecretKeySpec(key, "HmacSHA256"))
        data.forEach { update(it) }
        doFinal()
    }

    /**
     * Framing and encryption of one connection. Nonces are counters and each
     * direction has its own key, so frames cannot be replayed or reordered.
     */
    private class Link(private val socket: Socket, budgetMs: Long) {
        private val input = DataInputStream(socket.getInputStream())
        private var deadline = System.nanoTime() + budgetMs * 1_000_000
        private lateinit var outKey: SecretKeySpec
        private lateinit var inKey: SecretKeySpec
        private var sent = 0L
        private var received = 0L
        lateinit var transcript: ByteArray
            private set

        fun extend(budgetMs: Long) {
            deadline = System.nanoTime() + budgetMs * 1_000_000
        }

        /** A slow sender cannot stretch the exchange past the deadline. */
        private fun readFully(size: Int): ByteArray {
            val buffer = ByteArray(size)
            var offset = 0
            while (offset < size) {
                val left = (deadline - System.nanoTime()) / 1_000_000
                if (left <= 0) throw RingException(PROTOCOL)
                socket.soTimeout = left.toInt().coerceAtLeast(1)
                val count = input.read(buffer, offset, size - offset)
                if (count < 0) throw RingException(PROTOCOL)
                offset += count
            }
            return buffer
        }

        fun read(): ByteArray {
            val size = ByteBuffer.wrap(readFully(4)).int
            if (size !in 1..MAX_FRAME) throw RingException(PROTOCOL)
            return readFully(size)
        }

        fun write(body: ByteArray) {
            if (body.isEmpty() || body.size > MAX_FRAME) throw RingException(PROTOCOL)
            socket.getOutputStream().apply {
                write(ByteBuffer.allocate(4 + body.size).putInt(body.size).put(body).array())
                flush()
            }
        }

        fun secure(own: KeyPair, remote: ByteArray, first: ByteArray, second: ByteArray, initiator: Boolean) {
            val frame = JSONObject(String(remote))
            if (frame.getInt("v") != 1) throw RingException(PROTOCOL)
            val remoteKey = KeyFactory.getInstance("EC")
                .generatePublic(X509EncodedKeySpec(Base64.getDecoder().decode(frame.getString("e")))) as ECPublicKey
            if (remoteKey.params.order != (own.public as ECPublicKey).params.order) throw RingException(PROTOCOL)
            val secret = KeyAgreement.getInstance("ECDH").run {
                init(own.private)
                doPhase(remoteKey, true)
                generateSecret()
            }
            transcript = MessageDigest.getInstance("SHA-256").run {
                update(first)
                digest(second)
            }
            // HKDF-SHA256 with the transcript as salt.
            val prk = hmac(transcript, secret)
            val toResponder = hmac(prk, KEY_INFO.toByteArray(), byteArrayOf(1))
            val toInitiator = hmac(prk, toResponder, KEY_INFO.toByteArray(), byteArrayOf(2))
            outKey = SecretKeySpec(if (initiator) toResponder else toInitiator, "AES")
            inKey = SecretKeySpec(if (initiator) toInitiator else toResponder, "AES")
        }

        private fun cipher(mode: Int, key: SecretKeySpec, counter: Long): Cipher {
            val nonce = ByteBuffer.allocate(12).putInt(0).putLong(counter).array()
            return Cipher.getInstance("AES/GCM/NoPadding").apply { init(mode, key, GCMParameterSpec(128, nonce)) }
        }

        fun send(value: JSONObject) =
            write(cipher(Cipher.ENCRYPT_MODE, outKey, sent++).doFinal(value.toString().toByteArray()))

        fun receive(): JSONObject {
            val sealed = read()
            return JSONObject(String(cipher(Cipher.DECRYPT_MODE, inKey, received++).doFinal(sealed)))
        }
    }
}

/** Listens for paired devices on the local network. */
class RingServer(
    port: Int,
    private val self: () -> RingSelf,
    private val lookup: (String) -> RingPeer?,
    private val handle: (RingCaller, JSONObject) -> JSONObject,
) {
    private val listener = ServerSocket().apply {
        reuseAddress = true
        bind(InetSocketAddress(port))
    }
    private val workers = Executors.newCachedThreadPool()
    private val slots = Semaphore(8)
    private val recent = mutableMapOf<String, MutableList<Long>>()

    val port: Int get() = listener.localPort

    init {
        thread(name = "croccoc-ring-accept", isDaemon = true) {
            while (!listener.isClosed) {
                val socket = try {
                    listener.accept()
                } catch (error: IOException) {
                    if (!listener.isClosed) Thread.sleep(50)
                    continue
                }
                if (!Ring.isLocal(socket.inetAddress) || !allow(socket.inetAddress.hostAddress.orEmpty()) || !slots.tryAcquire()) {
                    runCatching { socket.close() }
                    continue
                }
                workers.execute {
                    try {
                        socket.use { Ring.serve(it, self(), lookup, handle) }
                    } catch (error: Exception) {
                        // The caller broke the protocol or left; there is nobody to answer.
                    } finally {
                        slots.release()
                    }
                }
            }
        }
    }

    /** At most 30 connections a minute from one address. Runs on the accept thread only. */
    private fun allow(ip: String): Boolean {
        val now = System.nanoTime()
        recent.values.forEach { times -> times.removeAll { now - it > 60_000_000_000L } }
        recent.entries.removeAll { it.value.isEmpty() }
        val times = recent.getOrPut(ip) { mutableListOf() }
        if (times.size >= 30) return false
        times += now
        return true
    }

    fun close() {
        runCatching { listener.close() }
        workers.shutdownNow()
    }
}
