package io.github.croccoc.app

import java.io.File
import java.util.Locale
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream

/** Packs files into one ZIP and leaves out folders and files that are not worth sending. */
object SmartZip {
    private val junkFolders = setOf(
        ".git", ".svn", ".hg", "node_modules", "__pycache__", ".gradle", ".idea", ".vs", ".venv", "venv",
        ".cache", ".pytest_cache", ".mypy_cache", ".next", ".dart_tool",
    )
    private val junkFiles = setOf(".ds_store", "thumbs.db", "desktop.ini")

    fun isJunk(name: String, folder: Boolean): Boolean {
        val lower = name.lowercase(Locale.ROOT)
        if (folder) return lower in junkFolders
        return lower in junkFiles || lower.endsWith(".tmp") || lower.endsWith("~") || lower.endsWith(".pyc")
    }

    /** Returns the number of files written. An item the user chose directly is never left out. */
    fun pack(roots: List<File>, target: File): Int {
        var count = 0
        ZipOutputStream(target.outputStream().buffered()).use { zip ->
            fun add(file: File, path: String) {
                if (file.isDirectory) {
                    zip.putNextEntry(ZipEntry("$path/").apply { time = file.lastModified() })
                    zip.closeEntry()
                    file.listFiles().orEmpty().sortedBy { it.name }
                        .filterNot { isJunk(it.name, it.isDirectory) }
                        .forEach { add(it, "$path/${it.name}") }
                } else {
                    zip.putNextEntry(ZipEntry(path).apply { time = file.lastModified() })
                    file.inputStream().use { it.copyTo(zip) }
                    zip.closeEntry()
                    count++
                }
            }
            roots.forEach { add(it, it.name) }
        }
        return count
    }
}
