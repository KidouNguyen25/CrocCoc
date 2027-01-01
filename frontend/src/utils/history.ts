export const HISTORY_KEY = 'croccoc.history.v1'
export const HISTORY_LIMIT = 100

const STATES = new Set([
  'IDLE', 'PREPARING', 'WAITING_FOR_PEER', 'AWAITING_ACCEPTANCE', 'TRANSFERRING',
  'FINALIZING', 'CANCELLING', 'COMPLETED', 'FAILED', 'CANCELLED',
])
const FINISHED = new Set(['COMPLETED', 'FAILED', 'CANCELLED'])

/**
 * Only metadata is stored: no connection code, file name or path.
 * `label` is a generic text such as "Gửi 3 mục".
 */
export interface StoredSession {
  id: string
  direction: 'send' | 'receive'
  label: string
  at: string
  status: string
}

type StorageLike = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

function isStoredSession(value: unknown): value is StoredSession {
  if (typeof value !== 'object' || value === null) return false
  const item = value as Record<string, unknown>
  return typeof item.id === 'string' && /^[0-9a-f]{1,64}$/.test(item.id) &&
    (item.direction === 'send' || item.direction === 'receive') &&
    typeof item.label === 'string' && item.label.length <= 80 &&
    typeof item.at === 'string' && Number.isFinite(Date.parse(item.at)) &&
    typeof item.status === 'string' && STATES.has(item.status)
}

function metadataOnly({ id, direction, label, at, status }: StoredSession): StoredSession {
  return { id, direction, label, at, status }
}

/** Read saved history. Corrupt, tampered or unavailable storage gives an empty list. */
export function loadHistory(storage: StorageLike): StoredSession[] {
  try {
    const raw = storage.getItem(HISTORY_KEY)
    if (!raw || raw.length > 64 * 1024) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter(isStoredSession).slice(0, HISTORY_LIMIT).map(metadataOnly)
  } catch {
    return []
  }
}

export function saveHistory(storage: StorageLike, items: StoredSession[]): void {
  try {
    const safe = items.filter(isStoredSession).slice(0, HISTORY_LIMIT).map(metadataOnly)
    if (safe.length === 0) storage.removeItem(HISTORY_KEY)
    else storage.setItem(HISTORY_KEY, JSON.stringify(safe))
  } catch {
    // Storage can be blocked or full. History is a convenience, so ignore it.
  }
}

/** A saved session that was still running when the app closed can no longer be tracked. */
export function isFinishedState(status: string): boolean {
  return FINISHED.has(status)
}