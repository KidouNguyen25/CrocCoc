import qrcode from 'qrcode-generator'

// The library keeps only the low byte of each character by default, which breaks
// device names with accents.
qrcode.stringToBytes = text => Array.from(new TextEncoder().encode(text))

export const QR_QUIET_ZONE = 4
// Pairing texts hold a key and a signature. Denser codes are hard to scan.
const MAX_QR_TEXT = 900

/** Build a QR matrix for a short text. Returns undefined when the text is empty or too long. */
export function qrMatrix(text: string): boolean[][] | undefined {
  if (!text || text.length > MAX_QR_TEXT) return undefined
  try {
    const qr = qrcode(0, 'M')
    qr.addData(text)
    qr.make()
    const size = qr.getModuleCount()
    return Array.from({ length: size }, (_, row) => Array.from({ length: size }, (_, col) => qr.isDark(row, col)))
  } catch {
    return undefined
  }
}

/** One SVG path of unit squares for all dark modules, offset by the quiet zone. */
export function qrPath(matrix: boolean[][]): string {
  const parts: string[] = []
  matrix.forEach((row, y) => {
    let x = 0
    while (x < row.length) {
      if (!row[x]) { x += 1; continue }
      let end = x
      while (end < row.length && row[end]) end += 1
      parts.push(`M${x + QR_QUIET_ZONE} ${y + QR_QUIET_ZONE}h${end - x}v1h-${end - x}z`)
      x = end
    }
  })
  return parts.join('')
}
