// A remuxed stream has no range requests: the browser only knows the time since the stream
// started at `offset`. These helpers turn that into real media time and back.

export function displayTime(offsetSec: number, elementSec: number): number {
  return offsetSec + (Number.isFinite(elementSec) ? elementSec : 0)
}

export function clampSeek(t: number, durationSec: number): number {
  if (!Number.isFinite(t) || t < 0) return 0
  if (durationSec > 0 && t > durationSec - 1) return Math.max(0, durationSec - 1)
  return t
}

// withStart: the remux URL starting at t seconds (t rounded up to the millisecond, so a keyframe time
// never rounds down to before the keyframe; 0 adds nothing).
export function withStart(url: string, t: number): string {
  if (!(t > 0)) return url
  return url + (url.includes('?') ? '&' : '?') + 't=' + Math.ceil(t * 1000) / 1000
}
