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

// workQueue: the queue of a work, without its PV and without second copies of a track in another
// format (same name without the extension, same length within a second). The copy next to the
// pressed track stays; the pressed track itself always does, and so does what has no known length.
export function workQueue(list: Entry[], pressed: Entry, pv?: string): Entry[] {
  const cut = (e: Entry) => {
    const dot = e.name.lastIndexOf('.')
    return dot > 0 ? [e.name.slice(0, dot).toLowerCase(), e.name.slice(dot + 1).toLowerCase()] : [e.name.toLowerCase(), '']
  }
  const dir = (e: Entry) => e.path.slice(0, e.path.lastIndexOf('/'))
  const near = (e: Entry) => (e.path === pressed.path ? 0 : dir(e) === dir(pressed) ? 1 : 2)
  const kept = new Map<string, { ext: string; ms: number }[]>() // by name without extension
  const out = new Set<string>()
  for (const e of [...list].sort((a, b) => near(a) - near(b))) {
    if (e.path !== pressed.path && e.path === pv) continue
    const [name, ext] = cut(e)
    const ms = e.durationMs ?? 0
    const same = kept.get(name) ?? []
    if (e.path !== pressed.path && ms && same.some((k) => k.ext !== ext && k.ms && Math.abs(k.ms - ms) <= 1000)) continue
    kept.set(name, [...same, { ext, ms }])
    out.add(e.path)
  }
  return list.filter((e) => out.has(e.path))
}
