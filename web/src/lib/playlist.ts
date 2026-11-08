import type { Entry } from './api'

// playable: the entries that can go in a play queue (audio and video files on online drives).
export function playable(entries: Entry[]): Entry[] {
  return entries.filter((e) => (e.kind === 'video' || e.kind === 'audio') && !e.offline && !e.broken)
}

// nextIndex: the track after i, or -1 at the end.
export function nextIndex(i: number, len: number): number {
  return i >= 0 && i + 1 < len ? i + 1 : -1
}

// prevIndex: like a music player, "previous" restarts the current track once it has played
// for more than 3 s; otherwise it goes to the track before (or restarts the first one).
export function prevIndex(i: number, len: number, posSec: number): { index: number; restart: boolean } {
  if (len === 0 || i < 0) return { index: -1, restart: false }
  if (posSec > 3 || i === 0) return { index: i, restart: true }
  return { index: i - 1, restart: false }
}
