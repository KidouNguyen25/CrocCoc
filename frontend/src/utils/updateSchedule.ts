export const UPDATE_CHECK_INTERVAL_MS = 6 * 60 * 60 * 1000
export const UPDATE_CHECK_START_DELAY_MS = 1500
export const UPDATE_CHECK_SETTING = 'croccoc.autoCheckUpdates.v1'
export const UPDATE_DOWNLOAD_SETTING = 'croccoc.autoDownloadUpdates.v1'

export function readUpdatePreference(storage: Pick<Storage, 'getItem'>, key: string): boolean {
  try {
    return storage.getItem(key) !== 'false'
  } catch {
    return true
  }
}

export function saveUpdatePreference(storage: Pick<Storage, 'setItem'>, key: string, enabled: boolean): void {
  try {
    storage.setItem(key, String(enabled))
  } catch {
    // Settings remain effective for this process if storage is unavailable.
  }
}

type Schedule = (callback: () => void, delay: number) => () => void
const scheduleAfter: Schedule = (callback, delay) => {
  const timer = setTimeout(callback, delay)
  return () => clearTimeout(timer)
}

// Delay the initial check and schedule the next only after the current
// check settles. Cleanup cancels future callbacks, including after a slow
// request finishes. The caller separately guards manual/automatic overlap.
export function scheduleUpdateChecks(
  check: () => Promise<void>,
  schedule: Schedule = scheduleAfter,
): () => void {
  let stopped = false
  let cancel = () => {}
  const run = async () => {
    if (stopped) return
    try {
      await check()
    } catch {
      // A transient failure must not stop future checks.
    } finally {
      if (!stopped) cancel = schedule(() => void run(), UPDATE_CHECK_INTERVAL_MS)
    }
  }
  cancel = schedule(() => void run(), UPDATE_CHECK_START_DELAY_MS)
  return () => {
    stopped = true
    cancel()
  }
}
