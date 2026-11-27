const LATEST_RELEASE_API = 'https://api.github.com/repos/KidouNguyen25/CrocCoc/releases/latest'
const STABLE_VERSION = /^v?(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$/

function parseStableVersion(value: unknown): number[] | undefined {
  if (typeof value !== 'string') return undefined
  const match = STABLE_VERSION.exec(value)
  return match ? match.slice(1).map(Number) : undefined
}

export function isNewerStableVersion(latest: string, current: string): boolean {
  const left = parseStableVersion(latest)
  const right = parseStableVersion(current)
  if (!left || !right) throw new Error('Invalid stable version')
  for (let i = 0; i < 3; i++) {
    if (left[i] !== right[i]) return left[i] > right[i]
  }
  return false
}

export type ReleaseCheckResult =
  | { state: 'available'; version: string }
  | { state: 'current'; version: string }
  | { state: 'unpublished' }

export async function checkLatestRelease(current: string, request: typeof fetch = fetch): Promise<ReleaseCheckResult> {
  if (!parseStableVersion(current)) throw new Error('Invalid local version')
  const response = await request(LATEST_RELEASE_API, {
    method: 'GET',
    headers: { Accept: 'application/vnd.github+json' },
    credentials: 'omit',
    redirect: 'error',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
    signal: AbortSignal.timeout(8000),
  })
  if (response.status === 404) return { state: 'unpublished' }
  if (!response.ok) throw new Error('Release lookup failed')
  const release: unknown = await response.json()
  if (!release || typeof release !== 'object') throw new Error('Invalid release metadata')
  const { tag_name: tag, draft, prerelease } = release as Record<string, unknown>
  if (typeof tag !== 'string' || !parseStableVersion(tag) || draft !== false || prerelease !== false) {
    throw new Error('Not a stable release')
  }
  const version = tag.replace(/^v/, '')
  // Only return the version; never trust remote URLs or execute downloaded files.
  return { state: isNewerStableVersion(version, current) ? 'available' : 'current', version }
}
