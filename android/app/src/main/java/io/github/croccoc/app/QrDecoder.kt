package io.github.croccoc.app

import kotlin.math.abs
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** Reads a QR code from a grey image. Works offline and in pure Kotlin, like the encoder. */
object QrDecoder {
    private class Finder(var x: Double, var y: Double, var module: Double, var hits: Int)

    /** The image as black and white, plus the geometry helpers that need it. */
    private class Bits(val width: Int, val height: Int, private val dark: BooleanArray) {
        fun at(x: Int, y: Int) = x in 0 until width && y in 0 until height && dark[y * width + x]
        fun at(x: Double, y: Double) = at(x.toInt(), y.toInt())
    }

    /** [luma] holds [height] rows of [stride] bytes, of which the first [width] are used. */
    fun decode(luma: ByteArray, width: Int, height: Int, stride: Int = width): String? {
        if (width < 40 || height < 40) return null
        val bits = threshold(luma, width, height, stride)
        val finders = finders(bits)
        for (corners in corners(finders)) {
            grid(bits, corners)?.let { return it }
        }
        return null
    }

    // --- Image ---

    /** Compares each pixel with the average around it, so shadows and glare matter less. */
    private fun threshold(luma: ByteArray, width: Int, height: Int, stride: Int): Bits {
        val columns = (width + 7) / 8
        val rows = (height + 7) / 8
        val average = Array(rows) { IntArray(columns) }
        for (by in 0 until rows) {
            val top = min(by * 8, height - 8)
            for (bx in 0 until columns) {
                val left = min(bx * 8, width - 8)
                var sum = 0
                var low = 255
                var high = 0
                for (y in top until top + 8) {
                    for (x in left until left + 8) {
                        val value = luma[y * stride + x].toInt() and 0xff
                        sum += value
                        if (value < low) low = value
                        if (value > high) high = value
                    }
                }
                var level = sum / 64
                if (high - low <= 24) {
                    // A flat block is background, unless it is darker than its neighbours.
                    level = low / 2
                    if (by > 0 && bx > 0) {
                        val near = (average[by - 1][bx] + 2 * average[by][bx - 1] + average[by - 1][bx - 1]) / 4
                        if (low < near) level = near
                    }
                }
                average[by][bx] = level
            }
        }
        val dark = BooleanArray(width * height)
        for (by in 0 until rows) {
            val cy = by.coerceIn(2, rows - 3)
            for (bx in 0 until columns) {
                val cx = bx.coerceIn(2, columns - 3)
                var sum = 0
                for (dy in -2..2) for (dx in -2..2) sum += average[cy + dy][cx + dx]
                val level = sum / 25
                for (y in by * 8 until min(by * 8 + 8, height)) {
                    for (x in bx * 8 until min(bx * 8 + 8, width)) {
                        dark[y * width + x] = (luma[y * stride + x].toInt() and 0xff) <= level
                    }
                }
            }
        }
        return Bits(width, height, dark)
    }

    private fun looksLikeFinder(runs: IntArray): Boolean {
        val total = runs.sum()
        if (total < 7 || runs.any { it == 0 }) return false
        val module = total / 7.0
        val slack = module / 2
        return abs(module - runs[0]) < slack && abs(module - runs[1]) < slack && abs(3 * module - runs[2]) < 3 * slack &&
            abs(module - runs[3]) < slack && abs(module - runs[4]) < slack
    }

    /** Measures the 1:1:3:1:1 pattern through a point. Returns its centre and size along the line. */
    private fun crossCheck(bits: Bits, x: Int, y: Int, dx: Int, dy: Int, limit: Int): Pair<Double, Int>? {
        val runs = IntArray(5)
        fun walk(sign: Int, order: IntArray): Int {
            var step = if (sign > 0) 1 else 0
            for ((index, slot) in order.withIndex()) {
                val wantDark = index % 2 == 0
                while (true) {
                    val px = x + dx * step * sign
                    val py = y + dy * step * sign
                    if (px !in 0 until bits.width || py !in 0 until bits.height || bits.at(px, py) != wantDark) break
                    runs[slot]++
                    if (runs[slot] > limit) return -1
                    step++
                }
            }
            return step
        }
        val before = walk(-1, intArrayOf(2, 1, 0))
        val after = walk(1, intArrayOf(2, 3, 4))
        if (before < 0 || after < 0 || !looksLikeFinder(runs)) return null
        val origin = if (dx != 0) x else y
        return origin + after - runs[4] - runs[3] - runs[2] / 2.0 to runs.sum()
    }

