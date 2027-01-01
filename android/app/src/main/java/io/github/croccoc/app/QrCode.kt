package io.github.croccoc.app

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/**
 * Pure-Kotlin ISO/IEC 18004 QR Code encoder (Byte mode, ECC Level L, Versions 1..20).
 * Zero external dependencies so connection-code and pairing QRs work offline.
 */
object QrEncoder {
    private data class VersionSpec(
        val version: Int,
        val totalCodewords: Int,
        val dataCodewords: Int,
        val ecPerBlock: Int,
        val g1Blocks: Int,
        val g1Data: Int,
        val g2Blocks: Int,
        val g2Data: Int,
        val align: IntArray,
    )

    private val SPECS = arrayOf(
        VersionSpec(1, 26, 19, 7, 1, 19, 0, 0, intArrayOf()),
        VersionSpec(2, 44, 34, 10, 1, 34, 0, 0, intArrayOf(6, 18)),
        VersionSpec(3, 70, 55, 15, 1, 55, 0, 0, intArrayOf(6, 22)),
        VersionSpec(4, 100, 80, 20, 1, 80, 0, 0, intArrayOf(6, 26)),
        VersionSpec(5, 134, 108, 26, 1, 108, 0, 0, intArrayOf(6, 30)),
        VersionSpec(6, 172, 136, 18, 2, 68, 0, 0, intArrayOf(6, 34)),
        VersionSpec(7, 196, 156, 20, 2, 78, 0, 0, intArrayOf(6, 22, 38)),
        VersionSpec(8, 242, 194, 24, 2, 97, 0, 0, intArrayOf(6, 24, 42)),
        VersionSpec(9, 292, 232, 30, 2, 116, 0, 0, intArrayOf(6, 26, 46)),
        VersionSpec(10, 346, 274, 18, 2, 68, 2, 69, intArrayOf(6, 28, 50)),
        VersionSpec(11, 404, 324, 20, 4, 81, 0, 0, intArrayOf(6, 30, 54)),
        VersionSpec(12, 466, 370, 24, 2, 92, 2, 93, intArrayOf(6, 32, 58)),
        VersionSpec(13, 532, 428, 26, 4, 107, 0, 0, intArrayOf(6, 34, 62)),
        VersionSpec(14, 581, 461, 30, 3, 115, 1, 116, intArrayOf(6, 26, 46, 66)),
        VersionSpec(15, 655, 523, 22, 5, 87, 1, 88, intArrayOf(6, 26, 48, 70)),
        VersionSpec(16, 733, 589, 24, 5, 98, 1, 99, intArrayOf(6, 26, 50, 74)),
        VersionSpec(17, 815, 647, 28, 1, 107, 5, 108, intArrayOf(6, 30, 54, 78)),
        VersionSpec(18, 901, 721, 30, 5, 120, 1, 121, intArrayOf(6, 30, 56, 82)),
        VersionSpec(19, 991, 795, 28, 3, 113, 4, 114, intArrayOf(6, 30, 58, 86)),
        VersionSpec(20, 1085, 861, 28, 3, 107, 5, 108, intArrayOf(6, 34, 62, 90)),
    )

    private val GF_EXP = IntArray(512)
    private val GF_LOG = IntArray(256)

    init {
        var x = 1
        for (i in 0 until 255) {
            GF_EXP[i] = x
            GF_LOG[x] = i
            x = x shl 1
            if (x and 0x100 != 0) x = x xor 0x11d
        }
        for (i in 255 until 512) GF_EXP[i] = GF_EXP[i - 255]
    }

    internal fun gfMul(a: Int, b: Int): Int = if (a == 0 || b == 0) 0 else GF_EXP[GF_LOG[a] + GF_LOG[b]]

    internal fun gfExp(power: Int): Int = GF_EXP[power]

    internal fun gfInverse(a: Int): Int = GF_EXP[255 - GF_LOG[a]]

    private fun rsGenerator(degree: Int): IntArray {
        var poly = intArrayOf(1)
        for (i in 0 until degree) {
            val next = IntArray(poly.size + 1)
            val root = GF_EXP[i]
            for (j in poly.indices) {
                next[j] = next[j] xor poly[j]
                next[j + 1] = next[j + 1] xor gfMul(poly[j], root)
            }
            poly = next
        }
        return poly
    }

    private fun rsRemainder(data: IntArray, ecLen: Int): IntArray {
        val gen = rsGenerator(ecLen)
        val result = IntArray(ecLen)
        for (byte in data) {
            val factor = byte xor result[0]
            System.arraycopy(result, 1, result, 0, ecLen - 1)
            result[ecLen - 1] = 0
            for (i in 0 until ecLen) {
                result[i] = result[i] xor gfMul(gen[i + 1], factor)
            }
        }
        return result
    }

    private fun chooseSpec(byteLen: Int): VersionSpec? {
        for (spec in SPECS) {
            val countBits = if (spec.version <= 9) 8 else 16
            val neededBits = 4 + countBits + byteLen * 8
            if (neededBits <= spec.dataCodewords * 8) return spec
        }
        return null
    }

