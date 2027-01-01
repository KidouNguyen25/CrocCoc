package io.github.croccoc.app

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class QrCodeAndManualPeerTest {
    @Test
    fun encodesConnectionCodeWithValidFinderPatterns() {
        val code = "0123456789abcdef0123456789abcdef"
        val matrix = QrEncoder.encode(code)
        assertNotNull(matrix)
        val m = matrix!!
        // 32 bytes in Byte mode = 4 + 8 + 256 = 268 bits, fitting in Version 2-L (34 bytes = 272 bits) -> 25x25 modules.
        assertEquals(25, m.size)
        assertEquals(25, m[0].size)

        // Check all three 7x7 finder corners.
        val corners = listOf(0 to 0, 0 to m.size - 7, m.size - 7 to 0)
        for ((r0, c0) in corners) {
            for (dr in 0..6) {
                for (dc in 0..6) {
                    val expected = dr == 0 || dr == 6 || dc == 0 || dc == 6 || (dr in 2..4 && dc in 2..4)
                    assertEquals("finder ($r0,$c0)+($dr,$dc)", expected, m[r0 + dr][c0 + dc])
                }
            }
        }
        // Timing patterns alternate dark/light along row 6 and col 6 between separators.
        for (i in 8 until m.size - 8) {
            assertEquals("timing row $i", i % 2 == 0, m[6][i])
            assertEquals("timing col $i", i % 2 == 0, m[i][6])
        }
        // Dark module is fixed at (4*version + 9, 8) = (17, 8) for Version 2.
        assertTrue(m[17][8])
        // Deterministic encoding.
        val second = QrEncoder.encode(code)!!
        for (r in m.indices) assertArrayEquals(m[r], second[r])

        // 40 bytes pushes up to Version 3-L (55 byte capacity) -> 29x29 modules.
        val v3 = QrEncoder.encode("a".repeat(40))!!
        assertEquals(29, v3.size)
        assertTrue(v3[21][8])
    }

    @Test
    fun supportsVersion7PlusAndRejectsEmptyOrOversized() {
        assertNull(QrEncoder.encode(""))
        val medium = QrEncoder.encode("x".repeat(160))
        assertNotNull(medium)
        assertTrue(medium!!.size >= 45) // Version 7+ (includes version info bits)
        assertNull(QrEncoder.encode("x".repeat(860)))
    }

    @Test
    fun validatesManualPeerEndpoints() {
        assertEquals("192.168.43.1" to 9009, Wire.validateManualPeer("192.168.43.1:9009"))
        assertEquals("fe80::1" to 9009, Wire.validateManualPeer("[fe80::1]:9009"))
        assertNull(Wire.validateManualPeer("0.0.0.0:9009"))
        assertNull(Wire.validateManualPeer("192.168.1.1:70000"))
        assertNull(Wire.validateManualPeer("bad host:9009"))
        assertNull(Wire.validateManualPeer("192.168.1.1"))
    }
}