    private fun finders(bits: Bits): List<Finder> {
        val found = mutableListOf<Finder>()
        val limit = max(bits.width, bits.height) / 4
        val runs = IntArray(5)
        for (y in 1 until bits.height step 2) {
            runs.fill(0)
            var state = 0
            for (x in 0..bits.width) {
                val dark = x < bits.width && bits.at(x, y)
                if (dark == (state % 2 == 0) && x < bits.width) {
                    runs[state]++
                    continue
                }
                if (state == 4) {
                    if (looksLikeFinder(runs)) check(bits, x - runs[4] - runs[3] - runs[2] / 2, y, limit, found)
                    runs[0] = runs[2]
                    runs[1] = runs[3]
                    runs[2] = runs[4]
                    runs[3] = 1
                    runs[4] = 0
                    state = 3
                } else if (state == 0 && runs[0] == 0) {
                    continue
                } else if (x < bits.width) {
                    runs[++state]++
                }
            }
        }
        return found.sortedByDescending { it.hits }.take(12)
    }

    private fun check(bits: Bits, x: Int, y: Int, limit: Int, found: MutableList<Finder>) {
        val (cy, tall) = crossCheck(bits, x, y, 0, 1, limit) ?: return
        val (cx, wide) = crossCheck(bits, x, cy.toInt(), 1, 0, limit) ?: return
        if (max(tall, wide) > 2 * min(tall, wide)) return
        val module = (tall + wide) / 14.0
        val same = found.firstOrNull { abs(it.x - cx) <= 2 * module && abs(it.y - cy) <= 2 * module }
        if (same == null) {
            found += Finder(cx, cy, module, 1)
        } else {
            same.x = (same.x * same.hits + cx) / (same.hits + 1)
            same.y = (same.y * same.hits + cy) / (same.hits + 1)
            same.module = (same.module * same.hits + module) / (same.hits + 1)
            same.hits++
        }
    }

    /** Orders likely triples as top left, top right, bottom left. */
    private fun corners(found: List<Finder>): List<List<Finder>> {
        val triples = mutableListOf<Pair<Double, List<Finder>>>()
        for (i in found.indices) for (j in i + 1 until found.size) for (k in j + 1 until found.size) {
            val group = listOf(found[i], found[j], found[k])
            if (group.maxOf { it.module } > 1.7 * group.minOf { it.module }) continue
            // The corner is opposite the longest side.
            val corner = group.maxBy { candidate ->
                val (a, b) = group - candidate
                hypot(a.x - b.x, a.y - b.y)
            }
            val (a, b) = group - corner
            val sideA = hypot(a.x - corner.x, a.y - corner.y)
            val sideB = hypot(b.x - corner.x, b.y - corner.y)
            if (min(sideA, sideB) < 10 * corner.module * 0.7) continue
            val cosine = ((a.x - corner.x) * (b.x - corner.x) + (a.y - corner.y) * (b.y - corner.y)) / (sideA * sideB)
            val error = abs(sideA - sideB) / max(sideA, sideB) + abs(cosine)
            if (error > 0.8) continue
            val clockwise = (a.x - corner.x) * (b.y - corner.y) - (a.y - corner.y) * (b.x - corner.x) > 0
            triples += error to if (clockwise) listOf(corner, a, b) else listOf(corner, b, a)
        }
        return triples.sortedBy { it.first }.take(6).map { it.second }
    }

    /** Distance from a finder centre to its outer edge in a direction, which is 3.5 modules. */
    private fun edge(bits: Bits, from: Finder, dx: Double, dy: Double): Double? {
        var distance = 0.0
        for (wantDark in listOf(true, false, true)) {
            val start = distance
            while (bits.at(from.x + dx * distance, from.y + dy * distance) == wantDark) {
                distance += 0.5
                if (distance > from.module * 8) return null
            }
            if (distance == start) return null
        }
        return distance
    }

