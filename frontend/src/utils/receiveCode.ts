const SHARE_PREFIX = 'Mã CrocCoc của tôi đây nhé:'
const CROCCOC_CODE = /^[a-f0-9]{32}$/i

// Strip only the known share envelope, not arbitrary chat text.
// Keep existing plain-code support for compatible Croc senders.
export function normalizeReceiveCode(input: string): string {
  const value = input.trim()
  if (!value.startsWith(SHARE_PREFIX)) return value
  const candidate = value.slice(SHARE_PREFIX.length).trim()
  return CROCCOC_CODE.test(candidate) ? candidate : ''
}

/** The connection code in clipboard text, or an empty string when the text is something else. */
export function findConnectionCode(text: string): string {
  const code = normalizeReceiveCode(text)
  return CROCCOC_CODE.test(code) ? code : ''
}
