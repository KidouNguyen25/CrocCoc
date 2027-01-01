package io.github.croccoc.app

import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import org.json.JSONArray
import org.json.JSONObject
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.security.spec.X509EncodedKeySpec
import java.util.Locale

const val VISIBILITY_EVERYONE = "everyone"
const val VISIBILITY_TRUSTED = "trusted"
const val VISIBILITY_HIDDEN = "hidden"

data class PeerPermissions(
    val autoReceive: Boolean = false,
    val clipboardSync: Boolean = false,
    val maxAutoBytes: Long = 0L,
)

data class TrustedPeer(
    val deviceId: String,
    val displayName: String,
    val label: String,
    val publicKeyBase64: String,
    val closeFriend: Boolean = false,
    val permissions: PeerPermissions = PeerPermissions(),
    val blocked: Boolean = false,
    val requiresRevalidation: Boolean = false,
    val identityChanged: Boolean = false,
    val pairedAtMs: Long = 0L,
    val lastSeenAtMs: Long = 0L,
    val platform: String = "",
    val lastHost: String = "",
) {
    val usable get() = !blocked && !requiresRevalidation && !identityChanged
}

data class OfferCheck(val allowed: Boolean, val autoReceive: Boolean, val reason: String = "")

data class PairingPayload(
    val version: Int,
    val deviceId: String,
    val displayName: String,
    val publicKeyBase64: String,
    val nonce: String,
    val issuedAtMs: Long,
    val expiresAtMs: Long,
    val signatureBase64: String,
    /** Addresses where the ring of this device answers. A hint, so not signed. */
    val hosts: List<String> = emptyList(),
) {
    fun toJson(): String = JSONObject()
        .put("version", version)
        .put("deviceID", deviceId)
        .put("displayName", displayName)
        .put("publicKey", publicKeyBase64)
        .put("nonce", nonce)
        .put("issuedAtMs", issuedAtMs)
        .put("expiresAtMs", expiresAtMs)
        .put("signature", signatureBase64)
        .apply { if (hosts.isNotEmpty()) put("hosts", JSONArray(hosts)) }
        // Escaped slashes are optional in JSON and only make the QR code denser.
        .toString().replace("\\/", "/")

    companion object {
        fun fromJson(raw: String): PairingPayload {
            require(raw.length <= 8192) { "payload too large" }
            val o = JSONObject(raw)
            val hosts = o.optJSONArray("hosts") ?: JSONArray()
            return PairingPayload(
                version = o.getInt("version"),
                deviceId = o.getString("deviceID"),
                displayName = o.getString("displayName"),
                publicKeyBase64 = o.getString("publicKey"),
                nonce = o.getString("nonce"),
                issuedAtMs = o.getLong("issuedAtMs"),
                expiresAtMs = o.getLong("expiresAtMs"),
                signatureBase64 = o.getString("signature"),
                hosts = List(minOf(hosts.length(), 4)) { hosts.optString(it) },
            )
        }
    }
}

/** Pure-JVM signing abstraction so unit tests do not require AndroidKeyStore. */
interface DeviceSigner {
    fun publicKeyBytes(): ByteArray
    fun sign(data: ByteArray): ByteArray
    fun rotate(): ByteArray
}

object IdentityCodec {
    private const val DOMAIN = "croccoc.pair.v1"
    const val PRESENCE_EPOCH_MS = 3_600_000L