    private fun moduleBetween(bits: Bits, a: Finder, b: Finder): Double {
        val length = hypot(b.x - a.x, b.y - a.y)
        val dx = (b.x - a.x) / length
        val dy = (b.y - a.y) / length
        val edges = listOfNotNull(edge(bits, a, dx, dy), edge(bits, a, -dx, -dy), edge(bits, b, dx, dy), edge(bits, b, -dx, -dy))
        return if (edges.isEmpty()) (a.module + b.module) / 2 else edges.average() / 3.5
    }

    private fun grid(bits: Bits, corners: List<Finder>): String? {
        val (tl, tr, bl) = corners
        val across = hypot(tr.x - tl.x, tr.y - tl.y) / moduleBetween(bits, tl, tr)
        val down = hypot(bl.x - tl.x, bl.y - tl.y) / moduleBetween(bits, tl, bl)
        val version = (((across + down) / 2 + 7 - 17) / 4).roundToInt()
        // The size of a dense code is hard to measure, so the neighbours are tried as well.
        for (offset in intArrayOf(0, 1, -1, 2, -2, 3, -3)) {
            val candidate = version + offset
            if (candidate !in 1..40) continue
            val size = 17 + 4 * candidate
            for (fourth in fourthPoints(bits, tl, tr, bl, size)) {
                val edge = size - 3.5
                val from = doubleArrayOf(3.5, 3.5, edge, 3.5, 3.5, edge, fourth[0], fourth[1])
                val to = doubleArrayOf(tl.x, tl.y, tr.x, tr.y, bl.x, bl.y, fourth[2], fourth[3])
                val map = homography(from, to) ?: continue
                val modules = Array(size) { row ->
                    BooleanArray(size) { column ->
                        val u = column + 0.5
                        val v = row + 0.5
                        val w = map[6] * u + map[7] * v + 1
                        val x = (map[0] * u + map[1] * v + map[2]) / w
                        val y = (map[3] * u + map[4] * v + map[5]) / w
                        val reach = tl.module * 0.2
                        val votes = (if (bits.at(x, y)) 1 else 0) + (if (bits.at(x - reach, y)) 1 else 0) +
                            (if (bits.at(x + reach, y)) 1 else 0) + (if (bits.at(x, y - reach)) 1 else 0) +
                            (if (bits.at(x, y + reach)) 1 else 0)
                        votes >= 3
                    }
                }
                read(modules)?.let { return it }
            }
        }
        return null
    }

    /**
     * Candidates for the point that fixes the perspective, as module column, row, x and y:
     * the best matches for the last alignment pattern, one for each pattern next to it in
     * case a finger or a reflection covers the corner, then a plain parallelogram.
     */
    private fun fourthPoints(bits: Bits, tl: Finder, tr: Finder, bl: Finder, size: Int): List<DoubleArray> {
        val span = size - 7.0
        val ux = (tr.x - tl.x) / span
        val uy = (tr.y - tl.y) / span
        val vx = (bl.x - tl.x) / span
        val vy = (bl.y - tl.y) / span
        val plain = doubleArrayOf(size - 3.5, size - 3.5, tr.x + bl.x - tl.x, tr.y + bl.y - tl.y)
        if (size < 25) return listOf(plain)
        val reach = 4 + size / 10
        val near = 1.5 * hypot(ux, uy)

        fun search(column: Int, row: Int, count: Int): List<DoubleArray> {
            val matches = mutableListOf<Triple<Int, Double, Pair<Double, Double>>>()
            for (i in -2 * reach..2 * reach) {
                for (j in -2 * reach..2 * reach) {
                    val u = column - 3 + i / 2.0
                    val v = row - 3 + j / 2.0
                    val x = tl.x + ux * u + vx * v
                    val y = tl.y + uy * u + vy * v
                    var score = 0
                    for (dy in -2..2) for (dx in -2..2) {
                        val dark = max(abs(dx), abs(dy)) != 1
                        if (bits.at(x + ux * dx + vx * dy, y + uy * dx + vy * dy) == dark) score++
                    }
                    if (score >= 22) matches += Triple(score, hypot(i / 2.0, j / 2.0), x to y)
                }
            }
            val best = mutableListOf<DoubleArray>()
            for (match in matches.sortedWith(compareByDescending<Triple<Int, Double, Pair<Double, Double>>> { it.first }.thenBy { it.second })) {
                if (best.any { hypot(it[2] - match.third.first, it[3] - match.third.second) < near }) continue
                // The centre is the middle of all equally good positions next to each other.
                val group = matches.filter {
                    it.first == match.first && hypot(it.third.first - match.third.first, it.third.second - match.third.second) < near
                }
                best += doubleArrayOf(column + 0.5, row + 0.5, group.map { it.third.first }.average(), group.map { it.third.second }.average())
                if (best.size == count) break
            }
            return best
        }

        val centres = alignment((size - 17) / 4)
        val last = centres[1]
        val before = centres.getOrNull(2) ?: return search(last, last, 4) + plain
        return search(last, last, 4) + search(before, before, 1) + search(last, before, 1) + search(before, last, 1) + plain
    }

