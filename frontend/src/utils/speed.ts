export interface SpeedSample {
  t: number
  bytes: number
}

const WINDOW_MS = 8000
const MIN_SPAN_MS = 1000

/** Convert a wire byte value to a safe number, or undefined when invalid. */
export function toSafeBytes(value: unknown): number | undefined {
  if (typeof value === 'string' && !/^[0-9]+$/.test(value)) return undefined
  const num = typeof value === 'string' ? Number(value) : value
  return typeof num === 'number' && Number.isSafeInteger(num) && num >= 0 ? num : undefined
}

/** Add a sample and keep only the recent window. A byte counter that goes backwards restarts the window. */
export function pushSpeedSample(samples: SpeedSample[], t: number, bytes: number): SpeedSample[] {
  if (!Number.isFinite(t) || t < 0 || toSafeBytes(bytes) === undefined) return samples
  const last = samples[samples.length - 1]
  const base = last && (bytes < last.bytes || t < last.t) ? [] : samples
  const recent = [...base, { t, bytes }].filter((sample) => t - sample.t <= WINDOW_MS)
  // Preserve the oldest in-window sample for the rate estimate, even during bursts.
  return recent.length > 256 ? [recent[0], ...recent.slice(-255)] : recent
}

/** Average bytes per second over the window, or undefined until at least one second of data exists. */
export function estimateSpeed(samples: SpeedSample[]): number | undefined {
  if (samples.length < 2) return undefined
  const first = samples[0]
  const last = samples[samples.length - 1]
  const span = last.t - first.t
  if (!Number.isFinite(span) || span < MIN_SPAN_MS) return undefined
  if (toSafeBytes(first.bytes) === undefined || toSafeBytes(last.bytes) === undefined) return undefined
  const rate = ((last.bytes - first.bytes) * 1000) / span
  return Number.isFinite(rate) && rate > 0 ? rate : undefined
}
