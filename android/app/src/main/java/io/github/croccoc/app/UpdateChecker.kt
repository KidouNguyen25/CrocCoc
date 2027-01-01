package io.github.croccoc.app

import org.json.JSONArray
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

data class ReleaseInfo(
    val version: String,
    val downloadUrl: String,
    val sha256: String,
    val hasUpdate: Boolean,
)

/**
 * Checks the official GitHub Releases API over HTTPS. Never auto-installs APKs;
 * always surfaces metadata for explicit user confirmation.
 */
object UpdateChecker {
    // Android releases have their own tags, so the latest release of the repository can be a Windows one.
    private const val ENDPOINT = "https://api.github.com/repos/KidouNguyen25/CrocCoc/releases?per_page=50"
    private const val TAG_PREFIX = "android-v"
    private val SEMVER = Regex("^v?(\\d+)\\.(\\d+)\\.(\\d+)$")

    fun parseVersion(raw: String): List<Int>? {
        val m = SEMVER.matchEntire(raw.trim()) ?: return null
        return m.groupValues.drop(1).map { it.toInt() }
    }

    fun isNewer(current: String, candidate: String): Boolean {
        val c = parseVersion(current) ?: return false
        val n = parseVersion(candidate) ?: return false
        for (i in 0..2) {
            if (n[i] != c[i]) return n[i] > c[i]
        }
        return false
    }

    fun verifySha256(bytes: ByteArray, expectedHex: String): Boolean {
        if (!Regex("^[0-9a-fA-F]{64}$").matches(expectedHex.trim())) return false
        val actual = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        return actual.equals(expectedHex.trim(), ignoreCase = true)
    }

    fun checkLatest(currentVersion: String): ReleaseInfo? = runCatching {
        val conn = (URL(ENDPOINT).openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = 6000
            readTimeout = 6000
            setRequestProperty("Accept", "application/vnd.github+json")
            setRequestProperty("User-Agent", "CrocCoc-Android")
        }
        try {
            if (conn.responseCode != 200) return@runCatching null
            val body = conn.inputStream.bufferedReader().readText()
            val releases = JSONArray(body)
            val obj = (0 until releases.length()).map { releases.getJSONObject(it) }.filter {
                !it.optBoolean("draft", true) && !it.optBoolean("prerelease", true) &&
                    parseVersion(it.optString("tag_name").removePrefix(TAG_PREFIX)) != null &&
                    it.optString("tag_name").startsWith(TAG_PREFIX)
            }.reduceOrNull { best, next ->
                if (isNewer(best.getString("tag_name").removePrefix(TAG_PREFIX), next.getString("tag_name").removePrefix(TAG_PREFIX))) next else best
            }
            // No Android release yet means that this version is current.
            if (obj == null) return@runCatching ReleaseInfo(currentVersion, "", "", false)
            val tag = obj.getString("tag_name").removePrefix(TAG_PREFIX)
            val assets = obj.optJSONArray("assets")
            var apkUrl = ""
            if (assets != null) {
                for (i in 0 until assets.length()) {
                    val asset = assets.getJSONObject(i)
                    val name = asset.optString("name", "")
                    val url = asset.optString("browser_download_url", "")
                    if (name.endsWith(".apk") && url.startsWith("https://github.com/KidouNguyen25/CrocCoc/releases/download/")) {
                        apkUrl = url
                        break
                    }
                }
            }
            ReleaseInfo(
                version = tag,
                downloadUrl = apkUrl,
                sha256 = "",
                hasUpdate = isNewer(currentVersion, tag),
            )
        } finally {
            conn.disconnect()
        }
    }.getOrNull()
}
