package io.github.croccoc.app

import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.time.LocalTime
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread

internal fun testIdentity(name: String, clockMs: () -> Long = System::currentTimeMillis) =
    IdentityManager(FakeEcSigner(), clockMs = clockMs).also { it.updateDisplayName(name) }

class RingProtocolTest {
    private val pc = testIdentity("PC")
    private val phone = testIdentity("Phone")
    private val handled = AtomicInteger()
    private var server: RingServer? = null

    private fun self(identity: IdentityManager) = RingSelf(identity.deviceId, identity.publicKey, identity::sign)

    private fun listen(identity: IdentityManager, handle: (RingCaller, JSONObject) -> JSONObject): String {
        server = RingServer(0, { self(identity) }, identity::ringPeer) { caller, request ->
            handled.incrementAndGet()
            handle(caller, request)
        }
        return "127.0.0.1:${server!!.port}"
    }

    private fun failure(block: () -> Unit): String = (runCatching(block).exceptionOrNull() as? RingException)?.code.orEmpty()

    @After
    fun stop() {
        server?.close()
    }

    @Test
    fun pairedDevicesExchangeRequests() {
        pc.verifyAndPair(phone.createPairingPayload())
        phone.verifyAndPair(pc.createPairingPayload())
        val address = listen(phone) { caller, request ->
            JSONObject().put("ok", true).put("known", caller.known).put("echo", request.getString("body"))
        }
        val body = "Xin chào ".repeat(1500)
        val answer = Ring.call(address, self(pc), phone.deviceId, phone.publicKey, JSONObject().put("type", "text").put("body", body))
        assertTrue(answer.getBoolean("ok") && answer.getBoolean("known"))
        assertEquals(body, answer.getString("echo"))
    }

    @Test
    fun strangersAndBlockedDevicesGetNoAnswer() {
        val address = listen(phone) { _, _ -> JSONObject().put("ok", true) }
        val ping = JSONObject().put("type", "ping")
        // The request of an unknown device never reaches the handler.
        assertEquals(Ring.PROTOCOL, failure { Ring.call(address, self(pc), phone.deviceId, phone.publicKey, ping) })
        phone.verifyAndPair(pc.createPairingPayload())
        phone.setPeerBlocked(pc.deviceId, true)
        assertEquals(Ring.UNTRUSTED, failure { Ring.call(address, self(pc), phone.deviceId, phone.publicKey, ping) })
        assertEquals(0, handled.get())
    }

    @Test
    fun aDeviceThatMustBePairedAgainMayOnlyAskToPair() {
        phone.verifyAndPair(pc.createPairingPayload())
        // A new identity makes every known device pair again.
        phone.rotateIdentity()
        val address = listen(phone) { caller, _ -> JSONObject().put("ok", true).put("known", caller.known) }
        assertEquals(Ring.PROTOCOL, failure { Ring.call(address, self(pc), phone.deviceId, phone.publicKey, JSONObject().put("type", "ping")) })
        assertEquals(0, handled.get())
        val answer = Ring.call(address, self(pc), phone.deviceId, phone.publicKey, JSONObject().put("type", "pair"))
        assertTrue(answer.getBoolean("ok") && !answer.getBoolean("known"))
    }

    @Test
    fun anImpostorAtTheAddressIsRefused() {
        val other = testIdentity("Other")
        phone.verifyAndPair(pc.createPairingPayload())
        val address = listen(phone) { _, _ -> JSONObject().put("ok", true) }
        assertEquals(Ring.UNTRUSTED, failure { Ring.call(address, self(pc), other.deviceId, other.publicKey, JSONObject().put("type", "ping")) })
        assertEquals(0, handled.get())
    }

    @Test
    fun aChangedFrameEndsTheConnection() {
        phone.verifyAndPair(pc.createPairingPayload())
        val target = listen(phone) { _, _ -> JSONObject().put("ok", true) }.substringAfter(':').toInt()
        ServerSocket(0, 1, InetAddress.getByName("127.0.0.1")).use { middle ->
            thread(isDaemon = true) {
                middle.accept().use { caller ->
                    Socket("127.0.0.1", target).use { real ->
                        thread(isDaemon = true) { runCatching { real.getInputStream().copyTo(caller.getOutputStream()) } }
                        val buffer = ByteArray(65_536)
                        var chunks = 0
                        while (true) {
                            val count = caller.getInputStream().read(buffer)
                            if (count < 0) break
                            // The first chunk is the open hello; everything after it is sealed.
                            if (chunks++ > 0) buffer[count - 1] = (buffer[count - 1] + 1).toByte()
                            real.getOutputStream().write(buffer, 0, count)
                        }
                    }
                }
            }
            val code = failure {
                Ring.call("127.0.0.1:${middle.localPort}", self(pc), phone.deviceId, phone.publicKey, JSONObject().put("type", "ping"))
            }
            assertEquals(Ring.UNTRUSTED, code)
            assertEquals(0, handled.get())
        }
    }