    fun deriveDeviceId(pubBytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(pubBytes).take(8).joinToString("") { "%02x".format(it) }

    /** The id a device announces on the LAN. It changes every hour; only paired devices can match it. */
    fun presenceId(publicKeyBase64: String, atMs: Long): String =
        deriveDeviceId("croccoc.presence.v1|$publicKeyBase64|${Math.floorDiv(atMs, PRESENCE_EPOCH_MS)}".toByteArray())

    fun formatLabel(deviceId: String): String {
        if (deviceId.length != 16) return "CrocCoc"
        val upper = deviceId.uppercase(Locale.ROOT)
        return "CrocCoc-${upper.substring(0, 8)}-${upper.substring(8)}"
    }

    fun sanitizeName(raw: String): String {
        val clean = raw.trim()
        require(clean.isNotEmpty() && clean.length <= 48 && clean.none { it.code < 0x20 || it == '|' }) {
            "invalid display name"
        }
        return clean
    }

    fun canonicalBytes(
        deviceId: String,
        pubBase64: String,
        nonce: String,
        issuedAtMs: Long,
        expiresAtMs: Long,
        displayName: String,
    ): ByteArray = "$DOMAIN|$deviceId|$pubBase64|$nonce|$issuedAtMs|$expiresAtMs|$displayName".toByteArray(Charsets.UTF_8)

    fun verifyEcdsa(pubBytes: ByteArray, data: ByteArray, sigBytes: ByteArray): Boolean = runCatching {
        val key = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(pubBytes))
        Signature.getInstance("SHA256withECDSA").run {
            initVerify(key)
            update(data)
            verify(sigBytes)
        }
    }.getOrDefault(false)
}