    /** Solves the projective map that takes four points to four others. */
    private fun homography(from: DoubleArray, to: DoubleArray): DoubleArray? {
        val rows = Array(8) { index ->
            val point = index / 2
            val u = from[2 * point]
            val v = from[2 * point + 1]
            val target = to[index]
            if (index % 2 == 0) {
                doubleArrayOf(u, v, 1.0, 0.0, 0.0, 0.0, -u * target, -v * target, target)
            } else {
                doubleArrayOf(0.0, 0.0, 0.0, u, v, 1.0, -u * target, -v * target, target)
            }
        }
        for (column in 0 until 8) {
            val pivot = (column until 8).maxBy { abs(rows[it][column]) }
            if (abs(rows[pivot][column]) < 1e-9) return null
            rows[column] = rows[pivot].also { rows[pivot] = rows[column] }
            for (row in 0 until 8) {
                if (row == column) continue
                val factor = rows[row][column] / rows[column][column]
                for (k in column..8) rows[row][k] -= factor * rows[column][k]
            }
        }
        return DoubleArray(8) { rows[it][8] / rows[it][it] }
    }

    // --- Code ---

    private val ecPerBlock = arrayOf(
        intArrayOf(7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22, 24, 28, 30, 28, 28, 28, 28, 30, 30, 26, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30),
        intArrayOf(10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28),
        intArrayOf(13, 22, 18, 26, 18, 24, 18, 22, 20, 24, 28, 26, 24, 20, 30, 24, 28, 28, 26, 30, 28, 30, 30, 30, 30, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30),
        intArrayOf(17, 28, 22, 16, 22, 28, 26, 26, 24, 28, 24, 28, 22, 24, 24, 30, 28, 28, 26, 28, 30, 24, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30),
    )
    private val blockCount = arrayOf(
        intArrayOf(1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6, 6, 6, 6, 7, 8, 8, 9, 9, 10, 12, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 20, 21, 22, 24, 25),
        intArrayOf(1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49),
        intArrayOf(1, 1, 2, 2, 4, 4, 6, 6, 8, 8, 8, 10, 12, 16, 12, 17, 16, 18, 21, 20, 23, 23, 25, 27, 29, 34, 34, 35, 38, 40, 43, 45, 48, 51, 53, 56, 59, 62, 65, 68),
        intArrayOf(1, 1, 2, 4, 4, 4, 5, 6, 8, 8, 11, 11, 16, 16, 18, 16, 19, 21, 25, 25, 25, 34, 30, 32, 35, 37, 40, 42, 45, 48, 51, 54, 57, 60, 63, 66, 70, 74, 77, 81),
    )

    /** Table row for the two level bits of the format information: M, L, H, Q. */
    private val levelRow = intArrayOf(1, 0, 3, 2)

