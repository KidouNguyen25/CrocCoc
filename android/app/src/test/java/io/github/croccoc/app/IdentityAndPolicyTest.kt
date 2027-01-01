package io.github.croccoc.app

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec

internal class FakeEcSigner : DeviceSigner {
    private var pair = generate()
    private fun generate() = KeyPairGenerator.getInstance("EC").run {
        initialize(ECGenParameterSpec("secp256r1"))
        generateKeyPair()
    }
    override fun publicKeyBytes(): ByteArray = pair.public.encoded
    override fun sign(data: ByteArray): ByteArray = Signature.getInstance("SHA256withECDSA").run {
        initSign(pair.private)
        update(data)
        sign()
    }
    override fun rotate(): ByteArray {
        pair = generate()
        return publicKeyBytes()
    }
}

class IdentityAndPolicyTest {
    @Test
    fun pairingReplayExpiryAndIdentityRotationWork() {
        var now = 1_700_000_000_000L
        val alice = IdentityManager(FakeEcSigner(), clockMs = { now }, spamMaxPerPeer = 10)
        val bob = IdentityManager(FakeEcSigner(), clockMs = { now }, spamMaxPerPeer = 10)

        val payload = bob.createPairingPayload(60_000L)
        val peer = alice.verifyAndPair(payload)
        assertFalse(peer.closeFriend)
        assertFalse(peer.permissions.autoReceive)

        assertTrue(runCatching { alice.verifyAndPair(payload) }.isFailure)

        val expired = bob.createPairingPayload(10_000L)
        now += 15_000L
        assertTrue(runCatching { alice.verifyAndPair(expired) }.isFailure)

        alice.setPeerTrust(peer.deviceId, true, PeerPermissions(autoReceive = true, maxAutoBytes = 1024L))
        val ok = alice.evaluateIncomingOffer(peer.deviceId, peer.publicKeyBase64, 512L, false)
        assertTrue(ok.allowed && ok.autoReceive)
        val big = alice.evaluateIncomingOffer(peer.deviceId, peer.publicKeyBase64, 4096L, false)
        assertTrue(big.allowed && !big.autoReceive)

        alice.rotateIdentity()
        assertTrue(alice.listPeers().single().requiresRevalidation)
        assertFalse(alice.listPeers().single().permissions.autoReceive)
    }

    @Test
    fun exportImportStripsPrivateKeysAndForcesRevalidation() {
        val src = IdentityManager(FakeEcSigner())
        val friend = IdentityManager(FakeEcSigner())
        val paired = src.verifyAndPair(friend.createPairingPayload())
        src.setPeerTrust(paired.deviceId, true, PeerPermissions(autoReceive = true, clipboardSync = true))

        val exported = src.exportBundleJson()
        assertFalse(exported.lowercase().contains("private"))
        assertFalse(exported.lowercase().contains("seed"))

        val dst = IdentityManager(FakeEcSigner())
        assertEquals(1, dst.importBundleJson(exported))
        val restored = dst.listPeers().single()
        assertTrue(restored.requiresRevalidation)
        assertFalse(restored.permissions.autoReceive)

        val smuggled = JSONObject(exported).put("privateKey", "leak").toString()
        assertTrue(runCatching { dst.importBundleJson(smuggled) }.isFailure)
    }

    @Test
    fun safetyPolicyPinAndConcurrencyCaps() {
        assertTrue(SafetyPolicy.isDangerousFileName("doc.pdf.exe"))
        assertTrue(SafetyPolicy.isDangerousFileName("app.apk"))
        assertFalse(SafetyPolicy.isDangerousFileName("photo.png"))

        assertEquals(1, SafetyPolicy.effectiveConcurrency(6, POWER_BATTERY_SAVER, false))
        assertEquals(2, SafetyPolicy.effectiveConcurrency(6, POWER_BALANCED, true))

        val hash = SafetyPolicy.hashPin("1234", "abcd")
        assertTrue(SafetyPolicy.verifyPin("1234", "abcd", hash))
        assertFalse(SafetyPolicy.verifyPin("9999", "abcd", hash))
    }
}