/** Pure-JVM trust manager backing IdentityStore and unit tests. */
class IdentityManager(
    private val signer: DeviceSigner,
    private val clockMs: () -> Long = System::currentTimeMillis,
    private val spamMaxPerPeer: Int = 12,
    private val spamWindowMs: Long = 60_000L,
    private val encodeB64: (ByteArray) -> String = { java.util.Base64.getEncoder().encodeToString(it) },
    private val decodeB64: (String) -> ByteArray = { java.util.Base64.getDecoder().decode(it) },
    private val onPersist: (String) -> Unit = {},
    val defaultName: String = "Android",
) {
    var displayName: String = defaultName
        private set
    var visibility: String = VISIBILITY_EVERYONE
        private set
    var keyVersion: Int = 1
        private set

    private val peers = linkedMapOf<String, TrustedPeer>()
    private val seenNonces = linkedMapOf<String, Long>()
    private val issuedNonces = linkedMapOf<String, Long>()
    private val rateBuckets = mutableMapOf<String, MutableList<Long>>()

    val deviceId: String get() = IdentityCodec.deriveDeviceId(signer.publicKeyBytes())
    val label: String get() = IdentityCodec.formatLabel(deviceId)
    val publicKey: String get() = encodeB64(signer.publicKeyBytes())

    fun sign(data: ByteArray): ByteArray = signer.sign(data)

    @Synchronized
    fun peer(peerId: String): TrustedPeer? = peers[peerId]

    /** The paired device behind an id seen on the network. */
    @Synchronized
    fun peerByPresence(id: String): TrustedPeer? {
        val now = clockMs()
        return peers.values.firstOrNull { peer ->
            (-1..1).any { IdentityCodec.presenceId(peer.publicKeyBase64, now + it * IdentityCodec.PRESENCE_EPOCH_MS) == id }
        }
    }

    /** Remembers where a device answered. Empty values keep what is stored. */
    @Synchronized
    fun updatePeerContact(peerId: String, name: String, platform: String, host: String) {
        val current = peers[peerId] ?: return
        val next = current.copy(
            displayName = runCatching { IdentityCodec.sanitizeName(name) }.getOrDefault(current.displayName),
            platform = platform.takeIf { it == "windows" || it == "android" } ?: current.platform,
            lastHost = host.ifEmpty { current.lastHost },
            lastSeenAtMs = clockMs(),
        )
        val worthSaving = next.copy(lastSeenAtMs = current.lastSeenAtMs) != current ||
            next.lastSeenAtMs - current.lastSeenAtMs > 60_000L
        peers[peerId] = next
        if (worthSaving) saveState()
    }

    @Synchronized
    fun loadState(json: String) {
        if (json.isBlank()) return
        val obj = JSONObject(json)
        displayName = runCatching { IdentityCodec.sanitizeName(obj.optString("displayName", displayName)) }.getOrDefault(displayName)
        val vis = obj.optString("visibility", VISIBILITY_EVERYONE)
        if (vis in setOf(VISIBILITY_EVERYONE, VISIBILITY_TRUSTED, VISIBILITY_HIDDEN)) visibility = vis
        keyVersion = obj.optInt("keyVersion", 1).coerceAtLeast(1)
        peers.clear()
        val arr = obj.optJSONArray("peers") ?: JSONArray()
        for (i in 0 until arr.length()) {
            val p = arr.getJSONObject(i)
            val perms = p.optJSONObject("permissions") ?: JSONObject()
            val peer = TrustedPeer(
                deviceId = p.getString("deviceID"),
                displayName = p.getString("displayName"),
                label = IdentityCodec.formatLabel(p.getString("deviceID")),
                publicKeyBase64 = p.getString("publicKey"),
                closeFriend = p.optBoolean("closeFriend", false),
                permissions = PeerPermissions(
                    autoReceive = perms.optBoolean("autoReceive", false),
                    clipboardSync = perms.optBoolean("clipboardSync", false),
                    maxAutoBytes = perms.optLong("maxAutoBytes", 0L).coerceAtLeast(0L),
                ),
                blocked = p.optBoolean("blocked", false),
                requiresRevalidation = p.optBoolean("requiresRevalidation", false),
                identityChanged = p.optBoolean("identityChanged", false),
                pairedAtMs = p.optLong("pairedAtMs", 0L),
                lastSeenAtMs = p.optLong("lastSeenAtMs", 0L),
                platform = p.optString("platform"),
                lastHost = p.optString("lastHost"),
            )
            peers[peer.deviceId] = peer
        }
    }

    private fun saveState() {
        val arr = JSONArray()
        peers.values.forEach { p ->
            arr.put(
                JSONObject()
                    .put("deviceID", p.deviceId)
                    .put("displayName", p.displayName)
                    .put("publicKey", p.publicKeyBase64)
                    .put("closeFriend", p.closeFriend)
                    .put(
                        "permissions",
                        JSONObject()
                            .put("autoReceive", p.permissions.autoReceive)
                            .put("clipboardSync", p.permissions.clipboardSync)
                            .put("maxAutoBytes", p.permissions.maxAutoBytes),
                    )
                    .put("blocked", p.blocked)
                    .put("requiresRevalidation", p.requiresRevalidation)
                    .put("identityChanged", p.identityChanged)
                    .put("pairedAtMs", p.pairedAtMs)
                    .put("lastSeenAtMs", p.lastSeenAtMs)
                    .put("platform", p.platform)
                    .put("lastHost", p.lastHost),
            )
        }
        onPersist(
            JSONObject()
                .put("version", 1)
                .put("displayName", displayName)
                .put("visibility", visibility)
                .put("keyVersion", keyVersion)
                .put("peers", arr)
                .toString(),
        )
    }

    @Synchronized
    fun updateDisplayName(raw: String): String {
        displayName = IdentityCodec.sanitizeName(raw)
        saveState()
        return displayName
    }

    @Synchronized
    fun updateVisibility(mode: String) {
        require(mode in setOf(VISIBILITY_EVERYONE, VISIBILITY_TRUSTED, VISIBILITY_HIDDEN)) { "invalid visibility" }
        visibility = mode
        saveState()
    }

    @Synchronized
    fun rotateIdentity() {
        signer.rotate()
        keyVersion++
        seenNonces.clear()
        issuedNonces.clear()
        peers.entries.toList().forEach { (id, peer) ->
            peers[id] = peer.copy(
                requiresRevalidation = true,
                permissions = PeerPermissions(),
            )
        }
        saveState()
    }

    @Synchronized
    fun createPairingPayload(ttlMs: Long = 120_000L, hosts: List<String> = emptyList()): PairingPayload {
        val now = clockMs()
        val boundedTtl = ttlMs.coerceIn(10_000L, 15 * 60_000L)
        val nonce = ByteArray(16).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        val pubB64 = encodeB64(signer.publicKeyBytes())
        val sig = signer.sign(IdentityCodec.canonicalBytes(deviceId, pubB64, nonce, now, now + boundedTtl, displayName))
        issuedNonces.entries.removeAll { it.value <= now }
        issuedNonces[nonce] = now + boundedTtl
        return PairingPayload(1, deviceId, displayName, pubB64, nonce, now, now + boundedTtl, encodeB64(sig), hosts.take(4))
    }

    /** Stores a device that scanned a QR code of this one. [nonce] proves that it saw the code. */
    @Synchronized
    fun acceptPairRequest(payload: PairingPayload, nonce: String, callerId: String): TrustedPeer {
        val expires = issuedNonces[nonce]
        require(expires != null && expires > clockMs()) { "unknown challenge" }
        require(payload.deviceId == callerId) { "identity mismatch" }
        return verifyAndPair(payload).also { issuedNonces.remove(nonce) }
    }

    private fun allowRate(peerId: String): Boolean {
        val now = clockMs()
        val cutoff = now - spamWindowMs
        val list = rateBuckets.getOrPut(peerId) { mutableListOf() }
        list.removeAll { it <= cutoff }
        if (list.size >= spamMaxPerPeer) return false
        list.add(now)
        return true
    }

    @Synchronized
    fun verifyAndPair(payload: PairingPayload): TrustedPeer {
        require(payload.version == 1 && Regex("^[0-9a-f]{32}$").matches(payload.nonce)) { "invalid challenge" }
        val cleanName = IdentityCodec.sanitizeName(payload.displayName)
        val pubBytes = decodeB64(payload.publicKeyBase64)
        val derived = IdentityCodec.deriveDeviceId(pubBytes)
        require(derived == payload.deviceId && derived != deviceId) { "identity mismatch" }
        val canonical = IdentityCodec.canonicalBytes(
            derived, payload.publicKeyBase64, payload.nonce, payload.issuedAtMs, payload.expiresAtMs, cleanName,
        )
        require(IdentityCodec.verifyEcdsa(pubBytes, canonical, decodeB64(payload.signatureBase64))) { "invalid signature" }
        val now = clockMs()
        require(payload.expiresAtMs > now && payload.expiresAtMs > payload.issuedAtMs && payload.issuedAtMs <= now + 60_000L) {
            "challenge expired"
        }
        seenNonces.entries.removeAll { it.value <= now }
        val replayKey = "$derived:${payload.nonce}"
        require(replayKey !in seenNonces) { "challenge replayed" }
        require(allowRate(derived)) { "rate limited" }
        val existing = peers[derived]
        require(existing?.blocked != true) { "peer blocked" }
        if (existing != null && existing.publicKeyBase64 != payload.publicKeyBase64) {
            peers[derived] = existing.copy(identityChanged = true, requiresRevalidation = true, permissions = PeerPermissions())
            saveState()
            throw IllegalStateException("IDENTITY_CHANGED")
        }
        seenNonces[replayKey] = payload.expiresAtMs
        val peer = TrustedPeer(
            deviceId = derived,
            displayName = cleanName,
            label = IdentityCodec.formatLabel(derived),
            publicKeyBase64 = payload.publicKeyBase64,
            closeFriend = existing?.closeFriend ?: false,
            permissions = existing?.permissions?.takeUnless { existing.requiresRevalidation || existing.identityChanged } ?: PeerPermissions(),
            blocked = false,
            requiresRevalidation = false,
            identityChanged = false,
            pairedAtMs = now,
            lastSeenAtMs = now,
            platform = existing?.platform.orEmpty(),
            lastHost = existing?.lastHost.orEmpty(),
        )
        peers[derived] = peer
        saveState()
        return peer
    }

    @Synchronized
    fun listPeers(): List<TrustedPeer> = peers.values.sortedWith(compareBy({ it.displayName }, { it.deviceId }))

    @Synchronized
    fun setPeerTrust(peerId: String, closeFriend: Boolean, perms: PeerPermissions): TrustedPeer {
        val current = peers[peerId] ?: throw IllegalArgumentException("peer not found")
        require(!current.blocked) { "peer blocked" }
        val safePerms = if (!closeFriend || current.requiresRevalidation || current.identityChanged) {
            PeerPermissions()
        } else {
            perms.copy(maxAutoBytes = perms.maxAutoBytes.coerceAtLeast(0L))
        }
        val next = current.copy(closeFriend = closeFriend, permissions = safePerms)
        peers[peerId] = next
        saveState()
        return next
    }

    @Synchronized
    fun setPeerBlocked(peerId: String, blocked: Boolean): TrustedPeer {
        val current = peers[peerId] ?: throw IllegalArgumentException("peer not found")
        val next = if (blocked) current.copy(blocked = true, closeFriend = false, permissions = PeerPermissions()) else current.copy(blocked = false)
        peers[peerId] = next
        saveState()
        return next
    }

    @Synchronized
    fun removePeer(peerId: String) {
        peers.remove(peerId)
        saveState()
    }

    @Synchronized
    fun evaluateIncomingOffer(peerId: String, pubBase64: String, totalBytes: Long, viaExplicitCode: Boolean): OfferCheck {
        if (!allowRate(peerId)) return OfferCheck(false, false, "RATE_LIMITED")
        val peer = peers[peerId]
        if (peer?.blocked == true) return OfferCheck(false, false, "PEER_BLOCKED")
        if (peer != null && pubBase64.isNotEmpty() && peer.publicKeyBase64 != pubBase64) {
            peers[peerId] = peer.copy(identityChanged = true, requiresRevalidation = true, permissions = PeerPermissions())
            saveState()
            return OfferCheck(false, false, "IDENTITY_CHANGED")
        }
        if (visibility == VISIBILITY_HIDDEN && !viaExplicitCode) return OfferCheck(false, false, "HIDDEN_MODE")
        if (visibility == VISIBILITY_TRUSTED && !viaExplicitCode && (peer == null || peer.requiresRevalidation || peer.identityChanged)) {
            return OfferCheck(false, false, "TRUSTED_ONLY")
        }
        val auto = peer != null &&
            !peer.blocked &&
            !peer.requiresRevalidation &&
            !peer.identityChanged &&
            pubBase64.isNotEmpty() &&
            peer.publicKeyBase64 == pubBase64 &&
            peer.closeFriend &&
            peer.permissions.autoReceive &&
            (peer.permissions.maxAutoBytes <= 0L || totalBytes <= peer.permissions.maxAutoBytes)
        return OfferCheck(true, auto)
    }

    /** Exports settings and known peer directory strictly without private keys. */
    @Synchronized
    fun exportBundleJson(): String {
        val arr = JSONArray()
        peers.values.filterNot { it.blocked }.forEach {
            arr.put(
                JSONObject()
                    .put("deviceID", it.deviceId)
                    .put("displayName", it.displayName)
                    .put("publicKey", it.publicKeyBase64)
                    .put("closeFriend", it.closeFriend),
            )
        }
        return JSONObject()
            .put("version", 1)
            .put("exportedAtMs", clockMs())
            .put("displayName", displayName)
            .put("visibility", visibility)
            .put("peers", arr)
            .toString(2)
    }

    @Synchronized
    fun importBundleJson(raw: String): Int {
        require(raw.isNotBlank() && raw.length <= 256 * 1024) { "invalid bundle" }
        val obj = JSONObject(raw)
        obj.keys().forEach { key ->
            val lower = key.lowercase(Locale.ROOT)
            require("private" !in lower && "secret" !in lower && "seed" !in lower) { "PRIVATE_KEY_REJECTED" }
        }
        require(obj.getInt("version") == 1) { "unsupported bundle version" }
        val vis = obj.getString("visibility")
        require(vis in setOf(VISIBILITY_EVERYONE, VISIBILITY_TRUSTED, VISIBILITY_HIDDEN)) { "invalid visibility" }
        val name = IdentityCodec.sanitizeName(obj.getString("displayName"))
        val arr = obj.getJSONArray("peers")
        require(arr.length() <= 256) { "too many peers" }
        var imported = 0
        for (i in 0 until arr.length()) {
            val item = arr.getJSONObject(i)
            val pubB64 = item.getString("publicKey")
            val id = item.getString("deviceID")
            require(IdentityCodec.deriveDeviceId(decodeB64(pubB64)) == id) { "peer key mismatch" }
            if (id == deviceId) continue
            val existing = peers[id]
            if (existing?.blocked == true) continue
            peers[id] = TrustedPeer(
                deviceId = id,
                displayName = IdentityCodec.sanitizeName(item.getString("displayName")),
                label = IdentityCodec.formatLabel(id),
                publicKeyBase64 = pubB64,
                closeFriend = item.optBoolean("closeFriend", false),
                permissions = PeerPermissions(),
                blocked = false,
                requiresRevalidation = true,
                identityChanged = existing != null && existing.publicKeyBase64 != pubB64,
            )
            imported++
        }
        displayName = name
        visibility = vis
        saveState()
        return imported
    }
}

