package io.github.croccoc.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.time.LocalDate
import java.util.zip.ZipFile

class SmartZipStatsQueueTest {
    @get:Rule
    val folder = TemporaryFolder()

    @Test
    fun zipKeepsTheTreeAndLeavesJunkOut() {
        val project = folder.newFolder("dự án")
        File(project, "src/node_modules/lib").mkdirs()
        File(project, "empty").mkdir()
        File(project, "src/main.kt").writeText("xin chào")
        File(project, "src/node_modules/lib/index.js").writeText("junk")
        File(project, "Thumbs.db").writeText("junk")
        File(project, "notes.tmp").writeText("junk")
        val chosen = folder.newFile("chosen.tmp").apply { writeText("wanted") }
        val target = File(folder.root, "out.zip")

        assertEquals(2, SmartZip.pack(listOf(project, chosen), target))
        ZipFile(target).use { zip ->
            val names = zip.entries().toList().map { it.name }.toSet()
            assertEquals(setOf("dự án/", "dự án/empty/", "dự án/src/", "dự án/src/main.kt", "chosen.tmp"), names)
            assertEquals("xin chào", zip.getInputStream(zip.getEntry("dự án/src/main.kt")).bufferedReader().readText())
        }
    }

    @Test
    fun statisticsCountPerDayAndForgetOldDays() {
        var day = LocalDate.of(2026, 9, 1)
        var stored = ""
        val stats = TransferStats({ day }) { stored = it }
        stats.record(sent = true, ok = true, bytes = 100, bytesPerSec = 50)
        day = LocalDate.of(2026, 12, 20)
        stats.record(sent = true, ok = true, bytes = 1000, bytesPerSec = 400)
        stats.record(sent = false, ok = true, bytes = 500, bytesPerSec = 300)
        stats.record(sent = false, ok = false, bytes = 9999, bytesPerSec = 9999)

        val copy = TransferStats({ day }).apply { load(stored) }.snapshot()
        assertEquals(DayStats(1000, 500, 1, 1, 1), copy.total)
        assertEquals(400, copy.bestBytesPerSec)
        assertEquals(14, copy.days.size)
        assertEquals(day, copy.days.last().first)
        assertEquals(copy.total, copy.days.last().second)

        stats.reset()
        assertEquals(DayStats(), TransferStats({ day }).apply { load(stored) }.snapshot().total)
        assertEquals(DayStats(), TransferStats({ day }).apply { load("broken") }.snapshot().total)
    }

    @Test
    fun queueSendsOnlyToReadyDevicesAndWaitsLongerAfterErrors() {
        var now = 1_000_000L
        var stored = ""
        val queue = QueueManager({ now }) { stored = it }
        val first = queue.enqueue("text", "a", "a", recipientId = "pc")
        val urgent = queue.enqueue("text", "b", "b", priority = 2, recipientId = "pc")
        queue.enqueue("text", "c", "c")

        assertNull(queue.claim(emptySet()))
        assertNull(queue.claim(setOf("other")))
        assertEquals(urgent.id, queue.claim(setOf("pc"))!!.id)
        assertEquals(first.id, queue.claim(setOf("pc"))!!.id)
        assertNull(queue.claim(setOf("pc", "")).takeIf { it?.recipientId?.isNotEmpty() == true })

        queue.settle(urgent.id, "", retry = true)
        assertEquals("completed", queue.list().first { it.id == urgent.id }.state)

        queue.settle(first.id, "PEER_PROTOCOL", retry = true)
        now += 14_000
        assertNull(queue.claim(setOf("pc")))
        now += 1_000
        assertEquals(first.id, queue.claim(setOf("pc"))!!.id)
        queue.settle(first.id, "PEER_PROTOCOL", retry = true)
        now += 29_000
        assertNull(queue.claim(setOf("pc")))
        now += 1_000

        // A device that leaves does not use up an attempt.
        queue.claim(setOf("pc"))
        queue.postpone(first.id)
        assertEquals(2, queue.list().first { it.id == first.id }.attempts)

        repeat(QueueManager.MAX_ATTEMPTS) {
            now += 16 * 60_000
            if (queue.claim(setOf("pc")) != null) queue.settle(first.id, "PEER_PROTOCOL", retry = true)
        }
        assertEquals("failed", queue.list().first { it.id == first.id }.state)
        assertEquals("pending", queue.action(first.id, "retry_now")!!.state)

        // A send that was cut off starts again with the app.
        queue.claim(setOf("pc"))
        val restarted = QueueManager({ now }).apply { load(stored) }
        assertEquals("pending", restarted.list().first { it.id == first.id }.state)
        assertEquals(1, restarted.pruneExpired())
    }

    @Test
    fun anItemWithoutDeviceIsSentByHand() {
        val queue = QueueManager({ 1_000L })
        val item = queue.enqueue("text", "a", "a")
        assertEquals("sending", queue.take(item.id)!!.state)
        assertNull(queue.take(item.id))
        queue.settle(item.id, "CANCELLED", retry = false)
        assertEquals("failed", queue.list().single().state)
        assertTrue(queue.take(item.id) != null)
    }

    @Test
    fun textKindsAreRecognised() {
        assertEquals("url", textKind(" https://example.com/a?b=c "))
        assertEquals("text", textKind("see https://example.com"))
        assertEquals("text", textKind("https://example.com and more"))
        assertEquals("contact", textKind("BEGIN:VCARD\nVERSION:3.0\nEND:VCARD"))
    }
}