    private fun buildCodewords(bytes: ByteArray, spec: VersionSpec): IntArray {
        val bits = ArrayList<Int>(spec.dataCodewords * 8)
        fun push(value: Int, count: Int) {
            for (i in count - 1 downTo 0) bits.add((value ushr i) and 1)
        }
        push(0b0100, 4) // Byte mode
        push(bytes.size, if (spec.version <= 9) 8 else 16)
        for (b in bytes) push(b.toInt() and 0xff, 8)
        val maxBits = spec.dataCodewords * 8
        push(0, minOf(4, maxBits - bits.size))
        while (bits.size % 8 != 0) bits.add(0)
        val data = IntArray(spec.dataCodewords)
        val byteCount = bits.size / 8
        for (i in 0 until byteCount) {
            var v = 0
            for (j in 0 until 8) v = (v shl 1) or bits[i * 8 + j]
            data[i] = v
        }
        var pad = 0
        for (i in byteCount until spec.dataCodewords) {
            data[i] = if (pad % 2 == 0) 0xEC else 0x11
            pad++
        }

        val dataBlocks = ArrayList<IntArray>()
        val ecBlocks = ArrayList<IntArray>()
        var offset = 0
        repeat(spec.g1Blocks) {
            val blk = data.copyOfRange(offset, offset + spec.g1Data)
            offset += spec.g1Data
            dataBlocks.add(blk)
            ecBlocks.add(rsRemainder(blk, spec.ecPerBlock))
        }
        repeat(spec.g2Blocks) {
            val blk = data.copyOfRange(offset, offset + spec.g2Data)
            offset += spec.g2Data
            dataBlocks.add(blk)
            ecBlocks.add(rsRemainder(blk, spec.ecPerBlock))
        }

        val out = IntArray(spec.totalCodewords)
        var outIdx = 0
        val maxDataLen = maxOf(spec.g1Data, spec.g2Data)
        for (i in 0 until maxDataLen) {
            for (blk in dataBlocks) {
                if (i < blk.size) out[outIdx++] = blk[i]
            }
        }
        for (i in 0 until spec.ecPerBlock) {
            for (blk in ecBlocks) out[outIdx++] = blk[i]
        }
        return out
    }

    // ECC Level L = 01
    private fun bchFormatBits(mask: Int): Int = formatBits((0b01 shl 3) or mask)

    internal fun formatBits(data: Int): Int {
        var rem = data shl 10
        for (i in 14 downTo 10) {
            if ((rem ushr i) and 1 != 0) rem = rem xor (0x537 shl (i - 10))
        }
        return ((data shl 10) or rem) xor 0x5412
    }

    private fun bchVersionBits(version: Int): Int {
        var rem = version shl 12
        for (i in 17 downTo 12) {
            if ((rem ushr i) and 1 != 0) rem = rem xor (0x1F25 shl (i - 12))
        }
        return (version shl 12) or rem
    }

    internal fun maskBit(mask: Int, r: Int, c: Int): Boolean = when (mask) {
        0 -> (r + c) % 2 == 0
        1 -> r % 2 == 0
        2 -> c % 3 == 0
        3 -> (r + c) % 3 == 0
        4 -> ((r / 2) + (c / 3)) % 2 == 0
        5 -> ((r * c) % 2) + ((r * c) % 3) == 0
        6 -> (((r * c) % 2) + ((r * c) % 3)) % 2 == 0
        else -> (((r + c) % 2) + ((r * c) % 3)) % 2 == 0
    }

    private fun penalty(modules: Array<BooleanArray>): Int {
        val n = modules.size
        var score = 0
        // Horizontal and vertical runs
        for (r in 0 until n) {
            var run = 1
            for (c in 1 until n) {
                if (modules[r][c] == modules[r][c - 1]) run++
                else {
                    if (run >= 5) score += 3 + (run - 5)
                    run = 1
                }
            }
            if (run >= 5) score += 3 + (run - 5)
        }
        for (c in 0 until n) {
            var run = 1
            for (r in 1 until n) {
                if (modules[r][c] == modules[r - 1][c]) run++
                else {
                    if (run >= 5) score += 3 + (run - 5)
                    run = 1
                }
            }
            if (run >= 5) score += 3 + (run - 5)
        }
        // 2x2 blocks
        for (r in 0 until n - 1) {
            for (c in 0 until n - 1) {
                val v = modules[r][c]
                if (modules[r][c + 1] == v && modules[r + 1][c] == v && modules[r + 1][c + 1] == v) score += 3
            }
        }
        // Dark ratio balance
        var dark = 0
        for (row in modules) for (cell in row) if (cell) dark++
        val pct = dark * 100 / (n * n)
        score += (kotlin.math.abs(pct - 50) / 5) * 10
        return score
    }

