package io.github.croccoc.app

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import java.security.MessageDigest
import java.security.SecureRandom
import java.time.LocalTime
import java.util.Locale

const val COLLISION_RENAME = "rename"
const val COLLISION_REJECT = "reject"

const val POWER_MAXIMUM = "maximum"
const val POWER_BALANCED = "balanced"
const val POWER_BATTERY_SAVER = "battery_saver"

const val ORGANIZE_NONE = "none"
const val ORGANIZE_DATE = "date"
const val ORGANIZE_DEVICE = "device"

const val ROUTE_AUTO = "auto"
const val ROUTE_P2P_ONLY = "p2p_only"

object SafetyPolicy {
    private val dangerousExtensions = setOf(
        "exe", "msi", "msp", "msix", "appx", "bat", "cmd", "com", "scr", "pif",
        "ps1", "psm1", "vbs", "vbe", "js", "jse", "wsf", "wsh", "hta", "reg",
        "lnk", "url", "apk", "xapk", "aab", "sh", "bash", "jar", "dll", "sys",
        "docm", "xlsm", "pptm", "iso",
    )

    fun isDangerousFileName(name: String): Boolean {
        val base = name.substringAfterLast('/').substringAfterLast('\\').trim().trimEnd('.', ' ')
        val dot = base.lastIndexOf('.')
        if (dot <= 0 || dot == base.lastIndex) return false
        return base.substring(dot + 1).lowercase(Locale.ROOT) in dangerousExtensions
    }

    fun effectiveConcurrency(maxConcurrency: Int, powerMode: String, thermalThrottled: Boolean): Int {
        var limit = maxConcurrency.coerceIn(1, 8)
        limit = when (powerMode) {
            POWER_BATTERY_SAVER -> 1
            POWER_BALANCED -> limit.coerceAtMost(4)
            else -> limit
        }
        return if (thermalThrottled && limit > 1) (limit / 2).coerceAtLeast(1) else limit
    }

    /** True when [now] is inside a "HH:MM" window, which may cross midnight. */
    fun inQuietHours(from: String, to: String, now: LocalTime): Boolean {
        val start = runCatching { LocalTime.parse(from) }.getOrNull() ?: return false
        val end = runCatching { LocalTime.parse(to) }.getOrNull() ?: return false
        return if (start <= end) now >= start && now < end else now >= start || now < end
    }

    /** Computes salted SHA-256 hash so plaintext PIN is never stored on disk. */
    fun hashPin(pin: String, saltHex: String): String {
        val digest = MessageDigest.getInstance("SHA-256")
            .digest("$saltHex:$pin".toByteArray(Charsets.UTF_8))
        return digest.joinToString("") { "%02x".format(it) }
    }

    fun verifyPin(pin: String, saltHex: String, expectedHash: String): Boolean {
        val actual = hashPin(pin, saltHex)
        return MessageDigest.isEqual(actual.toByteArray(Charsets.UTF_8), expectedHash.toByteArray(Charsets.UTF_8))
    }

    fun isCellularMetered(context: Context): Boolean {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return false
        val network = cm.activeNetwork ?: return false
        val caps = cm.getNetworkCapabilities(network) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) &&
            !caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) &&
            !caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
    }
}

/** Stores non-secret runtime policy, onboarding state, notification toggles, and salted PIN hash. */
class RuntimeStore(context: Context) {
    private val prefs = context.getSharedPreferences("croccoc_runtime", Context.MODE_PRIVATE)

    var onboardingDone: Boolean
        get() = prefs.getBoolean("onboardingDone", false)
        set(value) = prefs.edit().putBoolean("onboardingDone", value).apply()

    var receiveSubfolder: String
        get() = prefs.getString("receiveSubfolder", "CrocCoc") ?: "CrocCoc"
        set(value) {
            val clean = Files.safeName(value).ifBlank { "CrocCoc" }
            prefs.edit().putString("receiveSubfolder", clean).apply()
        }

    var collisionPolicy: String
        get() = prefs.getString("collisionPolicy", COLLISION_RENAME) ?: COLLISION_RENAME
        set(value) {
            if (value == COLLISION_RENAME || value == COLLISION_REJECT) {
                prefs.edit().putString("collisionPolicy", value).apply()
            }
        }

    var powerMode: String
        get() = prefs.getString("powerMode", POWER_BALANCED) ?: POWER_BALANCED
        set(value) {
            if (value in setOf(POWER_MAXIMUM, POWER_BALANCED, POWER_BATTERY_SAVER)) {
                prefs.edit().putString("powerMode", value).apply()
            }
        }

