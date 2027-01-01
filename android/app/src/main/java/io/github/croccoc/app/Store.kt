package io.github.croccoc.app

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.webkit.MimeTypeMap
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Something the user chose to send. Text shared by another app has no Uri. */
data class Source(
    val name: String,
    val uri: Uri? = null,
    val folder: Boolean = false,
    val text: String? = null,
    /** A copy in private storage, kept for the queue. */
    val path: String? = null,
)

/** Copies chosen content into private storage and publishes received files. */
object Files {
    const val MAX_ITEMS = 10_000

    fun safeName(raw: String?): String {
        val name = (raw ?: "").replace(Regex("[\\\\/\\u0000-\\u001f:*?\"<>|]"), "_").trim().trimEnd('.')
        return if (name.isEmpty() || name == "..") "file" else name.take(150)
    }

    fun describe(context: Context, uri: Uri): Source {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
            if (it.moveToFirst()) return Source(safeName(it.getString(0)), uri)
        }
        return Source(safeName(uri.lastPathSegment), uri)
    }

    fun describeFolder(context: Context, tree: Uri): Source {
        val document = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree))
        return describe(context, document).copy(uri = tree, folder = true)
    }

    private fun unique(parent: File, name: String): File {
        var candidate = File(parent, name)
        var number = 1
        val stem = name.substringBeforeLast('.', name)
        val ext = name.removePrefix(stem)
        while (candidate.exists()) candidate = File(parent, "$stem (${number++})$ext")
        return candidate
    }

    /** Returns the top-level files and folders written under [outbox]. */
    fun stage(context: Context, sources: List<Source>, outbox: File): List<File> {
        var count = 0
        fun copy(uri: Uri, target: File) {
            if (++count > MAX_ITEMS) throw IOException("too many items")
            val input = context.contentResolver.openInputStream(uri) ?: throw IOException("unreadable")
            input.use { from -> target.outputStream().use { from.copyTo(it) } }
        }
        fun copyTree(tree: Uri, documentId: String, target: File) {
            if (!target.mkdir()) throw IOException("cannot create folder")
            val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, documentId)
            val columns = arrayOf(
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
            )
            val cursor = context.contentResolver.query(children, columns, null, null, null)
                ?: throw IOException("unreadable folder")
            cursor.use {
                while (it.moveToNext()) {
                    val child = unique(target, safeName(it.getString(1)))
                    if (it.getString(2) == DocumentsContract.Document.MIME_TYPE_DIR) {
                        if (++count > MAX_ITEMS) throw IOException("too many items")
                        copyTree(tree, it.getString(0), child)
                    } else {
                        copy(DocumentsContract.buildDocumentUriUsingTree(tree, it.getString(0)), child)
                    }
                }
            }
        }
        return sources.map { source ->
            val target = unique(outbox, source.name)
            when {
                source.text != null -> target.writeText(source.text)
                source.path != null -> if (!File(source.path).copyRecursively(target)) throw IOException("unreadable")
                source.folder -> copyTree(source.uri!!, DocumentsContract.getTreeDocumentId(source.uri), target)
                else -> copy(source.uri!!, target)
            }
            target
        }
    }

    /**
     * Copies the verified staging tree into a Downloads folder honoring collisionPolicy
     * and returns the folder used. Existing files are never overwritten: "rename" adds a
     * number, "reject" fails. With [shared] the folder may exist already and only the
     * received items in it are renamed.
     */
    fun publish(
        context: Context,
        staging: File,
        folder: String,
        collisionPolicy: String = COLLISION_RENAME,
        shared: Boolean = false,
    ): String {
        fun exists(selection: String, vararg values: String): Boolean {
            val probe = context.contentResolver.query(
                MediaStore.Downloads.EXTERNAL_CONTENT_URI, arrayOf(MediaStore.MediaColumns._ID), selection, values, null,
            )
            return probe?.use { it.moveToFirst() } == true
        }
        fun folderExists(candidate: String) = exists("${MediaStore.MediaColumns.RELATIVE_PATH} LIKE ?", "Download/$candidate/%")
        fun freeFolder(wanted: String): String {
            if (!folderExists(wanted)) return wanted
            if (collisionPolicy == COLLISION_REJECT) throw IOException("destination exists")
            return (1 until 10_000).asSequence().map { "$wanted ($it)" }.first { !folderExists(it) }
        }
        val resolvedFolder = if (shared) folder else freeFolder(folder)
        val renamed = mutableMapOf<String, String>()
        if (shared) {
            staging.listFiles().orEmpty().forEach { root ->
                if (root.isDirectory) {
                    renamed[root.name] = freeFolder("$folder/${root.name}").removePrefix("$folder/")
                } else if (collisionPolicy == COLLISION_REJECT && exists(
                        "${MediaStore.MediaColumns.RELATIVE_PATH} = ? AND ${MediaStore.MediaColumns.DISPLAY_NAME} = ?",
                        "Download/$folder/", root.name,
                    )
                ) {
                    throw IOException("destination exists")
                }
            }
        }
        val created = mutableListOf<Uri>()
        try {
            staging.walkTopDown().filter { it.isFile }.forEach { file ->
                val inside = file.parentFile!!.relativeTo(staging).invariantSeparatorsPath
                val root = inside.substringBefore('/')
                val parent = (renamed[root] ?: root) + inside.removePrefix(root)
                val relative = listOf("Download", resolvedFolder, parent).filter { it.isNotEmpty() }.joinToString("/")
                val mime = MimeTypeMap.getSingleton().getMimeTypeFromExtension(file.extension.lowercase())
                    ?: "application/octet-stream"
                val values = ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, file.name)
                    put(MediaStore.MediaColumns.MIME_TYPE, mime)
                    put(MediaStore.MediaColumns.RELATIVE_PATH, relative)
                    put(MediaStore.MediaColumns.IS_PENDING, 1)
                }
                val resolver = context.contentResolver
                val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                    ?: throw IOException("cannot create download")
                created += uri
                val output = resolver.openOutputStream(uri) ?: throw IOException("cannot write download")
                output.use { to -> file.inputStream().use { it.copyTo(to) } }
            }
            val ready = ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }
            created.forEach { context.contentResolver.update(it, ready, null, null) }
        } catch (error: Exception) {
            created.forEach { runCatching { context.contentResolver.delete(it, null, null) } }
            throw error
        }
        return resolvedFolder
    }
}

