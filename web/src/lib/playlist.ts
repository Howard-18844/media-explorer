import type { Entry } from './api'

// playable: the entries that can go in a play queue (audio and video files on online drives).
export function playable(entries: Entry[]): Entry[] {
  return entries.filter((e) => (e.kind === 'video' || e.kind === 'audio') && !e.offline && !e.broken)
}

export type Repeat = 'off' | 'all' | 'one'

// shuffled: every index of the queue once, in random order, starting with `first`.
export function shuffled(len: number, first: number, rnd: () => number = Math.random): number[] {
  const rest = Array.from({ length: len }, (_, i) => i).filter((i) => i !== first)
  for (let i = rest.length - 1; i > 0; i--) {
    const j = Math.floor(rnd() * (i + 1))
    ;[rest[i], rest[j]] = [rest[j], rest[i]]
  }
  return first >= 0 && first < len ? [first, ...rest] : rest
}

// nextIndex: the track after i, or -1 at the end. order: the shuffled order, if any; wrap: go round.
export function nextIndex(i: number, len: number, order: number[] | null = null, wrap = false): number {
  const at = order ? order.indexOf(i) : i
  if (at < 0 || i >= len) return -1
  const n = at + 1 < len ? at + 1 : wrap ? 0 : -1
  return n < 0 || !order ? n : order[n]
}

// prevIndex: like a music player, "previous" restarts the current track once it has played
// for more than 3 s; otherwise it goes to the track before (or restarts the first one).
export function prevIndex(i: number, len: number, posSec: number, order: number[] | null = null): { index: number; restart: boolean } {
  if (len === 0 || i < 0) return { index: -1, restart: false }
  const at = order ? order.indexOf(i) : i
  if (posSec > 3 || at <= 0) return { index: i, restart: true }
  return { index: order ? order[at - 1] : at - 1, restart: false }
}