    var routeMode: String
        get() = prefs.getString("routeMode", ROUTE_AUTO) ?: ROUTE_AUTO
        set(value) {
            if (value == ROUTE_AUTO || value == ROUTE_P2P_ONLY) {
                prefs.edit().putString("routeMode", value).apply()
            }
        }

    var maxConcurrency: Int
        get() = prefs.getInt("maxConcurrency", 4).coerceIn(1, 8)
        set(value) = prefs.edit().putInt("maxConcurrency", value.coerceIn(1, 8)).apply()

    var allowMobileData: Boolean
        get() = prefs.getBoolean("allowMobileData", false)
        set(value) = prefs.edit().putBoolean("allowMobileData", value).apply()

    var autoDiscovery: Boolean
        get() = prefs.getBoolean("autoDiscovery", true)
        set(value) = prefs.edit().putBoolean("autoDiscovery", value).apply()

    /** Keeps the phone reachable for paired devices while the app is closed. */
    var backgroundReady: Boolean
        get() = prefs.getBoolean("backgroundReady", false)
        set(value) = prefs.edit().putBoolean("backgroundReady", value).apply()

    /** Uses the relay of a paired computer on the same network when there is one. */
    var lanDirect: Boolean
        get() = prefs.getBoolean("lanDirect", true)
        set(value) = prefs.edit().putBoolean("lanDirect", value).apply()

    var smartZip: Boolean
        get() = prefs.getBoolean("smartZip", false)
        set(value) = prefs.edit().putBoolean("smartZip", value).apply()

    var organizeMode: String
        get() = prefs.getString("organizeMode", ORGANIZE_NONE) ?: ORGANIZE_NONE
        set(value) {
            if (value in setOf(ORGANIZE_NONE, ORGANIZE_DATE, ORGANIZE_DEVICE)) {
                prefs.edit().putString("organizeMode", value).apply()
            }
        }

    var quietHours: Boolean
        get() = prefs.getBoolean("quietHours", false)
        set(value) = prefs.edit().putBoolean("quietHours", value).apply()

    var quietFrom: String
        get() = prefs.getString("quietFrom", "22:00") ?: "22:00"
        set(value) = prefs.edit().putString("quietFrom", value).apply()

    var quietTo: String
        get() = prefs.getString("quietTo", "07:00") ?: "07:00"
        set(value) = prefs.edit().putString("quietTo", value).apply()

    val quietNow: Boolean
        get() = quietHours && SafetyPolicy.inQuietHours(quietFrom, quietTo, LocalTime.now())

    var historyRetentionDays: Int
        get() = prefs.getInt("historyRetentionDays", 30).coerceIn(1, 365)
        set(value) = prefs.edit().putInt("historyRetentionDays", value.coerceIn(1, 365)).apply()

    var historyMaxItems: Int
        get() = prefs.getInt("historyMaxItems", 100).coerceIn(1, 500)
        set(value) = prefs.edit().putInt("historyMaxItems", value.coerceIn(1, 500)).apply()

    var notifyIncoming: Boolean
        get() = prefs.getBoolean("notifyIncoming", true)
        set(value) = prefs.edit().putBoolean("notifyIncoming", value).apply()

    var notifyCompleted: Boolean
        get() = prefs.getBoolean("notifyCompleted", true)
        set(value) = prefs.edit().putBoolean("notifyCompleted", value).apply()

    var notifyFailed: Boolean
        get() = prefs.getBoolean("notifyFailed", true)
        set(value) = prefs.edit().putBoolean("notifyFailed", value).apply()

    var notifyCancelled: Boolean
        get() = prefs.getBoolean("notifyCancelled", true)
        set(value) = prefs.edit().putBoolean("notifyCancelled", value).apply()

    val hasPinLock: Boolean
        get() = !prefs.getString("pinHash", null).isNullOrEmpty()

    fun setPin(pin: String): Boolean {
        if (!Regex("^\\d{4,8}$").matches(pin)) return false
        val salt = ByteArray(16).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        val hash = SafetyPolicy.hashPin(pin, salt)
        prefs.edit().putString("pinSalt", salt).putString("pinHash", hash).apply()
        return true
    }

    fun clearPin() = prefs.edit().remove("pinSalt").remove("pinHash").apply()

    fun checkPin(pin: String): Boolean {
        val salt = prefs.getString("pinSalt", null) ?: return true
        val hash = prefs.getString("pinHash", null) ?: return true
        return SafetyPolicy.verifyPin(pin, salt, hash)
    }
}