/** Relay, theme and history. History keeps metadata only: no codes, names or paths. */
class Settings(context: Context) {
    private val prefs = context.getSharedPreferences("croccoc", Context.MODE_PRIVATE)

    var theme: String
        get() = prefs.getString("theme", "system")!!
        set(value) = prefs.edit().putString("theme", value).apply()

    val relayAddress: String
        get() = prefs.getString("relayAddress", null) ?: PUBLIC_RELAY

    val relayPassword: String
        get() = prefs.getString("relayPassword", null)?.let { open(it) } ?: PUBLIC_PASSWORD

    fun saveRelay(address: String, password: String): Boolean {
        val ok = Regex("^[A-Za-z0-9.\\-\\[\\]:]{1,250}:\\d{1,5}$").matches(address) &&
            password.isNotBlank() && password.length <= 128 && password.none { it == '\n' || it == '\r' }
        if (!ok) return false
        prefs.edit().putString("relayAddress", address).putString("relayPassword", seal(password)).apply()
        return true
    }

    fun resetRelay() = prefs.edit().remove("relayAddress").remove("relayPassword").apply()

    fun history(): List<HistoryItem> = runCatching {
        val array = JSONArray(prefs.getString("history", "[]"))
        List(array.length()) {
            val item = array.getJSONObject(it)
            HistoryItem(item.getLong("at"), item.getBoolean("sent"), item.getString("phase"))
        }
    }.getOrDefault(emptyList())

    fun addHistory(item: HistoryItem, maxItems: Int = 100, retentionDays: Int = 30) {
        val cutoff = System.currentTimeMillis() - retentionDays.coerceIn(1, 365).toLong() * 86_400_000L
        val array = JSONArray()
        (listOf(item) + history())
            .filter { it.at >= cutoff }
            .take(maxItems.coerceIn(1, 500))
            .forEach {
                array.put(JSONObject().put("at", it.at).put("sent", it.sent).put("phase", it.phase))
            }
        prefs.edit().putString("history", array.toString()).apply()
    }

    fun clearHistory() = prefs.edit().remove("history").apply()

    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        generator.init(
            KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build(),
        )
        return generator.generateKey()
    }

    private fun seal(value: String): String {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key()) }
        return Base64.encodeToString(cipher.iv + cipher.doFinal(value.toByteArray()), Base64.NO_WRAP)
    }

    private fun open(sealed: String): String? = runCatching {
        val bytes = Base64.decode(sealed, Base64.NO_WRAP)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, 12))
        String(cipher.doFinal(bytes, 12, bytes.size - 12))
    }.getOrNull()

    companion object {
        // The same public relay the desktop application uses by default.
        const val PUBLIC_RELAY = "croc.schollz.com:9009"
        const val PUBLIC_PASSWORD = "pass123"
        private const val KEY_ALIAS = "croccoc.relay"
    }
}

data class HistoryItem(val at: Long, val sent: Boolean, val phase: String)
