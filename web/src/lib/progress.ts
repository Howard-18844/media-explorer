// Watch-progress rules, matching the server (§5.13): under 10 s is "not started", and within the
// last 5 % or the last 30 s of the duration (whichever is larger) is "finished".

export type Progress = { positionMs: number; durationMs: number }

export const MIN_START_MS = 10_000

export function isFinished(posMs: number, durMs: number): boolean {
  if (!(durMs > 0)) return false
  return durMs - posMs <= Math.max(durMs * 0.05, 30_000)
}

// countsAsWatched: playing this far marks the file as watched (the server applies the same rule).
// At most the last quarter counts, so a short clip has to be played.
export function countsAsWatched(posMs: number, durMs: number): boolean {
  return durMs > 0 && durMs - posMs <= Math.min(Math.max(durMs * 0.05, 30_000), durMs / 4)
}

// resumeAt: where to start playing, in ms (0 = from the beginning).
export function resumeAt(p: Progress | null | undefined): number {
  if (!p || !(p.positionMs >= MIN_START_MS)) return 0
  if (isFinished(p.positionMs, p.durationMs)) return 0
  return p.positionMs
}

// fraction: 0..1 for a progress bar.
export function fraction(p: Progress | null | undefined): number {
  if (!p || !(p.durationMs > 0)) return 0
  return Math.max(0, Math.min(1, p.positionMs / p.durationMs))
}

// How often progress is saved while playing.
export const SAVE_EVERY_MS = 10_000
export function shouldSave(now: number, lastSaved: number): boolean {
  return now - lastSaved >= SAVE_EVERY_MS
}