    /** Encodes [text] as a square boolean matrix (true = dark module). Returns null if empty or too long. */
    fun encode(text: String): Array<BooleanArray>? {
        if (text.isEmpty()) return null
        val bytes = text.toByteArray(Charsets.UTF_8)
        val spec = chooseSpec(bytes.size) ?: return null
        val size = 17 + spec.version * 4
        val reserved = Array(size) { BooleanArray(size) }
        val base = Array(size) { BooleanArray(size) }

        fun setFunc(r: Int, c: Int, dark: Boolean) {
            if (r in 0 until size && c in 0 until size) {
                reserved[r][c] = true
                base[r][c] = dark
            }
        }

        fun placeFinder(top: Int, left: Int) {
            for (dr in -1..7) {
                for (dc in -1..7) {
                    val r = top + dr
                    val c = left + dc
                    if (r !in 0 until size || c !in 0 until size) continue
                    val inside = dr in 0..6 && dc in 0..6
                    val dark = inside && (dr == 0 || dr == 6 || dc == 0 || dc == 6 || (dr in 2..4 && dc in 2..4))
                    setFunc(r, c, dark)
                }
            }
        }

        placeFinder(0, 0)
        placeFinder(0, size - 7)
        placeFinder(size - 7, 0)

        // Timing patterns
        for (i in 8 until size - 8) {
            setFunc(6, i, i % 2 == 0)
            setFunc(i, 6, i % 2 == 0)
        }

        // Alignment patterns
        for (ar in spec.align) {
            for (ac in spec.align) {
                val overlapsFinder = (ar <= 8 && ac <= 8) || (ar <= 8 && ac >= size - 9) || (ar >= size - 9 && ac <= 8)
                if (overlapsFinder) continue
                for (dr in -2..2) {
                    for (dc in -2..2) {
                        val dark = kotlin.math.max(kotlin.math.abs(dr), kotlin.math.abs(dc)) != 1
                        setFunc(ar + dr, ac + dc, dark)
                    }
                }
            }
        }

        // Reserve format info cells
        for (i in 0..8) {
            if (i != 6) {
                reserved[8][i] = true
                reserved[i][8] = true
            }
        }
        for (i in 0..7) {
            reserved[8][size - 1 - i] = true
            reserved[size - 1 - i][8] = true
        }
        setFunc(4 * spec.version + 9, 8, true) // Dark module

        // Version info (versions >= 7)
        if (spec.version >= 7) {
            val vBits = bchVersionBits(spec.version)
            for (i in 0 until 18) {
                val bit = ((vBits ushr i) and 1) != 0
                val a = size - 11 + (i % 3)
                val b = i / 3
                setFunc(b, a, bit)
                setFunc(a, b, bit)
            }
        }

        val codewords = buildCodewords(bytes, spec)
        val totalBits = codewords.size * 8
        var bitIdx = 0
        var col = size - 1
        var upward = true
        while (col > 0) {
            if (col == 6) col--
            for (i in 0 until size) {
                val r = if (upward) size - 1 - i else i
                for (dc in 0..1) {
                    val c = col - dc
                    if (!reserved[r][c]) {
                        val dark = if (bitIdx < totalBits) {
                            ((codewords[bitIdx / 8] ushr (7 - (bitIdx % 8))) and 1) != 0
                        } else {
                            false
                        }
                        base[r][c] = dark
                        bitIdx++
                    }
                }
            }
            upward = !upward
            col -= 2
        }

        var bestMask = 0
        var bestScore = Int.MAX_VALUE
        var bestMatrix: Array<BooleanArray> = base

        for (mask in 0..7) {
            val candidate = Array(size) { r ->
                BooleanArray(size) { c ->
                    if (reserved[r][c]) base[r][c] else base[r][c] xor maskBit(mask, r, c)
                }
            }
            val fmt = bchFormatBits(mask)
            for (i in 0..14) {
                val bit = ((fmt ushr i) and 1) != 0
                when {
                    i < 6 -> candidate[i][8] = bit
                    i < 8 -> candidate[i + 1][8] = bit
                    else -> candidate[size - 15 + i][8] = bit
                }
                when {
                    i < 8 -> candidate[8][size - 1 - i] = bit
                    i < 9 -> candidate[8][7] = bit
                    else -> candidate[8][14 - i] = bit
                }
            }
            val score = penalty(candidate)
            if (score < bestScore) {
                bestScore = score
                bestMask = mask
                bestMatrix = candidate
            }
        }
        return if (bestMask in 0..7) bestMatrix else bestMatrix
    }
}

@Composable
fun QrCodeCard(data: String, modifier: Modifier = Modifier) {
    val matrix = remember(data) { QrEncoder.encode(data) } ?: return
    val quiet = 4
    val total = matrix.size + quiet * 2
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(14.dp))
            .background(Color.White)
            .padding(6.dp),
    ) {
        Canvas(modifier = Modifier.aspectRatio(1f)) {
            val cell = size.width / total
            for (r in matrix.indices) {
                for (c in matrix[r].indices) {
                    if (matrix[r][c]) {
                        drawRect(
                            color = Color(0xFF0F1215),
                            topLeft = Offset((c + quiet) * cell, (r + quiet) * cell),
                            size = Size(cell + 0.5f, cell + 0.5f),
                        )
                    }
                }
            }
        }
    }
}