/** AndroidKeyStore-backed ECDSA P-256 identity keypair. */
private class KeystoreSigner : DeviceSigner {
    private fun loadOrCreate(): java.security.KeyStore.PrivateKeyEntry {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getEntry(ALIAS, null) as? KeyStore.PrivateKeyEntry)?.let { return it }
        generate()
        return ks.getEntry(ALIAS, null) as KeyStore.PrivateKeyEntry
    }

    private fun generate() {
        val gen = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
        gen.initialize(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN or KeyProperties.PURPOSE_VERIFY)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                .setDigests(KeyProperties.DIGEST_SHA256)
                .build(),
        )
        gen.generateKeyPair()
    }

    @Volatile
    private var publicKey: ByteArray? = null

    override fun publicKeyBytes(): ByteArray =
        publicKey ?: loadOrCreate().certificate.publicKey.encoded.also { publicKey = it }

    override fun sign(data: ByteArray): ByteArray = Signature.getInstance("SHA256withECDSA").run {
        initSign(loadOrCreate().privateKey)
        update(data)
        sign()
    }

    override fun rotate(): ByteArray {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        if (ks.containsAlias(ALIAS)) ks.deleteEntry(ALIAS)
        generate()
        publicKey = null
        return publicKeyBytes()
    }

    companion object {
        private const val ALIAS = "croccoc.identity.ec"
    }
}

/** Context wrapper storing trust state inside private SharedPreferences. */
class IdentityStore private constructor(context: Context) {
    private val prefs = context.getSharedPreferences("croccoc_identity", Context.MODE_PRIVATE)
    val manager: IdentityManager = IdentityManager(
        signer = KeystoreSigner(),
        encodeB64 = { Base64.encodeToString(it, Base64.NO_WRAP) },
        decodeB64 = { Base64.decode(it, Base64.NO_WRAP) },
        onPersist = { prefs.edit().putString("state", it).apply() },
        defaultName = runCatching { IdentityCodec.sanitizeName(Build.MODEL) }.getOrDefault("Android"),
    ).also {
        it.loadState(prefs.getString("state", "") ?: "")
    }

    companion object {
        private var instance: IdentityStore? = null

        /** One instance, because the screens and the network share its state. */
        @Synchronized
        fun get(context: Context): IdentityStore =
            instance ?: IdentityStore(context.applicationContext).also { instance = it }
    }
}