    /** Reads the text of a module matrix (true = dark). Returns null when it is not a readable code. */
    fun read(modules: Array<BooleanArray>): String? {
        val size = modules.size
        val version = (size - 17) / 4
        val (level, mask) = format(modules) ?: return null
        val reserved = functionModules(version)
        val row = levelRow[level]
        val blocks = blockCount[row][version - 1]
        val ec = ecPerBlock[row][version - 1]
        val total = reserved.sumOf { line -> line.count { !it } } / 8
        val codewords = IntArray(total)
        var bit = 0
        var column = size - 1
        var upward = true
        while (column > 0) {
            if (column == 6) column--
            for (i in 0 until size) {
                val r = if (upward) size - 1 - i else i
                for (c in column downTo column - 1) {
                    if (reserved[r][c] || bit >= total * 8) continue
                    if (modules[r][c] xor QrEncoder.maskBit(mask, r, c)) {
                        codewords[bit / 8] = codewords[bit / 8] or (1 shl (7 - bit % 8))
                    }
                    bit++
                }
            }
            upward = !upward
            column -= 2
        }
        val shortBlocks = blocks - total % blocks
        val shortData = total / blocks - ec
        val parts = Array(blocks) { IntArray(shortData + (if (it >= shortBlocks) 1 else 0) + ec) }
        var next = 0
        for (i in 0..shortData) for (part in parts) if (i < part.size - ec) part[i] = codewords[next++]
        for (i in 0 until ec) for (part in parts) part[part.size - ec + i] = codewords[next++]
        val data = mutableListOf<Int>()
        for (part in parts) {
            if (!correct(part, ec)) return null
            for (i in 0 until part.size - ec) data += part[i]
        }
        return text(data, version)
    }

    private fun format(modules: Array<BooleanArray>): Pair<Int, Int>? {
        val size = modules.size
        var first = 0
        var second = 0
        for (i in 0..14) {
            val a = when {
                i < 6 -> modules[i][8]
                i < 8 -> modules[i + 1][8]
                else -> modules[size - 15 + i][8]
            }
            val b = when {
                i < 8 -> modules[8][size - 1 - i]
                i < 9 -> modules[8][7]
                else -> modules[8][14 - i]
            }
            if (a) first = first or (1 shl i)
            if (b) second = second or (1 shl i)
        }
        val (distance, value) = (0 until 32).map { value ->
            val valid = QrEncoder.formatBits(value)
            min(Integer.bitCount(valid xor first), Integer.bitCount(valid xor second)) to value
        }.minBy { it.first }
        return if (distance <= 3) value shr 3 to (value and 7) else null
    }

    /** Rows and columns of the alignment patterns: 6, then the others from the far edge inwards. */
    private fun alignment(version: Int): List<Int> {
        val count = version / 7 + 2
        val step = (version * 8 + count * 3 + 5) / (count * 4 - 4) * 2
        return listOf(6) + (0 until count - 1).map { 10 + 4 * version - it * step }
    }

    private fun functionModules(version: Int): Array<BooleanArray> {
        val size = 17 + 4 * version
        val reserved = Array(size) { BooleanArray(size) }
        fun fill(rows: IntRange, columns: IntRange) {
            for (r in rows) for (c in columns) reserved[r][c] = true
        }
        fill(0..8, 0..8)
        fill(0..8, size - 8 until size)
        fill(size - 8 until size, 0..8)
        fill(6..6, 0 until size)
        fill(0 until size, 6..6)
        if (version >= 2) {
            val positions = alignment(version)
            for (r in positions) for (c in positions) {
                val onFinder = (r == 6 && (c == 6 || c == size - 7)) || (r == size - 7 && c == 6)
                if (!onFinder) fill(r - 2..r + 2, c - 2..c + 2)
            }
        }
        if (version >= 7) {
            fill(0..5, size - 11..size - 9)
            fill(size - 11..size - 9, 0..5)
        }
        return reserved
    }

