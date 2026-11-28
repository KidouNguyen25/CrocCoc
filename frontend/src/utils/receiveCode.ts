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
