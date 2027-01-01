package io.github.croccoc.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Random
import kotlin.math.cos
import kotlin.math.sin

class QrDecoderTest {
    private fun sample(size: Int, seed: Long = 7) = Random(seed).let { random ->
        String(CharArray(size) { "abcdefghijklmnopqrstuvwxyz0123456789{}:,\"/+="[random.nextInt(44)] })
    }

    /** Photographs a code: turned, tilted, blurred, unevenly lit and noisy. */
    private fun photo(
        text: String,
        width: Int,
        height: Int,
        module: Double,
        degrees: Double,
        tilt: Double = 0.0,
        noise: Int = 0,
        shade: Int = 0,
        covered: Boolean = false,
    ): ByteArray {
        val matrix = QrEncoder.encode(text)!!
        val angle = Math.toRadians(degrees)
        val random = Random(1)
        val out = ByteArray(width * height)
        for (y in 0 until height) for (x in 0 until width) {
            var dark = 0
            // Four samples per pixel give the soft edges of a lens.
            for (part in 0 until 4) {
                val dx = x + (part % 2) * 0.5 - width / 2.0
                val dy = y + (part / 2) * 0.5 - height / 2.0
                val depth = 1 + tilt * (dx + 0.6 * dy) / width
                val u = (dx * cos(angle) + dy * sin(angle)) / module / depth + matrix.size / 2.0
                val v = (-dx * sin(angle) + dy * cos(angle)) / module / depth + matrix.size / 2.0
                // Something lies on the bottom right corner.
                if (covered && u > matrix.size * 0.7 && v > matrix.size * 0.9) dark = 2
                else if (u >= 0 && v >= 0 && u < matrix.size && v < matrix.size && matrix[v.toInt()][u.toInt()]) dark++
            }
            val light = 215 - dark * 42 - shade * x / width + (if (noise > 0) random.nextInt(2 * noise + 1) - noise else 0)
            out[y * width + x] = light.coerceIn(0, 255).toByte()
        }
        return out
    }

    @Test
    fun readsEveryVersionTheEncoderWrites() {
        val sizes = (17 + 4..17 + 4 * 20 step 4).toMutableSet()
        for (length in 5..855 step 10) {
            val text = sample(length)
            val matrix = QrEncoder.encode(text)!!
            assertEquals("length $length", text, QrDecoder.read(matrix))
            sizes.remove(matrix.size)
        }
        assertTrue("versions without a test: $sizes", sizes.isEmpty())
    }

    @Test
    fun keepsAccents() {
        val name = "Máy bàn của Đức"
        assertEquals(name, QrDecoder.read(QrEncoder.encode(name)!!))
    }

    @Test
    fun repairsDamagedModules() {
        val text = sample(300)
        val matrix = QrEncoder.encode(text)!!
        val random = Random(3)
        repeat(18) {
            val row = 9 + random.nextInt(matrix.size - 18)
            val column = 9 + random.nextInt(matrix.size - 18)
            matrix[row][column] = !matrix[row][column]
        }
        assertEquals(text, QrDecoder.read(matrix))
        for (row in 12 until 40) for (column in 12 until 40) matrix[row][column] = false
        assertNull(QrDecoder.read(matrix))
    }

    @Test
    fun readsPhotosOfAConnectionCode() {
        val code = "0123456789abcdef0123456789abcdef"
        for (degrees in listOf(0.0, 17.0, 45.0, 90.0, 180.0, 233.0)) {
            val image = photo(code, 1280, 720, 9.0, degrees, tilt = 0.15, noise = 12, shade = 60)
            assertEquals("turned $degrees", code, QrDecoder.decode(image, 1280, 720))
        }
    }

    @Test
    fun readsPhotosOfADensePairingCode() {
        val text = sample(540)
        for ((degrees, tilt) in listOf(0.0 to 0.0, 4.0 to 0.1, 92.0 to 0.15, 200.0 to -0.12, 31.0 to 0.2)) {
            val image = photo(text, 1920, 1080, 9.0, degrees, tilt, noise = 10, shade = 40)
            assertEquals("turned $degrees tilt $tilt", text, QrDecoder.decode(image, 1920, 1080))
        }
    }

    @Test
    fun readsACodeWithACoveredCorner() {
        val text = sample(470)
        for (tilt in listOf(0.1, -0.12)) {
            val image = photo(text, 1280, 960, 6.0, 3.0, tilt, noise = 8, covered = true)
            assertEquals("tilt $tilt", text, QrDecoder.decode(image, 1280, 960))
        }
    }

    @Test
    fun findsNothingInNoise() {
        val random = Random(9)
        assertNull(QrDecoder.decode(ByteArray(640 * 480) { random.nextInt(256).toByte() }, 640, 480))
        assertNull(QrDecoder.decode(ByteArray(640 * 480) { 200.toByte() }, 640, 480))
    }

    @Test
    fun respectsTheRowStride() {
        val code = "fedcba9876543210fedcba9876543210"
        val image = photo(code, 640, 480, 8.0, 0.0)
        val padded = ByteArray(704 * 480)
        for (row in 0 until 480) System.arraycopy(image, row * 640, padded, row * 704, 640)
        assertEquals(code, QrDecoder.decode(padded, 640, 480, 704))
    }

    @Test
    fun scannedTextsAreSorted() {
        val code = "0123456789abcdef0123456789abcdef"
        assertEquals(Scanned.Code(code), Scanned.parse(code))
        assertEquals(Scanned.Code(code), Scanned.parse(Wire.shareMessage(code)))
        assertEquals(code, Wire.normalizeCode(Wire.shareMessage(code)))
        assertTrue(Scanned.parse("{\"publicKey\":\"x\",\"nonce\":\"$code\"}") is Scanned.Pairing)
        assertNull(Scanned.parse("{\"nonce\":\"$code\"}"))
        assertNull(Scanned.parse("https://example.com"))
        assertNull(Scanned.parse(code + "0"))
    }

    @Test
    fun aFullPairingPayloadFitsInACode() {
        val manager = testIdentity("Điện thoại của Nguyễn Văn Đường ở phòng khách")
        val payload = manager.createPairingPayload(hosts = listOf("192.168.100.123:47920", "192.168.137.1:47920", "10.10.100.200:47920"))
        val matrix = QrEncoder.encode(payload.toJson())
        assertNotNull(matrix)
        assertEquals(payload, PairingPayload.fromJson(QrDecoder.read(matrix!!)!!))
    }
}
