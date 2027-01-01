import test from 'node:test'
import assert from 'node:assert/strict'
import qrcode from 'qrcode-generator'
import { qrMatrix, qrPath, QR_QUIET_ZONE } from './qr.ts'

test('a short code gives a square matrix with the three finder patterns', () => {
  const matrix = qrMatrix('1234-alpha-beta-gamma')
  assert.ok(matrix)
  const size = matrix.length
  assert.ok(size >= 21)
  for (const row of matrix) assert.equal(row.length, size)
  // Finder pattern: 7x7 dark outer ring at three corners, never the bottom-right.
  for (const [r, c] of [[0, 0], [0, size - 7], [size - 7, 0]]) {
    for (let i = 0; i < 7; i += 1) {
      assert.ok(matrix[r][c + i] && matrix[r + 6][c + i] && matrix[r + i][c] && matrix[r + i][c + 6])
    }
    assert.ok(!matrix[r + 1][c + 1] && matrix[r + 2][c + 2])
  }
})

test('same text always gives the same matrix', () => {
  assert.deepEqual(qrMatrix('same-code'), qrMatrix('same-code'))
  assert.notDeepEqual(qrMatrix('code-one'), qrMatrix('code-two'))
})

test('names with accents are stored as UTF-8', () => {
  const name = 'Máy bàn của Đức'
  const bytes = new TextEncoder().encode(name)
  const utf8 = qrcode.stringToBytes
  qrcode.stringToBytes = () => [...bytes]
  const expected = qrMatrix('same bytes')
  qrcode.stringToBytes = utf8
  assert.deepEqual(qrMatrix(name), expected)
})

test('empty or oversized text is rejected without throwing', () => {
  assert.equal(qrMatrix(''), undefined)
  assert.equal(qrMatrix('x'.repeat(901)), undefined)
})

test('path covers every dark module once and stays inside the quiet zone', () => {
  const matrix = qrMatrix('path-check')
  const path = qrPath(matrix)
  assert.match(path, /^M\d+ \d+h\d+v1h-\d+z/)
  let area = 0
  for (const match of path.matchAll(/M(\d+) (\d+)h(\d+)v1/g)) {
    const [x, y, w] = [Number(match[1]), Number(match[2]), Number(match[3])]
    assert.ok(x >= QR_QUIET_ZONE && y >= QR_QUIET_ZONE && x + w <= matrix.length + QR_QUIET_ZONE)
    area += w
  }
  assert.equal(area, matrix.flat().filter(Boolean).length)
})