    /** Repairs a Reed-Solomon block in place. Returns false when it has too many errors. */
    private fun correct(block: IntArray, ec: Int): Boolean {
        val mul = QrEncoder::gfMul
        val power = QrEncoder::gfExp
        fun syndromes() = IntArray(ec) { i -> block.fold(0) { value, byte -> mul(value, power(i)) xor byte } }
        fun evaluate(poly: IntArray, x: Int) = poly.foldRight(0) { term, value -> mul(value, x) xor term }

        val syndrome = syndromes()
        if (syndrome.all { it == 0 }) return true
        // Berlekamp-Massey finds the error locator, lowest power first.
        var locator = IntArray(ec + 1).also { it[0] = 1 }
        var previous = locator.copyOf()
        var errors = 0
        var gap = 1
        var last = 1
        for (n in 0 until ec) {
            var delta = syndrome[n]
            for (i in 1..errors) delta = delta xor mul(locator[i], syndrome[n - i])
            if (delta == 0) {
                gap++
                continue
            }
            val before = locator.copyOf()
            val factor = mul(delta, QrEncoder.gfInverse(last))
            for (i in 0..ec - gap) locator[i + gap] = locator[i + gap] xor mul(factor, previous[i])
            if (2 * errors <= n) {
                errors = n + 1 - errors
                previous = before
                last = delta
                gap = 1
            } else {
                gap++
            }
        }
        if (2 * errors > ec) return false
        val evaluator = IntArray(ec) { n -> (0..n).fold(0) { sum, i -> sum xor mul(locator[i], syndrome[n - i]) } }
        val slope = IntArray(ec) { i -> if (i % 2 == 0) locator[i + 1] else 0 }
        var repaired = 0
        for (position in block.indices) {
            val exponent = block.size - 1 - position
            val inverse = power((255 - exponent % 255) % 255)
            if (evaluate(locator, inverse) != 0) continue
            val divisor = evaluate(slope, inverse)
            if (divisor == 0) return false
            val value = mul(evaluate(evaluator, inverse), QrEncoder.gfInverse(divisor))
            block[position] = block[position] xor mul(value, power(exponent % 255))
            repaired++
        }
        return repaired == errors && syndromes().all { it == 0 }
    }

    private const val ALPHANUMERIC = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

    private fun text(data: List<Int>, version: Int): String? {
        var position = 0
        fun left() = data.size * 8 - position
        fun take(count: Int): Int {
            var value = 0
            repeat(count) {
                value = (value shl 1) or ((data[position / 8] shr (7 - position % 8)) and 1)
                position++
            }
            return value
        }
        val step = if (version <= 9) 0 else if (version <= 26) 1 else 2
        val out = java.io.ByteArrayOutputStream()
        while (left() >= 4) {
            when (take(4)) {
                0 -> break
                1 -> {
                    val width = 10 + 2 * step
                    if (left() < width) return null
                    var count = take(width)
                    while (count > 0) {
                        val digits = min(count, 3)
                        if (left() < digits * 3 + 1) return null
                        out.write(take(digits * 3 + 1).toString().padStart(digits, '0').toByteArray())
                        count -= digits
                    }
                }
                2 -> {
                    val width = 9 + 2 * step
                    if (left() < width) return null
                    var count = take(width)
                    while (count > 0) {
                        val need = if (count >= 2) 11 else 6
                        if (left() < need) return null
                        val value = take(need)
                        if (value >= (if (count >= 2) 45 * 45 else 45)) return null
                        if (count >= 2) out.write(ALPHANUMERIC[value / 45].code)
                        out.write(ALPHANUMERIC[value % 45].code)
                        count -= 2
                    }
                }
                4 -> {
                    val width = if (step == 0) 8 else 16
                    if (left() < width) return null
                    val count = take(width)
                    if (left() < count * 8) return null
                    repeat(count) { out.write(take(8)) }
                }
                7 -> {
                    // The character set is UTF-8 in practice; only skip its number.
                    if (left() < 8) return null
                    val lead = take(8)
                    val more = if (lead and 0x80 == 0) 0 else if (lead and 0x40 == 0) 8 else 16
                    if (left() < more) return null
                    take(more)
                }
                else -> return null
            }
        }
        return out.toString("UTF-8").ifEmpty { null }
    }
}
