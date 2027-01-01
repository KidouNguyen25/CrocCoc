package io.github.croccoc.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class QueueAndSelectiveWireTest {
    @Test
    fun queuePriorityAndSevenDayExpiry() {
        var now = 1_700_000_000_000L
        val q = QueueManager(clockMs = { now })
        val low = q.enqueue("text", "low", "hello", priority = 0)
        val high = q.enqueue("url", "high", "https://example.com", priority = 2)
        assertEquals(high.id, q.list().first().id)

        q.action(high.id, "pause")
        assertEquals("paused", q.list().first { it.id == high.id }.state)

        assertTrue(runCatching { q.enqueue("url", "bad", "javascript:alert(1)") }.isFailure)

        now += QueueManager.TTL_MS + 1_000L
        assertEquals(2, q.pruneExpired())
        assertTrue(q.list().isEmpty())
        assertFalse(low.id == high.id)
    }

    @Test
    fun selectiveWireEncodingClosesAncestorsAndMatchesBitOrder() {
        val original = listOf(
            Entry("docs", true, 0),
            Entry("docs/a.txt", false, 10),
            Entry("docs/b.txt", false, 20),
            Entry("other.txt", false, 5),
        )
        val closed = Wire.closeSelection(original, setOf("docs/b.txt"))
        assertEquals(listOf("docs", "docs/b.txt"), closed.map { it.path })
        // Indices 0 (docs) and 2 (docs/b.txt) -> bits 0b0000_0101 = 0x05
        assertEquals("05", Wire.encodeSelection(original, closed))
        val frame = Wire.decision("offer-1", true, "/tmp/in", "05")
        assertTrue(frame.contains("\"selection\":\"05\""))
    }

    @Test
    fun updateCheckerComparesSemverAndSha256() {
        assertTrue(UpdateChecker.isNewer("0.3.0", "v0.3.1"))
        assertFalse(UpdateChecker.isNewer("0.3.0", "v0.3.0"))
        assertFalse(UpdateChecker.isNewer("0.3.0", "v0.3.1-beta"))
        val sample = "croccoc".toByteArray()
        val digest = java.security.MessageDigest.getInstance("SHA-256").digest(sample).joinToString("") { "%02x".format(it) }
        assertTrue(UpdateChecker.verifySha256(sample, digest))
        assertFalse(UpdateChecker.verifySha256(sample, "0".repeat(64)))
        assertFalse(UpdateChecker.verifySha256(sample, "not-a-hash"))
    }
}
