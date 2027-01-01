package io.github.croccoc.app

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class WireTest {
    private val code = "0123456789abcdef0123456789abcdef"

    @Test
    fun codeAcceptsBareCodeAndShareMessage() {
        assertEquals(code, Wire.normalizeCode("  $code  "))
        assertEquals(code, Wire.normalizeCode("Mã CrocCoc của tôi đây nhé:\n$code"))
        assertEquals("", Wire.normalizeCode("Mã CrocCoc của tôi đây nhé: not-a-code"))
        assertEquals("", Wire.normalizeCode("line one\nline two"))
        assertEquals("", Wire.normalizeCode("abc"))
    }

    @Test
    fun requestsCarryOnlyFieldsTheEngineKnows() {
        val receive = JSONObject(Wire.receiveRequest(code, "relay:9009", "pw"))
        assertEquals(
            setOf("version", "code", "relayAddress", "relayPassword", "continuePayload"),
            receive.keys().asSequence().toSet(),
        )
        val send = JSONObject(Wire.sendRequest(code, "relay:9009", "pw", listOf("/a/b"), "d".repeat(64)))
        assertEquals("send", send.getString("mode"))
        assertFalse(send.has("continuePayload"))
    }

    @Test
    fun rejectionNeverNamesAPayloadDirectory() {
        assertFalse(JSONObject(Wire.decision("o", false, "/tmp/x")).has("payloadDir"))
        assertEquals("/tmp/x", JSONObject(Wire.decision("o", true, "/tmp/x")).getString("payloadDir"))
    }

    @Test
    fun parsesOfferAndTerminalEvents() {
        val offer = Wire.parseEvent(
            """{"version":3,"status":"awaiting_decision","offerID":"ab","entries":[{"Path":"a","Directory":true,"SizeBytes":0},{"Path":"a/b","Directory":false,"SizeBytes":5}]}""",
        ) as EngineEvent.Offer
        assertEquals("ab", offer.offerId)
        assertEquals(Entry("a/b", false, 5), offer.entries[1])
        assertEquals(EngineEvent.Finished("rejected"), Wire.parseEvent("""{"version":3,"status":"rejected"}"""))
    }

    @Test(expected = IllegalArgumentException::class)
    fun refusesAnotherWireVersion() {
        Wire.parseEvent("""{"version":2,"status":"completed"}""")
    }

    @Test
    fun rejectsAmbiguousOrUnsafeManifestPaths() {
        val file = Entry("a/b", false, 3)
        assertFalse(Wire.matchesOffer(listOf(file, file), listOf(file)))
        assertFalse(Wire.matchesOffer(listOf(file), listOf(file, file)))
        val caseCollision = listOf(Entry("A.txt", false, 3), Entry("a.TXT", false, 4))
        assertFalse(Wire.matchesOffer(caseCollision, caseCollision))
        for (path in listOf("../b", "/b", "a//b", "a/./b", "a\\b", "C:/drive", "a:stream", "CON", "dir/NUL.txt", "name.", "name ", "control\u0001char")) {
            val unsafe = listOf(Entry(path, false, 3))
            assertFalse("unsafe path accepted: ${path.toList().map { it.code }}", Wire.matchesOffer(unsafe, unsafe))
        }
        val negative = listOf(file.copy(size = -1))
        assertFalse(Wire.matchesOffer(negative, negative))
    }

    @Test
    fun rejectsFileAsAncestorAndNullPath() {
        val parent = Entry("a", false, 3)
        val child = Entry("a/b/c", false, 1)
        val conflict = listOf(parent, child)
        assertFalse(Wire.matchesOffer(conflict, conflict))
        assertFalse(Wire.matchesOffer(conflict.reversed(), conflict.reversed()))
        val nullPath = listOf(Entry("a\u0000b", false, 1))
        assertFalse(Wire.matchesOffer(nullPath, nullPath))
        val siblings = listOf(parent, Entry("ab/c", false, 1))
        assertTrue(Wire.matchesOffer(siblings, siblings))
    }

    @Test
    fun stagedTreeMustMatchTheOffer() {
        val offered = listOf(Entry("t/a", false, 3), Entry("t/empty", true, 0))
        val good = listOf(Entry("t", true, 0), Entry("t/a", false, 3), Entry("t/empty", true, 0))
        assertTrue(Wire.matchesOffer(offered, good))
        assertFalse(Wire.matchesOffer(offered, good + Entry("t/extra", false, 1)))
        assertFalse(Wire.matchesOffer(offered, good + Entry("t/other", true, 0)))
        assertFalse(Wire.matchesOffer(offered, good.map { if (it.path == "t/a") it.copy(size = 4) else it }))
        assertFalse(Wire.matchesOffer(offered, good.filterNot { it.path == "t/empty" }))
    }
}