    @Test
    fun scanningOneCodePairsBothDevices() {
        val address = listen(phone) { caller, request ->
            val peer = phone.acceptPairRequest(PairingPayload.fromJson(request.getString("payload")), request.getString("nonce"), caller.deviceId)
            JSONObject().put("ok", true).put("name", peer.displayName)
        }
        val shown = phone.createPairingPayload(hosts = listOf(address))
        val scanned = PairingPayload.fromJson(shown.toJson())
        pc.verifyAndPair(scanned)
        fun request() = JSONObject().put("type", "pair").put("payload", pc.createPairingPayload().toJson()).put("nonce", scanned.nonce)
        assertTrue(Ring.call(scanned.hosts.single(), self(pc), phone.deviceId, phone.publicKey, request()).getBoolean("ok"))
        assertTrue(phone.peer(pc.deviceId)!!.usable)
        assertTrue(pc.peer(phone.deviceId)!!.usable)

        // Nobody can pair with a code that was never shown, or was used already.
        val thief = testIdentity("Thief")
        assertTrue(runCatching { phone.acceptPairRequest(thief.createPairingPayload(), "00".repeat(16), thief.deviceId) }.isFailure)
        assertTrue(runCatching { phone.acceptPairRequest(thief.createPairingPayload(), scanned.nonce, thief.deviceId) }.isFailure)
        assertNull(phone.peer(thief.deviceId))
    }

    @Test
    fun aPairingCodeOfTheDesktopAppIsAccepted() {
        // Made by backend/identity on Windows.
        val raw = """{"version":1,"deviceID":"852658c116b1789c","displayName":"Máy bàn của Đức","publicKey":"MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEDA1B8vTePetan9HGsiGhTweTxgbRM22Ahx5F+ZaqjzYhEJBgJwlQ7fIlJE3/hWlYWV5L0Cigzat2XUtBr/KAZg==","nonce":"f1e6ca87b095ffdc2bb2da68ac63e06b","issuedAtMs":1798793889049,"expiresAtMs":1798794009049,"signature":"MEUCIDO4VuL/IFCERlXCcAsGpQL5K3lsxaqNF4c9NkuC9UQvAiEA8w1hHqpX4YAeWRWqdfjxNMSzlzV/ReJfqDUj0uD1+8c=","hosts":["192.168.1.20"]}"""
        val payload = PairingPayload.fromJson(raw)
        val mine = testIdentity("Mine") { payload.issuedAtMs + 1_000 }
        assertEquals("Máy bàn của Đức", mine.verifyAndPair(payload).displayName)
        assertEquals(listOf("192.168.1.20"), payload.hosts)
    }

    @Test
    fun offlineAndPublicAddressesAreRefused() {
        val port = ServerSocket(0).use { it.localPort }
        val ping = JSONObject().put("type", "ping")
        assertEquals(Ring.OFFLINE, failure { Ring.call("127.0.0.1:$port", self(pc), phone.deviceId, phone.publicKey, ping) })
        // The address belongs to something else now.
        ServerSocket(0, 1, InetAddress.getByName("127.0.0.1")).use { stranger ->
            thread(isDaemon = true) { stranger.accept().close() }
            assertEquals(Ring.OFFLINE, failure { Ring.call("127.0.0.1:${stranger.localPort}", self(pc), phone.deviceId, phone.publicKey, ping) })
        }
        assertNull(Ring.address("8.8.8.8"))
        assertNull(Ring.address("example.com"))
        assertNull(Ring.address("192.168.1.300"))
        assertNull(Ring.address("192.168.1.3:99999"))
        assertEquals(Ring.PORT, Ring.address("192.168.1.3")!!.port)
        assertEquals(9000, Ring.address(" 10.0.2.2:9000 ")!!.port)
    }

    @Test
    fun presenceIdMatchesTheDesktopAndChangesEveryHour() {
        // SHA-256 of "croccoc.presence.v1|KEY|494444", the text that backend/identity hashes.
        val at = 494_444L * 3_600_000
        assertEquals("33a63fd3bb865bd7", IdentityCodec.presenceId("KEY", at))
        assertEquals("33a63fd3bb865bd7", IdentityCodec.presenceId("KEY", at + 3_599_999))
        assertFalse(IdentityCodec.presenceId("KEY", at + 3_600_000) == "33a63fd3bb865bd7")

        var now = at
        val mine = testIdentity("Mine") { now }
        mine.verifyAndPair(testIdentity("Other") { now }.createPairingPayload())
        val other = mine.listPeers().single()
        val seen = IdentityCodec.presenceId(other.publicKeyBase64, now)
        now += 3_600_000
        assertEquals(other.deviceId, mine.peerByPresence(seen)?.deviceId)
        now += 2 * 3_600_000
        assertNull(mine.peerByPresence(seen))
    }

    @Test
    fun quietHoursMayCrossMidnight() {
        fun quiet(from: String, to: String, now: String) = SafetyPolicy.inQuietHours(from, to, LocalTime.parse(now))
        assertTrue(quiet("22:00", "07:00", "23:30"))
        assertTrue(quiet("22:00", "07:00", "06:59"))
        assertFalse(quiet("22:00", "07:00", "07:00"))
        assertFalse(quiet("22:00", "07:00", "12:00"))
        assertTrue(quiet("12:00", "13:30", "12:00"))
        assertFalse(quiet("12:00", "13:30", "13:30"))
        assertFalse(quiet("12:00", "12:00", "12:00"))
        assertFalse(quiet("bad", "07:00", "01:00"))
    }
}
