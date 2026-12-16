export interface SpeedSample {
  t: number
  bytes: number
}

const WINDOW_MS = 8000
const MIN_SPAN_MS = 1000

/** Convert a wire byte value to a safe number, or undefined when invalid. */
export function toSafeBytes(value: unknown): number | undefined {
  const num = typeof value === 'string' ? Number(value) : value
  return typeof num === 'number' && Number.isSafeInteger(num) && num >= 0 ? num : undefined
}

/** Add a sample and keep only the recent window. A byte counter that goes backwards restarts the window. */
export function pushSpeedSample(samples: SpeedSample[], t: number, bytes: number): SpeedSample[] {
  const last = samples[samples.length - 1]
  const base = last && (bytes < last.bytes || t < last.t) ? [] : samples
  return [...base, { t, bytes }].filter((sample) => t - sample.t <= WINDOW_MS)
}

/** Average bytes per second over the window, or undefined until at least one second of data exists. */
export function estimateSpeed(samples: SpeedSample[]): number | undefined {
  if (samples.length < 2) return undefined
  const first = samples[0]
  const last = samples[samples.length - 1]
  const span = last.t - first.t
  if (span < MIN_SPAN_MS) return undefined
  const rate = ((last.bytes - first.bytes) * 1000) / span
  return rate > 0 ? rate : undefined
}
